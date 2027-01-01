package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Embedded-terminal command capture.
//
// GitGummy launches the user's shell with startup-file shims that load the
// user's own zsh/bash configuration unchanged and then install hooks emitting
// OSC 133 command boundaries on the terminal:
//
//	ESC ] 133;C;<base64(command line)> BEL   command about to run
//	ESC ] 133;G BEL                          GitGummy private "ack" request
//	ESC ] 133;D;<exit code> BEL              command finished, prompt is back
//
// The private 133;G marker lets a hook wait (on an inherited pipe) until
// GitGummy has captured its "before" checkpoint. Without it a fast command
// such as `rm tracked.txt` could finish before the snapshot was taken, and the
// undo entry would miss the change. The scanner strips every 133; marker, so
// none of this reaches the terminal view.

const (
	// shellIntegrationDirPrefix names the per-process temporary directory that
	// holds the generated startup-file shims.
	shellIntegrationDirPrefix = "gitgummy-shell-"

	zshShimDirName = "zsh"
	bashShimName   = "bashrc"

	// userZdotdirEnv carries the user's original ZDOTDIR to the zsh shims
	// (empty when it was unset). The shims restore it before sourcing each of
	// the user's own startup files so those files see their normal environment.
	userZdotdirEnv = "GITGUMMY_USER_ZDOTDIR"

	// shellAckFDEnv tells the hooks that fd 3 is the checkpoint handshake pipe.
	shellAckFDEnv = "GITGUMMY_ACK_FD"
	shellAckFD    = 3
)

var (
	shellIntegrationMu   sync.Mutex
	shellIntegrationPath string
)

// ensureShellIntegration lazily creates the per-process directory holding the
// zsh and bash startup shims and writes the shims once. If the directory was
// removed by a previous ServiceShutdown it is recreated, so repeated Start
// calls keep working.
func ensureShellIntegration() (string, error) {
	shellIntegrationMu.Lock()
	defer shellIntegrationMu.Unlock()

	if shellIntegrationPath != "" {
		if info, err := os.Stat(shellIntegrationPath); err == nil && info.IsDir() {
			return shellIntegrationPath, nil
		}
		shellIntegrationPath = ""
	}

	dir, err := os.MkdirTemp("", shellIntegrationDirPrefix+"*")
	if err != nil {
		return "", err
	}
	if err := writeShellIntegration(dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	shellIntegrationPath = dir
	return dir, nil
}

// cleanupShellIntegration removes the generated shims. It is best-effort and
// idempotent; a later ensureShellIntegration call creates a fresh directory.
func cleanupShellIntegration() {
	shellIntegrationMu.Lock()
	defer shellIntegrationMu.Unlock()
	if shellIntegrationPath == "" {
		return
	}
	_ = os.RemoveAll(shellIntegrationPath)
	shellIntegrationPath = ""
}

func writeShellIntegration(dir string) error {
	zshDir := filepath.Join(dir, zshShimDirName)
	if err := os.MkdirAll(zshDir, 0o700); err != nil {
		return err
	}
	files := []struct {
		name string
		data string
	}{
		{filepath.Join(zshDir, ".zshenv"), zshZdotdirFor(dir, "zshenv")},
		{filepath.Join(zshDir, ".zprofile"), zshZdotdirFor(dir, "zprofile")},
		{filepath.Join(zshDir, ".zshrc"), zshZdotdirFor(dir, "zshrc")},
		{filepath.Join(dir, bashShimName), bashRcShim},
	}
	for _, f := range files {
		if err := os.WriteFile(f.name, []byte(f.data), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// shellLaunchArgs returns the argv and extra environment for launching shell
// with GitGummy's startup shims. When hooks is false the caller should use the
// plain "-l" launch (unknown shells, or if the shims could not be created).
func shellLaunchArgs(shell string) (args, env []string, hooks bool) {
	switch filepath.Base(shell) {
	case "zsh":
		dir, err := ensureShellIntegration()
		if err != nil {
			return []string{"-l"}, nil, false
		}
		return []string{"-i", "-l"}, []string{
			"ZDOTDIR=" + filepath.Join(dir, zshShimDirName),
			userZdotdirEnv + "=" + os.Getenv("ZDOTDIR"),
		}, true
	case "bash":
		dir, err := ensureShellIntegration()
		if err != nil {
			return []string{"-l"}, nil, false
		}
		return []string{"--rcfile", filepath.Join(dir, bashShimName), "-i"}, nil, true
	default:
		return []string{"-l"}, nil, false
	}
}

// zshZdotdirFor renders the shim for one zsh startup file, with dir as the
// baked-in integration directory. Each shim restores the user's real ZDOTDIR,
// sources the user's corresponding file untouched, and then points ZDOTDIR
// back at the shim directory so zsh reads our next shim. The .zshrc shim
// additionally restores the user's ZDOTDIR for good before installing the
// hooks, so commands, .zlogin and .zlogout see the normal environment.
func zshZdotdirFor(dir, file string) string {
	shimDir := shellSingleQuote(filepath.Join(dir, zshShimDirName))
	restore := `if [[ -n "${__gitgummy_real_zdotdir-}" ]]; then
  export ZDOTDIR="$__gitgummy_real_zdotdir"
else
  unset ZDOTDIR
fi`
	repoint := `if [[ -n "${ZDOTDIR-}" ]]; then
  __gitgummy_real_zdotdir="$ZDOTDIR"
else
  __gitgummy_real_zdotdir="$HOME"
fi
export ZDOTDIR="$__gitgummy_shim_dir"`

	var b strings.Builder
	b.WriteString("# GitGummy zsh shell integration. Loads the user's own startup files\n")
	b.WriteString("# untouched, then installs OSC 133 command tracking hooks.\n")
	b.WriteString("__gitgummy_shim_dir=" + shimDir + "\n")
	switch file {
	case "zshenv":
		b.WriteString(`# The launch overrides ZDOTDIR; put the user's value back before reading
# their .zshenv (or unset it when they had none, so $HOME is used).
__gitgummy_real_zdotdir=${GITGUMMY_USER_ZDOTDIR-}
unset GITGUMMY_USER_ZDOTDIR
`)
		b.WriteString(restore + "\n")
		b.WriteString(`if [[ -f "${ZDOTDIR:-$HOME}/.zshenv" ]]; then
  builtin source "${ZDOTDIR:-$HOME}/.zshenv"
fi

# The user's .zshenv may set ZDOTDIR; remember where their config really
# lives, then return to our shims so .zprofile/.zshrc come from here.
`)
		b.WriteString(repoint + "\n")
	case "zprofile":
		b.WriteString(restore + "\n")
		b.WriteString(`if [[ -f "${ZDOTDIR:-$HOME}/.zprofile" ]]; then
  builtin source "${ZDOTDIR:-$HOME}/.zprofile"
fi

`)
		b.WriteString(repoint + "\n")
	case "zshrc":
		b.WriteString(restore + "\n")
		b.WriteString(`if [[ -f "${ZDOTDIR:-$HOME}/.zshrc" ]]; then
  builtin source "${ZDOTDIR:-$HOME}/.zshrc"
fi

# /etc/zshrc and user files that never set HISTFILE default it to
# ${ZDOTDIR}/.zsh_history while ZDOTDIR points at our temporary shims. Put it
# back under the user's real config directory so history is not lost.
if [[ -n "${HISTFILE-}" && "$HISTFILE" == "$__gitgummy_shim_dir"/* ]]; then
  HISTFILE="${__gitgummy_real_zdotdir}/${HISTFILE#"$__gitgummy_shim_dir"/}"
fi

# Restore the user's normal ZDOTDIR so their commands and the remaining
# startup files (.zlogin/.zlogout) see the environment they expect.
`)
		b.WriteString(restore + "\n")
		b.WriteString(zshHooks)
	}
	return b.String()
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// The zsh hooks are installed after the user's .zshrc, so a user precmd/preexec
// hook can neither replace them nor run after they emit. zsh preserves $? for
// each precmd hook, so the exit status read here is the command's own.
const zshHooks = `
# --- GitGummy command tracking ---------------------------------------------
__gitgummy_emit() {
  # Write to the controlling terminal so redirections of a command cannot
  # capture the markers; fall back to stdout when there is no tty.
  printf "$@" > /dev/tty 2>/dev/null || printf "$@"
}
__gitgummy_ack_wait() {
  if [[ "${GITGUMMY_ACK_FD-}" == 3 ]]; then
    IFS= read -r -t 10 -u 3 _ 2>/dev/null || true
  fi
}
__gitgummy_preexec() {
  local __gitgummy_b64
  __gitgummy_b64=$(printf '%s' "$1" | command base64 | command tr -d '\n')
  __gitgummy_emit '\033]133;C;%s\007' "$__gitgummy_b64"
  # Ask GitGummy to snapshot the repository and wait for its acknowledgement
  # before the command gets to change anything.
  __gitgummy_emit '\033]133;G\007'
  __gitgummy_ack_wait
  return 0
}
__gitgummy_precmd() {
  local __gitgummy_status=$?
  __gitgummy_emit '\033]133;D;%s\007' "$__gitgummy_status"
  return 0
}
autoload -Uz add-zsh-hook
add-zsh-hook preexec __gitgummy_preexec
add-zsh-hook precmd __gitgummy_precmd
unset __gitgummy_shim_dir __gitgummy_real_zdotdir
`

// bashRcShim is passed to bash via --rcfile. bash does not read /etc/profile
// or the login profile when --rcfile is used, so the shim sources them first,
// then ~/.bashrc, preserving whatever PROMPT_COMMAND the user's files set.
//
// bash 3.2 (macOS) has no PS0, so pre-exec capture uses a DEBUG trap. The trap
// fires before every simple command; only the first firing of a command line
// announces the command, using `history 1` to recover the full line. The
// PROMPT_COMMAND wrapper closes the command and reports the exit status that
// the DEBUG trap saved just before PROMPT_COMMAND was invoked.
const bashRcShim = `# GitGummy bash shell integration (sourced through --rcfile).
# Run the files a login shell would read, then the interactive ~/.bashrc.
if [ -r /etc/profile ]; then
  . /etc/profile
fi
if [ -r "$HOME/.bash_profile" ]; then
  . "$HOME/.bash_profile"
elif [ -r "$HOME/.bash_login" ]; then
  . "$HOME/.bash_login"
elif [ -r "$HOME/.profile" ]; then
  . "$HOME/.profile"
fi
if [ -r "$HOME/.bashrc" ]; then
  . "$HOME/.bashrc"
fi

# --- GitGummy command tracking ---------------------------------------------
# Keep every command the user's startup files put in PROMPT_COMMAND (bash 3.2
# uses a string; newer bash may use an array) and wrap it. Unset first so
# assigning a scalar cannot leave stale array elements in newer bash.
__gitgummy_user_prompt_commands=("${PROMPT_COMMAND[@]-}")
unset PROMPT_COMMAND

__gitgummy_in_prompt=0
__gitgummy_line_open=0
__gitgummy_last_status=0

__gitgummy_emit() {
  # Write to the controlling terminal so redirections of a command cannot
  # capture the markers; fall back to stdout when there is no tty.
  printf "$@" > /dev/tty 2>/dev/null || printf "$@"
}
__gitgummy_set_status() {
  return "$1"
}
__gitgummy_ack() {
  if [ "${GITGUMMY_ACK_FD-}" = 3 ]; then
    IFS= read -r -t 10 -u 3 __gitgummy_ack_reply 2>/dev/null || true
  fi
}
__gitgummy_debug_trap() {
  local __gitgummy_rc=$?
  if [ "$__gitgummy_in_prompt" = 1 ]; then
    return 0
  fi
  # The trap also fires for the PROMPT_COMMAND invocation itself (at startup
  # and after an empty line). That is not a user command. When a command line
  # is open, this firing sees the user command's real exit status (the prompt
  # wrapper cannot, as the trap runs first), so remember it.
  if [ "${BASH_COMMAND-}" = "__gitgummy_prompt_command" ]; then
    if [ "$__gitgummy_line_open" = 1 ]; then
      __gitgummy_last_status=$__gitgummy_rc
    fi
    return 0
  fi
  if [ "$__gitgummy_line_open" = 1 ]; then
    return 0
  fi
  __gitgummy_line_open=1

  local __gitgummy_line __gitgummy_num __gitgummy_cmd __gitgummy_b64
  __gitgummy_line=$(HISTTIMEFORMAT= builtin history 1 2>/dev/null)
  # history 1 prints "  <number>  <command line>"; strip the number, an
  # optional "*" modified marker, and surrounding whitespace.
  __gitgummy_line=${__gitgummy_line#"${__gitgummy_line%%[![:space:]]*}"}
  __gitgummy_num=${__gitgummy_line%%[![:digit:]]*}
  __gitgummy_line=${__gitgummy_line#"$__gitgummy_num"}
  __gitgummy_line=${__gitgummy_line#\*}
  __gitgummy_line=${__gitgummy_line#"${__gitgummy_line%%[![:space:]]*}"}
  __gitgummy_cmd=$__gitgummy_line

  __gitgummy_b64=$(printf '%s' "$__gitgummy_cmd" | command base64 | command tr -d '\n')
  __gitgummy_emit '\033]133;C;%s\007' "$__gitgummy_b64"
  # Ask GitGummy to snapshot the repository and wait for its acknowledgement
  # before the command gets to change anything.
  __gitgummy_emit '\033]133;G\007'
  __gitgummy_ack
  return 0
}
__gitgummy_prompt_command() {
  __gitgummy_in_prompt=1
  # Returning a non-zero status from PROMPT_COMMAND would terminate an
  # interactive shell running with "set -e", so leave errexit off while the
  # prompt runs and restore it before returning in that case.
  local __gitgummy_errexit=0
  case $- in
    *e*) __gitgummy_errexit=1; set +e ;;
  esac

  # On a command line this is the status saved just before PROMPT_COMMAND was
  # invoked; on an empty line it is the status the previous prompt preserved,
  # which matches what an unwrapped PROMPT_COMMAND would see.
  local __gitgummy_status=$__gitgummy_last_status
  if [ "$__gitgummy_line_open" = 1 ]; then
    __gitgummy_emit '\033]133;D;%s\007' "$__gitgummy_status"
  fi
  __gitgummy_line_open=0

  local __gitgummy_uc
  for __gitgummy_uc in "${__gitgummy_user_prompt_commands[@]}"; do
    if [ -n "$__gitgummy_uc" ]; then
      # Make the command's exit status visible as $? to the user's command,
      # just as it would be in an unwrapped PROMPT_COMMAND.
      __gitgummy_set_status "$__gitgummy_status"
      eval "$__gitgummy_uc"
    fi
  done

  __gitgummy_last_status=$__gitgummy_status
  __gitgummy_in_prompt=0
  if [ "$__gitgummy_errexit" = 1 ]; then
    set -e
    return 0
  fi
  # Preserve $? for prompts that display it.
  return "$__gitgummy_status"
}
PROMPT_COMMAND=__gitgummy_prompt_command
# Install the trap last so enabling it does not fire for the setup commands
# above. The trap's first firing is the PROMPT_COMMAND invocation, which it
# recognizes and skips.
trap '__gitgummy_debug_trap' DEBUG
`

// ---- Streaming OSC 133 scanner -------------------------------------------
//
// The scanner is fed PTY output in arbitrary chunks. It passes every byte
// through unchanged except ESC ] 133;... (BEL | ESC \) markers, which it strips
// and decodes into command-start/command-done events. Other OSC sequences
// (window titles and the like), ANSI colours and UTF-8 text are untouched.
//
// A marker whose ESC / ESC ] / "133" prefix is split across reads is held until
// the next chunk decides what it is, and an incomplete UTF-8 sequence at the
// end of a chunk is held until its remaining bytes arrive, so partial sequences
// never leak into the visible stream.

const (
	// maxOSCBuffer bounds the payload kept for one OSC 133 marker. A marker
	// larger than this is malformed; it is stripped and skipped without letting
	// memory grow without bound.
	maxOSCBuffer = 1 << 20

	oscMarkerPrefix = "133;"
	// oscAckKind is GitGummy's private 133 subcommand: the hook asks the host
	// to acknowledge a command start after the "before" checkpoint is captured.
	oscAckKind = "G"
)

type oscEventKind byte

const (
	oscCommandStart oscEventKind = 'C'
	oscCommandDone  oscEventKind = 'D'
)

// oscEvent is one command boundary decoded from terminal output.
type oscEvent struct {
	Kind     oscEventKind
	Command  string // decoded command line for oscCommandStart
	ExitCode int    // command status for oscCommandDone
}

type oscScanState uint8

const (
	scanText oscScanState = iota
	scanEscape
	scanOSCPrefix // saw ESC ], matching the "133;" prefix
	scanOSC       // inside a 133; marker, collecting its payload
	scanOSCPass   // inside some other OSC, passing its bytes through
	scanOSCSkip   // 133 marker that exceeded maxOSCBuffer
)

// oscScanner incrementally decodes GitGummy's command markers from a terminal
// byte stream. The zero value is ready to use. It is not safe for concurrent
// use; each terminal session keeps its own scanner.
type oscScanner struct {
	state oscScanState

	// utf8Buf holds the leading bytes of an incomplete UTF-8 sequence at the
	// end of a chunk so it can be emitted whole on the next Feed.
	utf8Buf []byte

	// oscBuf holds the matched prefix bytes while deciding whether an OSC is a
	// 133 marker, or the marker payload once "133;" has matched.
	oscBuf []byte
	// oscMatched is true once the "133;" prefix has matched.
	oscMatched bool
	// oscEsc is true when the last byte seen inside a buffered OSC was ESC
	// (hold it until the next byte decides between the ESC \ terminator and an
	// ESC that is part of the payload).
	oscEsc bool
	// oscPassEsc is true when the last byte passed through in scanOSCPass was
	// ESC, so a following '\' closes the OSC.
	oscPassEsc bool

	// active is true between an accepted 133;C and its 133;D.
	active bool

	// ackRequests counts 133;G handshake markers seen since TakeAckRequests.
	ackRequests int
}

// Feed consumes a chunk of terminal output and returns the visible bytes and
// any command events completed by this chunk. Bytes belonging to an incomplete
// escape sequence or UTF-8 character at the end of data are held for the next
// call.
func (s *oscScanner) Feed(data []byte) (visible []byte, events []oscEvent) {
	for _, b := range data {
		switch s.state {
		case scanText:
			visible = s.feedText(visible, b)
		case scanEscape:
			visible, events = s.feedEscape(visible, events, b)
		case scanOSCPrefix:
			visible, events = s.feedOSCPrefix(visible, events, b)
		case scanOSC:
			visible, events = s.feedOSC(visible, events, b)
		case scanOSCPass:
			visible = s.feedOSCPass(visible, b)
		case scanOSCSkip:
			events = s.feedOSCSkip(events, b)
		}
	}
	return visible, events
}

// Flush ends the stream: it returns any held incomplete text bytes. An
// incomplete 133; marker is dropped rather than leaked; an ambiguous partial
// prefix (a lone ESC or ESC ] 133 without ';') is passed through unchanged.
func (s *oscScanner) Flush() (visible []byte, events []oscEvent) {
	visible = append(visible, s.utf8Buf...)
	s.utf8Buf = s.utf8Buf[:0]

	switch s.state {
	case scanEscape:
		visible = append(visible, 0x1b)
	case scanOSCPrefix:
		// The OSC was never confirmed to be a 133 marker: pass it through.
		visible = append(visible, 0x1b, ']')
		visible = append(visible, s.oscBuf...)
		if s.oscEsc {
			visible = append(visible, 0x1b)
		}
	case scanOSC:
		// A confirmed 133 marker with no terminator: drop it.
	case scanOSCPass:
		// Every byte was already emitted as it arrived.
	case scanOSCSkip:
		// Oversized marker, already dropped.
	}

	*s = oscScanner{}
	return visible, events
}

// TakeAckRequests returns and clears the number of 133;G handshake markers seen
// so far, so the caller can release that many shells waiting on the checkpoint
// handshake pipe.
func (s *oscScanner) TakeAckRequests() int {
	n := s.ackRequests
	s.ackRequests = 0
	return n
}

// reset drops all buffered state; used by tests and Flush.
func (s *oscScanner) reset() {
	*s = oscScanner{}
}

func (s *oscScanner) feedText(visible []byte, b byte) []byte {
	if len(s.utf8Buf) > 0 {
		if b >= 0x80 && b <= 0xBF {
			s.utf8Buf = append(s.utf8Buf, b)
			if len(s.utf8Buf) == utf8SeqLen(s.utf8Buf[0]) {
				visible = append(visible, s.utf8Buf...)
				s.utf8Buf = s.utf8Buf[:0]
			}
			return visible
		}
		// Not a valid continuation: pass the held bytes through unchanged and
		// process b normally.
		visible = append(visible, s.utf8Buf...)
		s.utf8Buf = s.utf8Buf[:0]
	}

	switch {
	case b == 0x1b:
		s.state = scanEscape
	case b < 0x80:
		visible = append(visible, b)
	default:
		if utf8SeqLen(b) > 0 {
			s.utf8Buf = append(s.utf8Buf[:0], b)
		} else {
			// Invalid lead byte: pass it through as-is.
			visible = append(visible, b)
		}
	}
	return visible
}

func (s *oscScanner) feedEscape(visible []byte, events []oscEvent, b byte) ([]byte, []oscEvent) {
	if b == ']' {
		s.state = scanOSCPrefix
		s.oscBuf = s.oscBuf[:0]
		s.oscMatched = false
		s.oscEsc = false
		s.oscPassEsc = false
		return visible, events
	}
	// Not an OSC: pass the ESC through and process b as ordinary text (if b is
	// another ESC this keeps us in scanEscape for the new one).
	visible = append(visible, 0x1b)
	s.state = scanText
	visible = s.feedText(visible, b)
	return visible, events
}

func (s *oscScanner) feedOSCPrefix(visible []byte, events []oscEvent, b byte) ([]byte, []oscEvent) {
	if s.oscEsc {
		if b == '\\' {
			// ESC \ terminated an OSC that never matched "133;": pass it all
			// through unchanged.
			visible = s.flushOSCPrefix(visible)
			visible = append(visible, 0x1b, '\\')
			s.oscEsc = false
			s.state = scanText
			return visible, events
		}
		// The ESC was payload, so the prefix cannot match any more. Pass
		// everything through and keep scanning for the terminator.
		visible = s.flushOSCPrefix(visible)
		visible = append(visible, 0x1b)
		s.oscEsc = false
		s.state = scanOSCPass
		s.oscPassEsc = true
		return s.feedOSCPass(visible, b), events
	}
	if b == 0x1b {
		s.oscEsc = true
		return visible, events
	}
	if b == 0x07 {
		visible = s.flushOSCPrefix(visible)
		visible = append(visible, b)
		s.state = scanText
		return visible, events
	}
	if b == oscMarkerPrefix[len(s.oscBuf)] {
		s.oscBuf = append(s.oscBuf, b)
		if len(s.oscBuf) == len(oscMarkerPrefix) {
			// ESC ] 133; — this is one of our markers; strip it and collect
			// the payload.
			s.oscMatched = true
			s.oscBuf = s.oscBuf[:0]
			s.state = scanOSC
		}
		return visible, events
	}
	// Prefix mismatch: this OSC is not ours; pass it through unchanged.
	visible = s.flushOSCPrefix(visible)
	s.state = scanOSCPass
	s.oscPassEsc = false
	return s.feedOSCPass(visible, b), events
}

func (s *oscScanner) feedOSC(visible []byte, events []oscEvent, b byte) ([]byte, []oscEvent) {
	if s.oscEsc {
		if b == '\\' {
			// ESC \ ends the marker; the ESC is not part of the payload.
			s.oscEsc = false
			events = s.finishMarker(events)
			s.state = scanText
			return visible, events
		}
		// ESC is payload; keep it and continue with b.
		if len(s.oscBuf) >= maxOSCBuffer {
			s.enterOSCSkip()
			return visible, events
		}
		s.oscBuf = append(s.oscBuf, 0x1b)
		s.oscEsc = false
	}
	switch b {
	case 0x1b:
		s.oscEsc = true
		return visible, events
	case 0x07:
		events = s.finishMarker(events)
		s.state = scanText
		return visible, events
	}
	if len(s.oscBuf) >= maxOSCBuffer {
		// Malformed or gigantic marker: stop buffering, strip the rest until
		// its terminator, and keep memory bounded.
		s.enterOSCSkip()
		return visible, events
	}
	s.oscBuf = append(s.oscBuf, b)
	return visible, events
}

func (s *oscScanner) feedOSCPass(visible []byte, b byte) []byte {
	visible = append(visible, b)
	if b == 0x07 {
		s.oscPassEsc = false
		s.state = scanText
		return visible
	}
	if s.oscPassEsc && b == '\\' {
		s.oscPassEsc = false
		s.state = scanText
		return visible
	}
	s.oscPassEsc = b == 0x1b
	return visible
}

func (s *oscScanner) feedOSCSkip(events []oscEvent, b byte) []oscEvent {
	if s.oscEsc {
		if b == '\\' {
			s.oscEsc = false
			s.resetMarkerState()
			s.state = scanText
			return events
		}
		s.oscEsc = false
	}
	switch b {
	case 0x1b:
		s.oscEsc = true
	case 0x07:
		s.resetMarkerState()
		s.state = scanText
	}
	return events
}

// flushOSCPrefix emits "ESC ]" plus the prefix bytes matched so far.
func (s *oscScanner) flushOSCPrefix(visible []byte) []byte {
	visible = append(visible, 0x1b, ']')
	visible = append(visible, s.oscBuf...)
	s.oscBuf = s.oscBuf[:0]
	return visible
}

func (s *oscScanner) enterOSCSkip() {
	s.resetMarkerState()
	s.state = scanOSCSkip
}

func (s *oscScanner) resetMarkerState() {
	s.oscBuf = s.oscBuf[:0]
	s.oscMatched = false
	s.oscEsc = false
}

// finishMarker decodes the payload of a complete 133; marker (the bytes after
// "133;") into events, tolerating user shell integrations that emit the same
// markers: a start is accepted only while no command is active, a done only
// while one is, and stray or nested markers are stripped silently.
func (s *oscScanner) finishMarker(events []oscEvent) []oscEvent {
	payload := string(s.oscBuf)
	s.resetMarkerState()

	kind, data, hasData := strings.Cut(payload, ";")
	switch kind {
	case "C":
		if s.active {
			return events
		}
		s.active = true
		cmd := ""
		if hasData && data != "" {
			if decoded, err := base64.StdEncoding.DecodeString(data); err == nil {
				cmd = string(decoded)
			} else if decoded, err := base64.RawStdEncoding.DecodeString(data); err == nil {
				cmd = string(decoded)
			}
			// Undecodable base64 is treated as an empty command.
		}
		events = append(events, oscEvent{Kind: oscCommandStart, Command: cmd})
	case "D":
		if !s.active {
			return events
		}
		s.active = false
		code := 0
		if hasData {
			field := data
			if i := strings.IndexByte(field, ';'); i >= 0 {
				field = field[:i]
			}
			if v, err := strconv.Atoi(strings.TrimSpace(field)); err == nil {
				code = v
			}
		}
		events = append(events, oscEvent{Kind: oscCommandDone, ExitCode: code})
	case oscAckKind:
		s.ackRequests++
	}
	return events
}

// utf8SeqLen returns the length of the UTF-8 sequence starting with lead byte
// b, or 0 when b cannot start a valid sequence.
func utf8SeqLen(b byte) int {
	switch {
	case b >= 0xC2 && b <= 0xDF:
		return 2
	case b >= 0xE0 && b <= 0xEF:
		return 3
	case b >= 0xF0 && b <= 0xF4:
		return 4
	default:
		return 0
	}
}

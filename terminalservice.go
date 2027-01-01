package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"gitgummy/internal/git"

	"github.com/creack/pty"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	terminalOutputEvent      = "terminal:output"
	terminalExitEvent        = "terminal:exit"
	terminalCommandDoneEvent = "terminal:command-done"
)

// TerminalOutput is one chunk of shell output. Data is base64: raw bytes may
// split multi-byte UTF-8 sequences, so they are not sent as plain strings.
type TerminalOutput struct {
	ID   string `json:"id"`
	Data string `json:"data"`
}

// TerminalCommandDone is emitted when a command run in a terminal finishes
// and its checkpoint has been captured. Recorded reports whether the command
// changed the repository and became an undo entry.
type TerminalCommandDone struct {
	ID       string `json:"id"`
	Dir      string `json:"dir"`
	Command  string `json:"command"`
	ExitCode int    `json:"exitCode"`
	Recorded bool   `json:"recorded"`
	Label    string `json:"label,omitempty"`
}

type terminalSession struct {
	ptmx *os.File
	cmd  *exec.Cmd
	ack  *os.File      // write end of the checkpoint handshake pipe; nil without hooks
	done chan struct{} // closed once the shell has exited
}

// terminalActiveCommand is the command line announced by 133;C whose "before"
// checkpoint is being kept until its 133;D arrives.
type terminalActiveCommand struct {
	command   string
	before    git.RepoCheckpoint
	hasBefore bool
}

// How long a shell gets to end its jobs after SIGHUP before it is killed.
const terminalHangupGrace = 2 * time.Second

// TerminalService runs interactive shells attached to ptys, one per session
// id (the frontend uses one per repository tab), so a command keeps running
// while another tab is shown.
type TerminalService struct {
	mu       sync.Mutex
	sessions map[string]*terminalSession
	tokenFn  func() string

	// commandDone, when set (tests), is called after the Wails event for every
	// finished command. It is called after the checkpoint has been recorded.
	commandDone func(TerminalCommandDone)
}

// Start launches the user's shell in dir as session id, replacing a running
// session with the same id.
func (t *TerminalService) Start(id, dir string, cols, rows int) error {
	if id == "" {
		return errors.New("terminal session id is required")
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("not a directory: %s", dir)
	}

	t.Stop(id)

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	args, hookEnv, hooks := shellLaunchArgs(shell)
	cmd := exec.Command(shell, args...)
	cmd.Dir = dir
	env := append(os.Environ(), "TERM=xterm-256color")
	env = append(env, hookEnv...)
	if t.tokenFn != nil && os.Getenv("GH_TOKEN") == "" {
		if tok := t.tokenFn(); tok != "" {
			env = append(env, "GH_TOKEN="+tok)
		}
	}

	// The hooks wait for a newline on this pipe before running a command, so
	// the "before" checkpoint is always captured before the command can change
	// the repository. The child inherits the read end as fd 3.
	var ackRead, ackWrite *os.File
	if hooks {
		if r, w, err := os.Pipe(); err == nil {
			ackRead, ackWrite = r, w
			cmd.ExtraFiles = []*os.File{ackRead}
			env = append(env, fmt.Sprintf("%s=%d", shellAckFDEnv, shellAckFD))
		}
	}
	cmd.Env = env

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if ackRead != nil {
		_ = ackRead.Close()
	}
	if err != nil {
		if ackWrite != nil {
			_ = ackWrite.Close()
		}
		return fmt.Errorf("failed to start shell: %w", err)
	}

	s := &terminalSession{ptmx: ptmx, cmd: cmd, ack: ackWrite, done: make(chan struct{})}
	t.mu.Lock()
	if t.sessions == nil {
		t.sessions = map[string]*terminalSession{}
	}
	t.sessions[id] = s
	t.mu.Unlock()

	go t.pump(id, s)
	return nil
}

func (t *TerminalService) pump(id string, s *terminalSession) {
	defer func() {
		if s.ack != nil {
			_ = s.ack.Close()
			s.ack = nil
		}
	}()

	readDone := make(chan struct{})
	go func() {
		_ = s.cmd.Wait()
		close(s.done)
		// A job that outlives the shell (disowned, nohup) can keep the pty
		// open and the read below blocked; once the shell is gone, give the
		// reader a moment to drain the last output, then close the pty.
		select {
		case <-readDone:
		case <-time.After(200 * time.Millisecond):
			_ = s.ptmx.Close()
		}
	}()

	scanner := &oscScanner{}
	var active *terminalActiveCommand

	// handleChunk runs the scanner over PTY bytes, forwards only the visible
	// output, and turns command markers into checkpoints/undo entries.
	handleChunk := func(data []byte) {
		visible, events := scanner.Feed(data)
		emitTerminalOutput(id, visible)
		for _, ev := range events {
			switch ev.Kind {
			case oscCommandStart:
				// A command can only start when none is active (the scanner
				// ignores nested C markers).
				active = &terminalActiveCommand{command: ev.Command}
				if before, err := git.CaptureCheckpoint(s.cmd.Dir); err == nil {
					active.before = before
					active.hasBefore = true
				}
				// On failure (for example a non-git directory) the command is
				// still tracked for its callback, but nothing is recorded.
			case oscCommandDone:
				if active == nil {
					continue
				}
				finished := active
				active = nil
				t.finishTerminalCommand(id, s.cmd.Dir, finished, ev.ExitCode)
			}
		}
		// Release shells waiting on the checkpoint handshake only after the
		// start events above have captured their "before" checkpoints.
		if n := scanner.TakeAckRequests(); n > 0 && s.ack != nil {
			for i := 0; i < n; i++ {
				if _, err := s.ack.Write([]byte("\n")); err != nil {
					break
				}
			}
		}
	}

	buf := make([]byte, 8192)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			handleChunk(buf[:n])
		}
		if err != nil {
			// End of stream: release any held partial text as visible output.
			visible, _ := scanner.Flush()
			emitTerminalOutput(id, visible)
			break
		}
	}
	close(readDone)
	<-s.done
	_ = s.ptmx.Close()

	t.mu.Lock()
	current := t.sessions[id] == s
	if current {
		delete(t.sessions, id)
	}
	t.mu.Unlock()

	// Only report an exit the user did not ask for (Stop removes it first).
	if current {
		if app := application.Get(); app != nil {
			app.Event.Emit(terminalExitEvent, id)
		}
	}
}

// finishTerminalCommand captures the "after" checkpoint, records the command
// as a terminal undo action when both checkpoints are available, and reports
// the result as an event and (for tests) the commandDone callback.
func (t *TerminalService) finishTerminalCommand(id, dir string, active *terminalActiveCommand, exitCode int) {
	cmdText := strings.TrimSpace(active.command)
	label := "Terminal: " + cmdText
	if cmdText == "" {
		label = "Terminal: command"
	}

	recorded := false
	if active.hasBefore {
		if after, err := git.CaptureCheckpoint(dir); err == nil {
			if ok, err := git.RecordAction(dir, git.UndoSourceTerminal, label, active.before, after); err == nil {
				recorded = ok
			}
		}
	}

	payload := TerminalCommandDone{
		ID:       id,
		Dir:      dir,
		Command:  active.command,
		ExitCode: exitCode,
		Recorded: recorded,
		Label:    label,
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(terminalCommandDoneEvent, payload)
	}
	if fn := t.commandDone; fn != nil {
		fn(payload)
	}
}

// emitTerminalOutput sends one chunk of visible terminal output to the
// frontend. Empty chunks are skipped.
func emitTerminalOutput(id string, data []byte) {
	if len(data) == 0 {
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(terminalOutputEvent, TerminalOutput{ID: id, Data: base64.StdEncoding.EncodeToString(data)})
	}
}

func (t *TerminalService) session(id string) *terminalSession {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sessions[id]
}

// Write sends user keystrokes to session id.
func (t *TerminalService) Write(id, data string) error {
	s := t.session(id)
	if s == nil {
		return errors.New("terminal is not running")
	}
	_, err := s.ptmx.WriteString(data)
	return err
}

// Resize updates the pty window size of session id.
func (t *TerminalService) Resize(id string, cols, rows int) error {
	s := t.session(id)
	if s == nil {
		return nil
	}
	return pty.Setsize(s.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// Stop terminates session id, if it is running.
func (t *TerminalService) Stop(id string) {
	t.mu.Lock()
	s := t.sessions[id]
	delete(t.sessions, id)
	t.mu.Unlock()
	stopSession(s)
}

// ServiceShutdown stops every shell when the app quits and waits for them,
// so their jobs are not left running.
func (t *TerminalService) ServiceShutdown() error {
	t.mu.Lock()
	sessions := t.sessions
	t.sessions = nil
	t.mu.Unlock()
	for _, s := range sessions {
		stopSession(s)
	}
	for _, s := range sessions {
		select {
		case <-s.done:
		case <-time.After(terminalHangupGrace + time.Second):
		}
	}
	// The startup shims are no longer needed once every shell has exited. A
	// later Start recreates the directory.
	cleanupShellIntegration()
	return nil
}

// stopSession hangs up the shell like closing a terminal window does: on
// SIGHUP the shell passes the hangup on to its jobs, background ones
// included, so `npm run dev &` does not outlive its tab. A plain kill would
// orphan those jobs. A shell that ignores the hangup is killed after a grace
// period. Jobs started with nohup or disowned keep running, as intended.
func stopSession(s *terminalSession) {
	if s == nil || s.cmd.Process == nil {
		return
	}
	_ = s.cmd.Process.Signal(syscall.SIGHUP)
	go func() {
		select {
		case <-s.done:
		case <-time.After(terminalHangupGrace):
			_ = s.cmd.Process.Kill()
		}
	}()
}

package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitgummy/internal/git"
)

// ---- OSC 133 scanner tests ------------------------------------------------

func oscC(cmd string) string {
	return "\x1b]133;C;" + base64.StdEncoding.EncodeToString([]byte(cmd)) + "\x07"
}

func oscD(code string) string {
	return "\x1b]133;D;" + code + "\x07"
}

func formatOSCEvents(events []oscEvent) string {
	var b strings.Builder
	for _, ev := range events {
		if ev.Kind == oscCommandStart {
			fmt.Fprintf(&b, "C(%q);", ev.Command)
		} else {
			fmt.Fprintf(&b, "D(%d);", ev.ExitCode)
		}
	}
	return b.String()
}

func scanAll(scanner *oscScanner, chunks ...string) ([]byte, []oscEvent) {
	var visible []byte
	var events []oscEvent
	for _, chunk := range chunks {
		v, e := scanner.Feed([]byte(chunk))
		visible = append(visible, v...)
		events = append(events, e...)
	}
	return visible, events
}

func TestOSCScannerChunkInvariance(t *testing.T) {
	stream := "hello " +
		oscC("git status") +
		"\x1b[31mred\x1b[0m\r\n" +
		oscD("0") +
		"\x1b]0;window title\x07" +
		"héllo ✓ 日本語\r\n" +
		"\x1b]133;A\x07prompt$ \x1b]133;B\x07" +
		oscC(`git commit --allow-empty -m "from terminal"`) +
		"ok" +
		oscD("1") +
		"\x1b]133;D;7\x07" + // stray D: must be stripped and ignored
		"\x1b]133;C;" + base64.StdEncoding.EncodeToString([]byte("plain")) + "\x1b\\" + // ST terminator
		oscD("0")

	wantVisible := "hello " +
		"\x1b[31mred\x1b[0m\r\n" +
		"\x1b]0;window title\x07" +
		"héllo ✓ 日本語\r\n" +
		"prompt$ " +
		"ok"
	wantEvents := formatOSCEvents([]oscEvent{
		{Kind: oscCommandStart, Command: "git status"},
		{Kind: oscCommandDone, ExitCode: 0},
		{Kind: oscCommandStart, Command: `git commit --allow-empty -m "from terminal"`},
		{Kind: oscCommandDone, ExitCode: 1},
		{Kind: oscCommandStart, Command: "plain"},
		{Kind: oscCommandDone, ExitCode: 0},
	})

	check := func(name string, chunks ...string) {
		t.Helper()
		scanner := &oscScanner{}
		visible, events := scanAll(scanner, chunks...)
		if string(visible) != wantVisible {
			t.Fatalf("%s: visible output mismatch\n got: %q\nwant: %q", name, visible, wantVisible)
		}
		if got := formatOSCEvents(events); got != wantEvents {
			t.Fatalf("%s: events mismatch\n got: %s\nwant: %s", name, got, wantEvents)
		}
	}

	check("whole stream", stream)
	check("byte at a time", func() []string {
		chunks := make([]string, 0, len(stream))
		for i := 0; i < len(stream); i++ {
			chunks = append(chunks, stream[i:i+1])
		}
		return chunks
	}()...)
	// Every two-chunk split, including splits in the middle of ESC, the
	// "133;" prefix, the base64 payload, ST and UTF-8 sequences.
	for i := 0; i <= len(stream); i++ {
		check(fmt.Sprintf("split at %d", i), stream[:i], stream[i:])
	}
	// A few other chunk sizes.
	for size := 2; size <= 13; size++ {
		var chunks []string
		for i := 0; i < len(stream); i += size {
			end := i + size
			if end > len(stream) {
				end = len(stream)
			}
			chunks = append(chunks, stream[i:end])
		}
		check(fmt.Sprintf("chunk size %d", size), chunks...)
	}
}

func TestOSCScannerHoldsPartialUTF8(t *testing.T) {
	scanner := &oscScanner{}

	// "✓" is E2 9C 93. A chunk ending inside it must not emit the partial bytes.
	visible, events := scanner.Feed([]byte("abc\xe2\x9c"))
	if string(visible) != "abc" || len(events) != 0 {
		t.Fatalf("partial UTF-8 leaked: visible=%q events=%v", visible, events)
	}
	visible, _ = scanner.Feed([]byte("\x93def"))
	if string(visible) != "✓def" {
		t.Fatalf("completed UTF-8 wrong: %q", visible)
	}

	// Trailing incomplete sequence is released by Flush.
	visible, _ = scanner.Feed([]byte("x\xe2\x9c"))
	if string(visible) != "x" {
		t.Fatalf("incomplete UTF-8 leaked early: %q", visible)
	}
	flushed, _ := scanner.Flush()
	if !bytes.Equal(flushed, []byte("\xe2\x9c")) {
		t.Fatalf("Flush = %q, want raw pending UTF-8 bytes", flushed)
	}
}

func TestOSCScannerStateTolerance(t *testing.T) {
	t.Run("stray done ignored", func(t *testing.T) {
		scanner := &oscScanner{}
		visible, events := scanAll(scanner, "a"+oscD("0")+"b")
		if string(visible) != "ab" || len(events) != 0 {
			t.Fatalf("visible=%q events=%v", visible, events)
		}
	})

	t.Run("nested start and duplicate done ignored", func(t *testing.T) {
		scanner := &oscScanner{}
		stream := oscC("first") + oscC("second") + oscD("2") + oscD("3") + oscC("third") + oscD("4")
		visible, events := scanAll(scanner, stream)
		if len(visible) != 0 {
			t.Fatalf("markers leaked: %q", visible)
		}
		want := "C(\"first\");D(2);C(\"third\");D(4);"
		if got := formatOSCEvents(events); got != want {
			t.Fatalf("events = %s, want %s", got, want)
		}
	})

	t.Run("plain and malformed payloads", func(t *testing.T) {
		scanner := &oscScanner{}
		stream := "\x1b]133;C\x07" + // plain C with no payload
			"\x1b]133;D\x07" + // missing exit code -> 0
			"\x1b]133;C;!!!not-base64!!!\x07" + // invalid base64 -> empty command
			"\x1b]133;D;notanumber\x07" + // invalid exit code -> 0
			"\x1b]133;D;5;extra\x07" + // stray D (first already closed)
			"\x1b]133;C;" + base64.RawStdEncoding.EncodeToString([]byte("unpadded")) + "\x07" +
			"\x1b]133;D;3;extra\x07"
		visible, events := scanAll(scanner, stream)
		if len(visible) != 0 {
			t.Fatalf("markers leaked: %q", visible)
		}
		want := `C("");D(0);C("");D(0);C("unpadded");D(3);`
		if got := formatOSCEvents(events); got != want {
			t.Fatalf("events = %s, want %s", got, want)
		}
	})

	t.Run("unknown 133 kinds and acks", func(t *testing.T) {
		scanner := &oscScanner{}
		stream := "\x1b]133;A\x07" + "\x1b]133;B\x07" + "\x1b]133;P;k=v\x07" +
			"\x1b]133;G\x07" + oscC("x") + "\x1b]133;G\x07" + oscD("0")
		visible, events := scanAll(scanner, stream)
		if len(visible) != 0 {
			t.Fatalf("markers leaked: %q", visible)
		}
		if got := formatOSCEvents(events); got != `C("x");D(0);` {
			t.Fatalf("events = %s", got)
		}
		if got := scanner.TakeAckRequests(); got != 2 {
			t.Fatalf("TakeAckRequests = %d, want 2", got)
		}
		if got := scanner.TakeAckRequests(); got != 0 {
			t.Fatalf("second TakeAckRequests = %d, want 0", got)
		}
	})

	t.Run("non-133 OSC and ANSI pass through", func(t *testing.T) {
		scanner := &oscScanner{}
		stream := "\x1b]0;title\x07\x1b[32mgreen\x1b[0m\x1b]1337;File=x\x1b\\\x1b]133;A\x07"
		visible, events := scanAll(scanner, stream)
		want := "\x1b]0;title\x07\x1b[32mgreen\x1b[0m\x1b]1337;File=x\x1b\\"
		if string(visible) != want {
			t.Fatalf("visible = %q, want %q", visible, want)
		}
		if len(events) != 0 {
			t.Fatalf("unexpected events: %v", events)
		}
	})
}

func TestOSCScannerBoundsOversizedMarker(t *testing.T) {
	scanner := &oscScanner{}
	// A huge 133 marker is stripped, skipped, and does not prevent later
	// markers from being decoded.
	visible, _ := scanner.Feed([]byte("\x1b]133;C;" + strings.Repeat("A", maxOSCBuffer+1024)))
	if len(visible) != 0 {
		t.Fatalf("oversized marker leaked %d bytes", len(visible))
	}
	if len(scanner.oscBuf) > maxOSCBuffer {
		t.Fatalf("marker buffer grew to %d bytes, above the %d bound", len(scanner.oscBuf), maxOSCBuffer)
	}
	visible, events := scanAll(scanner, "\x07after"+oscC("ok")+oscD("0"))
	if string(visible) != "after" {
		t.Fatalf("visible = %q", visible)
	}
	if got := formatOSCEvents(events); got != `C("ok");D(0);` {
		t.Fatalf("events = %s", got)
	}

	// A large non-133 OSC is passed through unchanged.
	title := "\x1b]0;" + strings.Repeat("t", 32*1024) + "\x07"
	visible, events = scanAll(&oscScanner{}, title)
	if string(visible) != title || len(events) != 0 {
		t.Fatalf("large non-133 OSC was not passed through (visible %d bytes, events %v)", len(visible), events)
	}
}

func TestOSCScannerFlush(t *testing.T) {
	t.Run("lone escape", func(t *testing.T) {
		scanner := &oscScanner{}
		visible, _ := scanner.Feed([]byte("a\x1b"))
		if string(visible) != "a" {
			t.Fatalf("visible = %q", visible)
		}
		flushed, _ := scanner.Flush()
		if string(flushed) != "\x1b" {
			t.Fatalf("Flush = %q", flushed)
		}
		if visible, _ := scanner.Feed([]byte("b")); string(visible) != "b" {
			t.Fatalf("scanner unusable after Flush: %q", visible)
		}
	})

	t.Run("unconfirmed OSC prefix passes through", func(t *testing.T) {
		scanner := &oscScanner{}
		visible, _ := scanner.Feed([]byte("x\x1b]133"))
		if string(visible) != "x" {
			t.Fatalf("visible = %q", visible)
		}
		flushed, events := scanner.Flush()
		if string(flushed) != "\x1b]133" || len(events) != 0 {
			t.Fatalf("Flush = %q events=%v", flushed, events)
		}
	})

	t.Run("incomplete confirmed marker is dropped", func(t *testing.T) {
		scanner := &oscScanner{}
		visible, _ := scanner.Feed([]byte("x\x1b]133;C;" + base64.StdEncoding.EncodeToString([]byte("abc"))))
		if string(visible) != "x" {
			t.Fatalf("visible = %q", visible)
		}
		flushed, events := scanner.Flush()
		if len(flushed) != 0 || len(events) != 0 {
			t.Fatalf("Flush leaked incomplete marker: %q events=%v", flushed, events)
		}
	})
}

// ---- End-to-end shell hook tests ------------------------------------------

func runGitForTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// newHookTestRepo creates a tiny repository with one committed tracked.txt.
func newHookTestRepo(t *testing.T) (dir, head string) {
	t.Helper()
	dir = t.TempDir()
	runGitForTest(t, dir, "init", "-b", "main")
	runGitForTest(t, dir, "config", "user.name", "GitGummy Test")
	runGitForTest(t, dir, "config", "user.email", "gitgummy-test@example.com")
	runGitForTest(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitForTest(t, dir, "add", "tracked.txt")
	runGitForTest(t, dir, "commit", "-m", "initial")
	head = runGitForTest(t, dir, "rev-parse", "HEAD")
	return dir, head
}

// isolateGitConfig keeps the user's global/system git configuration (hooks,
// signing, aliases) from changing the behaviour of the test repositories.
func isolateGitConfig(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
}

// waitTerminalCommand waits for a finished-command callback matching want.
// Callbacks for other commands (if any) are logged and skipped.
func waitTerminalCommand(t *testing.T, events <-chan TerminalCommandDone, timeout time.Duration, want func(TerminalCommandDone) bool) TerminalCommandDone {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case ev := <-events:
			if want(ev) {
				return ev
			}
			t.Logf("skipping unrelated terminal command event: %+v", ev)
		case <-timer.C:
			t.Fatalf("timed out after %s waiting for terminal command event", timeout)
			return TerminalCommandDone{}
		}
	}
}

// waitForFileText polls path until it contains substr. The prompt wrapper
// emits 133;D before running the user's PROMPT_COMMAND (so the exit status is
// the command's own), which means the callback can arrive a moment before the
// user's prompt hook has written its output.
func waitForFileText(t *testing.T, path, substr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for {
		if data, err := os.ReadFile(path); err == nil {
			last = string(data)
			if strings.Contains(last, substr) {
				return last
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q in %s:\n%s", substr, path, last)
			return last
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestShellHookTerminalCommands(t *testing.T) {
	for _, shellPath := range []string{"/bin/zsh", "/bin/bash"} {
		shellPath := shellPath
		t.Run(filepath.Base(shellPath), func(t *testing.T) {
			if _, err := os.Stat(shellPath); err != nil {
				t.Skipf("%s is not available: %v", shellPath, err)
			}
			isolateGitConfig(t)
			t.Setenv("SHELL", shellPath)

			repoDir, initialHead := newHookTestRepo(t)
			original, err := os.ReadFile(filepath.Join(repoDir, "tracked.txt"))
			if err != nil {
				t.Fatal(err)
			}

			const sessionID = "hook-test"
			events := make(chan TerminalCommandDone, 32)
			svc := &TerminalService{commandDone: func(ev TerminalCommandDone) { events <- ev }}
			if err := svc.Start(sessionID, repoDir, 110, 32); err != nil {
				t.Fatalf("start shell: %v", err)
			}
			defer svc.ServiceShutdown()

			// 1. A ref-changing command: git commit --allow-empty.
			commitCmd := `git commit --allow-empty -m "from terminal"`
			if err := svc.Write(sessionID, commitCmd+"\n"); err != nil {
				t.Fatalf("write commit command: %v", err)
			}
			ev := waitTerminalCommand(t, events, 15*time.Second, func(ev TerminalCommandDone) bool {
				return strings.Contains(ev.Command, "git commit")
			})
			if ev.ID != sessionID || ev.Dir != repoDir {
				t.Fatalf("payload identity wrong: %+v", ev)
			}
			if ev.ExitCode != 0 {
				t.Fatalf("commit exit code = %d, want 0 (payload %+v)", ev.ExitCode, ev)
			}
			if !ev.Recorded {
				t.Fatalf("commit was not recorded: %+v", ev)
			}
			if !strings.HasPrefix(ev.Label, "Terminal: ") || !strings.Contains(ev.Label, "git commit") {
				t.Fatalf("label = %q, want a Terminal: prefix with the command", ev.Label)
			}
			committedHead := runGitForTest(t, repoDir, "rev-parse", "HEAD")
			if committedHead == initialHead {
				t.Fatalf("commit did not move HEAD (%s)", committedHead)
			}

			state, err := git.GetUndoState(repoDir)
			if err != nil {
				t.Fatalf("GetUndoState: %v", err)
			}
			if !state.CanUndo || len(state.UndoEntries) == 0 {
				t.Fatalf("terminal commit missing from undo timeline: %+v", state)
			}
			top := state.UndoEntries[0]
			if top.Source != git.UndoSourceTerminal || top.Label != ev.Label {
				t.Fatalf("top undo entry = %+v, want terminal entry %q", top, ev.Label)
			}

			res, err := git.Undo(repoDir, false)
			if err != nil {
				t.Fatalf("Undo commit: %v", err)
			}
			if !res.Applied {
				t.Fatalf("Undo commit was not applied: %+v", res)
			}
			if got := runGitForTest(t, repoDir, "rev-parse", "HEAD"); got != initialHead {
				t.Fatalf("HEAD after undo = %s, want %s", got, initialHead)
			}
			if got := runGitForTest(t, repoDir, "status", "--porcelain"); got != "" {
				t.Fatalf("working tree not clean after undo:\n%s", got)
			}

			// 2. A fast working-tree change: rm tracked.txt. The shell hook
			// waits for the before checkpoint, so this must be recorded too.
			if err := svc.Write(sessionID, "rm tracked.txt\n"); err != nil {
				t.Fatalf("write rm command: %v", err)
			}
			ev = waitTerminalCommand(t, events, 15*time.Second, func(ev TerminalCommandDone) bool {
				return strings.TrimSpace(ev.Command) == "rm tracked.txt"
			})
			if ev.ExitCode != 0 || !ev.Recorded {
				t.Fatalf("rm result = %+v, want exit 0 and recorded", ev)
			}
			if ev.Label != "Terminal: rm tracked.txt" {
				t.Fatalf("rm label = %q", ev.Label)
			}
			if _, err := os.Stat(filepath.Join(repoDir, "tracked.txt")); !os.IsNotExist(err) {
				t.Fatalf("tracked.txt should be gone after rm, stat err = %v", err)
			}
			state, err = git.GetUndoState(repoDir)
			if err != nil {
				t.Fatalf("GetUndoState after rm: %v", err)
			}
			if len(state.UndoEntries) == 0 || state.UndoEntries[0].Source != git.UndoSourceTerminal || state.UndoEntries[0].Label != ev.Label {
				t.Fatalf("rm undo entry missing: %+v", state)
			}
			res, err = git.Undo(repoDir, false)
			if err != nil {
				t.Fatalf("Undo rm: %v", err)
			}
			if !res.Applied {
				t.Fatalf("Undo rm was not applied: %+v", res)
			}
			restored, err := os.ReadFile(filepath.Join(repoDir, "tracked.txt"))
			if err != nil {
				t.Fatalf("tracked.txt was not restored: %v", err)
			}
			if !bytes.Equal(restored, original) {
				t.Fatalf("tracked.txt content = %q, want %q", restored, original)
			}
			if got := runGitForTest(t, repoDir, "status", "--porcelain"); got != "" {
				t.Fatalf("working tree not clean after undoing rm:\n%s", got)
			}

			// 3. The real exit status of a failing (non-mutating) command is
			// reported and nothing is recorded.
			if err := svc.Write(sessionID, "false\n"); err != nil {
				t.Fatalf("write false: %v", err)
			}
			ev = waitTerminalCommand(t, events, 15*time.Second, func(ev TerminalCommandDone) bool {
				return strings.TrimSpace(ev.Command) == "false"
			})
			if ev.ExitCode != 1 {
				t.Fatalf("false exit code = %d, want 1 (payload %+v)", ev.ExitCode, ev)
			}
			if ev.Recorded {
				t.Fatalf("false should not be recorded: %+v", ev)
			}

			// Shut the repository shell down before checking a non-git
			// directory; this also validates that a later Start recreates the
			// integration files cleaned up by ServiceShutdown.
			if err := svc.ServiceShutdown(); err != nil {
				t.Fatalf("ServiceShutdown: %v", err)
			}

			nonGitDir := t.TempDir()
			plainEvents := make(chan TerminalCommandDone, 8)
			plain := &TerminalService{commandDone: func(ev TerminalCommandDone) { plainEvents <- ev }}
			if err := plain.Start("plain", nonGitDir, 90, 24); err != nil {
				t.Fatalf("start shell in non-git dir: %v", err)
			}
			defer plain.ServiceShutdown()
			if err := plain.Write("plain", "echo not a repository\n"); err != nil {
				t.Fatalf("write non-git command: %v", err)
			}
			ev = waitTerminalCommand(t, plainEvents, 15*time.Second, func(ev TerminalCommandDone) bool {
				return strings.Contains(ev.Command, "echo not a repository")
			})
			if ev.Dir != nonGitDir || ev.ID != "plain" {
				t.Fatalf("non-git payload identity wrong: %+v", ev)
			}
			if ev.ExitCode != 0 || ev.Recorded {
				t.Fatalf("non-git command = %+v, want exit 0 and not recorded", ev)
			}
			if !strings.HasPrefix(ev.Label, "Terminal: ") {
				t.Fatalf("non-git label = %q", ev.Label)
			}
			// The terminal must still be usable after the failed capture.
			if err := plain.Write("plain", "echo still alive\n"); err != nil {
				t.Fatalf("write after non-git command: %v", err)
			}
			ev = waitTerminalCommand(t, plainEvents, 15*time.Second, func(ev TerminalCommandDone) bool {
				return strings.Contains(ev.Command, "echo still alive")
			})
			if ev.ExitCode != 0 || ev.Recorded {
				t.Fatalf("second non-git command = %+v", ev)
			}
		})
	}
}

// TestShellHookZshHonorsUserZDOTDIR checks that the zsh shim sources the
// user's .zshenv/.zprofile/.zshrc/.zlogin from their real ZDOTDIR and restores
// ZDOTDIR for them, instead of exposing the temporary shim directory.
func TestShellHookZshHonorsUserZDOTDIR(t *testing.T) {
	const zshPath = "/bin/zsh"
	if _, err := os.Stat(zshPath); err != nil {
		t.Skipf("%s is not available: %v", zshPath, err)
	}
	isolateGitConfig(t)
	t.Setenv("SHELL", zshPath)

	tmp := t.TempDir()
	marker := filepath.Join(tmp, "startup.log")
	userZDOTDIR := filepath.Join(tmp, "user-zdotdir")
	if err := os.MkdirAll(userZDOTDIR, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".zshenv", ".zprofile", ".zshrc", ".zlogin"} {
		line := fmt.Sprintf("echo %s=%s >> %q\n", name, "${ZDOTDIR:-<unset>}", marker)
		if err := os.WriteFile(filepath.Join(userZDOTDIR, name), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ZDOTDIR", userZDOTDIR)

	workDir := t.TempDir()
	events := make(chan TerminalCommandDone, 8)
	svc := &TerminalService{commandDone: func(ev TerminalCommandDone) { events <- ev }}
	if err := svc.Start("zdot", workDir, 100, 30); err != nil {
		t.Fatalf("start zsh: %v", err)
	}
	defer svc.ServiceShutdown()
	if err := svc.Write("zdot", "echo zdotdir ok\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	ev := waitTerminalCommand(t, events, 15*time.Second, func(ev TerminalCommandDone) bool {
		return strings.Contains(ev.Command, "echo zdotdir ok")
	})
	if ev.ExitCode != 0 {
		t.Fatalf("command exit code = %d", ev.ExitCode)
	}

	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("user startup files were not sourced: %v", err)
	}
	text := string(data)
	for _, name := range []string{".zshenv", ".zprofile", ".zshrc", ".zlogin"} {
		want := fmt.Sprintf("%s=%s", name, userZDOTDIR)
		if !strings.Contains(text, want) {
			t.Fatalf("startup log missing %q (user ZDOTDIR not restored?):\n%s", want, text)
		}
	}
	if idxZshrc, idxZlogin := strings.Index(text, ".zshrc="), strings.Index(text, ".zlogin="); idxZshrc < 0 || idxZlogin < 0 || idxZlogin < idxZshrc {
		t.Fatalf("unexpected startup order:\n%s", text)
	}
}

// TestShellHookBashSourcesStartupFiles checks that the bash shim sources
// /etc/profile, the login profile and ~/.bashrc, preserves the user's
// PROMPT_COMMAND (with the real exit status), and keeps working on bash 3.2.
func TestShellHookBashSourcesStartupFiles(t *testing.T) {
	const bashPath = "/bin/bash"
	if _, err := os.Stat(bashPath); err != nil {
		t.Skipf("%s is not available: %v", bashPath, err)
	}
	isolateGitConfig(t)
	t.Setenv("SHELL", bashPath)

	tmp := t.TempDir()
	marker := filepath.Join(tmp, "bash-startup.log")
	fakeHome := filepath.Join(tmp, "home")
	if err := os.MkdirAll(fakeHome, 0o755); err != nil {
		t.Fatal(err)
	}
	profile := fmt.Sprintf("export GITGUMMY_TEST_PROFILE=1\necho profile >> %q\n", marker)
	if err := os.WriteFile(filepath.Join(fakeHome, ".bash_profile"), []byte(profile), 0o644); err != nil {
		t.Fatal(err)
	}
	bashrc := fmt.Sprintf(`export GITGUMMY_TEST_BASHRC=1
PS1='fake[$?]$ '
PROMPT_COMMAND='echo "pc status=$? profile=$GITGUMMY_TEST_PROFILE bashrc=$GITGUMMY_TEST_BASHRC" >> %q'
echo bashrc >> %q
`, marker, marker)
	if err := os.WriteFile(filepath.Join(fakeHome, ".bashrc"), []byte(bashrc), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)

	workDir := t.TempDir()
	events := make(chan TerminalCommandDone, 8)
	svc := &TerminalService{commandDone: func(ev TerminalCommandDone) { events <- ev }}
	if err := svc.Start("bashrc", workDir, 100, 30); err != nil {
		t.Fatalf("start bash: %v", err)
	}
	defer svc.ServiceShutdown()

	if err := svc.Write("bashrc", "false\n"); err != nil {
		t.Fatalf("write false: %v", err)
	}
	ev := waitTerminalCommand(t, events, 15*time.Second, func(ev TerminalCommandDone) bool {
		return strings.TrimSpace(ev.Command) == "false"
	})
	if ev.ExitCode != 1 {
		t.Fatalf("false exit code = %d, want 1", ev.ExitCode)
	}

	text := waitForFileText(t, marker, "pc status=1 ", 5*time.Second)
	if !strings.Contains(text, "profile\n") {
		t.Fatalf("login profile was not sourced:\n%s", text)
	}
	if !strings.Contains(text, "bashrc\n") {
		t.Fatalf("~/.bashrc was not sourced:\n%s", text)
	}
	// The last PROMPT_COMMAND run after `false` must still be the user's and
	// see the real status (1) and both startup files' exports.
	lines := strings.Split(strings.TrimSpace(text), "\n")
	last := lines[len(lines)-1]
	if !strings.Contains(last, "pc status=1 ") || !strings.Contains(last, "profile=1 bashrc=1") {
		t.Fatalf("user PROMPT_COMMAND did not preserve status/environment after false:\n%s", text)
	}
	promptLinesAfterFalse := len(lines)

	// Pressing Enter on an empty line must keep showing the previous status,
	// just as an unwrapped PROMPT_COMMAND would, and must not announce a
	// command.
	if err := svc.Write("bashrc", "\n"); err != nil {
		t.Fatalf("write empty line: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(marker)
		if err == nil {
			text = string(data)
			lines = strings.Split(strings.TrimSpace(text), "\n")
			if len(lines) > promptLinesAfterFalse {
				if !strings.Contains(lines[len(lines)-1], "pc status=1 ") {
					t.Fatalf("status after empty line wrong:\n%s", text)
				}
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("user PROMPT_COMMAND did not run for empty line:\n%s", text)
		}
		time.Sleep(20 * time.Millisecond)
	}
	promptLinesAfterFalse = len(lines)

	if err := svc.Write("bashrc", "true\n"); err != nil {
		t.Fatalf("write true: %v", err)
	}
	ev = waitTerminalCommand(t, events, 15*time.Second, func(ev TerminalCommandDone) bool {
		return strings.TrimSpace(ev.Command) == "true"
	})
	if ev.ExitCode != 0 {
		t.Fatalf("true exit code = %d, want 0", ev.ExitCode)
	}
	// Wait for one more prompt run (the startup and post-false lines have the
	// same text shape), and check the newest one reports status 0.
	deadline = time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(marker)
		if err == nil {
			text = string(data)
			lines = strings.Split(strings.TrimSpace(text), "\n")
			if len(lines) > promptLinesAfterFalse && strings.Contains(lines[len(lines)-1], "pc status=0 ") {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("user PROMPT_COMMAND status after true wrong:\n%s", text)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

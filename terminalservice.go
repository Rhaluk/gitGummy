package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	terminalOutputEvent = "terminal:output"
	terminalExitEvent   = "terminal:exit"
)

// TerminalOutput is one chunk of shell output. Data is base64: raw bytes may
// split multi-byte UTF-8 sequences, so they are not sent as plain strings.
type TerminalOutput struct {
	ID   string `json:"id"`
	Data string `json:"data"`
}

type terminalSession struct {
	ptmx *os.File
	cmd  *exec.Cmd
	done chan struct{} // closed once the shell has exited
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
	cmd := exec.Command(shell, "-l")
	cmd.Dir = dir
	env := append(os.Environ(), "TERM=xterm-256color")
	if t.tokenFn != nil && os.Getenv("GH_TOKEN") == "" {
		if tok := t.tokenFn(); tok != "" {
			env = append(env, "GH_TOKEN="+tok)
		}
	}
	cmd.Env = env

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return fmt.Errorf("failed to start shell: %w", err)
	}

	s := &terminalSession{ptmx: ptmx, cmd: cmd, done: make(chan struct{})}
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

	buf := make([]byte, 8192)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			if app := application.Get(); app != nil {
				app.Event.Emit(terminalOutputEvent, TerminalOutput{ID: id, Data: base64.StdEncoding.EncodeToString(buf[:n])})
			}
		}
		if err != nil {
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

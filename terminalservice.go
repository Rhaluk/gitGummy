package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"

	"github.com/creack/pty"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const terminalOutputEvent = "terminal:output"

// TerminalService runs a single interactive shell attached to a pty and
// streams its output to the frontend as base64 chunks (raw bytes may split
// multi-byte UTF-8 sequences, so they are not sent as plain strings).
type TerminalService struct {
	mu   sync.Mutex
	ptmx *os.File
	cmd  *exec.Cmd
}

// Start launches the user's shell in dir, replacing any running session.
func (t *TerminalService) Start(dir string, cols, rows int) error {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("not a directory: %s", dir)
	}

	t.Stop()

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	cmd := exec.Command(shell, "-l")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return fmt.Errorf("failed to start shell: %w", err)
	}

	t.mu.Lock()
	t.ptmx, t.cmd = ptmx, cmd
	t.mu.Unlock()

	go t.pump(ptmx, cmd)
	return nil
}

func (t *TerminalService) pump(ptmx *os.File, cmd *exec.Cmd) {
	buf := make([]byte, 8192)
	for {
		n, err := ptmx.Read(buf)
		if n > 0 {
			if app := application.Get(); app != nil {
				app.Event.Emit(terminalOutputEvent, base64.StdEncoding.EncodeToString(buf[:n]))
			}
		}
		if err != nil {
			break
		}
	}
	_ = cmd.Wait()

	t.mu.Lock()
	if t.ptmx == ptmx {
		t.ptmx, t.cmd = nil, nil
	}
	t.mu.Unlock()
	_ = ptmx.Close()
}

// Write sends user keystrokes to the shell.
func (t *TerminalService) Write(data string) error {
	t.mu.Lock()
	ptmx := t.ptmx
	t.mu.Unlock()
	if ptmx == nil {
		return errors.New("terminal is not running")
	}
	_, err := ptmx.WriteString(data)
	return err
}

// Resize updates the pty window size.
func (t *TerminalService) Resize(cols, rows int) error {
	t.mu.Lock()
	ptmx := t.ptmx
	t.mu.Unlock()
	if ptmx == nil {
		return nil
	}
	return pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// Stop terminates the running shell, if any.
func (t *TerminalService) Stop() {
	t.mu.Lock()
	ptmx, cmd := t.ptmx, t.cmd
	t.ptmx, t.cmd = nil, nil
	t.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if ptmx != nil {
		_ = ptmx.Close()
	}
}

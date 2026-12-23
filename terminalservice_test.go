package main

import (
	"testing"
	"time"
)

func TestTerminalSessionsAreIndependent(t *testing.T) {
	var ts TerminalService
	dir := t.TempDir()
	if err := ts.Start("a", dir, 80, 24); err != nil {
		t.Fatal(err)
	}
	if err := ts.Start("b", dir, 80, 24); err != nil {
		t.Fatal(err)
	}
	defer ts.ServiceShutdown()

	a, b := ts.session("a"), ts.session("b")
	if a == nil || b == nil || a == b {
		t.Fatal("expected two separate sessions")
	}

	// Stopping one tab's shell leaves the other running.
	ts.Stop("a")
	if ts.session("a") != nil {
		t.Fatal("session a still registered")
	}
	if err := ts.Write("a", "echo hi\n"); err == nil {
		t.Fatal("write to stopped session must fail")
	}
	time.Sleep(100 * time.Millisecond)
	if err := ts.Write("b", "echo still here\n"); err != nil {
		t.Fatalf("session b died with a: %v", err)
	}
	if b.cmd.ProcessState != nil {
		t.Fatal("session b exited")
	}

	// Restarting the same id replaces only that session.
	if err := ts.Start("b", dir, 80, 24); err != nil {
		t.Fatal(err)
	}
	if ts.session("b") == b {
		t.Fatal("restart must replace the session")
	}

	if err := ts.Start("", dir, 80, 24); err == nil {
		t.Fatal("empty id must fail")
	}
	ts.ServiceShutdown()
	if ts.session("b") != nil {
		t.Fatal("shutdown must stop all sessions")
	}
}

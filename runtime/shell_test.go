//go:build unix

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alma-herdr/core"
	"alma-herdr/hc/hctest"
	"alma-herdr/transcript"
)

func TestPlainShellInSelectedWorkspace(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "here"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	b := New(Config{})
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Error(err)
		}
	})
	s, err := b.CreateSession(t.Context(), core.LaunchSpec{Agent: core.AgentShell, WorkspaceID: b.AddWorkspace(dir)})
	if err != nil {
		t.Fatal(err)
	}
	driver, err := b.requireDriver(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SendTerminalText(s.ID, "test -f here && printf 'shell-%s\\n' ready", false); err != nil {
		t.Fatal(err)
	}
	if err := b.SendTerminalKeys(s.ID, "enter"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "shell command output", func() bool { return strings.Contains(b.Terminal(s.ID).PlainText(), "shell-ready") })
	if err := b.DeleteSession(s.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Session(s.ID); ok || driver.Alive() {
		t.Fatal("removed terminal still present or running")
	}
}

func TestHeldShellKeepsItsProcess(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	server := hctest.New(t)
	open := func() *LiveBackend {
		b := New(Config{Core: server.Dial, Project: dir, DiscoverOptions: transcript.DiscoverOptions{HomeDir: dir}})
		t.Cleanup(func() { _ = b.Close() })
		if err := b.DiscoverNow(); err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := open()
	s, err := b.CreateSession(t.Context(), core.LaunchSpec{Agent: core.AgentShell, Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SendTerminalText(s.ID, "marker=ready\r", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "shell echo", func() bool { return strings.Contains(b.Terminal(s.ID).PlainText(), "marker=ready") })
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	b = open()
	sessions := b.Sessions()
	if len(sessions) != 1 || sessions[0].Agent != core.AgentShell || !sessions[0].Attached {
		t.Fatalf("restored terminals: %+v", sessions)
	}
	id := sessions[0].ID
	if err := b.SendTerminalText(id, "echo still-$marker\r", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "restored shell variable", func() bool { return strings.Contains(b.Terminal(id).PlainText(), "still-ready") })
	if err := b.DeleteSession(id); err != nil {
		t.Fatal(err)
	}
	if sessions := open().Sessions(); len(sessions) != 0 {
		t.Fatalf("removed terminal restored: %+v", sessions)
	}
}

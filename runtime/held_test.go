package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/hc/hctest"
	"alma-herdr/transcript"
)

func TestHeldTerminalOfInstalledCore(t *testing.T) { checkHeld(t, hctest.Real(t)) }
func TestPuttingAwayOfInstalledCore(t *testing.T)  { checkPutAway(t, hctest.Real(t)) }

// installCLI puts this test's stand-in for a CLI on the PATH, behind a script that
// tells it what to be: a herdr-core has an environment of its own.
func installCLI(t *testing.T, dir, name string) {
	t.Helper()
	path := filepath.Join(dir, name)
	script := fmt.Sprintf("#!/bin/sh\nHERDR_FAKE_CLI=%s HERDR_FAKE_HOME='%s' exec '%s' \"$@\"\n", name, dir, os.Args[0])
	if goruntime.GOOS == "windows" {
		path += ".cmd"
		script = fmt.Sprintf("@ECHO off\r\nSET HERDR_FAKE_CLI=%s\r\nSET HERDR_FAKE_HOME=%s\r\n\"%s\" %%*\r\n", name, dir, os.Args[0])
	}
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func checkHeld(t *testing.T, dial hc.Dialer) {
	ctx := context.Background()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	installCLI(t, home, "codex")
	open := func(folder string) *LiveBackend {
		b := New(Config{Core: dial, Project: folder, PollInterval: 30 * time.Millisecond,
			DiscoverOptions: transcript.DiscoverOptions{HomeDir: home}})
		t.Cleanup(func() { _ = b.Close() })
		if err := b.Start(ctx); err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := open(home)
	s, err := b.CreateSession(ctx, core.LaunchSpec{Agent: core.AgentCodex, Cwd: home})
	if err != nil {
		t.Fatal(err)
	}
	address := b.sessions[s.ID].driver.(*hc.Terminal).Address()
	waitFor(t, "trust prompt", func() bool { s, _ := b.Session(s.ID); return s.PendingPrompt != nil })
	if err := b.AnswerPrompt(ctx, s.ID, core.PromptAnswer{OptionIndex: 0}); err != nil {
		t.Fatal(err)
	}
	send := func(id, text string) {
		if err := b.SendMessage(ctx, id, text); err != nil {
			t.Fatal(err)
		}
		waitFor(t, text, func() bool {
			return strings.Contains(texts(b.ChatPage(id, 0)), `you said "`+text+`"`)
		})
	}
	send(s.ID, "before")
	if err := b.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	s, _ = b.Session(s.ID)
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	other := open(t.TempDir())
	for _, s := range other.Sessions() {
		if s.Attached {
			t.Fatal("terminal leaked across projects")
		}
	}
	b = open(home)
	got := b.Sessions()
	if len(got) != 1 || !got[0].Attached || got[0].SessionID != s.SessionID || got[0].TranscriptPath != s.TranscriptPath {
		t.Fatalf("expected a single restored conversation, got %+v", got)
	}
	id := got[0].ID
	term := b.sessions[id].driver.(*hc.Terminal)
	if term.Address() != address {
		t.Fatal("new terminal instead of original")
	}
	send(id, "after")
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
}

// herdr-core keeps a program running until it is told otherwise, so putting a
// conversation away has to end its terminal: nothing lists it any more.
func checkPutAway(t *testing.T, dial hc.Dialer) {
	ctx := context.Background()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	installCLI(t, home, "codex")
	open := func() *LiveBackend {
		b := New(Config{Core: dial, Project: home, PollInterval: 30 * time.Millisecond,
			DiscoverOptions: transcript.DiscoverOptions{HomeDir: home}})
		t.Cleanup(func() { _ = b.Close() })
		if err := b.Start(ctx); err != nil {
			t.Fatal(err)
		}
		return b
	}
	said := func(b *LiveBackend, id, text string) func() bool {
		return func() bool { return strings.Contains(texts(b.ChatPage(id, 0)), `you said "`+text+`"`) }
	}
	daemon := hc.New(dial)
	defer daemon.Close()
	ended := func() bool {
		list, err := daemon.List(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		return !slices.ContainsFunc(list, hc.Record.Live)
	}

	b := open()
	s, err := b.CreateSession(ctx, core.LaunchSpec{Agent: core.AgentCodex, Cwd: home})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "trust prompt", func() bool { s, _ := b.Session(s.ID); return s.PendingPrompt != nil })
	if err := b.AnswerPrompt(ctx, s.ID, core.PromptAnswer{OptionIndex: 0}); err != nil {
		t.Fatal(err)
	}
	if err := b.SendMessage(ctx, s.ID, "before"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a reply", said(b, s.ID, "before"))
	if err := b.DiscoverNow(); err != nil { // labels the terminal with its conversation
		t.Fatal(err)
	}

	// Put away in the middle of a turn: the turn is finished first.
	if err := b.SendMessage(ctx, s.ID, "slow"); err != nil {
		t.Fatal(err)
	}
	s, _ = b.Session(s.ID)
	waitFor(t, "the turn to begin", func() bool {
		data, _ := os.ReadFile(s.TranscriptPath) // the chat shows a message before the CLI has it
		return strings.Contains(string(data), `"slow"`)
	})
	if err := b.SetArchived(s.ID, true); err != nil {
		t.Fatal(err)
	}
	// The window closes before that, so the next one has to see to it.
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if ended() {
		t.Fatal("the CLI was ended in the middle of its turn")
	}
	b = open()
	var list []core.Session
	waitFor(t, "the archived conversation's terminal to end", func() bool {
		list = b.ArchivedSessions()
		return ended() && len(list) == 1 && !list[0].Attached
	})
	if list[0].Status != core.StatusIdle {
		t.Fatalf("archived = %+v, want the one conversation at rest", list)
	}
	id := list[0].ID
	if b.load(id); !said(b, id, "slow")() {
		t.Errorf("the turn was cut short: %s", texts(b.ChatPage(id, 0)))
	}
	if len(b.Sessions()) != 0 {
		t.Errorf("the conversation came back to the list: %+v", b.Sessions())
	}
}

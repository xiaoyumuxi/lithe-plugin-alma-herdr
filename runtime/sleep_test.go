package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/hc/hctest"
	"alma-herdr/transcript"
)

func TestSleepOfInstalledCore(t *testing.T) { checkSleep(t, hctest.Real(t)) }

// sleeper is a conversation with the stand-in for Codex, held by a herdr-core.
type sleeper struct {
	*testing.T
	dial   hc.Dialer
	home   string
	daemon *hc.Client
}

func newSleeper(t *testing.T, dial hc.Dialer) *sleeper {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	installCLI(t, home, "codex")
	s := &sleeper{T: t, dial: dial, home: home, daemon: hc.New(dial)}
	t.Cleanup(s.daemon.Close)
	return s
}

func (s *sleeper) open(project string) *LiveBackend {
	b := New(Config{Core: s.dial, Project: project, PollInterval: 30 * time.Millisecond,
		DiscoverOptions: transcript.DiscoverOptions{HomeDir: s.home}})
	s.Cleanup(func() { _ = b.Close() })
	if err := b.Start(context.Background()); err != nil {
		s.Fatal(err)
	}
	return b
}

// talk starts a conversation, says something and waits for the end of the turn.
func (s *sleeper) talk(b *LiveBackend, permission string) core.Session {
	s.Helper()
	ctx := context.Background()
	c, err := b.CreateSession(ctx, core.LaunchSpec{Agent: core.AgentCodex, Cwd: s.home, PermissionMode: permission})
	if err != nil {
		s.Fatal(err)
	}
	waitFor(s.T, "trust prompt", func() bool { s, _ := b.Session(c.ID); return s.PendingPrompt != nil })
	if err := b.AnswerPrompt(ctx, c.ID, core.PromptAnswer{OptionIndex: 0}); err != nil {
		s.Fatal(err)
	}
	if err := b.SendMessage(ctx, c.ID, "before"); err != nil {
		s.Fatal(err)
	}
	waitFor(s.T, "the turn to end", func() bool {
		c, _ = b.Session(c.ID)
		return c.Status == core.StatusDone && c.TranscriptPath != ""
	})
	if err := b.DiscoverNow(); err != nil { // labels the terminal with its conversation
		s.Fatal(err)
	}
	return c
}

func (s *sleeper) live() (live []hc.Record) {
	s.Helper()
	list, err := s.daemon.List(context.Background(), nil)
	if err != nil {
		s.Fatal(err)
	}
	for _, r := range list {
		if r.Live() {
			live = append(live, r)
		}
	}
	return live
}

func (s *sleeper) said(b *LiveBackend, id, text string) func() bool {
	return func() bool { return strings.Contains(texts(b.ChatPage(id, 0)), text) }
}

func (s *sleeper) ended() bool { return len(s.live()) == 0 }

func checkSleep(t *testing.T, dial hc.Dialer) {
	s := newSleeper(t, dial)
	b := s.open(s.home)
	c := s.talk(b, core.PermissionAuto)
	if b.Busy() {
		t.Error("an idle CLI that is let run keeps the window")
	}
	b.SetSleepAfter(time.Hour)
	if !b.Busy() {
		t.Error("nobody would put the CLI to sleep if the window went")
	}
	b.SetSleepAfter(50 * time.Millisecond)
	waitFor(t, "the idle CLI to end", func() bool { c, _ := b.Session(c.ID); return s.ended() && !c.Attached })
	c, _ = b.Session(c.ID)
	if c.Status != core.StatusDone || !c.Unread || len(b.Sessions()) != 1 {
		t.Fatalf("asleep, the conversation is %+v", c)
	}
	if b.Busy() {
		t.Error("a window without a CLI is busy")
	}

	// The settings outlast the window, and the next message wakes it.
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	b = s.open(s.home)
	list := b.Sessions()
	if len(list) != 1 || list[0].PermissionMode != core.PermissionAuto {
		t.Fatalf("opened again: %+v", list)
	}
	if err := b.SendMessage(context.Background(), list[0].ID, "after"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a reply from the conversation woken up", s.said(b, list[0].ID, `you said "after" (resumed=true)`))
	if live := s.live(); len(live) != 1 || live[0].Labels["permission"] != core.PermissionAuto {
		t.Errorf("woken up as %+v", live)
	}
	b.mu.RLock()
	path, _ := b.choiceFile(b.sessions[list[0].ID])
	b.mu.RUnlock()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the settings the CLI was started with are still kept: %v", err)
	}
}

func TestWakesWith(t *testing.T) {
	for _, c := range []struct {
		agent              core.AgentKind
		picked, seen, want string
	}{
		{core.AgentClaude, "bypass", "", "bypass"},
		{core.AgentClaude, "bypass", "bypassPermissions", "bypass"},
		{core.AgentClaude, "bypass", "acceptEdits", "auto"},
		{core.AgentClaude, "bypass", "plan", "ask"},
		{core.AgentClaude, "", "plan", "ask"},
		{core.AgentClaude, "ask", "bypassPermissions", "ask"},
		{core.AgentClaude, "", "default", ""},
		{core.AgentPi, "", "plan", ""},
	} {
		st := newSessionState(core.Session{Agent: c.agent, PermissionMode: c.seen}, nil, nil)
		st.live.choice.permission = c.picked
		if got := st.wakesWith(); got != c.want {
			t.Errorf("%s started in %q, now in %q: %q, want %q", c.agent, c.picked, c.seen, got, c.want)
		}
	}
}

//go:build unix

package runtime

import (
	"context"
	"os"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc/hctest"
)

func TestSleep(t *testing.T) { checkSleep(t, hctest.New(t).Dial) }

// What an idle CLI still has to do, or the user with it, keeps it running.
func TestStaysAwake(t *testing.T) {
	s := newSleeper(t, hctest.New(t).Dial)
	b := s.open(s.home)
	c := s.talk(b, "")
	looked := func() bool {
		b.mu.RLock()
		defer b.mu.RUnlock()
		return b.sessions[c.ID].live.kept
	}
	again := func() { // as if it was time to look once more
		b.mu.Lock()
		b.sessions[c.ID].live.lookAt = time.Time{}
		b.sessions[c.ID].live.kept = false
		b.mu.Unlock()
	}

	if err := b.SendTerminalText(c.ID, "not sent yet", false); err != nil {
		t.Fatal(err)
	}
	b.SetSleepAfter(50 * time.Millisecond)
	waitFor(t, "a look at the draft", looked)
	if b.Busy() {
		t.Error("a CLI that stays awake keeps the window")
	}
	if err := b.SendTerminalKeys(c.ID, "ctrl+c"); err != nil {
		t.Fatal(err)
	}
	goal := func(status string) {
		f, err := os.OpenFile(c.TranscriptPath, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		line := `{"type":"event_msg","timestamp":"` + time.Now().UTC().Format(time.RFC3339Nano) + `","payload":{"type":"thread_goal_updated","goal":{"status":"` + status + `"}}}` + "\n"
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
	}
	goal("active")
	again()
	waitFor(t, "a look at the goal", looked)
	if s.ended() {
		t.Fatal("a CLI with a goal was ended")
	}
	goal("complete")
	again()
	waitFor(t, "the CLI to end", s.ended)
}

// A message that comes in as the CLI is being ended starts it again.
func TestMessageWhileFallingAsleep(t *testing.T) {
	s := newSleeper(t, hctest.New(t).Dial)
	b := s.open(s.home)
	c := s.talk(b, "")
	b.mu.Lock()
	st := b.sessions[c.ID]
	st.live.ending = true
	driver := st.driver
	b.mu.Unlock()
	if err := b.SendMessage(context.Background(), c.ID, "wait"); err != nil {
		t.Fatal(err)
	}
	b.end(c.ID, st, driver)
	waitFor(t, "the reply", s.said(b, c.ID, `you said "wait" (resumed=true)`))
}

// Terminals of a project that is not open are ended by the window that is.
func TestStrays(t *testing.T) {
	daemon := hctest.New(t)
	s := newSleeper(t, daemon.Dial)
	ctx := context.Background()
	b := s.open(s.home)
	c := s.talk(b, "")
	address := s.live()[0].Address
	old := time.Now().Add(-2 * time.Hour)
	daemon.Age(address, 3*time.Hour)
	if err := os.Chtimes(c.TranscriptPath, old, old); err != nil {
		t.Fatal(err)
	}
	other := s.open(t.TempDir())
	other.SetSleepAfter(time.Minute)
	look := func() {
		t.Helper()
		waitFor(t, "the last look to end", func() bool { return other.sweeping.CompareAndSwap(false, true) })
		clear(other.strayAt)
		other.sweeping.Store(false)
		if err := other.DiscoverNow(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the look to end", func() bool { return !other.sweeping.Load() })
	}

	look()
	if s.ended() {
		t.Fatal("a terminal was ended whose window is open")
	}
	b.used(c.ID, func(l *liveState) { l.typedAt = l.usedAt })
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if l := s.live()[0].Labels; l[windowLabel] != "" || l[draftLabel] == "" {
		t.Fatalf("the window left its terminal as %v", l)
	}
	look()
	if s.ended() {
		t.Fatal("a terminal was ended that has text not sent")
	}
	if err := s.daemon.SetLabels(ctx, address, map[string]string{draftLabel: ""}); err != nil {
		t.Fatal(err)
	}
	other.SetSleepAfter(0)
	look()
	if s.ended() {
		t.Fatal("a terminal was ended although CLIs are let run")
	}
	key := historyKey(core.Session{Agent: core.AgentCodex, Cwd: s.home, SessionID: c.SessionID}, "")
	if err := other.saveHistory(key, archived); err != nil {
		t.Fatal(err)
	}
	look()
	if !s.ended() {
		t.Fatal("the terminal of an archived conversation runs on")
	}
}

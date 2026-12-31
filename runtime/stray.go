package runtime

import (
	"context"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/limit"
	"alma-herdr/proc"
	"alma-herdr/prompt"
)

// A window that closes leaves its terminals running, and only a window of the
// same project takes them up again. When none does, whichever window is open ends
// those that nobody has used for a while, by the same rules as its own.
const (
	windowLabel = "window" // the window that has the terminal
	draftLabel  = "draft"  // when text was typed that is not sent, in Unix milliseconds
)

var windowCount atomic.Uint64

// newWindow is "<process>-<number>": a process can have several windows.
func newWindow() string { return fmt.Sprintf("%d-%d", os.Getpid(), windowCount.Add(1)) }

// inWindow reports whether the window that has the terminal still runs.
func inWindow(r hc.Record) bool {
	id, _, _ := strings.Cut(r.Labels[windowLabel], "-")
	pid, _ := strconv.Atoi(id)
	return pid > 0 && proc.Alive(pid)
}

func draftOf(r hc.Record) time.Time {
	if ms, err := strconv.ParseInt(r.Labels[draftLabel], 10, 64); err == nil {
		return time.UnixMilli(ms)
	}
	return time.Time{}
}

// leaveHeld tells the other windows that this one lets go of its terminals. It
// does not wait for a herdr-core that is gone.
func (b *LiveBackend) leaveHeld() {
	left := make(map[string]map[string]string)
	b.mu.RLock()
	for _, st := range b.sessions {
		t, ok := st.driver.(*hc.Terminal)
		if !ok || !t.Alive() || st.live.elsewhere {
			continue
		}
		labels := map[string]string{windowLabel: ""}
		if at := st.live.typedAt; !at.IsZero() {
			labels[draftLabel] = strconv.FormatInt(at.UnixMilli(), 10)
		}
		left[t.Address()] = labels
	}
	b.mu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for address, labels := range left {
		if ctx.Err() != nil || !b.held.Connected() {
			return
		}
		_ = b.held.SetLabels(ctx, address, labels)
	}
}

// sweepStrays ends the terminals among records that no window has and nobody uses.
func (b *LiveBackend) sweepStrays(records []hc.Record) {
	if !b.sweeping.CompareAndSwap(false, true) {
		return
	}
	here := make(map[string]bool)
	b.mu.RLock()
	for _, st := range b.sessions {
		if t, ok := st.driver.(*hc.Terminal); ok {
			here[t.Address()] = true
		}
	}
	b.mu.RUnlock()

	now := time.Now()
	maps.DeleteFunc(b.strayAt, func(_ string, at time.Time) bool { return !now.Before(at) })
	var strays []hc.Record
	for _, r := range records {
		_, looked := b.strayAt[r.Address]
		if r.Live() && r.Labels["app"] == owner && core.AgentKind(r.Labels["agent"]).HasChat() && r.Labels["folder"] != "" &&
			!here[r.Address] && !looked && now.Sub(r.Created()) > strayAfter && !inWindow(r) {
			strays = append(strays, r)
			b.strayAt[r.Address] = now.Add(sleepRetry)
		}
	}
	if len(strays) == 0 {
		b.sweeping.Store(false)
		return
	}
	b.background(func() {
		defer b.sweeping.Store(false)
		for _, r := range strays {
			b.endStray(r)
		}
	})
}

func (b *LiveBackend) endStray(r hc.Record) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	l := r.Labels
	s := core.Session{Agent: core.AgentKind(l["agent"]), Cwd: l["folder"], SessionID: l["conversation"],
		TranscriptPath: l["transcript"]}
	if s.TranscriptPath == "" && s.SessionID != "" {
		s.TranscriptPath = b.cfg.Registry.FindTranscript(s.Agent, s.SessionID, s.Cwd, b.cfg.DiscoverOptions)
	}
	written := writtenAt(s)
	if s.TranscriptPath != "" && written.IsZero() {
		return // not to be resumed from
	}
	st := newSessionState(s, nil, nil)
	st.live.choice = launchChoice{model: l["model"], effort: l["effort"], permission: l["permission"], at: r.Created()}
	if s.TranscriptPath != "" {
		if reader, err := b.cfg.Registry.Open(s.Agent, s.TranscriptPath); err == nil {
			if settings, err := reader.Settings(); err == nil {
				mergeSettings(&st.session, settings)
			}
		}
	}
	fallback := ""
	if s.SessionID == "" && s.TranscriptPath == "" {
		fallback = terminalIdentity(r)
	}
	st.history.key = historyKey(st.session, fallback)
	path, err := b.historyFile(st.history.key)
	if err != nil {
		return
	}
	mark, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return
	}
	putAway := len(mark) > 0

	idle := time.Duration(b.sleepAfter.Load())
	if !putAway && idle <= 0 || time.Since(latest(r.Created(), written)) < max(idle, strayAfter) {
		return
	}
	screen, err := b.held.Read(ctx, r.Address)
	if err != nil {
		return
	}
	if line := prompt.ParseStatusLine(screen); line != nil && line.Working {
		return
	}
	if !putAway && (time.Since(draftOf(r)) < draftKept || limit.MenuOpen(screen) || readPrompt(s.Agent, screen, nil, nil) != nil) {
		return
	}
	now, err := b.held.Get(ctx, r.Address)
	if err != nil || !putAway && hasWork(s, now.PID) {
		return
	}
	// Its project may have been opened meanwhile.
	if now, err = b.held.Get(ctx, r.Address); err != nil || inWindow(now) {
		return
	}
	if s.SessionID != "" {
		st.live.choice.permission = st.wakesWith()
		b.keepChoice(st)
	}
	_ = b.held.End(ctx, r.Address)
}

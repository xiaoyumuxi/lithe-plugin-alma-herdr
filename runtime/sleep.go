package runtime

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"alma-herdr/core"
	"alma-herdr/proc"
	"alma-herdr/pty"
	"alma-herdr/transcript"
)

// A CLI holds hundreds of megabytes, at work or not, and herdr-core keeps it
// running for good. One that nobody has used for a while is ended; its
// conversation stays in the list, is read from its transcript as before, and the
// next message resumes it. As in Alma's server-go/internal/herdr/sleepsweep.go.
const (
	// sleepRetry is how long a CLI is left alone that had something to do.
	sleepRetry = 10 * time.Minute
	// draftKept is how long text typed into the terminal and never sent keeps the
	// CLI that has it.
	draftKept = 24 * time.Hour
	// strayAfter is how long a terminal has been quiet that is ended although it
	// is of another project, when no window has it any more.
	strayAfter = time.Hour
)

// SetSleepAfter sets how long a CLI may be idle before it is ended; zero lets
// every CLI run.
func (b *LiveBackend) SetSleepAfter(idle time.Duration) {
	if b.sleepAfter.Swap(int64(max(idle, 0))) == int64(max(idle, 0)) {
		return
	}
	b.mu.Lock()
	for _, st := range b.sessions {
		st.live.lookAt, st.live.kept = time.Time{}, false
	}
	b.mu.Unlock()
	b.emit(core.SnapshotEvent{Kind: "sessions"})
}

// usedAt is when the CLI was last used from here. b.mu is held.
func (st *sessionState) usedAt() time.Time {
	l := &st.live
	return latest(l.launchedAt, l.usedAt, l.typedAt, l.actedAt)
}

// used notes that the user is at the terminal of a conversation.
func (b *LiveBackend) used(id string, note func(*liveState)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st := b.sessions[id]; st != nil {
		st.live.usedAt = time.Now()
		note(&st.live)
	}
}

// LookAt notes that the user looks at the terminal of a conversation.
func (b *LiveBackend) LookAt(id string) {
	b.mu.RLock()
	st := b.sessions[id]
	recent := st == nil || st.driver == nil || time.Since(st.live.usedAt) < time.Minute
	b.mu.RUnlock()
	if recent {
		return
	}
	b.used(id, func(*liveState) {})
}

func latest(times ...time.Time) time.Time { return slices.MaxFunc(times, time.Time.Compare) }

// sleeps reports whether the CLI is going to be ended once it was idle for long
// enough. b.mu is held.
func (b *LiveBackend) sleeps(st *sessionState) bool {
	return b.sleepAfter.Load() > 0 && !st.live.kept && !st.live.elsewhere && st.session.Agent.HasChat() && st.resumable() &&
		(st.session.Status == core.StatusIdle || st.session.Status == core.StatusDone)
}

// endUnused ends the CLI of a conversation that was put away, once it has nothing
// left to do, and of one that nobody has used for a while. The poll loop asks, so
// a CLI at work ends after its turn, and one left over from an earlier run ends
// as well.
func (b *LiveBackend) endUnused(id string) {
	now := time.Now()
	b.mu.Lock()
	st := b.sessions[id]
	if st == nil || !st.canEnd(now) {
		b.mu.Unlock()
		return
	}
	l, driver, sess := &st.live, st.driver, st.session
	if st.history.state != "" {
		l.ending = true
		b.mu.Unlock()
		b.background(func() { b.end(id, st, driver) })
		return
	}
	idle := time.Duration(b.sleepAfter.Load())
	used, typed := st.usedAt(), l.typedAt
	if idle <= 0 || l.looking || l.elsewhere || now.Before(l.lookAt) || now.Before(used.Add(idle)) {
		b.mu.Unlock()
		return
	}
	l.looking = true
	b.mu.Unlock()

	b.background(func() {
		used, working := latest(used, writtenAt(sess)), false
		rested := !time.Now().Before(used.Add(idle))
		if rested {
			working = time.Since(typed) < draftKept || hasWork(sess, pidOf(driver))
		}
		b.mu.Lock()
		l.looking = false
		was := l.kept
		l.kept = working
		switch now := time.Now(); {
		case !rested:
			l.lookAt = used.Add(idle)
		case working:
			l.lookAt = now.Add(sleepRetry)
		default:
			// Somebody may have used it meanwhile.
			l.ending = st.driver == driver && st.canEnd(now) && !st.usedAt().After(used)
		}
		ending := l.ending
		if ending {
			l.choice.permission = st.wakesWith()
			b.keepChoice(st)
		}
		b.mu.Unlock()
		if ending {
			b.end(id, st, driver)
		} else if was != working {
			b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
		}
	})
}

// end ends the CLI of st, which is marked as ending. A message that came in
// meanwhile starts it again.
func (b *LiveBackend) end(id string, st *sessionState, driver pty.Driver) {
	var err error
	if b.held != nil {
		err = driver.Close()
	} else {
		err = b.ptyMgr.Stop(id)
	}
	b.mu.Lock()
	st.live.ending = false
	if err != nil {
		st.live.endAgainAt = time.Now().Add(endRetry)
	} else if st.driver == driver {
		st.driver, st.lastPrompt = nil, nil
		s := &st.session
		s.Attached, s.BlockedKind = false, ""
		if s.Status != core.StatusDone || st.history.state != "" {
			s.Status = core.StatusIdle // a reply nobody has read yet stays marked
		}
		s.Activity, s.TurnStartedAt, s.PendingPrompt = "", time.Time{}, nil
	}
	wake := err == nil && len(st.live.outbox) > 0
	b.mu.Unlock()
	if wake {
		_ = b.Connect(context.Background(), id)
	}
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
}

// wakesWith is the permission tier the conversation is resumed in: the one it was
// started with, or a more careful one that was picked in the terminal since. b.mu
// is held.
func (st *sessionState) wakesWith() string {
	picked := st.live.choice.permission
	modes := st.session.Agent.PermissionModes() // from the most careful one on
	seen := st.session.EffectivePermissionMode()
	if seen == "plan" && len(modes) > 0 {
		return modes[0]
	}
	if at := slices.Index(modes, seen); at >= 0 && at < slices.Index(modes, picked) {
		return seen
	}
	return picked
}

// writtenAt is when a conversation last grew. Subagents write to files of their
// own in a folder beside the transcript.
func writtenAt(s core.Session) time.Time {
	if s.TranscriptPath == "" {
		return time.Time{}
	}
	if s.Agent == core.AgentOpenCode { // all its conversations are in one database
		return transcript.OpenCodeUpdated(s.TranscriptPath)
	}
	info, err := os.Stat(s.TranscriptPath)
	if err != nil {
		return time.Time{}
	}
	at := info.ModTime()
	if dir := strings.TrimSuffix(s.TranscriptPath, ".jsonl"); dir != s.TranscriptPath {
		_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := d.Info(); err == nil && info.ModTime().After(at) {
				at = info.ModTime()
			}
			return nil
		})
	}
	return at
}

// hasWork reports whether something would be lost with an idle CLI: a goal or a
// loop it goes on with, or a program it left running. It counts as having some
// when that cannot be found out.
func hasWork(s core.Session, pid int) bool {
	if s.TranscriptPath != "" && goesOn(s.Agent, s.SessionID, s.TranscriptPath, time.Now()) {
		return true
	}
	if pid <= 0 {
		return true
	}
	all, err := proc.List()
	if err != nil {
		return true
	}
	work, found := proc.Background(all, pid)
	return !found || len(work) > 0
}

func pidOf(driver pty.Driver) int {
	if p, ok := driver.(interface{ PID() int }); ok {
		return p.PID()
	}
	return 0
}

// keptChoice is what the user picked for a conversation whose CLI does not run,
// so that it is resumed the same after the app was closed.
type keptChoice struct {
	Model      string `json:"model,omitempty"`
	Effort     string `json:"effort,omitempty"`
	Permission string `json:"permission,omitempty"`
}

func (b *LiveBackend) choiceFile(st *sessionState) (string, bool) {
	if st.history.key == "" {
		return "", false
	}
	path, err := b.markFile("choice-v1", st.history.key)
	return path, err == nil
}

// keepChoice writes it down. b.mu is held.
func (b *LiveBackend) keepChoice(st *sessionState) {
	path, ok := b.choiceFile(st)
	if !ok {
		return
	}
	c := st.live.choice
	kept := keptChoice{Model: c.model, Effort: c.effort, Permission: c.permission}
	if kept == (keptChoice{}) {
		_ = os.Remove(path)
	} else if data, err := json.Marshal(kept); err == nil {
		_ = writeMark(path, string(data))
	}
}

func (b *LiveBackend) dropChoice(st *sessionState) {
	if path, ok := b.choiceFile(st); ok {
		_ = os.Remove(path)
	}
}

// takeChoice takes up what was written down about st, which is now known by its
// key. b.mu is held.
func (b *LiveBackend) takeChoice(st *sessionState) {
	path, ok := b.choiceFile(st)
	if !ok || st.driver != nil || !st.live.choice.at.IsZero() {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	var kept keptChoice
	if data, err := os.ReadFile(path); err != nil || json.Unmarshal(data, &kept) != nil {
		return
	}
	st.live.choice = launchChoice{model: kept.Model, effort: kept.Effort, permission: kept.Permission, at: info.ModTime()}
	st.showChoice()
}

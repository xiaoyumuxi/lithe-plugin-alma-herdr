package runtime

import (
	"regexp"
	"strings"
	"time"

	"alma-herdr/core"
)

// Alma's herdr/watch.go backoff. Only a terminal task_complete failure is
// eligible, never a tool's output or Codex's own reconnecting status.
var streamDelays = [...]time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute}
var transientStream = regexp.MustCompile("(?i)stream disconnected|connection (reset|dropped|lost|closed|refused)|timed? ?out|network error|error sending request|ECONNRESET|ETIMEDOUT|bad gateway|service unavailable|overloaded|\\b(500|502|503|504|529)\\b")
var permanentStream = regexp.MustCompile("(?i)\\b(40[0-4]|413|429)\\b|unauthorized|forbidden|permission denied|authentication|log ?in|quota|limit|credits?|account|invalid|not allowed|region|context length|too long")

type streamState struct {
	echo     string // the submitted message, until the transcript acknowledges it
	owned    bool
	attempts int
}

func (st *sessionState) clearStreamRetry() {
	st.live.stream = streamState{}
	st.session.StreamRetry = nil
}

// Only called for a fresh transcript tail. Reopening history never sends input.
func (st *sessionState) streamStopped(now time.Time) {
	if !st.live.stream.owned || len(st.items) == 0 {
		return
	}
	last := st.items[len(st.items)-1]
	if last.Kind != core.ItemNotice {
		return
	}
	msg, failed := strings.CutPrefix(last.Text, "Codex stopped: ")
	if !failed && last.Text != "Interrupted" {
		return
	}
	if !failed || !transientStream.MatchString(msg) || permanentStream.MatchString(msg) {
		st.clearStreamRetry()
		return
	}
	st.live.actedAt = time.Time{} // task_complete supersedes the input grace period
	st.live.stream.owned = false
	n := st.live.stream.attempts
	retry := &core.StreamRetry{NoticeID: last.ID, Attempt: n + 1}
	if n < len(streamDelays) {
		retry.At = now.Add(streamDelays[n])
	}
	st.session.StreamRetry = retry
}

// Check and enqueue under the same lock as user input. An automatic retry
// belongs to this live terminal only and must never reconnect a closed one.
func (b *LiveBackend) retryStream(st *sessionState, now time.Time) bool {
	s := st.session
	retry := s.StreamRetry
	if !s.Attached || s.External || st.history.state != "" || st.turnOpen() ||
		s.PendingPrompt != nil || s.UsageLimit != nil || s.Resume != nil ||
		len(s.Queued) > 0 || len(st.live.outbox) > 0 ||
		len(st.items) == 0 || st.items[len(st.items)-1].ID != retry.NoticeID {
		st.clearStreamRetry()
		return false
	}
	if retry.At.IsZero() || now.Before(retry.At) || st.live.delivering || st.live.readySince.IsZero() ||
		(s.Status != core.StatusDone && s.Status != core.StatusIdle) {
		return false
	}
	st.session.StreamRetry = nil
	st.live.stream.attempts = retry.Attempt
	b.enqueue(st, core.ContinueText)
	return true
}

func (b *LiveBackend) cancelStream(id string) {
	b.mu.Lock()
	st := b.sessions[id]
	changed := st != nil && st.session.StreamRetry != nil
	if st != nil {
		st.clearStreamRetry()
	}
	b.mu.Unlock()
	if changed {
		b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	}
}

// ResolveStream handles only the notice the user clicked, even if another
// poll has already queued a continuation or a different turn has stopped.
func (b *LiveBackend) ResolveStream(id, notice string, resume bool) {
	b.mu.Lock()
	st := b.sessions[id]
	if st == nil || st.session.StreamRetry == nil || st.session.StreamRetry.NoticeID != notice {
		b.mu.Unlock()
		return
	}
	if resume {
		st.session.StreamRetry = &core.StreamRetry{NoticeID: notice, At: b.now()}
	} else {
		st.clearStreamRetry()
	}
	b.mu.Unlock()
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	if resume {
		b.background(func() { b.pollSession(id) })
	}
}

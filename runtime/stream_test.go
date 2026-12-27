package runtime

import (
	"context"
	"fmt"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/pty"
)

const disconnected = "stream disconnected before completion: error sending request"

func TestStreamRetryFromCodexTranscript(t *testing.T) {
	l := newLimitTest(t)
	l.write(`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"stream disconnected before completion: error sending request"}}}`)
	b := l.backend(Config{KeyGroupPause: time.Millisecond})
	term := pty.NewMockPTY(core.AgentCodex, 100, 30).WithID("s-1")
	term.SetScreen("────────────\n› \n────────────\n  GPT-6 low · ~/test")
	if _, err := b.AttachSession(core.Session{ID: "s-1", Agent: core.AgentCodex, Cwd: l.home}, term, l.path); err != nil {
		t.Fatal(err)
	}
	if l.session(b).StreamRetry != nil {
		t.Fatal("retried an old error")
	}
	if err := b.SendMessage(context.Background(), "s-1", "run tests"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "initial message", func() bool { return typedInto(term) == "run tests|enter" })
	term.ClearSent()
	writeFailure := func(message string) {
		at := time.Now().UTC().Format(time.RFC3339Nano)
		l.write(
			fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":%q}]}}`, at, message),
			fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"task_complete","error":{"message":%q}}}`, at, disconnected),
		)
		b.PollOnce()
	}
	writeFailure("run tests")
	retry := l.session(b).StreamRetry
	if retry == nil || retry.At.Sub(l.now()) != 2*time.Second || retry.Attempt != 1 {
		t.Fatalf("first retry %+v", retry)
	}
	l.pass(time.Second)
	b.PollOnce()
	if len(term.Sent()) != 0 {
		t.Fatal("retried early")
	}
	l.pass(time.Second)
	waitFor(t, "continuation", func() bool { b.PollOnce(); return typedInto(term) == "Continue|enter" })
	b.ResolveStream("s-1", retry.NoticeID, true)
	b.PollOnce()
	if l.session(b).StreamRetry != nil || typedInto(term) != "Continue|enter" {
		t.Fatal("duplicate retry")
	}
	writeFailure(core.ContinueText)
	retry = l.session(b).StreamRetry
	if retry == nil || retry.At.Sub(l.now()) != 5*time.Second || retry.Attempt != 2 {
		t.Fatalf("second retry %+v", retry)
	}
	b.ResolveStream("s-1", retry.NoticeID, false)
	l.pass(time.Minute)
	b.PollOnce()
	if l.session(b).StreamRetry != nil || typedInto(term) != "Continue|enter" {
		t.Fatal("retried after cancellation")
	}
}

func TestStreamRetryGuards(t *testing.T) {
	now := time.Now()
	for _, msg := range []string{
		"Interrupted", disconnected, "Codex stopped: 401 network error",
		"Codex stopped: 429 stream disconnected", "Codex stopped: invalid model",
		"Codex stopped: error sending request: permission denied",
	} {
		st := sessionState{items: []core.ChatItem{{Kind: core.ItemNotice, Text: msg}}}
		st.live.stream.owned = true
		st.streamStopped(now)
		if st.session.StreamRetry != nil {
			t.Errorf("retried %q", msg)
		}
	}
	st := sessionState{items: []core.ChatItem{{ID: "n", Kind: core.ItemNotice, Text: "Codex stopped: " + disconnected}}}
	st.live.stream = streamState{owned: true, attempts: 5}
	st.streamStopped(now)
	if r := st.session.StreamRetry; r == nil || !r.At.IsZero() {
		t.Fatalf("retry after exhaustion: %+v", r)
	}
}

func TestStreamRetryYieldsToOtherInput(t *testing.T) {
	for _, reason := range []string{"terminal typing", "terminal exit", "approval", "usage limit", "new turn"} {
		t.Run(reason, func(t *testing.T) {
			now := time.Now()
			st := &sessionState{
				session: core.Session{Agent: core.AgentCodex, Attached: true, Status: core.StatusDone},
				driver:  pty.NewMockPTY(core.AgentCodex, 100, 30),
				items:   []core.ChatItem{{ID: "n", Kind: core.ItemNotice, Text: "Codex stopped: " + disconnected}},
			}
			st.live.readySince = now
			st.live.stream.owned = true
			st.streamStopped(now)
			b := &LiveBackend{sessions: map[string]*sessionState{"s": st}}
			switch reason {
			case "terminal typing":
				if err := b.SendTerminalText("s", "draft", false); err != nil {
					t.Fatal(err)
				}
			case "terminal exit":
				st.session.Attached = false
			case "approval":
				st.session.PendingPrompt = &core.PendingPrompt{}
			case "usage limit":
				st.session.UsageLimit = &core.UsageLimit{}
			case "new turn":
				st.items = append(st.items, core.ChatItem{ID: "other", Kind: core.ItemUser})
			}
			if st.session.StreamRetry != nil {
				b.retryStream(st, now.Add(time.Minute))
			}
			if st.session.StreamRetry != nil || len(st.live.outbox) != 0 {
				t.Fatal("continuation still pending")
			}
		})
	}
}

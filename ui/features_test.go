package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/prompt"
	"alma-herdr/theme"

	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
)

// menu picks an item of the menu of a row.
func menu(t *testing.T, sess *headless.Session, row, item string) {
	t.Helper()
	if err := errors.Join(sess.RightClickLabel(row), sess.Rest()); err != nil {
		t.Fatalf("menu of %s: %v", row, err)
	}
	click(t, sess, item)
}

func TestPutAwayReadReopenAndDelete(t *testing.T) {
	a, sess := openTestSession(t, Options{Mode: theme.ModeLight})
	const id, title = "s-omp-hosts", "Hosts list refactor"
	click(t, sess, title)
	menu(t, sess, title, "Archive")
	if a.ActiveSessionID() == id || slices.ContainsFunc(a.listedSessions(), func(s core.Session) bool { return s.ID == id }) {
		t.Fatal("an archived conversation must leave the list and the page")
	}

	// Among the past ones it can be read, but not written to.
	click(t, sess, "Past chats")
	click(t, sess, title)
	if a.ActiveSessionID() != id || fields(sess) != 0 || !sess.HasText("Reopen") {
		t.Fatalf("a past conversation must open to be read: active = %q, %d message boxes", a.ActiveSessionID(), fields(sess))
	}
	click(t, sess, "Back to conversations")
	if a.ActiveSessionID() == id {
		t.Fatal("the list does not have the past conversation that is still open")
	}
	click(t, sess, "Past chats")
	click(t, sess, title)
	click(t, sess, "Reopen "+title)
	if a.ActiveSessionID() != id || fields(sess) != 1 || sess.HasText("Reopen") {
		t.Fatal("a reopened conversation must be in the list and open")
	}

	menu(t, sess, title, "Delete")
	click(t, sess, "Cancel")
	if _, ok := a.Backend().Session(id); !ok {
		t.Fatal("Cancel deleted the conversation")
	}
	menu(t, sess, title, "Delete")
	click(t, sess, "Remove")
	if _, ok := a.Backend().Session(id); ok {
		t.Fatal("the conversation is still there")
	}
}

// The buttons in a row are not the row: they do not open it.
func TestThePermissionOfARowIsSwitchedWithoutOpeningIt(t *testing.T) {
	a, sess := openTestSession(t, Options{Mode: theme.ModeLight})
	open := a.ActiveSessionID()
	click(t, sess, "Flaky deploy check: Auto mode")
	click(t, sess, "Full access")
	await(t, sess, "the new tier", func() bool {
		s, _ := a.Backend().Session("s-codex-deploy")
		return s.EffectivePermissionMode() == core.PermissionBypass
	})
	if a.ActiveSessionID() != open {
		t.Fatalf("%q was opened", a.ActiveSessionID())
	}
}

func TestPermissionLabels(t *testing.T) {
	for mode, want := range map[string]string{
		core.PermissionAsk: "Ask every time", core.PermissionAuto: "Auto mode", core.PermissionBypass: "Full access",
		"plan": "Plan", "": "Permission mode",
	} {
		if got := permLabel(core.AgentClaude, mode); got != want {
			t.Errorf("permLabel(%q) = %q, want %q", mode, got, want)
		}
	}
}

type failingLaunchBackend struct {
	*DemoStore
	launchErr error
	attempts  int
}

func (b *failingLaunchBackend) CreateSession(_ context.Context, spec core.LaunchSpec) (core.Session, error) {
	b.attempts++
	if b.launchErr != nil {
		return core.Session{}, b.launchErr
	}
	return b.DemoStore.CreateSession(context.Background(), spec)
}

func TestMissingCLILaunchShowsFriendlyErrorWithRetryAndDismiss(t *testing.T) {
	backend := &failingLaunchBackend{
		DemoStore: NewDemoStore(),
		launchErr: errors.New(`cannot start "pi": No such file or directory (os error 2)`),
	}
	_, sess := openTestSession(t, Options{Backend: backend, Mode: theme.ModeLight})

	if err := sess.ClickLabel("New chat"); err != nil {
		t.Fatalf("open launcher: %v", err)
	}
	if err := sess.ClickLabel("New pi chat"); err != nil {
		t.Fatalf("click New pi session: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after failed launch: %v", err)
	}
	if !sess.HasText("pi CLI not found") {
		t.Fatalf("expected friendly missing-CLI title, texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Retry"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	if backend.attempts != 2 {
		t.Fatalf("retry attempts = %d, want 2", backend.attempts)
	}
	if err := sess.ClickLabel("Dismiss"); err != nil {
		t.Fatalf("click dismiss: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after dismiss: %v", err)
	}
	if sess.HasText("pi CLI not found") {
		t.Fatal("launch error banner should disappear after Dismiss")
	}
}

func TestCodexFooterWithSpacesInModelName(t *testing.T) {
	screen := "\n› fix the layout\n\n  GPT-6.3 Astra high · ~/Dev/OpenRes/Lithe-core-rust\n"
	model, effort := prompt.CodexFooter(screen)
	if model != "GPT-6.3 Astra" || effort != "high" {
		t.Fatalf("CodexFooter = (%q, %q), want (%q, %q)", model, effort, "GPT-6.3 Astra", "high")
	}
}

func TestComposerSlashAndMentionCompletion(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ui", "chat_panel.go"), []byte("package ui\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := NewDemoStore()
	for i := range store.sessions {
		store.sessions[i].Cwd = dir
	}
	a, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight, Workspace: dir})
	a.files.folders = map[string]*folderFiles{dir: {at: time.Now(), list: listFiles(dir)}}
	ps := a.pane(a.ActiveSessionID())
	pick := func(label string) {
		t.Helper()
		if err := errors.Join(sess.Frame(), sess.Rest(), sess.ClickLabel(label), sess.Rest()); err != nil {
			t.Fatalf("click %s: %v; texts=%v", label, err, sess.Texts())
		}
	}

	ps.draft = "/comp"
	pick("/compact")
	if ps.draft != "/compact " {
		t.Fatalf("draft = %q, want %q", ps.draft, "/compact ")
	}
	ps.draft = "/rel" // the project's own
	pick("/release")
	if ps.draft != "/release " {
		t.Fatalf("draft = %q, want %q", ps.draft, "/release ")
	}
	ps.draft = "ask @expl"
	pick("@Explore")
	if ps.draft != "ask @agent-Explore " {
		t.Fatalf("draft = %q, want the subagent in it", ps.draft)
	}
	ps.draft = "check @chat_p"
	pick("chat_panel.go")
	if ps.draft != "check @ui/chat_panel.go " {
		t.Fatalf("draft = %q, want the file by its path", ps.draft)
	}
}

// What a pick puts into the message is what the CLI of the chat reads.
func TestCompletionByAgent(t *testing.T) {
	const dir = "/work"
	a, _ := openTestSession(t, Options{Backend: NewDemoStore(), Mode: theme.ModeLight, Workspace: t.TempDir()})
	a.files.folders = map[string]*folderFiles{dir: {at: time.Now().Add(time.Hour), list: withFolders([]string{"ui/chat.go", "my notes.md"})}}
	for _, tc := range []struct{ agent, draft, label, want string }{
		{"claude", "look @chat", "chat.go", "look @ui/chat.go "},
		{"claude", "look @notes", "my notes.md", `look @"my notes.md" `},
		{"claude", "看看@chat", "chat.go", "看看 @ui/chat.go "},
		{"claude", "fix 12 $review", "$review-pr", "/review-pr fix 12 "},
		{"claude", "/loop 5m $review", "$review-pr", "/loop 5m /review-pr "},
		{"claude", "then /review", "/review-pr", "/review-pr then "},
		{"claude", "@plan", "@Plan", "@agent-Plan "},
		{"codex", "look @chat", "chat.go", "look ui/chat.go "},
		{"codex", "look ＠notes", "my notes.md", `look "my notes.md" `},
		{"codex", "用￥review", "$review-pr", "用 $review-pr "},
		{"codex", "@review", "@review-pr", "$review-pr "},
		{"agy", "look @notes", "my notes.md", "look @my notes.md "},
		{"agy", "$review", "$review-pr", "/review-pr "},
		{"pi", "fix 12 $review", "$review-pr", "/skill:review-pr fix 12 "},
		{"pi", "/skill:rev", "/skill:review-pr", "/skill:review-pr "},
		{"omp", "fix 12 $review", "$review-pr", "fix 12 /skill:review-pr "},
		{"omp", "fix 12 /review", "/review-pr", "fix 12 /skill:review-pr "},
		{"opencode", "ask @gen", "@general", "ask @general "},
		{"opencode", "ask $review", "$review-pr", "ask @review-pr "},
		{"opencode", "look @ui", "ui", "look @ui/ "},
		{"opencode", "、und", "/undo", "/undo "},
	} {
		ps := &paneState{draft: tc.draft}
		c, ok := a.completion(core.Session{Agent: core.AgentKind(tc.agent), Cwd: dir}, ps)
		i := slices.IndexFunc(c.items, func(item completionItem) bool { return item.label == tc.label })
		if !ok || i < 0 {
			t.Errorf("%s %q: no %q in %+v", tc.agent, tc.draft, tc.label, c.items)
			continue
		}
		if ps.complete(c, i); ps.draft != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.agent, tc.draft, ps.draft, tc.want)
		}
	}
	// These have to leave Enter to the message.
	for _, tc := range []struct{ agent, draft string }{
		{"claude", "costs $5"}, {"claude", "echo $HOME"}, {"pi", "see /review"}, {"codex", "see /review"},
		{"claude", "/Users/me/shot.png"}, {"claude", "me@chat"}, {"agy", "@general"}, {"codex", "@general"},
	} {
		if c, ok := a.completion(core.Session{Agent: core.AgentKind(tc.agent), Cwd: dir}, &paneState{draft: tc.draft}); ok {
			t.Errorf("%s %q opens %+v", tc.agent, tc.draft, c.items)
		}
	}
}

// The panel is for the word at the caret, and leaves what comes after it.
func TestCompletionAtTheCaret(t *testing.T) {
	const dir = "/work"
	a, _ := openTestSession(t, Options{Backend: NewDemoStore(), Mode: theme.ModeLight, Workspace: t.TempDir()})
	a.files.folders = map[string]*folderFiles{dir: {at: time.Now().Add(time.Hour), list: withFolders([]string{"ui/chat.go"})}}
	sess := core.Session{Agent: core.AgentClaude, Cwd: dir}
	at := func(draft string, caret int) *paneState {
		ps := &paneState{draft: draft, editor: text.NewEditor("")}
		setText(ps.editor, draft, caret)
		return ps
	}
	ps := at("看 @chat 这个 file", 7)
	c, ok := a.completion(sess, ps)
	if !ok {
		t.Fatal("no panel in the middle of the message")
	}
	ps.complete(c, 0)
	if want := "看 @ui/chat.go 这个 file"; ps.draft != want || ps.editor.String() != want || ps.editor.Caret() != len([]rune("看 @ui/chat.go ")) {
		t.Fatalf("draft %q, field %q, caret %d", ps.draft, ps.editor.String(), ps.editor.Caret())
	}
	for draft, caret := range map[string]int{"look @chat": 3, "look @chat.go": 7, "look @ui/chat.go now": 16} {
		if c, ok := a.completion(sess, at(draft, caret)); ok {
			t.Errorf("%q at %d opens %+v", draft, caret, c.items)
		}
	}
}

func TestACommandStaysBeforeItsFiles(t *testing.T) {
	for text, want := range map[string]string{
		"/review this":     `/review this "/tmp/a b.png" /tmp/c.png`,
		"what is this?":    `"/tmp/a b.png" /tmp/c.png what is this?`,
		"/Users/me/x.go ?": `"/tmp/a b.png" /tmp/c.png /Users/me/x.go ?`,
	} {
		if got := joinMessage([]string{"/tmp/a b.png", "/tmp/c.png"}, text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// A conversation put off comes back when it asks something new, but not for what
// it asked already.
func TestAPutOffChatThatAsksIsBack(t *testing.T) {
	question := func(q string) *core.PendingPrompt { return &core.PendingPrompt{Agent: core.AgentClaude, Question: &q} }
	now := time.Now()
	p := &prefs{}
	p.data.fill()
	s := core.Session{ID: "claude:a", SessionID: "a", Agent: core.AgentClaude, PendingPrompt: question("Run rm?")}
	p.putOff(prefsKey(s), now.Add(time.Hour))
	p.putOffAsking(prefsKey(s), asks(s))
	step := func(after time.Duration, pr *core.PendingPrompt, want bool) {
		t.Helper()
		s.PendingPrompt = pr
		if off, _ := p.putOffStill(s, now.Add(after)); off != want {
			t.Fatalf("after %s: put off %v, want %v", after, off, want)
		}
	}
	step(time.Minute, question("Run rm?"), true) // what it was put off with
	step(2*time.Minute, nil, true)
	step(3*time.Minute, question("Run make?"), true) // it may be a screen redrawn
	step(3*time.Minute+time.Second, nil, true)
	step(4*time.Minute, question("Run make?"), true)
	step(4*time.Minute+askSettle, question("Run make?"), false)
	step(5*time.Minute, nil, false)
	if len(p.data.Later) != 0 || len(p.data.LaterAsked) != 0 {
		t.Errorf("kept %+v", p.data)
	}
}

func TestCompactionUnfoldsItsSummary(t *testing.T) {
	store := NewDemoStore()
	a, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight})
	id := a.ActiveSessionID()
	store.chats[id] = append(store.chats[id], core.ChatItem{ID: "compacted", Kind: core.ItemNotice, Text: "Context compacted", Summary: "Goal: rename the helper"})
	shows := func() bool {
		if err := errors.Join(sess.Frame(), sess.Rest()); err != nil {
			t.Fatal(err)
		}
		return slices.Contains(sess.Texts(), "Goal: rename the helper")
	}
	if shows() {
		t.Fatal("the summary is open at first")
	}
	click(t, sess, "Context compacted")
	if !shows() {
		t.Errorf("no summary in %q", sess.Texts())
	}
}

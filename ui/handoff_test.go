package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
)

type handoffStore struct {
	*DemoStore
	sendErr   error
	launchCtx context.Context
}

func (b *handoffStore) InstalledAgents() []core.AgentKind {
	return []core.AgentKind{core.AgentOmp, core.AgentClaude, core.AgentCodex, core.AgentShell}
}

func (b *handoffStore) CreateSession(ctx context.Context, spec core.LaunchSpec) (core.Session, error) {
	b.launchCtx = ctx
	return b.DemoStore.CreateSession(ctx, spec)
}

func (b *handoffStore) SendMessage(ctx context.Context, id, text string) error {
	if b.sendErr != nil {
		return b.sendErr
	}
	return b.DemoStore.SendMessage(ctx, id, text)
}

func openHandoff(t *testing.T, sess *headless.Session, title string) {
	t.Helper()
	hit, err := sess.Locate(title)
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.RightClick(hit.Bounds.X+26, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	click(t, sess, "Hand off…")
}

func TestHandoffFromTheSidebar(t *testing.T) {
	const id = "s-omp-hosts"
	store := &handoffStore{DemoStore: NewDemoStore()}
	for i := range store.sessions {
		if store.sessions[i].ID == id {
			store.sessions[i].Cwd = t.TempDir()
		}
	}
	from, _ := store.Session(id)
	store.chats[id] = []core.ChatItem{at("u", core.ItemUser, 1, "Move the list"), at("t", core.ItemThinking, 2, "private reasoning"), at("a", core.ItemAssistant, 3, "List moved")}
	a, sess := openTestSession(t, Options{Backend: store})
	settle(t, sess)
	old := a.ActiveSessionID()
	a.prefs.fold("earlier", false)
	settle(t, sess)
	openHandoff(t, sess, from.DisplayTitle())
	await(t, sess, "installed targets", func() bool { return sess.HasText("This computer") })
	if !hasHit(sess, "Claude Code") || !hasHit(sess, "Codex") || hasHit(sess, "omp") {
		t.Fatal("only other installed agents should be offered")
	}
	click(t, sess, "Codex")
	click(t, sess, "Advanced")
	if hasHit(sess, "Folder") {
		t.Fatal("folder should be hidden")
	}
	click(t, sess, "Advanced")
	if !hasHit(sess, "Folder") {
		t.Fatal("missing folder setting")
	}
	click(t, sess, "Note")
	if err := sess.Type("Test the changes"); err != nil {
		t.Fatal(err)
	}
	click(t, sess, "Hand off")
	await(t, sess, "new conversation", func() bool { return a.ActiveSessionID() != old })
	if store.launchCtx.Done() != nil {
		t.Fatal("the agent lifetime depends on the handoff job")
	}
	target, ok := store.Session(a.ActiveSessionID())
	if !ok || target.Agent != core.AgentCodex || target.Cwd != from.Cwd || target.WorkspaceID != from.WorkspaceID || target.PermissionMode == core.PermissionBypass {
		t.Fatalf("wrong target: %+v", target)
	}
	var messages []string
	for _, item := range store.ChatPage(target.ID, 20).Items {
		if item.Kind == core.ItemUser {
			messages = append(messages, item.Text)
		}
	}
	if len(messages) != 1 || !strings.Contains(messages[0], "Move the list") || !strings.Contains(messages[0], "List moved") || !strings.Contains(messages[0], "Test the changes") || strings.Contains(messages[0], "private reasoning") {
		t.Fatalf("brief = %q", messages)
	}
	if n := store.ChatPage(id, 20).Total; n != 3 {
		t.Fatalf("source has %d messages", n)
	}
}

func TestHandoffTakesInputOverSplitAndPendingPrompt(t *testing.T) {
	store := NewDemoStore()
	a, win := openTestSession(t, Options{Backend: store, PromptGuard: -1})
	dragConversation(t, win, "Hosts list refactor", 380, 390)
	dropConversation(t, win, 380, 390)
	a.SelectSession("s-claude-relay")
	settle(t, win)
	active := a.ActiveSessionID()
	n := len(store.Sessions())
	if !win.HasText("Do you want to proceed?") {
		t.Fatal("missing original approval prompt")
	}
	openHandoff(t, win, "Hosts list refactor")
	await(t, win, "agent list", func() bool { return win.HasText("This computer") })
	click(t, win, "Claude Code")
	if a.ActiveSessionID() != active {
		t.Fatal("clicking the dialog activated the pane underneath")
	}
	if err := win.Keys("escape"); err != nil {
		t.Fatal(err)
	}
	await(t, win, "dismiss handoff", func() bool { return !win.HasText("This computer") })
	if a.handoff != nil || len(store.Sessions()) != n || !win.HasText("Do you want to proceed?") {
		t.Fatal("escape should dismiss only the handoff")
	}
}

func TestHandoffKeepsFailedSendInTheNewDraft(t *testing.T) {
	store := &handoffStore{DemoStore: NewDemoStore(), sendErr: errors.New("agent unavailable")}
	for i := range store.sessions {
		if store.sessions[i].ID == "s-omp-hosts" {
			store.sessions[i].Cwd = t.TempDir()
		}
	}
	a, sess := openTestSession(t, Options{Backend: store})
	a.prefs.fold("earlier", false)
	settle(t, sess)
	n := len(store.Sessions())
	openHandoff(t, sess, "Hosts list refactor")
	await(t, sess, "agent list", func() bool { return sess.HasText("This computer") })
	click(t, sess, "Hand off")
	await(t, sess, "send error", func() bool { return sess.HasText("agent unavailable") })
	if len(store.Sessions()) != n+1 || !strings.Contains(a.pane(a.ActiveSessionID()).draft, "## Where it stands") {
		t.Fatal("missing draft or duplicate target")
	}
}

func TestHandoffPromptLimits(t *testing.T) {
	from := core.Session{Agent: core.AgentClaude, Title: "Original"}
	queued := at("q", core.ItemUser, 1, "queued")
	queued.Queued = true
	if handoffPrompt(from, []core.ChatItem{queued}, "") != "" {
		t.Fatal("an unsent draft must not start a conversation")
	}
	var items []core.ChatItem
	for i := range 60 {
		items = append(items, at("a", core.ItemAssistant, i, strings.Repeat("图", 2600)))
	}
	items = append(items, at("u", core.ItemUser, 61, "Latest request"))
	brief := handoffPrompt(from, items, "Next")
	if !utf8.ValidString(brief) || utf8.RuneCountInString(brief) > 6300 || !strings.Contains(brief, "Latest request") || !strings.HasSuffix(brief, "Next") {
		t.Fatal("the latest request and note should fit in a bounded UTF-8 brief")
	}
}

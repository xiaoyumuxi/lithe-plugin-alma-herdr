package ui

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
)

func dragConversation(t *testing.T, win *headless.Session, label string, x, y float32) {
	t.Helper()
	row := rowBounds(t, win, label)
	if err := win.Press(row.X+40, row.Y+row.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := win.Move(x, y); err != nil {
		t.Fatal(err)
	}
}

func dropConversation(t *testing.T, win *headless.Session, x, y float32) {
	t.Helper()
	if err := win.Release(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, win)
}

// Both panes have controls with the same names.
func clickFirstPane(t *testing.T, win *headless.Session, label string) {
	t.Helper()
	for _, hit := range win.Snapshot().Hits {
		if hit.Label == label && !hit.Offscreen {
			b := hit.Bounds
			if err := win.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			settle(t, win)
			return
		}
	}
	t.Fatalf("missing %s", label)
}

func TestSplitFromHistoryInAnotherWindow(t *testing.T) {
	a := New(Options{Host: &editor{}})
	t.Cleanup(a.Close)
	open := func(cfg app.Config) *headless.Session {
		cfg.Width, cfg.Height = 1240, 780
		win, err := headless.Open(cfg, nil, headless.Options{Scale: 1})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(win.Close)
		return win
	}
	history := open(a.HistoryConfig(func() gfx.Rect { return gfx.Rect{X: 40, Y: 40, Width: 260, Height: 740} }))
	chat := open(a.ChatConfig(func() gfx.Rect { return gfx.Rect{X: 300, Y: 40, Width: 940, Height: 740} }))
	click(t, history, "Hosts list refactor")
	settle(t, chat)
	dragConversation(t, history, "Settings store in Go", 1110, 365)
	zone, ok := a.dropZone()
	if !a.drag.moved || !ok || zone.bounds != (gfx.Rect{X: 770, Y: 40, Width: 470, Height: 740}) {
		t.Fatalf("drag %+v, zone %+v, chat %+v", a.drag, zone, a.split.bounds)
	}
	dropConversation(t, history, 1110, 365)
	settle(t, chat)
	left, right := rowBounds(t, chat, "Message omp"), rowBounds(t, chat, "Message Codex")
	if fields(chat) != 2 || left.X+left.Width > right.X || a.ChatTitle() != "Settings store in Go" {
		t.Fatalf("panes %v and %v, title %s", left, right, a.ChatTitle())
	}
	for _, step := range []struct{ field, id, text string }{{"Message omp", "s-omp-hosts", "left message"}, {"Message Codex", "s-codex-settings", "right message"}} {
		click(t, chat, step.field)
		if err := chat.Type(step.text); err != nil {
			t.Fatal(err)
		}
		if err := chat.Keys("enter"); err != nil {
			t.Fatal(err)
		}
		if a.ActiveSessionID() != step.id || !slices.ContainsFunc(a.backend.ChatPage(step.id, 20).Items, func(it core.ChatItem) bool { return it.Kind == core.ItemUser && it.Text == step.text }) {
			t.Fatalf("message for %s, active %s, draft %s", step.id, a.ActiveSessionID(), a.pane(step.id).draft)
		}
	}
	divider := rowBounds(t, chat, "Resize split panes")
	x, y := divider.X+divider.Width/2, divider.Y+divider.Height/2
	if err := chat.Press(x, y); err != nil {
		t.Fatal(err)
	}
	if err := chat.Move(x-60, y); err != nil {
		t.Fatal(err)
	}
	dropConversation(t, chat, x-60, y)
	if rowBounds(t, chat, "Message omp").Width >= left.Width {
		t.Fatal("divider did not move")
	}
	clickFirstPane(t, chat, "Terminal")
	if fields(chat) != 1 || !hasHit(chat, "Message Codex") {
		t.Fatalf("switching the left pane must keep the right composer, fields %d, active %s", fields(chat), a.ChatTitle())
	}
	clickFirstPane(t, chat, "Close split pane")
	if fields(chat) != 1 || a.ChatTitle() != "Settings store in Go" || hasHit(chat, "Resize split panes") {
		t.Fatal("closing the terminal should leave the other conversation")
	}
}

func TestSplitScrollFollowsPointerAndPreservesBothDrafts(t *testing.T) {
	store := NewDemoStore()
	const left, right = "s-omp-hosts", "s-codex-settings"
	for _, id := range []string{left, right} {
		store.chats[id] = nil
		for i := range 40 {
			store.chats[id] = append(store.chats[id], message(i))
		}
	}
	a, win := openTestSession(t, Options{Backend: store})
	click(t, win, "Hosts list refactor")
	dragConversation(t, win, "Settings store in Go", 1080, 390)
	dropConversation(t, win, 1080, 390)
	l, r := a.pane(left), a.pane(right)
	first, second := l.scroller.SettledOffset(), r.scroller.SettledOffset()
	if err := win.Scroll(gfx.ScrollEvent{X: 540, Y: 290, DeltaY: -125}); err != nil {
		t.Fatal(err)
	}
	settle(t, win)
	if l.scroller.SettledOffset() >= first || r.scroller.SettledOffset() != second || a.ActiveSessionID() != right {
		t.Fatalf("wheel over the left pane: %v, %v", l.scroller.SettledOffset(), r.scroller.SettledOffset())
	}
	for _, field := range []string{"Message omp", "Message Codex"} {
		click(t, win, field)
		if err := win.Type(field + " draft"); err != nil {
			t.Fatal(err)
		}
	}
	click(t, win, "Move chat to the sidebar")
	if fields(win) != 2 || !win.HasText("Message omp draft") || !win.HasText("Message Codex draft") {
		t.Fatalf("missing drafts after moving chat: %q and %q", l.draft, r.draft)
	}
	click(t, win, "Move chat to the editor")
	dragConversation(t, win, "Settings store in Go", 380, 390)
	dropConversation(t, win, 380, 390)
	if rowBounds(t, win, "Message Codex").X >= rowBounds(t, win, "Message omp").X {
		t.Fatal("moving an open session left did not swap the panes")
	}
	a.archiveSession(left, true)
	settle(t, win)
	if fields(win) != 1 || !hasHit(win, "Message Codex") || hasHit(win, "Close split pane") {
		t.Fatal("archiving the other pane should end the split")
	}
}

func TestSplitCancelsAndStacks(t *testing.T) {
	a, win := openTestSession(t, Options{})
	click(t, win, "Hosts list refactor")
	click(t, win, "Message omp")
	if err := win.Type("left draft"); err != nil {
		t.Fatal(err)
	}
	const other = "Settings store in Go"
	dragConversation(t, win, other, 760, 390)
	dropConversation(t, win, 760, 390)
	dragConversation(t, win, other, 400, 390)
	if err := win.Keys("escape"); err != nil {
		t.Fatal(err)
	}
	dropConversation(t, win, 400, 390)
	if fields(win) != 1 || a.ChatTitle() != "Hosts list refactor" {
		t.Fatal("cancelled drag changed conversations")
	}
	dragConversation(t, win, other, 720, 80)
	dropConversation(t, win, 720, 80)
	top, bottom := rowBounds(t, win, "Message Codex"), rowBounds(t, win, "Message omp")
	if top.Y+top.Height >= bottom.Y || a.pane("s-omp-hosts").draft != "left draft" {
		t.Fatalf("stacked panes: %v %v", top, bottom)
	}
	clickFirstPane(t, win, "Close split pane")
	if a.ChatTitle() != "Hosts list refactor" || !win.HasText("left draft") {
		t.Fatalf("missing original draft %q in %s", a.pane("s-omp-hosts").draft, a.ChatTitle())
	}
}

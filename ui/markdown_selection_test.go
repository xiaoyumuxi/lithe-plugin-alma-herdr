package ui

import (
	"runtime"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/theme"
)

func openMarkdown(t *testing.T, text string) (*App, *headless.Session, *markdownSelection) {
	t.Helper()
	b := &scriptedBackend{
		DemoStore: NewDemoStore(),
		session: core.Session{
			ID: "s1", WorkspaceID: "ws", Title: "A conversation", Agent: core.AgentClaude,
			Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true,
		},
		guard: -1,
		items: []core.ChatItem{
			{ID: "u1", Kind: core.ItemUser, Text: "hello"},
			{ID: "m1", Kind: core.ItemAssistant, Text: text},
		},
	}
	a, sess := openTestSession(t, Options{Backend: b, Mode: theme.ModeLight, PromptGuard: -1})
	settle(t, sess)
	md := a.pane("s1").markdown["m1"]
	if md == nil {
		t.Fatal("the assistant reply was not rendered as Markdown")
	}
	return a, sess, md
}

func caretPoint(t *testing.T, md *markdownSelection, offset int) (float32, float32) {
	t.Helper()
	rect, ok := md.state.CaretAt(offset)
	if !ok {
		t.Fatalf("no caret at offset %d in %q", offset, md.state.PlainText())
	}
	return rect.X + 1, rect.Y + rect.Height/2
}

func primaryKey() string {
	if runtime.GOOS == "darwin" {
		return "cmd"
	}
	return "ctrl"
}

func primaryModifierKey() gfx.Key {
	if runtime.GOOS == "darwin" {
		return gfx.KeyMetaLeft
	}
	return gfx.KeyControlLeft
}

func TestMarkdownBodySelectsAndCopiesText(t *testing.T) {
	const text = "Read [the guide](https://example.test/docs) now."
	_, sess, md := openMarkdown(t, text)
	plain := md.state.PlainText()
	at := strings.Index(plain, "guide")
	if at < 0 {
		t.Fatalf("rendered text %q has no link label", plain)
	}
	x, y := caretPoint(t, md, at)
	if err := sess.DoubleClick(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if selected := md.state.SelectedText(); selected != "guide" {
		t.Fatalf("double click selected %q, want %q", selected, "guide")
	}
	if err := sess.Keys(primaryKey() + "+c"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if copied := sess.Driver().Clipboard(); copied != "guide" {
		t.Fatalf("clipboard has %q, want %q", copied, "guide")
	}
	if err := sess.Keys(primaryKey() + "+a"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if selected := md.state.SelectedText(); selected != plain {
		t.Fatalf("select all selected %q, want %q", selected, plain)
	}
	if err := sess.Keys("escape"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if selected := md.state.SelectedText(); selected != "" {
		t.Fatalf("escape left %q selected", selected)
	}
	fromX, fromY := caretPoint(t, md, 0)
	toX, toY := caretPoint(t, md, len(plain)-1)
	if err := sess.Press(fromX, fromY); err != nil {
		t.Fatal(err)
	}
	if err := sess.Move(toX, toY); err != nil {
		t.Fatal(err)
	}
	if err := sess.Release(toX, toY); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if selected := md.state.SelectedText(); !strings.Contains(selected, "Read") || !strings.Contains(selected, "now") {
		t.Fatalf("drag selected %q, want the sentence", selected)
	}
}

func TestMarkdownLinkOpensInBrowser(t *testing.T) {
	const text = "Read [the guide](https://example.test/docs) now."
	_, sess, md := openMarkdown(t, text)
	at := strings.Index(md.state.PlainText(), "guide")
	if at < 0 {
		t.Fatal("rendered text has no link label")
	}
	x, y := caretPoint(t, md, at)
	if err := sess.Driver().KeyDown(primaryModifierKey(), ""); err != nil {
		t.Fatal(err)
	}
	if err := sess.Click(x, y); err != nil {
		t.Fatal(err)
	}
	if err := sess.Driver().KeyUp(primaryModifierKey(), ""); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	opened, ok := sess.Driver().LastOpenedURL()
	if !ok || opened != "https://example.test/docs" {
		t.Fatalf("clicked link opened %q (%v), want https://example.test/docs", opened, ok)
	}
}

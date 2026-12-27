package ui

import (
	"testing"

	"alma-herdr/core"
)

func TestTerminalTypesSymbolsAndSpaces(t *testing.T) {
	_, b, sess := openScreen(t, core.AgentCodex)
	x, y := overTerminal(t, sess)
	if err := sess.Click(x, y); err != nil {
		t.Fatal(err)
	}
	if err := sess.Compose("zhong"); err != nil {
		t.Fatal(err)
	}
	if editor := sess.Snapshot().Editor; editor == nil || !editor.Composing || len(b.term.Sent()) != 0 {
		t.Fatal("IME preedit must stay local until committed")
	}
	const text = "echo 中文 a+b (c) = / @ # $ % ^ & *"
	if err := sess.Type(text); err != nil {
		t.Fatal(err)
	}
	repaint(t, sess)
	sent := b.term.Sent()
	if len(sent) != 1 || string(sent[0].Raw) != text {
		t.Fatalf("the program got %+v, want %q", sent, text)
	}
}

func TestTerminalPasteAndControlKeys(t *testing.T) {
	_, b, sess := openScreen(t, core.AgentCodex)
	b.term.Feed("\x1b[?2004h")
	x, y := overTerminal(t, sess)
	if err := sess.Click(x, y); err != nil {
		t.Fatal(err)
	}
	sess.Driver().SetClipboard("  a\nb  ")
	for _, key := range []string{"cmd+v", "up", "tab", "backspace", "ctrl+c", "enter"} {
		if err := sess.Keys(key); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	var got string
	for _, input := range b.term.Sent() {
		got += string(input.Raw)
	}
	if want := "\x1b[200~  a\rb  \x1b[201~\x1b[A\t\x7f\x03\r"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTerminalSelectionAndLinks(t *testing.T) {
	a, b, sess := openScreen(t, core.AgentCodex)
	b.term.SetScreen("hello 中文\n\nworld localhost:8080/path.")
	repaint(t, sess)
	v := &a.pane("s1").term
	x, y := v.origin.X+v.grid.cellW/4, v.origin.Y+v.grid.line/2
	if err := sess.DoubleClick(x+2*v.grid.cellW, y); err != nil {
		t.Fatal(err)
	}
	if err := sess.Keys(primaryKey() + "+c"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if got := sess.Driver().Clipboard(); got != "hello" {
		t.Fatalf("word copy got %q", got)
	}
	start, end, bottom := x+6*v.grid.cellW, x+5*v.grid.cellW, y+2*v.grid.line
	if err := sess.Press(start, y); err != nil {
		t.Fatal(err)
	}
	if err := sess.Move(end, bottom); err != nil {
		t.Fatal(err)
	}
	if err := sess.Release(end, bottom); err != nil {
		t.Fatal(err)
	}
	if err := sess.Keys("ctrl+shift+c"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if got := sess.Driver().Clipboard(); got != "中文\n\nworld" {
		t.Fatalf("drag copy got %q (selection %q)", got, v.selectedText())
	}
	if len(b.term.Sent()) > 0 {
		t.Fatal("copy sent keys to the terminal")
	}
	if err := sess.Click(x+10*v.grid.cellW, bottom); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if url, ok := sess.Driver().LastOpenedURL(); !ok || url != "http://localhost:8080/path" {
		t.Fatalf("opened %q", url)
	}
}

func TestTerminalSelectionFollowsHistory(t *testing.T) {
	a, b, sess := openScreen(t, core.AgentCodex)
	b.term.SetScreen("中文 abc")
	repaint(t, sess)
	v := &a.pane("s1").term
	if err := sess.DoubleClick(v.origin.X+5.5*v.grid.cellW, v.origin.Y+v.grid.line/2); err != nil {
		t.Fatal(err)
	}
	b.print(1, 80)
	repaint(t, sess)
	if v.above == 0 || v.selectedText() != "abc" {
		t.Fatalf("history selection %q", v.selectedText())
	}
}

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

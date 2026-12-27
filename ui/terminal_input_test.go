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
	const text = "a+b (c) = / @ # $ % ^ & *"
	if err := sess.Type(text); err != nil {
		t.Fatal(err)
	}
	repaint(t, sess)
	sent := b.term.Sent()
	if len(sent) != 1 || string(sent[0].Raw) != text {
		t.Fatalf("the program got %+v, want %q", sent, text)
	}
}

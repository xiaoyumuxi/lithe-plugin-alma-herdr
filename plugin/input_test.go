package plugin

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestComposerKeepsSymbolsAndDoesNotSwallowThem(t *testing.T) {
	l := startLithe(t, newProject(t))
	chat := l.open(ChatFunction, true, "en")
	chat.awaits("Paint the fence")
	chat.click("Message Claude")
	l.until("host text field focused", func() bool { return chat.window.Type("x") == nil })
	l.until("composer shows x", func() bool { return chat.shows("x") })
	for _, ev := range []gfx.KeyEvent{
		{Modifiers: gfx.ModifierShift, Text: "="},
		{Text: "+"},
		{Modifiers: gfx.ModifierShift, Text: "a"},
	} {
		if chat.view.Shortcut(ev) {
			t.Fatalf("plugin swallowed plain key %+v", ev)
		}
	}
	const symbols = "a+b (c) = / @ # $ % ^ & *"
	if err := chat.window.Type(symbols); err != nil {
		t.Fatal(err)
	}
	l.until("composer shows symbols", func() bool { return chat.shows(symbols) })
}

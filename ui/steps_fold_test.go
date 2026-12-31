package ui

import (
	"testing"

	"alma-herdr/core"
)

// While the CLI works the last steps show. A click leaves one line, and another
// shows every step; before, it seemed to do nothing.
func TestARunAtWorkFoldsToOneLine(t *testing.T) {
	_, sess := openScripted(t, 0, func(b *scriptedBackend) {
		b.session.Status = core.StatusWorking
		b.items = []core.ChatItem{at("u", core.ItemUser, 0, "Go.")}
		for i, name := range []string{"one", "two", "three", "four", "five", "six"} {
			b.items = append(b.items, call(name, i+1, "Read", "/work/"+name+".go", nil))
		}
	})
	const head = "Read 6 files"
	shows := func(name string) bool { return sess.HasText("/work/" + name + ".go") }
	if shows("one") || !shows("three") || !shows("six") {
		t.Fatalf("at work it shows %q, want the last steps", sess.Texts())
	}
	click(t, sess, head)
	settle(t, sess)
	if shows("six") {
		t.Fatal("a click leaves the steps")
	}
	click(t, sess, head)
	settle(t, sess)
	if !shows("one") || !shows("six") {
		t.Fatalf("a second click shows %q, want every step", sess.Texts())
	}
}

func TestTabTakesTheSuggestion(t *testing.T) {
	b, sess := openScripted(t, 2, func(b *scriptedBackend) { b.session.Suggestion = "run the tests" })
	click(t, sess, "Message Claude")
	if err := sess.Keys("tab"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if len(b.messages()) != 0 {
		t.Fatal("Tab sent the suggestion")
	}
	if err := sess.Type(" twice"); err != nil {
		t.Fatal(err)
	}
	if err := sess.Keys("enter"); err != nil {
		t.Fatal(err)
	}
	await(t, sess, "the message", func() bool { m := b.messages(); return len(m) == 1 && m[0] == "run the tests twice" })
}

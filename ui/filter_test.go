package ui

import (
	"slices"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/theme"
)

func TestTheFilterChoosesAWorkspace(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight})
	if sess.HasText("Workspaces") {
		t.Fatal("the workspaces take room over the list")
	}
	click(t, sess, "Filter")
	click(t, sess, "website /Users/me/code/website")
	if app.SelectedWorkspace() != "ws-website" || app.workspaces.filter {
		t.Fatalf("selected %q, open %v", app.SelectedWorkspace(), app.workspaces.filter)
	}
	if !sess.HasText("Hero images") || sess.HasText("Settings store in Go") {
		t.Fatalf("the list is not that of the workspace: %q", sess.Texts())
	}
	click(t, sess, "All workspaces") // the cross over the list
	if app.SelectedWorkspace() != "" || !sess.HasText("Settings store in Go") {
		t.Fatal("the way back to all of them")
	}
}

func TestTheListIsGroupedByWorkspace(t *testing.T) {
	dir := t.TempDir()
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight, DataDir: dir, Height: 1600})
	before := app.listing(app.clock())
	click(t, sess, "Filter")
	click(t, sess, "Group by workspace")
	settle(t, sess)
	if sess.HasText("Yesterday") && !sess.HasText("Needs you") {
		t.Fatalf("texts = %q", sess.Texts())
	}
	for _, list := range before.days {
		for _, s := range list {
			if _, ok := sess.Hit(s.DisplayTitle()); !ok {
				t.Errorf("%q is in no section", s.DisplayTitle())
			}
		}
	}
	if err := app.prefs.save(); err != nil {
		t.Fatal(err)
	}
	if again := openPrefs(dir); !again.byWorkspace() || again.workspaceChips() {
		t.Error("the choice is forgotten")
	}
}

func TestDoneConversations(t *testing.T) {
	const id, title = "s-omp-hosts", "Hosts list refactor"
	store := NewDemoStore()
	store.sessions[store.findSessionLocked(id)].SessionID = "hosts"
	dir := t.TempDir()
	app, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight, DataDir: dir})
	done := func() []string { return ids(app.listing(app.clock()).done) }
	session := func() core.Session { s, _ := store.Session(id); return s }

	app.prefs.putOff(prefsKey(session()), app.clock().Add(time.Hour))
	settle(t, sess)
	menu(t, sess, title, "Done")
	if l := app.listing(app.clock()); !slices.Equal(done(), []string{id}) || len(l.later) != 0 {
		t.Fatalf("done %q, later %q", done(), ids(l.later))
	}
	click(t, sess, "Undo")
	if l := app.listing(app.clock()); len(done()) != 0 || !slices.Equal(ids(l.later), []string{id}) {
		t.Fatalf("undone: done %q, later %q", done(), ids(l.later))
	}
	app.prefs.putOff(prefsKey(session()), time.Time{})

	// Remembered, until something happens in it.
	app.prefs.setDone("codex:kept", time.Now())
	if err := app.prefs.save(); err != nil {
		t.Fatal(err)
	}
	if openPrefs(dir).doneAt("codex:kept").IsZero() {
		t.Fatal("the mark is forgotten")
	}
	for what, change := range map[string]func(*core.Session){
		"it works":       func(s *core.Session) { s.Status = core.StatusWorking },
		"it asks":        func(s *core.Session) { s.PendingPrompt = &core.PendingPrompt{} },
		"it was written": func(s *core.Session) { s.LastActive = app.clock().Add(time.Minute) },
	} {
		s := session()
		app.markDone(s, true)
		if change(&s); app.prefs.doneStill(s) || !app.prefs.doneAt(prefsKey(s)).IsZero() {
			t.Errorf("%s: still done", what)
		}
	}

	// One at work cannot be.
	busy := session()
	busy.Status = core.StatusWorking
	if app.markDone(busy, true); len(done()) != 0 {
		t.Error("marked as done while it works")
	}

	app.markDone(session(), true)
	settle(t, sess)
	click(t, sess, "Done") // unfolds the section
	settle(t, sess)
	click(t, sess, "Archive all")
	if len(done()) != 1 {
		t.Fatal("archived without asking")
	}
	click(t, sess, "Archive all")
	if len(done()) != 0 || len(store.ArchivedSessions()) == 0 {
		t.Fatalf("done %q after archiving all", done())
	}
}

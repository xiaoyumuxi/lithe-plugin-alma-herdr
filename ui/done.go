package ui

import (
	"time"

	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// A conversation can be marked as done: it moves to a folded section at the end of
// the list, and is back by itself once anything happens in it. As in Alma's
// hds_done.go.

const (
	// doneFor is how long a mark is kept.
	doneFor = 30 * 24 * time.Hour
	// doneSettle is how long after the mark the CLI may still write the end of
	// what it did to its transcript.
	doneSettle = 5 * time.Second
)

// finished reports whether there is nothing left to do in s, so that it can be
// marked as done.
func finished(s core.Session) bool {
	return s.Status != core.StatusWorking && !s.NeedsAttention() && !s.Snoozed()
}

// markDone marks s as done, or puts it back into the list.
func (a *App) markDone(s core.Session, done bool) {
	key, now := prefsKey(s), a.clock()
	if key == "" || done && !finished(s) {
		return
	}
	a.undone = undoneNotice{}
	if !done {
		a.prefs.setDone(key, time.Time{})
		a.wake()
		return
	}
	later := a.prefs.putOffUntil(key, now)
	a.prefs.putOff(key, time.Time{})
	if s.LastActive.After(now) {
		now = s.LastActive
	}
	a.prefs.setDone(key, now)
	if marker, ok := a.backend.(interface{ MarkRead(string) }); ok && s.Unread {
		marker.MarkRead(s.ID)
	}
	a.undone = undoneNotice{
		text: i18n.T("chat.settled", "Marked as Done"),
		undo: func() {
			a.prefs.setDone(key, time.Time{})
			a.prefs.putOff(key, later)
		},
		at: time.Now(),
	}
	a.wake()
}

func (a *App) doneMenu(m *ui.MenuItems, s core.Session) {
	key := prefsKey(s)
	if key == "" {
		return
	}
	if !a.prefs.doneAt(key).IsZero() {
		if m.Item(i18n.T("herdr.later.backToList", "Back to list")).Icon(iconUndo).Clicked() {
			a.markDone(s, false)
		}
		return
	}
	if m.Item(i18n.T("herdr.done.menu", "Done")).Icon(iconCheck).Disabled(!finished(s)).Clicked() {
		a.markDone(s, true)
	}
}

// renderDone draws the conversations marked as done, and a way to archive them all.
func (a *App) renderDone(p theme.Palette, list []core.Session, now time.Time) {
	a.renderSection(p, "done", i18n.T("herdr.done.section", "Done"), len(list), false, true, func() {
		a.renderRows(p, list, true, now)
		if !a.canPutAway() {
			return
		}
		label := i18n.T("sidebar.done.archiveAll", "Archive all")
		if !a.confirmArchiveDone {
			ui.Key("archive-done")
			b := ui.ButtonBase(label).Height(24).PadX(8).Gap(6).Radius(theme.RadiusControl).Items(ui.Center).Self(ui.Start)
			b.Children(func() {
				ui.Icon(iconArchive).Size(11, 11).Color(p.MutedForeground).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
				ui.Text(label).FontSize(theme.FontMeta).Color(p.MutedForeground).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
			})
			if b.Clicked() {
				a.confirmArchiveDone = true
			}
			return
		}
		ui.Column().FillWidth().PadSides(8, 8, 8, 10).Gap(7).MarginY(2).Radius(theme.RadiusRow).Background(p.Hover).Children(func() {
			ui.Wrap(i18n.T("herdr.done.archiveAllDesc", "You can still find them in Past chats.")).
				FontSize(theme.FontSub).LineHeight(16).Color(p.Foreground)
			ui.Row().FillWidth().Gap(6).Justify(ui.End).Children(func() {
				if textButton(p, i18n.T("common.cancel", "Cancel"), false).Clicked() {
					a.confirmArchiveDone = false
				}
				if textButton(p, label, false).Clicked() {
					a.confirmArchiveDone = false
					for _, s := range list {
						a.archiveSession(s.ID, true)
					}
				}
			})
		})
	})
}

// doneAt is when the conversation of key was marked as done; zero for one that
// is not.
func (p *prefs) doneAt(key string) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ms := p.data.Done[key]; ms != 0 {
		return time.UnixMilli(ms)
	}
	return time.Time{}
}

// setDone marks the conversation of key as done at a time, or as not done for a
// zero one.
func (p *prefs) setDone(key string, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, was := p.data.Done[key]; key == "" || at.IsZero() && !was {
		return
	}
	if at.IsZero() {
		delete(p.data.Done, key)
	} else {
		p.data.Done[key] = at.UnixMilli()
	}
	p.changed("done " + key)
}

// doneStill reports whether s is still done, and takes the mark off once
// something has happened in it: it works, asks, or was written to.
func (p *prefs) doneStill(s core.Session) bool {
	key := prefsKey(s)
	at := p.doneAt(key)
	if at.IsZero() {
		return false
	}
	if finished(s) && !s.LastActive.After(at.Add(doneSettle)) {
		return true
	}
	p.setDone(key, time.Time{})
	return false
}

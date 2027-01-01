package ui

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

const (
	dividerSize = 6
	paneWidth   = 300
	paneHeight  = 250
)

// Both editor views use window coordinates, even when they have different
// Viva pages. Only keep geometry from the last paint, never the row boxes.
type chatSplit struct {
	bounds  gfx.Rect
	ids     [2]string
	panes   [2]gfx.Rect
	stacked bool
	divider ui.SplitterState
}

func (s *chatSplit) open() bool         { return s.ids[0] != "" }
func (s *chatSplit) has(id string) bool { return id != "" && (id == s.ids[0] || id == s.ids[1]) }

func (s *chatSplit) replace(old, next string) {
	for i, id := range s.ids {
		if id == old {
			s.ids[i] = next
		}
	}
}

func (s *chatSplit) at(x, y float32) string {
	for i, r := range s.panes {
		if insidePane(r, x, y) {
			return s.ids[i]
		}
	}
	return ""
}

func insidePane(r gfx.Rect, x, y float32) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.Width && y < r.Y+r.Height
}

func (a *App) closePane(id string) {
	s := &a.split
	if !s.has(id) {
		return
	}
	keep := s.ids[0]
	if keep == id {
		keep = s.ids[1]
	}
	*s = chatSplit{bounds: s.bounds}
	a.SelectSession(keep)
}

func (a *App) renderSplit(width float32) bool {
	s := &a.split
	var sessions [2]core.Session
	for i, id := range s.ids {
		sess, ok := a.backend.Session(id)
		if !ok || sess.Archived {
			a.closePane(id)
			return false
		}
		sessions[i] = sess
	}
	if !s.has(a.activeSessionID) {
		*s = chatSplit{bounds: s.bounds}
		return false
	}
	// Keep the second conversation reachable when moved to a narrow sidebar.
	stacked := s.stacked || width < 2*paneWidth+dividerSize
	minSize := float32(paneWidth)
	ui.Key("split")
	var pair ui.Box
	if stacked {
		pair = ui.Column()
		minSize = paneHeight
	} else {
		pair = ui.Row()
	}
	pair.Fill().Children(func() {
		for i, sess := range sessions {
			if i == 1 {
				ui.Splitter(&s.divider).Mins(minSize, minSize).SplitterThickness(dividerSize).Label(i18n.T("lithe.split.resize", "Resize split panes"))
			}
			ui.Key("pane-" + sess.ID)
			box := ui.Column().MinWidth(0).MinHeight(0).Clip()
			room := width
			if stacked {
				box.FillWidth()
				if i == 0 {
					box.Height(s.divider.Pos).Shrink(0)
				}
			} else {
				box.FillHeight()
				room = s.divider.Pos
				if i == 0 {
					box.Width(room).Shrink(0)
				} else {
					room = width - room - dividerSize
				}
			}
			if i == 1 {
				box.Basis(0).Grow(1)
			}
			box.Draw(func(d *ui.DrawContext) { s.panes[i] = d.Rect }).Children(func() { a.renderSession(sess, true, room) })
		}
	})
	return true
}

type sessionDrag struct {
	id           string
	start, point gfx.Point
	moved        bool
}

type splitDrop struct {
	bounds         gfx.Rect
	stacked, first bool
}

// The central area is deliberately neutral. Choose the nearest available
// edge in the outer 30 percent, so narrow panels can still split vertically.
func (a *App) dropZone() (splitDrop, bool) {
	r, at := a.split.bounds, a.drag.point
	if a.chatAway || a.shell != nil && !a.shell.chatOpen || a.viewer != nil || a.notice() != nil {
		return splitDrop{}, false
	}
	if !insidePane(r, at.X, at.Y) || a.drag.id == a.activeSessionID && !a.split.open() {
		return splitDrop{}, false
	}
	left, top := at.X-r.X, at.Y-r.Y
	right, bottom := r.Width-left, r.Height-top
	dx, dy := min(left, right), min(top, bottom)
	across := dx < r.Width*.3 && r.Width >= 2*paneWidth+dividerSize
	down := dy < r.Height*.3 && r.Height >= 2*paneHeight+dividerSize
	switch {
	case across && (!down || dx <= dy):
		r.Width /= 2
		if left > right {
			r.X += r.Width
		}
		return splitDrop{bounds: r, first: left <= right}, true
	case down:
		r.Height /= 2
		if top > bottom {
			r.Y += r.Height
		}
		return splitDrop{bounds: r, stacked: true, first: top <= bottom}, true
	}
	return splitDrop{}, false
}

func (a *App) dropSession(zone splitDrop) {
	id, other := a.drag.id, a.activeSessionID
	if a.split.has(id) {
		other = a.split.ids[0]
		if other == id {
			other = a.split.ids[1]
		}
	}
	for _, key := range []string{id, other} {
		sess, ok := a.backend.Session(key)
		if !ok || sess.Archived {
			return
		}
	}
	ids := [2]string{other, id}
	if zone.first {
		ids = [2]string{id, other}
	}
	span := a.split.bounds.Width
	if zone.stacked {
		span = a.split.bounds.Height
	}
	a.split = chatSplit{bounds: a.split.bounds, ids: ids, stacked: zone.stacked, divider: ui.SplitterState{Ratio: .5, Pos: (span - dividerSize) / 2}}
	a.SelectSession(id)
	a.pane(id).focus = true
}

func (a *App) splitInput(cfg app.Config, history bool) app.Config {
	pointer := cfg.OnPointer
	cfg.OnPointer = func(ev gfx.PointerEvent) gfx.EventResult {
		if a.handoff != nil {
			return pointer(ev)
		}
		if history && a.dragRow(ev) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if (!history || a.shell != nil) && ev.Kind == gfx.PointerDown && a.split.open() && !a.Viewing() {
			if id := a.split.at(ev.X, ev.Y); id != "" && id != a.activeSessionID {
				a.SelectSession(id)
			}
		}
		return pointer(ev)
	}
	if history {
		key := cfg.OnKey
		cfg.OnKey = func(ev gfx.KeyEvent) gfx.EventResult {
			if ev.Key == gfx.KeyEscape && !ev.Release && a.drag.id != "" {
				a.drag = sessionDrag{}
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return key(ev)
		}
		deactivate := cfg.OnDeactivate
		cfg.OnDeactivate = func() gfx.EventResult {
			var res gfx.EventResult
			if deactivate != nil {
				res = deactivate()
			}
			if a.drag.id != "" {
				a.drag = sessionDrag{}
				res.Repaint = true
			}
			return res
		}
	}
	return cfg
}

func (a *App) dragRow(ev gfx.PointerEvent) bool {
	d := &a.drag
	pt := gfx.Point{X: ev.X, Y: ev.Y}
	switch ev.Kind {
	case gfx.PointerDown:
		*d = sessionDrag{}
		if ev.Button == gfx.PointerButtonPrimary && ev.Device != gfx.PointerTouch && !a.Viewing() {
			*d = sessionDrag{id: a.rows[ev.Target], start: pt}
		}
	case gfx.PointerExit:
		*d = sessionDrag{}
	case gfx.PointerMove, gfx.PointerUp:
		if d.id == "" {
			return false
		}
		dx, dy := pt.X-d.start.X, pt.Y-d.start.Y
		d.point, d.moved = pt, d.moved || dx*dx+dy*dy >= 25
		moved := d.moved
		if ev.Kind == gfx.PointerUp {
			if moved {
				if zone, ok := a.dropZone(); ok {
					a.dropSession(zone)
				}
			}
			*d = sessionDrag{}
		}
		return moved
	}
	return false
}

func (a *App) renderSessionDrag(p theme.Palette) {
	sess, ok := a.backend.Session(a.drag.id)
	if !ok {
		return
	}
	if zone, ok := a.dropZone(); ok {
		tint := theme.Hex("#1688ef")
		if p.Dark {
			tint = theme.Hex("#65b5ff")
		}
		ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: zone.bounds}).Children(func() {
			ui.Container().Fill().Radius(theme.RadiusCard).Background(tint.WithAlpha(.075)).Border(1, tint.WithAlpha(.85))
		})
	}
	label := sess.DisplayTitle()
	r := gfx.Rect{X: a.drag.point.X + 12, Y: a.drag.point.Y + 12, Width: min(230, ui.Canvas().TextWidth(label, 12)+42), Height: 28}
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerDrag, Bounds: r}).Children(func() {
		ui.Row().Fill().Items(ui.Center).PadX(10).Gap(6).Radius(theme.RadiusPill).Background(p.Popover).Border(1, p.Border).Shadow(gfx.ShadowMD).Children(func() {
			renderAgentMark(p, sess.Agent, 13, false)
			ui.Text(label).FontSize(12).Color(p.Foreground).Ellipsis().Shrink(1).MinWidth(0)
		})
	})
}

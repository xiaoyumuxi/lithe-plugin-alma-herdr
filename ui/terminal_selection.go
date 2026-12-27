package ui

import (
	"math"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
)

// Surface numbers are absolute scrollback rows, so a selection follows
// its text as the terminal produces more output.
type terminalSelection struct {
	id                    gfx.ID
	selection             ui.TextSelection
	lines                 []string
	end                   int
	history               func(int, int) [][]core.TerminalCell
	menuOpen, copyPending bool
	menuAt                gfx.Point
	link                  string
}

func terminalLine(row []core.TerminalCell) string {
	var b strings.Builder
	for _, c := range row {
		switch {
		case c.Rune != 0:
			b.WriteRune(c.Rune)
		case c.Width != 0:
			b.WriteByte(' ')
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func (v *termView) lineAt(row int) string {
	if row < v.first || row >= v.end {
		return ""
	}
	n := row - v.first - v.above
	if n < 0 {
		if rows := v.history(row, 1); len(rows) > 0 {
			return terminalLine(rows[0])
		}
	} else if n < len(v.lines) {
		return v.lines[n]
	}
	return ""
}

func (v *termView) point(at gfx.Point) (ui.TextPoint, bool) {
	if v.grid.cellW <= 0 || v.grid.line <= 0 || v.end <= v.first {
		return ui.TextPoint{}, false
	}
	row := v.first + int(math.Floor(float64((at.Y-v.origin.Y)/v.grid.line)))
	row = max(v.first, min(v.end-1, row))
	col := int((at.X - v.origin.X) / v.grid.cellW)
	line := v.lineAt(row)
	for offset, r := range line {
		col -= text.CellWidth(r)
		if col < 0 {
			return ui.TextPoint{Surface: row, Offset: offset}, true
		}
	}
	return ui.TextPoint{Surface: row, Offset: len(line)}, true
}

func (v *termView) linkAt(ev gfx.PointerEvent) string {
	p, ok := v.point(gfx.Point{X: ev.X, Y: ev.Y})
	if !ok || ev.X < v.origin.X || ev.Y < v.origin.Y || ev.Y >= v.origin.Y+float32(v.end-v.first)*v.grid.line {
		return ""
	}
	for _, link := range addressesIn(v.lineAt(p.Surface)) {
		if p.Offset >= link.from && p.Offset < link.to {
			return link.url
		}
	}
	return ""
}

func (v *termView) pointer(ev gfx.PointerEvent) gfx.EventResult {
	if ev.Kind == gfx.PointerDown && ev.Button == gfx.PointerButtonSecondary {
		v.menuOpen, v.menuAt = true, gfx.Point{X: ev.X, Y: ev.Y}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: v.id}
	}
	result := v.selection.PointerWithText(ev, v.point, v.lineAt)
	if !result.Handled {
		return gfx.EventResult{}
	}
	response := gfx.EventResult{Handled: true, Repaint: result.Changed}
	switch ev.Kind {
	case gfx.PointerDown:
		response.Focus = v.id
		v.link = ""
		if ev.ClickCount <= 1 && ev.Modifiers&gfx.ModifierShift == 0 {
			v.link = v.linkAt(ev)
		}
	case gfx.PointerMove:
		if !v.selection.Empty() {
			v.link = ""
		}
	case gfx.PointerUp:
		if v.link != "" && v.selection.Empty() && v.link == v.linkAt(ev) {
			_ = app.OpenURL(v.link)
		}
		v.link = ""
	}
	return response
}

func (v *termView) selectedText() string {
	if v.selection.Empty() {
		return ""
	}
	a, b := v.selection.Anchor.Surface, v.selection.Focus.Surface
	first, last := max(v.first, min(a, b)), min(v.end-1, max(a, b))
	var out strings.Builder
	for row := first; row <= last; row++ {
		if row != first {
			out.WriteByte('\n')
		}
		line := v.lineAt(row)
		start, end := v.selection.In(row).Range([]byte(line))
		out.WriteString(line[start:end])
	}
	return out.String()
}

func (v *termView) selectionKey(ev gfx.KeyEvent) bool {
	if ev.Release || v.selection.Empty() {
		return false
	}
	if ev.Key == gfx.KeyEscape {
		v.selection.Clear()
		return true
	}
	if strings.EqualFold(ev.Text, "c") && (ev.Modifiers == gfx.ModifierMeta || ev.Modifiers&^gfx.ModifierShift == gfx.ModifierControl) {
		v.copyPending = true
		return true
	}
	return false
}

func (a *App) terminalActions(control ui.Box, v *termView) {
	v.id = control.N().ID
	copyKey := false
	if !v.selection.Empty() {
		copyKey = control.Shortcut(ui.Primary, "c")
		if control.Shortcut(gfx.ModifierControl|gfx.ModifierShift, "c") {
			copyKey = true
		}
	}
	if v.copyPending || copyKey {
		v.copyPending = false
		if selected, clip := v.selectedText(), ui.CurrentPage().Clipboard(); selected != "" && clip != nil {
			ui.After(func() { a.report(clip.SetClipboardText(selected)) })
		}
	}
	ui.ContextMenuAt(control, &v.menuOpen, v.menuAt, func(m *ui.MenuItems) {
		if m.Item(i18n.T("chat.messageMenu.copy", "Copy")).Icon(iconCopy).Disabled(v.selection.Empty()).Clicked() {
			a.report(ui.SetClipboardText(v.selectedText()))
		}
		if m.Item(i18n.T("chat.messageMenu.selectAll", "Select All")).Clicked() {
			v.selection.Select(ui.TextPoint{Surface: v.first}, ui.TextPoint{Surface: v.end - 1, Offset: len(v.lineAt(v.end - 1))})
		}
	})
}

func (v *termView) decorate(canvas *gfx.Canvas, row int, line string, y float32) {
	g := v.grid
	span := func(start, end int) gfx.Rect {
		return gfx.Rect{X: v.origin.X + float32(cells(line[:start]))*g.cellW, Y: y, Width: float32(cells(line[start:end])) * g.cellW, Height: g.line}
	}
	for _, link := range addressesIn(line) {
		r := span(link.from, link.to)
		r.Y += r.Height - 2
		r.Height = 1
		canvas.Fill(r, g.look.Foreground.WithAlpha(.65))
	}
	if !v.selection.Empty() {
		start, end := v.selection.In(row).Range([]byte(line))
		if end > start {
			canvas.Fill(span(start, end), g.look.Cursor.WithAlpha(.32))
		}
	}
}

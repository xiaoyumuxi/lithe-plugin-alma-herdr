package ui

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"

	"alma-herdr/i18n"
	"alma-herdr/theme"
	"alma-herdr/transcript"
)

// Keep the selectable text and the LCS result across paints.
type diffView struct {
	hunk             transcript.DiffHunk
	full, preview    []diffLine
	hidden, expanded bool
	monoText
}

func (v *diffView) prepare(hunk transcript.DiffHunk, expanded bool) {
	if v.revision != 0 && hunk == v.hunk && expanded == v.expanded {
		return
	}
	if v.revision == 0 || hunk != v.hunk {
		v.hunk = hunk
		v.full = computeLineDiff(hunk.OldString, hunk.NewString)
		v.preview, v.hidden = diffPreview(v.full)
	}
	v.expanded = expanded
	lines := v.preview
	if expanded {
		lines = v.full
	}
	v.revision++
	v.lines = make(textview.Strings, len(lines))
	v.columns = 0
	for i, line := range lines {
		s := string(line.op) + " " + untab(line.text)
		v.lines[i] = s
		v.columns = max(v.columns, cells(s))
	}
}

func (a *App) renderFileLink(p theme.Palette, label, path string, size, weight float32) bool {
	if !filepath.IsAbs(path) {
		ui.Text(label).Mono().Weight(weight).FontSize(size).Color(p.MutedForeground).Ellipsis().MinWidth(0).Shrink(1)
		return false
	}
	open := i18n.T("herdr.chat.openFile", "Open {{file}}", "file", label)
	b := ui.ButtonBase(open).Tooltip(path).MinWidth(0).Shrink(1).Items(ui.Center).PadY(2)
	b.Children(func() {
		ui.Text(label).Mono().Weight(weight).FontSize(size).Color(p.MarkdownLook().Link).Ellipsis().Shrink(1).MinWidth(0).
			StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	})
	if b.Clicked() {
		a.report(app.OpenPath(path))
		return true
	}
	return false
}

func (a *App) renderDiff(p theme.Palette, ps *paneState, key string, d transcript.DiffHunk) {
	key = "diff:" + key
	v := ps.diffs[key]
	if v == nil {
		v = &diffView{}
		ps.diffs[key] = v
	}
	open := ps.unfolded(key, false)
	v.prepare(d, open)
	spec := v.spec(a, p, filepath.Base(d.FilePath), codeSize, codeLine, p.Code.Text)
	spec.PadX, spec.Scroll = 5, true
	cell, _ := ui.Canvas().MonoCellSize(codeSize, p.Terminal.Face)
	spec.ContentWidth = float32(v.columns)*cell + 2*spec.PadX
	spec.LineBackground = func(n int) gfx.Color {
		switch v.lines[n][0] {
		case '+':
			return p.DiffAddBg
		case '-':
			return p.DiffDelBg
		}
		return gfx.Color{}
	}
	lang := strings.TrimPrefix(filepath.Ext(d.FilePath), ".")
	colors := p.MarkdownLook().Code
	spec.Spans = func(_ int, line string, dst []textview.Span) []textview.Span {
		if line[0] != ' ' {
			ink := p.DiffAddFg
			if line[0] == '-' {
				ink = p.DiffDelFg
			}
			dst = append(dst, textview.Span{From: 0, To: 1, Color: ink})
		}
		var runs [16]components.MarkdownCodeRun
		for _, r := range highlightCodeLine(lang, line[2:], runs[:0]) {
			dst = append(dst, textview.Span{From: 2 + r.Start, To: 2 + r.End, Color: colors[r.Class], Italic: r.Class == components.CodeComment})
		}
		return dst
	}
	ui.Key(key)
	v.view.Declare(spec).FillWidth().Height(min(float32(len(v.lines))*codeLine, 24*codeLine))
	if v.hidden {
		more := i18n.T("herdr.prompt.showAll", "Show all {{count}} lines", "count", strconv.Itoa(len(v.full)))
		if open {
			more = i18n.T("herdr.chat.outputLess", "Show less")
		}
		renderMore(p, ps, key, more, open)
	}
}

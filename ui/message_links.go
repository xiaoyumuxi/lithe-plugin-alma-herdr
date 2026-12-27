package ui

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

// Reserve an em for the mark in the same word as the label, including on wrap.
const githubSpace = "\u2003"

var githubPath = regexp.MustCompile("^/([A-Za-z0-9-]+/[A-Za-z0-9_.-]+)(?:/(?:pull|issues)/([0-9]+)(?:/.*)?|/commit/([0-9a-fA-F]{7,64}))?/?$")

func githubLabel(dest string) string {
	u, err := url.Parse(dest)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	switch strings.ToLower(u.Host) {
	case "github.com", "www.github.com":
	default:
		return ""
	}
	parts := githubPath.FindStringSubmatch(u.EscapedPath())
	if parts == nil {
		return ""
	}
	if parts[2] != "" {
		return parts[1] + "#" + parts[2]
	}
	if parts[3] != "" {
		return parts[1] + "@" + parts[3][:7]
	}
	return parts[1]
}

func (m *markdownSelection) styleLinks(spans []markdown.Span) {
	for i := range spans {
		s := &spans[i]
		if s.Link == "" || s.Image != "" {
			continue
		}
		if file, ok := m.files[s.Link]; ok {
			if s.Text == s.Link {
				s.Text = file.name
			}
			s.Style |= markdown.Bold
			continue
		}
		if s.Style&markdown.Mono != 0 {
			continue
		}
		if label := githubLabel(s.Link); label != "" {
			if s.Text == s.Link {
				s.Text = label
			}
			if i == 0 || spans[i-1].Link != s.Link {
				s.Text = githubSpace + s.Text
			}
			s.Style |= markdown.Bold
		}
	}
}

// Layout and paint the same styled document so resizing preserves link targets
// and the byte offsets used by text selection.
func (m *markdownSelection) layout(canvas *gfx.Canvas, width float32) {
	var doc markdown.Document
	source, files := prepareFileLinks(m.state.Source, m.cwd, m.changes)
	m.files = files
	doc.Parse(source)
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		m.styleLinks(doc.Spans(b))
		m.styleLinks(doc.LabelSpans(b))
		for _, cell := range doc.Cells(b) {
			m.styleLinks(doc.CellSpans(cell))
		}
	}
	m.layoutWidth = width
	m.state.View.Layout(canvas, m.state.Style, &doc, width)
}

func (m *markdownSelection) draw(d *ui.DrawContext) {
	if d.Rect.Width != m.layoutWidth {
		m.layout(d.Canvas, d.Rect.Width)
	}
	start := len(d.Canvas.Hits())
	links := m.handlers.Parts()
	m.state.View.Paint(d.Canvas, components.MarkdownPaint{
		Look: m.state.Look, X: d.Rect.X, Y: d.Rect.Y, Clip: d.Rect,
		Links: links, Selection: m.state.Selection,
	})
	for _, hit := range d.Canvas.Hits()[start:] {
		if hit.Role != gfx.RoleLink {
			continue
		}
		index, ok := hit.ID.In(links)
		if !ok {
			continue
		}
		dest := m.state.Link(index)
		if file, ok := m.files[dest]; ok {
			d.Canvas.HoverHint(0, hit.Bounds, file.hint, hit.ID)
			continue
		}
		d.Canvas.HoverHint(0, hit.Bounds, dest, hit.ID)
		if !strings.HasPrefix(hit.Label, githubSpace) || githubLabel(dest) == "" {
			continue
		}
		size := m.state.Style.Size * .86
		r := hit.Bounds
		r.Y += (r.Height - size) / 2
		r.Width, r.Height = size, size
		d.Canvas.DrawIcon(iconGitHub, r, m.state.Look.Text)
	}
}

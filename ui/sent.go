package ui

import (
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/theme"
)

// What the user sent is plain text: nothing in it is markup. A skill it begins
// with stands out, and web addresses and paths in it open at a click. As in
// Alma's hdc_items.go (hdcUserWithSkillChips and hdcUserLinkedMarkdown).

// The rest of the message has to be apart from the name: /usr/bin is no skill.
var leadingSkill = regexp.MustCompile(`^[/$]([A-Za-z][A-Za-z0-9_.:-]{0,63})(?:\s+|$)`)

// splitSkill takes the skill a message begins with off it.
func splitSkill(text string) (name, rest string) {
	m := leadingSkill.FindStringSubmatch(text)
	if m == nil {
		return "", text
	}
	return m[1], text[len(m[0]):]
}

var (
	// A web address, a quoted path, or a path after a space or a bracket.
	sentLink = regexp.MustCompile("https?://[^\\s<>\"'`，。；、（）《》「」【】]+" +
		`|"(?:/|[A-Za-z]:\\)[^"\n]+"` +
		"|(?:^|[\\s(（：])(?:/|[A-Za-z]:\\\\)[^\\s\"'`<>()，。；、：（）《》「」【】]+")
	linkEnd = ".,;:!?*_~"
)

// sentMarkdown is a message with links as Markdown.
type sentMarkdown struct {
	raw    string
	source string   // "" for one with no link in it
	lines  []string // as they read, to measure the message by
}

// linkSent writes text as Markdown that reads the same, with its links in it. It
// returns no source for a text without any.
func linkSent(text string) sentMarkdown {
	out := sentMarkdown{raw: text}
	var b strings.Builder
	linked := false
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		// Indented, a line would be code, and a blank one would end the paragraph.
		body := strings.TrimLeft(line, " \t")
		b.WriteString(strings.Repeat("\u00a0", len(line)-len(body)))
		if line == "" {
			b.WriteString("\u00a0")
		}
		var shown strings.Builder
		shown.WriteString(line[:len(line)-len(body)])
		at := 0
		for _, m := range sentLink.FindAllStringIndex(body, -1) {
			label, dest, from := linkIn(body[m[0]:m[1]])
			if dest == "" {
				continue
			}
			from += m[0]
			b.WriteString(plainMarkdown(body[at:from]) + "[" + plainMarkdown(label) + "](" + dest + ")")
			shown.WriteString(body[at:from])
			if short := githubLabel(dest); short != "" {
				shown.WriteString(githubSpace + short)
			} else {
				shown.WriteString(label)
			}
			at, linked = from+len(label), true
		}
		b.WriteString(plainMarkdown(body[at:]))
		shown.WriteString(body[at:])
		out.lines = append(out.lines, shown.String())
	}
	if linked {
		out.source = b.String()
	}
	return out
}

// linkIn is the link in a match of sentLink: how it reads, where it goes, and
// where in the match it begins.
func linkIn(match string) (label, dest string, from int) {
	if strings.HasPrefix(match, "http") {
		label = strings.TrimRight(match, linkEnd)
		for strings.HasSuffix(label, ")") && strings.Count(label, "(") < strings.Count(label, ")") {
			label = strings.TrimRight(label[:len(label)-1], linkEnd)
		}
		u, err := url.Parse(label)
		if err != nil || u.Host == "" {
			return "", "", 0
		}
		return label, strings.NewReplacer("(", "%28", ")", "%29", `\`, "%5C").Replace(label), 0
	}
	if match[0] == '"' {
		label, from = match[1:len(match)-1], 1
	} else {
		from = strings.IndexAny(match, `/ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz`)
		label = strings.TrimRight(match[from:], linkEnd)
	}
	// One name after a slash is more likely a command than a file.
	path := filepath.Clean(label)
	if !filepath.IsAbs(path) || strings.Count(filepath.ToSlash(path), "/") < 2 {
		return "", "", 0
	}
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/")}
	return label, strings.NewReplacer("(", "%28", ")", "%29").Replace(u.String()), from
}

// plainMarkdown escapes what Markdown would take for markup. A reference stays in
// the text around it, where a backslash would cut it in two: an address in pieces
// breaks in odd places and does not read as the pull request it is.
func plainMarkdown(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 && strings.ContainsRune("\\`*_{}[]()<>#+-.!|~$&=:^", r) {
			b.WriteString("&#" + strconv.Itoa(int(r)) + ";")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// renderSent draws the text of a message from the user, at most width wide.
func (a *App) renderSent(p theme.Palette, ps *paneState, key, text string, width float32, ink gfx.Color, cwd string) {
	skill, rest := splitSkill(text)
	if skill == "" {
		a.renderSentText(p, ps, key, rest, width, ink, cwd)
		return
	}
	badge := float32(math.Ceil(float64(ui.Canvas().TextWidth(skill, theme.FontControl)))) + 26
	ui.Row().MinWidth(0).Gap(6).Items(ui.Start).Children(func() {
		ui.Row().Height(20.5).Items(ui.Center).Shrink(0).MaxWidth(width).Children(func() {
			ui.Row().Height(18).PadX(5).Gap(4).Items(ui.Center).MinWidth(0).Radius(theme.RadiusCode+1).
				Background(p.Primary.WithAlpha(.12)).Border(1, p.Primary.WithAlpha(.28)).Children(func() {
				ui.Icon(iconWand).Size(10, 10).Color(ink).Shrink(0)
				ui.Text(skill).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(ink).Ellipsis().MinWidth(0)
			})
		})
		if rest != "" {
			ui.Column().Shrink(1).MinWidth(0).Children(func() {
				a.renderSentText(p, ps, key, rest, max(width-badge-6, 80), ink, cwd)
			})
		}
	})
}

func (a *App) renderSentText(p theme.Palette, ps *paneState, key, text string, width float32, ink gfx.Color, cwd string) {
	sent, ok := ps.sentText[key]
	if !ok || sent.raw != text {
		sent = linkSent(text)
		ps.sentText[key] = sent
	}
	if sent.source == "" {
		ui.Wrap(text).FontSize(theme.FontBody).LineHeight(20.5).Color(ink)
		return
	}
	style, look := p.MarkdownStyle(), p.MarkdownLook()
	style.Size, style.LineHeight, look.Text = theme.FontBody, 20.5, ink
	widest := float32(0)
	for _, line := range sent.lines {
		widest = max(widest, ui.Canvas().TextWidth(line, theme.FontBody))
	}
	// Links are bold, which is a little wider than what was measured.
	width = min(width, float32(math.Ceil(float64(widest*1.06)))+2)
	ui.Container().Width(width).MinWidth(0).Children(func() {
		a.renderMarkdownAs(p, ps, "sent:"+key, sent.source, width, cwd, style, look, nil)
	})
}

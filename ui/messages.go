package ui

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
	"alma-herdr/transcript"
)

// One rhythm for everything a chat shows, as in Alma's chat_rhythm.go: the stack
// of blocks owns the space between them and a block brings no margin of its own,
// so any two neighbours stand equally far apart.
const (
	blockGap    = 12 // between two blocks
	tightGap    = 4  // between the lines of one thing: a message and its actions
	stepGap     = 6  // between the rows of an opened run of steps
	stepLine    = 23 // a line that opens something: steps, a thought
	actionSize  = 23
	headingRoom = 8 // more over a reply that begins with a heading, after another block
)

var leadingHeading = regexp.MustCompile(`^\s*#{1,6}[ \t]`)

// renderBlock draws one block of the chat, which is width wide.
func (a *App) renderBlock(p theme.Palette, ps *paneState, sess core.Session, b chatBlock, live bool, width float32, marks map[string]ui.Box) {
	ui.Key("block-" + b.key())
	// The gap below is the block's, so that the actions of a turn stay while the
	// pointer crosses it.
	zone := ui.Column().FillWidth().MinWidth(0).PadBottom(blockGap).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
	if first := b.items[0]; first.Kind == core.ItemUser && !first.Queued {
		marks[first.ID] = zone
	}
	cwd := sessionCwd(sess)
	zone.Children(func() {
		it := b.items[0]
		switch {
		case b.steps():
			a.renderSteps(p, ps, b, live, width, cwd)
		case it.Kind == core.ItemThinking:
			a.renderThought(p, ps, it, b.thoughts[0], live, width, cwd)
		case it.Kind == core.ItemTool && it.Tool != nil && isQuestion(it.Tool):
			a.renderQuestion(p, it.Tool)
		case it.Kind == core.ItemTool && it.Tool != nil:
			a.renderSubagent(p, ps, it, width, cwd)
		case it.Kind == core.ItemUser:
			a.renderUser(p, ps, sess, b, zone, width)
		case it.Kind == core.ItemAssistant:
			if b.headed {
				zone.PadTop(headingRoom)
			}
			a.renderReply(p, ps, b, live, width, cwd)
			if len(b.pictures) > 0 {
				a.renderMentioned(p, ps, b, width)
			}
		case it.Kind == core.ItemRecap:
			a.renderRecap(p, ps, it, width, cwd)
		case it.Kind == core.ItemTeammate:
			a.renderTeammate(p, ps, it, width, cwd)
		case it.Kind == core.ItemNotice && it.Command == "input":
			a.renderCommand(p, sess, it)
		case it.Kind == core.ItemNotice && it.Command == "output":
			a.renderCommandOutput(p, ps, it)
		case it.Kind == core.ItemNotice:
			a.renderNoticeItem(p, ps, it, width)
		}
		if zone.StateWithin().Hovered {
			ps.hoverTurn = b.turn
		}
		if b.end != nil {
			a.renderTurnEnd(p, ps, sess, b, ps.hoverTurn == b.turn, width)
		}
	})
}

// action is a quiet button of a message: show makes it visible.
func action(p theme.Palette, key, label string, icon gfx.Icon, ink gfx.Color, show bool) ui.Box {
	ui.Key(key)
	b := ui.ButtonBase(label).Tooltip(label).Size(actionSize, actionSize).Radius(theme.RadiusRow).Center().Shrink(0).
		Hover(ui.Look{}.Background(p.Muted.WithAlpha(.5))).Focused(ui.Look{}.Opacity(1))
	if !show {
		b.Opacity(0)
	}
	return b.Children(func() { ui.Icon(icon).Size(10.5, 10.5).Color(ink) })
}

const copiedFor = 1500 * time.Millisecond

// renderCopy copies text; a check says for a moment that it has.
func (a *App) renderCopy(p theme.Palette, ps *paneState, key, text string, show bool) {
	icon, ink := iconCopy, p.MutedForeground
	if left := copiedFor - time.Since(ps.copiedAt); ps.copied == key && left > 0 {
		icon, ink, show = iconCheck, p.StatusDone, true
		ui.Canvas().RequestFrameIn(left)
	}
	if action(p, "copy-"+key, i18n.T("chat.messageMenu.copy", "Copy"), icon, ink, show).Clicked() {
		if a.report(ui.SetClipboardText(text)) {
			ps.copied, ps.copiedAt = key, time.Now()
		}
	}
}

func renderMessageTime(p theme.Palette, at time.Time, show bool) {
	if at.IsZero() {
		return
	}
	t := ui.Text(at.Local().Format("15:04")).FontSize(theme.FontMeta).Color(p.MutedForeground).PadX(3.25).
		HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true}).Tooltip(at.Local().Format("2006-01-02 15:04:05"))
	if !show {
		t.Opacity(0)
	}
}

var leadingImage = regexp.MustCompile(`(?i)^\s*(?:"([^"\n]+\.(?:png|jpe?g|gif|webp|heic))"|(\S+\.(?:png|jpe?g|gif|webp|heic)))(?:\s+|$)`)

// sentPictures are the pictures that go with a message from the user, and its
// text without the paths of those the message box put in it.
func sentPictures(it core.ChatItem) (paths []string, text string) {
	paths, text = transcript.UploadImagesIn(sentText(it.Text))
	for {
		m := leadingImage.FindStringSubmatch(text)
		if m == nil || !filepath.IsAbs(m[1]+m[2]) {
			break
		}
		paths, text = append(paths, m[1]+m[2]), text[len(m[0]):]
	}
	if len(it.Images) > 0 {
		return nil, text // they are the same ones
	}
	for _, path := range transcript.ImagePathsIn(text) {
		if !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths, text
}

var pastedTag = regexp.MustCompile(`</?pasted_content[^>]*>`)

// sentText is what the user sent without the tags put around pasted text.
func sentText(text string) string {
	if strings.Contains(text, "pasted_content") {
		text = pastedTag.ReplaceAllString(text, "")
	}
	return strings.TrimSpace(text)
}

// renderUser draws what the user sent, on the right.
//
// A message sent from here is dimmed until the CLI has written it to its
// transcript. Some never get there (/status and other local commands), so after
// a while the bubble says where to look.
func (a *App) renderUser(p theme.Palette, ps *paneState, sess core.Session, b chatBlock, zone ui.Box, width float32) {
	it := b.items[0]
	width -= theme.UserBubbleLeftInset
	fg, caption := p.ChatUserFg, ""
	switch {
	case it.OnTerminal && it.Queued:
		fg, caption = fg.WithAlpha(.6), i18n.T("lithe.chat.waiting", "Waiting to send")
	case it.OnTerminal:
		fg = fg.WithAlpha(.6)
		if sess.Status != core.StatusWorking && time.Since(it.Time) > 8*time.Second {
			caption = i18n.T("lithe.chat.notLogged", "Not in the conversation log. The answer, if any, is in the terminal")
		}
	case it.Queued:
		caption = i18n.T("herdr.chat.sentWhileWorking", "Sent while working")
	}
	ui.Column().FillWidth().Items(ui.End).PadLeft(theme.UserBubbleLeftInset).Gap(tightGap).Children(func() {
		for i, im := range it.Images {
			a.renderPicture(p, ps, it.ID+"/"+strconv.Itoa(i), im.URL, 220, width)
		}
		for i, path := range b.pictures {
			if a.renderPicture(p, ps, it.ID+"/path"+strconv.Itoa(i), path, 220, width).missing() {
				renderFileName(p, path)
			}
		}
		if text := strings.TrimSpace(b.text); text != "" {
			ui.Column().MaxWidthPercent(100).Shrink(1).Radius(theme.RadiusBubble).Background(p.ChatUserBg).PadSides(8.125, 11.375, 8.125, 11.375).Children(func() {
				a.renderSent(p, ps, it.ID, text, width-2*11.375, fg, sessionCwd(sess))
			})
		}
		if caption != "" {
			ui.Row().Items(ui.Center).Gap(3.25).Children(func() {
				ui.Icon(iconClock).Size(9.75, 9.75).Color(p.MutedForeground)
				ui.Text(caption).FontSize(theme.FontMeta).Color(p.MutedForeground)
			})
		} else if it.Text != "" {
			show := zone.StateWithin().Hovered
			ui.Row().Height(actionSize).Items(ui.Center).Children(func() {
				renderMessageTime(p, it.Time, show)
				a.renderCopy(p, ps, it.ID, sentText(it.Text), show)
			})
		}
	})
}

// renderFileName stands for a picture that cannot be shown.
func renderFileName(p theme.Palette, path string) {
	ui.Row().Items(ui.Center).Gap(5).PadSides(5, 9, 5, 9).Radius(theme.RadiusRow).Background(p.Muted).Shrink(0).Children(func() {
		ui.Icon(iconFileText).Size(11.375, 11.375).Color(p.MutedForeground)
		ui.Text(filepath.Base(path)).FontSize(12).Color(p.Foreground)
	})
}

// renderMentioned draws the pictures whose paths are in a reply below it.
func (a *App) renderMentioned(p theme.Palette, ps *paneState, b chatBlock, width float32) {
	ui.Column().FillWidth().Items(ui.Start).Gap(6.5).Children(func() {
		for i, path := range b.pictures {
			ui.Container().PadTop(6.5).Children(func() {
				a.renderPicture(p, ps, b.key()+"/path"+strconv.Itoa(i), path, 260, width)
			})
		}
	})
}

// renderTurnEnd closes a finished turn: what it changed, the actions of its
// reply while the pointer is on the turn, and how long it took.
func (a *App) renderTurnEnd(p theme.Palette, ps *paneState, sess core.Session, b chatBlock, show bool, width float32) {
	end := b.end
	key := "changes:" + b.key()
	open := ps.unfolded(key, false)
	ui.Flow().FillWidth().Gap(3).Items(ui.Center).MarginTop(tightGap).Children(func() {
		if end.usage != (core.TurnUsage{}) {
			ps.renderUsage(p, b.key(), end.usage)
		}
		if len(end.files) > 0 {
			var add, del int
			for _, f := range end.files {
				add, del = add+f.add, del+f.del
			}
			label := i18n.T("herdr.chat.changedFiles", "Changed files")
			ui.Key(key)
			stat := ui.ButtonBase(label).Tooltip(label).Height(actionSize).PadX(5).Gap(5).Radius(theme.RadiusRow).Items(ui.Center).MarginRight(6.5).
				MarginLeft(-5).Hover(ui.Look{}.Background(p.Hover))
			stat.Children(func() {
				renderDiffStat(p, add, del)
				renderChevron(p, open, p.MutedForeground)
			})
			if stat.Clicked() {
				ps.fold(key, open, stat)
			}
		}
		ui.Flow().Gap(3).Items(ui.Center).Children(func() {
			a.replyActions(p, ps, sess, b, show || end.usage != (core.TurnUsage{}))
		})
	})
	if open {
		a.renderChanges(p, ps, sess, key, end.files, width)
	}
	if ps.unfolded("memory:"+b.key(), false) {
		ui.Wrap(b.items[0].MemoryCitations).FillWidth().FontSize(theme.FontMeta).LineHeight(17).Color(p.MutedForeground).Background(p.Muted).Radius(theme.RadiusRow).Pad(8)
	}
}

func renderDiffStat(p theme.Palette, add, del int) {
	ui.Text("+" + strconv.Itoa(add)).FontSize(11.5).Mono().Color(p.DiffAddFg).Shrink(0)
	ui.Text("−" + strconv.Itoa(del)).FontSize(11.5).Mono().Color(p.DiffDelFg).Shrink(0)
}

func renderChangeStats(p theme.Palette, f changedFile, width float32) {
	badge := "edit"
	if f.write {
		badge = "write"
	} else if len(f.diffs) > 1 {
		badge += " ×" + strconv.Itoa(len(f.diffs))
	}
	if width >= 330 {
		ui.Text(badge).Mono().FontSize(10.5).Weight(gfx.WeightMedium).Color(p.MutedForeground).Background(p.Muted).Radius(4).PadX(5).PadY(2).Shrink(0)
	}
	if f.write {
		if width >= 330 {
			size := len(f.diffs[0].NewString)
			label := strconv.Itoa(size) + " B"
			if size >= 1024 {
				label = fmt.Sprintf("%.1f KB", float64(size)/1024)
			}
			ui.Text(label).Mono().FontSize(11).Color(p.MutedForeground).Shrink(0)
		}
		ui.Text(i18n.N("herdr.chat.lineCount", f.add, "1 line", "{{count}} lines")).Mono().FontSize(11).Color(p.MutedForeground).Shrink(0)
		return
	}
	ui.Text("−" + strconv.Itoa(f.del)).Mono().FontSize(11.5).Color(p.DiffDelFg).Shrink(0)
	ui.Text("/").Mono().FontSize(11).Color(p.MutedForeground).Shrink(0)
	ui.Text("+" + strconv.Itoa(f.add)).Mono().FontSize(11.5).Color(p.DiffAddFg).Shrink(0)
	if width >= 380 {
		ui.Text(fmt.Sprintf("(%+d)", f.add-f.del)).Mono().FontSize(11).Color(p.MutedForeground).Shrink(0)
	}
}

// renderChanges lists the files a turn changed, each with its diff folded.
func (a *App) renderChanges(p theme.Palette, ps *paneState, sess core.Session, key string, files []changedFile, width float32) {
	cwd := sessionCwd(sess)
	paths := changedPaths(cwd, files)
	labels := fileLabels(paths)
	ui.Column().FillWidth().MarginTop(4).Children(func() {
		for i, f := range files {
			ui.Container().FillWidth().Height(.5).Background(p.Border)
			name := f.path
			if rel, err := filepath.Rel(cwd, f.path); err == nil && filepath.IsAbs(f.path) && filepath.IsLocal(rel) {
				name = rel
			}
			id := key + "/" + f.path
			open := ps.unfolded(id, false)
			ui.Key(id)
			row := ui.Row().FillWidth().Height(31).PadRight(5).Gap(5).Items(ui.Center)
			row.Children(func() {
				toggle := ui.ButtonBase(name).Width(21).FillHeight().Shrink(0).Center().Radius(theme.RadiusRow).Hover(ui.Look{}.Background(p.Hover))
				toggle.Children(func() { renderChevron(p, open, p.MutedForeground) })
				if toggle.Clicked() {
					ps.fold(id, open, toggle)
				}
				icon, ink := iconFilePen, p.Code.Function
				if f.write {
					icon, ink = iconFileText, p.DiffAddFg
				}
				ui.Icon(icon).Size(12, 12).Color(ink).Shrink(0)
				a.renderFileLink(p, labels[paths[i]], paths[i], 12, gfx.WeightSemibold)
				ui.Container().Grow(1)
				renderChangeStats(p, f, width)
			})
			if open {
				if name != labels[paths[i]] {
					ui.Row().FillWidth().PadX(5).Children(func() {
						a.renderFileLink(p, name, paths[i], theme.FontMeta, gfx.WeightRegular)
					})
				}
				for j, d := range f.diffs {
					a.renderDiff(p, ps, id+"/"+strconv.Itoa(j), d)
				}
			}
		}
		ui.Container().FillWidth().Height(.5).Background(p.Border)
	})
}

// renderChevron shows whether what follows is unfolded.
func renderChevron(p theme.Palette, open bool, ink gfx.Color) ui.Box {
	turn := float32(-math.Pi / 2)
	if open {
		turn = 0
	}
	return ui.Icon(iconChevronDown).Size(9.75, 9.75).Color(ink).IconTransform(gfx.IconTransform{Rotate: turn}).Shrink(0)
}

// renderReply draws an agent's reply, with the translation in place of it or under it.
func (a *App) renderReply(p theme.Palette, ps *paneState, b chatBlock, live bool, width float32, cwd string) {
	it := b.items[0]
	translation := a.translationFor(it.Text, !live && !it.Streaming, a.replyMode(ps, it.ID))
	source := it.Text
	if translation.Mode == translateTranslation && translation.Text != "" {
		source = translation.Text
	}
	var files []changedFile
	if b.end != nil {
		files = b.end.files
	}
	a.renderMarkdownStyled(p, ps, it.ID, source, width, cwd, false, false, files)
	if translation.Mode == translateBilingual && translation.Text != "" {
		a.renderTranslatedSection(p, ps, it.ID, translation.Text, width, cwd, false)
	}
}

// renderMarkdown draws text as Markdown; a note is smaller and quieter.
func (a *App) renderMarkdown(p theme.Palette, ps *paneState, key, text string, width float32, cwd string, note bool) {
	a.renderMarkdownStyled(p, ps, key, text, width, cwd, note, false, nil)
}

// markdownCache is the HTML-converted Markdown of one source.
type markdownCache struct {
	raw       string
	converted string
}

// markdownSelection is one rendered Markdown block: its layout, the selection the
// reader made in it, and the press that may open a link.
type markdownSelection struct {
	app         *App
	cwd         string
	changes     []changedFile
	files       map[string]fileLink
	state       uimarkdown.State
	handlers    ui.Handlers
	layoutWidth float32
	selection   ui.TextSelection
	id          gfx.ID
	width       float32
	press       gfx.Point
	moved       bool
	link        int
	menuOpen    bool
	menuAt      gfx.Point
}

func newMarkdownSelection(a *App) *markdownSelection {
	m := &markdownSelection{app: a, link: -1}
	m.handlers.Cursor = gfx.PointerCursorText
	m.handlers.Pointer = m.pointer
	m.handlers.Key = m.key
	return m
}

func (m *markdownSelection) textLen(int) int { return m.state.TextLen() }

func (m *markdownSelection) Height() float32 { return m.state.Height() }

func (m *markdownSelection) Relayout() {
	m.width = 0
}

// pointer selects text, opens a link on a click without a drag, and opens the
// copy menu on a secondary press.
func (m *markdownSelection) pointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button == gfx.PointerButtonSecondary {
			m.menuOpen, m.menuAt = true, gfx.Point{X: event.X, Y: event.Y}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: m.id}
		}
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		m.press = gfx.Point{X: event.X, Y: event.Y}
		m.moved, m.link = false, -1
		if index, ok := event.Target.In(m.handlers.Parts()); ok && event.ClickCount <= 1 && event.Modifiers&gfx.ModifierShift == 0 {
			m.link = index
		}
	case gfx.PointerMove, gfx.PointerUp:
		if !m.selection.Dragging() {
			return gfx.EventResult{}
		}
		// Ignore pointer jitter on clicks, including a captured release.
		if math.Abs(float64(event.X-m.press.X)) >= 3 || math.Abs(float64(event.Y-m.press.Y)) >= 3 {
			m.moved = true
		}
		if !m.moved {
			event.X, event.Y = m.press.X, m.press.Y
		}
	}
	result := m.selection.PointerWithText(event, func(at gfx.Point) (ui.TextPoint, bool) {
		offset, ok := m.state.OffsetAt(at)
		return ui.TextPoint{Offset: offset}, ok
	}, func(int) string { return m.state.PlainText() })
	if !result.Handled {
		return gfx.EventResult{}
	}
	response := gfx.EventResult{Handled: true, Repaint: result.Changed}
	if event.Kind == gfx.PointerDown {
		response.Focus = m.id
	}
	if event.Kind == gfx.PointerUp && !m.moved && m.link >= 0 && event.ClickCount <= 1 {
		if index, ok := event.Target.In(m.handlers.Parts()); ok && index == m.link {
			m.openLink(index)
		}
		m.link = -1
	}
	if result.Changed {
		m.state.Selection = m.selection.In(0)
	}
	return response
}

// key clears the selection with Escape.
func (m *markdownSelection) key(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Key != gfx.KeyEscape || m.selection.Empty() {
		return gfx.EventResult{}
	}
	m.selection.Clear()
	m.state.Selection = m.selection.In(0)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (m *markdownSelection) selectAll() {
	m.selection.SelectAll(1, m.textLen)
	m.state.Selection = m.selection.In(0)
}

func (m *markdownSelection) copySelection() {
	selected := m.state.SelectedText()
	if selected == "" {
		return
	}
	clipboard := ui.CurrentPage().Clipboard()
	if clipboard == nil {
		return
	}
	ui.After(func() { _ = clipboard.SetClipboardText(selected) })
}

func (m *markdownSelection) copyFromMenu() {
	if selected := m.state.SelectedText(); selected != "" {
		m.app.report(ui.SetClipboardText(selected))
	}
}

func (m *markdownSelection) openLink(index int) {
	dest := m.state.Link(index)
	if file, ok := m.files[dest]; ok {
		m.app.report(app.OpenPath(file.path))
		return
	}
	u, err := url.Parse(dest)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "mailto") || (u.Scheme != "mailto" && u.Hostname() == "") {
		return
	}
	m.app.report(app.OpenURL(u.String()))
}

func (m *markdownSelection) menu(items *ui.MenuItems) {
	if items.Item(i18n.T("chat.messageMenu.copy", "Copy")).Icon(iconCopy).Disabled(m.selection.Empty()).Clicked() {
		m.copyFromMenu()
	}
	if items.Item(i18n.T("chat.messageMenu.selectAll", "Select All")).Clicked() {
		m.selectAll()
	}
}

// renderMarkdownStyled draws text as Markdown; translated text is a little smaller and quieter.
func (a *App) renderMarkdownStyled(p theme.Palette, ps *paneState, key, text string, width float32, cwd string, note, translated bool, files []changedFile) {
	style, look := p.MarkdownStyle(), p.MarkdownLook()
	style.Highlight = highlightCodeLine
	style.Image = func(destination string) (gfx.Bitmap, bool) {
		return a.markdownImage(cwd, destination)
	}
	if note {
		style.Size, style.LineHeight, style.CodeSize = theme.FontControl, 20.3, 11.5
		look.Text = p.MutedForeground
	}
	if translated {
		if note {
			style.Size, style.LineHeight, style.CodeSize = theme.FontControl-0.5, 19.2, 11
		} else {
			style.Size, style.LineHeight, style.CodeSize = theme.FontProse-1, (theme.FontProse-1)*1.65, theme.FontCode-0.5
		}
		look.Text = p.MutedForeground
		look.Muted = p.MutedForeground.WithAlpha(0.8)
	}
	cached := ps.markdownText[key]
	if cached.raw != text {
		cached = markdownCache{raw: text, converted: markdownHTML(text)}
		ps.markdownText[key] = cached
	}
	a.renderMarkdownAs(p, ps, key, cached.converted, width, cwd, style, look, files)
}

// renderMarkdownAs draws Markdown with no HTML in it, in a style of the caller's.
func (a *App) renderMarkdownAs(p theme.Palette, ps *paneState, key, source string, width float32, cwd string, style components.MarkdownStyle, look components.MarkdownLook, files []changedFile) {
	m := ps.markdown[key]
	if m == nil {
		m = newMarkdownSelection(a)
		ps.markdown[key] = m
	}
	st := &m.state
	changed := st.Source != source || m.cwd != cwd || !slices.EqualFunc(files, m.changes, func(a, b changedFile) bool { return a.path == b.path })
	m.changes = files
	if changed {
		m.cwd = cwd
		m.link = -1
		m.menuOpen = false
	}
	// The height is known before the first paint, so nothing jumps.
	stale := changed || st.Style.Size != style.Size || st.Look.Text != look.Text || st.Height() <= 0 || m.width != width || ps.markdownGen[key] != a.markdownGen
	st.Source, st.Style, st.Look, m.width = source, style, look, width
	if stale && width > 0 {
		m.layout(ui.Canvas(), width)
		ps.markdownGen[key] = a.markdownGen
	}
	if width > 0 {
		m.selection.Clamp(1, m.textLen)
		st.Selection = m.selection.In(0)
	}
	ui.Key("md-" + key)
	control := ui.Control("Message", &m.handlers).Draw(m.draw).FillWidth().Height(max(st.Height(), style.LineHeight)).
		EllipsisTooltip(true).EllipsisTooltipOn(ui.TooltipTop)
	m.id = control.N().ID
	if control.Shortcut(ui.Primary, "a") {
		m.selectAll()
	}
	if control.Shortcut(ui.Primary, "c") {
		m.copySelection()
	}
	ui.ContextMenuAt(control, &m.menuOpen, m.menuAt, m.menu)
}

// renderCommand draws a command typed to the CLI.
func (a *App) renderCommand(p theme.Palette, sess core.Session, it core.ChatItem) {
	ui.Column().FillWidth().Items(ui.End).PadLeft(theme.UserBubbleLeftInset).Gap(3.25).Children(func() {
		ui.Column().MaxWidthPercent(100).Shrink(1).Radius(theme.RadiusBubble).Background(p.ChatUserBg).PadSides(6.5, 11.375, 6.5, 11.375).Children(func() {
			ui.Wrap(strings.TrimSpace(it.Text)).FontSize(theme.FontBody).LineHeight(20.15).Mono().Color(p.ChatUserFg)
		})
		if !it.OnTerminal {
			return
		}
		ui.Row().Items(ui.Center).Gap(4.875).Children(func() {
			ui.Text(i18n.T("herdr.chat.commandOnTerminal", "Shown on the terminal")).FontSize(theme.FontMeta).Color(p.MutedForeground.WithAlpha(.8))
			if sess.Archived {
				return
			}
			label := i18n.T("herdr.pane.showScreen", "Show terminal")
			b := ui.ButtonBase(label).Gap(3.25).Items(ui.Center)
			over := ui.Look{}.Color(p.Foreground)
			b.Children(func() {
				ui.Icon(iconTerminal).Size(9.75, 9.75).Color(p.MutedForeground).StateFrom(b).Hover(over)
				ui.Text(label).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground).StateFrom(b).Hover(over)
			})
			if b.Clicked() {
				a.pane(sess.ID).mode = ViewTerminal
			}
		})
	})
}

func (a *App) renderCommandOutput(p theme.Palette, ps *paneState, it core.ChatItem) {
	ui.Column().MinWidth(0).MaxWidthPercent(100).Items(ui.Start).Gap(3.25).Children(func() {
		a.renderPrinted(p, ps, "out:"+it.ID, it.Text)
	})
}

// renderMore is the link that unfolds the rest of key.
func renderMore(p theme.Palette, ps *paneState, key, label string, open bool) {
	ui.Key("more-" + key)
	b := ui.ButtonBase(label).Self(ui.Start)
	b.Children(func() {
		ui.Text(label).FontSize(theme.FontMeta).Color(p.MutedForeground).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	})
	if b.Clicked() {
		ps.fold(key, open, b)
	}
}

func (a *App) renderRecap(p theme.Palette, ps *paneState, it core.ChatItem, width float32, cwd string) {
	ui.Column().FillWidth().Radius(theme.RadiusCard).Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.4)).PadSides(8.125, 11.375, 8.125, 11.375).Gap(3.25).Children(func() {
		ui.Row().Gap(4.875).Items(ui.Center).Children(func() {
			ui.Icon(iconHistory).Size(11.375, 11.375).Color(p.MutedForeground)
			ui.Text(i18n.T("herdr.chat.recap", "Recap")).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground)
		})
		a.renderMarkdown(p, ps, it.ID, strings.TrimSpace(it.Text), width-24.75, cwd, true)
	})
}

func (a *App) renderTeammate(p theme.Palette, ps *paneState, it core.ChatItem, width float32, cwd string) {
	text, preview, from := strings.TrimSpace(it.Text), strings.TrimSpace(it.Summary), it.From
	if preview == "" {
		preview, _, _ = strings.Cut(text, "\n")
	}
	if from == "" {
		from = "?"
	}
	key := "mate:" + it.ID
	open := ps.unfolded(key, false)
	ui.Column().FillWidth().Radius(10).Border(1, p.Border.WithAlpha(.7)).Background(p.Muted.WithAlpha(.35)).Clip().Children(func() {
		title := i18n.T("herdr.chat.teammateMessage", "Message from @{{name}}", "name", from)
		b := ui.ButtonBase(title).FillWidth().Gap(6.5).Items(ui.Center).PadSides(6.5, 9.75, 6.5, 9.75).Hover(ui.Look{}.Background(p.Hover))
		b.Children(func() {
			ui.Icon(iconMessages).Size(11.375, 11.375).Color(p.MutedForeground).Shrink(0)
			ui.Text(title).FontSize(theme.FontControl).Weight(gfx.WeightSemibold).Color(p.Foreground).Shrink(0)
			if open {
				ui.Spacer()
			} else {
				ui.Text(preview).FontSize(theme.FontControl).Color(p.MutedForeground).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			}
			renderChevron(p, open, p.MutedForeground)
		})
		if b.Clicked() {
			ps.fold(key, open, b)
		}
		if open {
			ui.Container().FillWidth().Height(1).Background(p.Border.WithAlpha(.7))
			ui.Column().FillWidth().PadSides(8.125, 9.75, 8.125, 9.75).Children(func() {
				a.renderMarkdown(p, ps, it.ID, text, width-21.5, cwd, true)
			})
		}
	})
}

// renderNoticeItem draws a line of the CLI's own: news of its background work as
// a card, a short one between two hairlines, a long one in a box.
func (a *App) renderNoticeItem(p theme.Palette, ps *paneState, it core.ChatItem, width float32) {
	text := strings.TrimSpace(it.Text)
	if ev, ok := parseNotice(text); ok {
		renderNoticeEvent(p, it, ev)
		return
	}
	if summary := strings.TrimSpace(it.Summary); summary != "" {
		a.renderSummaryNotice(p, ps, it, summary, width)
		return
	}
	if len([]rune(text)) <= 80 && !strings.Contains(text, "\n") {
		ui.Row().FillWidth().Items(ui.Center).Gap(9.75).PadY(1.625).Children(func() {
			ui.Container().Grow(1).Height(1).Background(p.Border.WithAlpha(p.Border.Alpha * .6))
			ui.Text(noticeText(text)).FontSize(11.5).Color(p.MutedForeground.WithAlpha(.8)).Ellipsis().MaxWidthPercent(70).Shrink(1).MinWidth(0)
			ui.Container().Grow(1).Height(1).Background(p.Border.WithAlpha(p.Border.Alpha * .6))
		})
		return
	}
	key := "notice:" + it.ID
	open := ps.unfolded(key, false)
	long := strings.Count(text, "\n") >= 4 || len([]rune(text)) > 240
	ui.Column().FillWidth().Radius(10).Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.3)).PadSides(8, 11, 8, 11).Gap(4).Children(func() {
		body := ui.Wrap(text).FontSize(theme.FontControl).LineHeight(20).Color(p.MutedForeground).FillWidth()
		if !long {
			return
		}
		more := i18n.T("herdr.chat.outputLess", "Show less")
		if !open {
			body.MaxLines(4)
			more = i18n.T("herdr.chat.outputMore", "Show all")
		}
		renderMore(p, ps, key, more, open)
	})
}

// renderSummaryNotice draws the line where the context was compacted, which unfolds
// what the CLI goes on from.
func (a *App) renderSummaryNotice(p theme.Palette, ps *paneState, it core.ChatItem, summary string, width float32) {
	key := "summary:" + it.ID
	open := ps.unfolded(key, false)
	ui.Column().FillWidth().Gap(4).Children(func() {
		label := noticeText(strings.TrimSpace(it.Text))
		b := ui.ButtonBase(label).FillWidth().Items(ui.Center).Gap(9.75).PadY(1.625)
		b.Children(func() {
			ui.Container().Grow(1).Height(1).Background(p.Border.WithAlpha(p.Border.Alpha * .6))
			ui.Row().Items(ui.Center).Gap(4).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(label).FontSize(11.5).Color(p.MutedForeground.WithAlpha(.8)).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground)).Ellipsis().Shrink(1).MinWidth(0)
				renderChevron(p, open, p.MutedForeground)
			})
			ui.Container().Grow(1).Height(1).Background(p.Border.WithAlpha(p.Border.Alpha * .6))
		})
		if b.Clicked() {
			ps.fold(key, open, b)
		}
		if open {
			ui.Column().FillWidth().Radius(10).Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.3)).PadSides(8, 11, 8, 11).Children(func() {
				a.renderMarkdown(p, ps, it.ID, summary, width-24, "", true)
			})
		}
	})
}

// noticeText is a notice our reading of the transcript words, in the language of
// the views.
func noticeText(text string) string {
	switch text {
	case "Interrupted":
		return i18n.T("lithe.notice.interrupted", "Interrupted")
	case "Context compacted":
		return i18n.T("lithe.notice.compacted", "Context compacted")
	}
	return text
}

func renderNoticeEvent(p theme.Palette, it core.ChatItem, ev noticeEvent) {
	subject := iconLayers
	switch ev.subject {
	case noticeCommand:
		subject = iconTerminal
	case noticeAgent:
		subject = iconUsers
	case noticeMonitor:
		subject = iconMonitor
	}
	badge, ink := iconCircleDot, p.MutedForeground
	state, edge := p.MutedForeground, p.Border.WithAlpha(.6)
	switch ev.state {
	case noticeDone:
		badge, ink = iconCircleCheck, p.DiffAddFg
	case noticeFailed:
		badge, ink, state, edge = iconCircleX, p.DiffDelFg, p.DiffDelFg, p.Destructive.WithAlpha(.35)
	case noticeWaiting:
		badge = iconHourglass
	case noticeStopped:
		badge = iconCircleStop
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(10).PadSides(8.5, 12, 8.5, 10).Radius(theme.RadiusCard).Background(p.Card).Border(1, edge).Children(func() {
		renderTile(p, subject, badge, ink)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(ev.name).FontSize(theme.FontBody).Weight(gfx.WeightMedium).Color(p.Foreground).Ellipsis().FillWidth().MinWidth(0).
				HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true}).Tooltip(ev.name)
			meta := ev.subjectLabel()
			if !it.Time.IsZero() {
				meta += " · " + it.Time.Local().Format("15:04")
			}
			ui.Row().FillWidth().MinWidth(0).Gap(5).Children(func() {
				ui.Text(ev.stateLabel()).FontSize(11.5).Color(state).Ellipsis().Shrink(1).MinWidth(0)
				ui.Text("· " + meta).FontSize(11.5).Color(p.MutedForeground).Shrink(0)
			})
		})
	})
}

// renderTile draws what a card is about, with how it went at the corner.
func renderTile(p theme.Palette, subject, badge gfx.Icon, ink gfx.Color) {
	ui.Container().Size(28, 28).Radius(8).Background(p.Muted.WithAlpha(.7)).Center().Shrink(0).Children(func() {
		ui.Icon(subject).Size(13, 13).Color(p.MutedForeground)
		ui.Container().Absolute().Right(-3).Bottom(-3).Size(14, 14).Radius(theme.RadiusPill).Background(p.Card).Center().Children(func() {
			ui.Icon(badge).Size(12, 12).Color(ink)
		})
	})
}

// sendQueuedRest is how long Send now rests after a press while the same
// messages still wait: a second press would only repeat the key.
const sendQueuedRest = 10 * time.Second

// renderQueued draws the messages sent while the CLI works, until it takes them.
func (a *App) renderQueued(p theme.Palette, ps *paneState, sess core.Session) {
	ids := ""
	for _, q := range sess.Queued {
		ids += q.ID + "\x00"
	}
	ui.Column().FillWidth().Items(ui.End).PadLeft(theme.UserBubbleLeftInset).Gap(4.875).PadBottom(blockGap).Children(func() {
		ui.Row().Items(ui.Center).Gap(3.25).Children(func() {
			ui.Icon(iconClock).Size(9.75, 9.75).Color(p.MutedForeground)
			ui.Text(i18n.N("herdr.chat.queued", len(sess.Queued), "Queued", "{{count}} queued")).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.MutedForeground)
			if sess.Agent != core.AgentClaude || !sess.Attached {
				return // the others have no key for it
			}
			ui.Text("·").FontSize(11.5).Color(p.MutedForeground.WithAlpha(.6))
			label := i18n.T("herdr.chat.sendQueuedNow", "Send now")
			left := sendQueuedRest - time.Since(ps.queuedAt)
			resting := ps.queuedIDs == ids && left > 0
			b := ui.ButtonBase(label)
			if resting {
				b.Opacity(.5)
				ui.Canvas().RequestFrameIn(left)
			}
			b.Children(func() {
				ui.Text(label).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.MutedForeground).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
			})
			if b.Clicked() && !resting {
				ps.queuedAt, ps.queuedIDs = time.Now(), ids
				a.background(func(context.Context) error { return a.backend.SendTerminalKeys(sess.ID, "ctrl+x", "ctrl+s") }, func(err error) {
					if !a.report(err) {
						ps.queuedAt = time.Time{}
					}
				})
			}
		})
		for _, q := range sess.Queued {
			ui.Column().MaxWidthPercent(100).Shrink(1).Radius(theme.RadiusBubble).Border(1, p.Border.WithAlpha(.7)).Background(p.Canvas).PadSides(6.5, 9.75, 6.5, 9.75).Children(func() {
				ui.Wrap(sentText(q.Text)).FontSize(theme.FontBody).LineHeight(19).MaxLines(3).Color(p.MutedForeground)
			})
		}
	})
}

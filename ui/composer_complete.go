package ui

import (
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/catalog"
	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/prompt"
	"alma-herdr/theme"
)

// agentCatalog is what the CLIs offer. It answers at once with what it knows.
type agentCatalog interface {
	Launch(agent, cwd string) catalog.AgentLaunch
	Commands(agent, cwd string) []catalog.SlashCommand
	Skills(agent, cwd string) []catalog.SlashCommand
	Subagents(agent, cwd string) []catalog.SlashCommand
}

var _ agentCatalog = (*catalog.Catalog)(nil)

// completion is the panel over the composer: the commands of "/", the skills of
// "$", and the files, subagents and skills "@" names. catalog/triggers.go has
// what each CLI makes of them.
type completion struct {
	title string
	at    int // the draft from here to end is what a pick replaces
	end   int
	items []completionItem
}

type completionItem struct {
	icon   gfx.Icon
	label  string
	hint   string
	detail string
	insert string
	leads  bool // the CLI takes it only at the start of a message
}

// completionState is where the user is in the panel of one conversation.
type completionState struct {
	text   string // the draft the panel is for, up to the caret
	at     int
	hover  int
	reveal bool   // the row at has to come into view
	closed string // the draft it was closed at
}

// add puts an item in the list, unless one that inserts the same is there.
func (c *completion) add(section string, items ...completionItem) {
	for _, item := range items {
		if slices.ContainsFunc(c.items, func(have completionItem) bool { return have.insert == item.insert }) {
			continue
		}
		c.items = append(c.items, item)
		if c.title == "" {
			c.title = section
		} else if !slices.Contains(strings.Split(c.title, " · "), section) {
			c.title += " · " + section
		}
	}
}

// caretAt is the byte of the draft the caret is at: its end, unless the field
// shows this very draft and says otherwise.
func (ps *paneState) caretAt() int {
	if ps.editor == nil || ps.editor.String() != ps.draft {
		return len(ps.draft)
	}
	at := 0
	for range ps.editor.Caret() {
		_, n := utf8.DecodeRuneInString(ps.draft[at:])
		at += n
	}
	return at
}

// completion is the panel for the word before the caret, if it has one.
func (a *App) completion(sess core.Session, ps *paneState) (completion, bool) {
	end := ps.caretAt()
	text, tail := ps.draft[:end], ps.draft[end:]
	if text != ps.comp.text {
		ps.comp = completionState{text: text, hover: -1, reveal: true, closed: ps.comp.closed}
	}
	if text == "" || sess.External || sess.Archived || ps.comp.closed == ps.draft {
		return completion{}, false
	}
	if next, _ := utf8.DecodeRuneInString(tail); tail != "" && !unicode.IsSpace(next) && next < 0x2E80 {
		return completion{}, false // inside a word
	}
	c := a.completionFor(string(sess.Agent), sessionCwd(sess), text)
	c.end = end
	if tail != "" && slices.ContainsFunc(c.items, func(item completionItem) bool { return item.insert == text[c.at:] }) {
		return completion{}, false // the caret is back at one that was picked
	}
	ps.comp.at = min(max(ps.comp.at, 0), max(len(c.items)-1, 0))
	return c, len(c.items) > 0
}

// completionFor is what agent offers for the end of text.
func (a *App) completionFor(agent, cwd, text string) completion {
	var c completion
	commands := i18n.T("chat.commands", "Commands")
	skills := i18n.T("chat.skills.title", "Skills")
	skillItems := func(sigil string, list []catalog.SlashCommand) (out []completionItem) {
		for _, cmd := range list {
			insert, leads := catalog.SkillText(agent, cmd.Name)
			item := commandItem(cmd, sigil, iconSparkles, insert)
			item.leads = leads
			out = append(out, item)
		}
		return out
	}
	if query, ok := catalog.SlashQuery(text); ok {
		for _, cmd := range catalog.MatchSlashCommands(a.catalog.Commands(agent, cwd), query) {
			c.add(commands, commandItem(cmd, "/", iconTerminal, "/"+cmd.Name))
		}
		return c
	}
	if query, at, ok := catalog.InlineSlashQuery(text); ok && catalog.ListsSkillsInline(agent) {
		c.at = at
		c.add(skills, skillItems("/", catalog.MatchNames(a.catalog.Skills(agent, cwd), query))...)
		return c
	}
	if query, at, ok := catalog.MentionQueryOf("$", text); ok {
		c.at = at
		match := catalog.MatchNames
		if agent == "codex" { // as its own list does
			match = catalog.MatchSlashCommands
		}
		c.add(skills, skillItems("$", match(a.catalog.Skills(agent, cwd), query))...)
		return c
	}
	query, at, ok := catalog.MentionQueryOf("@", text)
	if !ok {
		return c
	}
	c.at = at
	for _, m := range catalog.MatchSubagents(agent, a.catalog.Subagents(agent, cwd), query) {
		c.add(i18n.T("herdr.composer.subagents", "Subagents"), commandItem(m, "@", iconAtSign, catalog.SubagentText(agent, m.Name)))
	}
	// A skill that starts with what is typed goes before the files.
	var named, others []catalog.SlashCommand
	if catalog.NamesSkillsWithAt(agent) {
		for _, m := range catalog.MatchNames(a.catalog.Skills(agent, cwd), query) {
			if query != "" && strings.HasPrefix(strings.ToLower(m.Name), strings.ToLower(query)) {
				named = append(named, m)
			} else {
				others = append(others, m)
			}
		}
	}
	c.add(skills, skillItems("@", named)...)
	for _, f := range matchFiles(a.files.files(cwd, a.wake), query) {
		item := completionItem{icon: iconFileText, label: path.Base(f.path), insert: catalog.FileText(agent, f.path)}
		if f.isDir {
			item.icon, item.insert = iconFolder, catalog.FileText(agent, f.path+"/")
		}
		if dir := path.Dir(f.path); dir != "." {
			item.detail = dir
		}
		c.add(i18n.T("lithe.complete.files", "Files"), item)
	}
	c.add(skills, skillItems("@", others)...)
	return c
}

func commandItem(cmd catalog.SlashCommand, sigil string, icon gfx.Icon, insert string) completionItem {
	return completionItem{
		icon: icon, label: sigil + cmd.Name, detail: cleanSingleLine(cmd.Description), insert: insert,
		hint: strings.TrimSuffix(strings.TrimPrefix(cmd.Hint, "<"), ">"),
	}
}

func sessionCwd(sess core.Session) string {
	if sess.Cwd != "" {
		return sess.Cwd
	}
	return sess.Settings.Cwd
}

// complete puts item i into the draft, and the caret behind it. What a CLI takes
// only at the start of a message goes there, with the rest after it.
func (ps *paneState) complete(c completion, i int) {
	item := c.items[i]
	head, tail := ps.draft[:c.at], strings.TrimPrefix(ps.draft[c.end:], " ")
	switch last, _ := utf8.DecodeLastRuneInString(head); {
	case item.leads && strings.TrimSpace(head) == "":
		head = item.insert + " "
	case item.leads && !prompt.IsSlashCommand(strings.TrimSpace(head)):
		head = item.insert + " " + strings.TrimLeftFunc(head, unicode.IsSpace)
	case head != "" && !unicode.IsSpace(last):
		head += " " + item.insert + " " // no CLI sees a name right behind Chinese text
	default:
		head += item.insert + " "
	}
	ps.draft = head + tail
	if ps.editor != nil {
		setText(ps.editor, ps.draft, utf8.RuneCountInString(head))
	}
}

// handleCompletionKey moves through the panel, takes from it or closes it.
func (a *App) handleCompletionKey(sess core.Session, ps *paneState, ev gfx.KeyEvent) gfx.EventResult {
	c, ok := a.completion(sess, ps)
	if !ok || ev.Modifiers != 0 {
		return gfx.EventResult{}
	}
	n := len(c.items)
	switch ev.Key {
	case gfx.KeyUp:
		ps.comp.at, ps.comp.reveal = (ps.comp.at+n-1)%n, true
	case gfx.KeyDown:
		ps.comp.at, ps.comp.reveal = (ps.comp.at+1)%n, true
	case gfx.KeyEscape:
		ps.comp.closed = ps.draft
	case gfx.KeyTab:
		ps.complete(c, ps.comp.at)
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

// renderCompletion draws the panel over the composer, whose card is height high.
func (a *App) renderCompletion(p theme.Palette, sess core.Session, ps *paneState, height float32) {
	c, ok := a.completion(sess, ps)
	if !ok {
		return
	}
	ui.Key("completion")
	ui.Column().Absolute().Left(0).Bottom(height+8).Width(min(320, max(a.chatWidth-24, 200))).
		Radius(theme.RadiusRow).Background(p.Popover).Border(1, p.Border).Shadow(gfx.ShadowMD).Clip().Children(func() {
		ui.Text(c.title).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground).PadSides(5, 9.75, 4, 9.75)
		ui.Key("completion-list")
		area := ui.Scroll().FillWidth().MaxHeight(240)
		var on ui.Box
		area.Children(func() {
			ui.Column().FillWidth().PadSides(0, 3.25, 3.25, 3.25).Children(func() {
				hover := -1
				for i, item := range c.items {
					row := a.renderCompletionRow(p, item, i == ps.comp.at)
					if row.StateWithin().Hovered {
						hover = i
					}
					if i == ps.comp.at {
						on = row
					}
					if row.Clicked() {
						ps.complete(c, i)
					}
				}
				if hover != ps.comp.hover {
					if hover >= 0 {
						ps.comp.at = hover
					}
					ps.comp.hover = hover
					ui.Canvas().RequestFrame()
				}
			})
		})
		if ps.comp.reveal && on.Valid() {
			revealIn(area, on, func() { ps.comp.reveal = false })
		}
	})
}

func (a *App) renderCompletionRow(p theme.Palette, item completionItem, on bool) ui.Box {
	ui.Key("complete-" + item.insert)
	row := ui.ButtonBase(item.label).FillWidth().PadSides(4.875, 6.5, 4.875, 6.5).Gap(8).Radius(theme.RadiusControl).Items(ui.Center)
	if on {
		row.Background(p.Foreground.WithAlpha(.1))
	} else {
		row.Hover(ui.Look{}.Background(p.Foreground.WithAlpha(.05)))
	}
	return row.Children(func() {
		ui.Icon(item.icon).Size(14, 14).Color(p.MutedForeground).Shrink(0)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(item.label).FontSize(theme.FontMeta).Mono().Color(p.Foreground.WithAlpha(.85)).Ellipsis().Shrink(1).MinWidth(0)
				if item.hint != "" {
					ui.Text(item.hint).FontSize(theme.FontMeta).Color(p.MutedForeground.WithAlpha(.8)).Ellipsis().Shrink(2).MinWidth(0)
				}
			})
			if item.detail != "" {
				ui.Text(item.detail).FontSize(theme.FontMeta).Color(p.MutedForeground).Ellipsis().FillWidth().MinWidth(0)
			}
		})
	})
}

// revealIn scrolls area so far that row is in view, and calls done.
func revealIn(area, row ui.Box, done func()) {
	state := area.ScrollState()
	area.DrawOver(func(d *ui.DrawContext) {
		done()
		r, view := row.Rect(), d.Rect
		by := float32(0)
		switch {
		case r.Y < view.Y:
			by = r.Y - view.Y - 4
		case r.Y+r.Height > view.Y+view.Height:
			by = r.Y + r.Height - view.Y - view.Height + 4
		default:
			return
		}
		state.ScrollTo(max(0, state.Offset+by))
		d.Canvas.RequestFrame()
	})
}

package ui

import (
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
	"alma-herdr/transcript"
)

const (
	railInset  = 11 // from the edge of the chat to the rows on the rail
	toolPadX   = 6.5
	toolIndent = toolPadX + 11.375 + 6.5 // a tool's detail stands under its name
	liveTail   = 4                       // steps that show while the CLI is at it
)

// renderSteps draws a run of thinking and tool calls as one line that unfolds.
// While the CLI is at it the last steps show under the line.
func (a *App) renderSteps(p theme.Palette, ps *paneState, b chatBlock, live bool, width float32, cwd string) {
	var tools []*core.ToolCall
	var running *core.ToolCall
	failed, thought := false, false
	var took time.Duration
	for i, it := range b.items {
		if it.Tool == nil {
			thought = true
			took += b.thoughts[i]
			continue
		}
		tools = append(tools, it.Tool)
		failed = failed || it.Tool.IsError
		if live && !it.Tool.Done && running == nil {
			running = it.Tool
		}
	}
	if len(tools) == 0 {
		ui.Column().FillWidth().Children(func() {
			for i, it := range b.items {
				last := live && i == len(b.items)-1
				a.renderThought(p, ps, it, b.thoughts[i], last, width, cwd)
			}
		})
		return
	}
	summary := stepsSummary(tools)
	switch {
	case running != nil && running.Summary != "":
		summary = running.Summary
	case running != nil:
		summary = toolTitle(running.Name)
	case live && b.items[len(b.items)-1].Kind == core.ItemThinking:
		summary = i18n.T("herdr.chat.thinking", "Thinking")
	case !live && thought:
		summary = thoughtFor(took) + " · " + summary
	}
	// A run the user did not touch shows its last steps while the CLI is at it, and
	// one line after that. A click on the line takes away what is under it, or
	// shows all of it.
	key := "steps:" + b.key()
	all := ps.unfolded(key, false)
	_, touched := ps.folds[key]
	open := all || live && !touched
	over := ui.Look{}.Color(p.Foreground)
	ink := p.MutedForeground
	ui.Row().FillWidth().MinWidth(0).Height(stepLine).Items(ui.Center).Children(func() {
		ui.Key(key)
		head := ui.ButtonBase(summary).Height(stepLine).MaxWidthPercent(100).MinWidth(0).Shrink(1).Gap(3.25).Items(ui.Center)
		head.Children(func() {
			if live {
				ui.Spinner().Size(9.75, 9.75).Shrink(0).MarginRight(1.625)
			} else {
				ui.Icon(iconWrench).Size(11.375, 11.375).Color(ink).Shrink(0).MarginRight(1.625).StateFrom(head).Hover(over)
			}
			ui.Text(summary).FontSize(theme.FontBody).Color(ink).Ellipsis().Shrink(1).MinWidth(0).StateFrom(head).Hover(over)
			if took := core.FormatStepDuration(b.span); took != "" && !live {
				ui.Text(took).FontSize(theme.FontBody).Color(ink.WithAlpha(ink.Alpha * .6)).Shrink(0).MarginLeft(3.25)
			}
			if failed && !live {
				ui.Icon(iconAlertCircle).Size(9.75, 9.75).Color(ink).Shrink(0).MarginLeft(1.625).StateFrom(head).Hover(over)
			}
			renderChevron(p, open, ink).StateFrom(head).Hover(over)
		})
		if head.Clicked() {
			ps.fold(key, open, head)
		}
		if !open && len(b.previews) > 0 {
			ui.Spacer()
			a.renderMiniPictures(p, ps, b.previews, width)
		}
	})
	if !open {
		return
	}
	from := 0
	if !all {
		from = max(0, len(b.items)-liveTail)
	}
	onRail(p, func() {
		ui.Column().FillWidth().MinWidth(0).Gap(stepGap).Children(func() {
			for i, it := range b.items[from:] {
				i += from
				if it.Kind == core.ItemThinking {
					last := live && i == len(b.items)-1
					ui.Column().FillWidth().PadX(toolPadX).Children(func() {
						a.renderThinking(p, ps, it, b.thoughts[i], last, all || last, width-railInset-2*toolPadX, cwd)
					})
					continue
				}
				a.renderTool(p, ps, it.Tool, cwd)
			}
		})
	})
}

// onRail draws body beside the line that ties it to the row above.
func onRail(p theme.Palette, body func()) {
	ui.Row().FillWidth().MinWidth(0).PadSides(stepGap, 0, 3, 5).Gap(5).Children(func() {
		ui.Container().Width(1).FillHeight().Background(p.Border).Shrink(0)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(body)
	})
}

// renderThought draws a thought that stands by itself, open while the CLI is at it.
func (a *App) renderThought(p theme.Palette, ps *paneState, it core.ChatItem, took time.Duration, live bool, width float32, cwd string) {
	a.thinking(p, ps, it, took, live, live, true, width, cwd)
}

// renderThinking draws a thought among the steps of a run.
func (a *App) renderThinking(p theme.Palette, ps *paneState, it core.ChatItem, took time.Duration, live, unfolded bool, width float32, cwd string) {
	a.thinking(p, ps, it, took, live, unfolded, false, width, cwd)
}

// thinking draws what the CLI thought under a line that folds it.
func (a *App) thinking(p theme.Palette, ps *paneState, it core.ChatItem, took time.Duration, live, unfolded, alone bool, width float32, cwd string) {
	title := i18n.T("herdr.chat.thinking", "Thinking")
	if !live {
		title = thoughtFor(took)
	}
	text := strings.TrimSpace(it.Text)
	key := "think:" + it.ID
	open := ps.unfolded(key, unfolded) && text != ""
	body := func() {
		translation := a.translatedText(text, !live && !it.Streaming)
		if translation.Mode == translateTranslation && translation.Text != "" {
			a.renderMarkdown(p, ps, it.ID, translation.Text, width, cwd, true)
			return
		}
		a.renderMarkdown(p, ps, it.ID, text, width, cwd, true)
		if translation.Mode == translateBilingual && translation.Text != "" {
			a.renderTranslatedSection(p, ps, it.ID, translation.Text, width, cwd, true)
		}
	}
	gap, size := float32(3.25), float32(12)
	if alone {
		width -= railInset + toolPadX
		gap, size = 0, theme.FontControl
	}
	ui.Column().FillWidth().MinWidth(0).Gap(gap).Children(func() {
		ui.Key(key)
		head := ui.ButtonBase(title).Self(ui.Start).Gap(3.25).Items(ui.Center)
		if alone {
			head.Height(stepLine)
		}
		over := ui.Look{}.Color(p.Foreground)
		head.Children(func() {
			ui.Text(title).FontSize(size).LineHeight(16.8).Color(p.MutedForeground).StateFrom(head).Hover(over)
			if text != "" {
				renderChevron(p, open, p.MutedForeground).StateFrom(head).Hover(over)
			}
		})
		if head.Clicked() && text != "" {
			ps.fold(key, open, head)
		}
		switch {
		case open && alone:
			onRail(p, func() {
				ui.Column().FillWidth().MinWidth(0).PadLeft(toolPadX).Children(body)
			})
		case open:
			body()
		}
	})
}

func fileTool(name string) bool {
	kind := kindOf(name)
	return kind == stepEdit || kind == stepRead && !strings.EqualFold(bareToolName(name), "list_dir")
}

// renderTool draws a call as a line: what it is, the gist of it and how it went.
// Its detail unfolds under the name.
func (a *App) renderTool(p theme.Palette, ps *paneState, t *core.ToolCall, cwd string) {
	key := "tool:" + t.ID
	open := ps.unfolded(key, false)
	gist := cleanSingleLine(transcript.ToolGist(t))
	if gist == "" {
		gist = cleanSingleLine(t.FilePath + t.Command)
	}
	ink := p.Foreground.WithAlpha(.8)
	if t.IsError {
		ink = p.Destructive
	}
	ui.Column().FillWidth().MinWidth(0).Children(func() {
		ui.Key(key)
		row := ui.ButtonBase(strings.TrimSpace(t.Name + " " + gist)).FillWidth().MinWidth(0).Height(theme.ToolRowHeight).Gap(6.5).PadX(toolPadX).
			Radius(theme.RadiusRow).Items(ui.Center).Hover(ui.Look{}.Background(p.Hover))
		openedFile := false
		row.Children(func() {
			ui.Icon(toolIcon(t.Name)).Size(11.375, 11.375).Color(p.MutedForeground.WithAlpha(.8)).Shrink(0)
			ui.Text(t.Name).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(ink).Shrink(0)
			if t.FilePath != "" && gist == t.FilePath && fileTool(t.Name) {
				openedFile = a.renderFileLink(p, gist, sessionFilePath(cwd, t.FilePath), 11.5, gfx.WeightRegular)
				ui.Container().Grow(1)
			} else {
				ui.Text(gist).FontSize(11.5).Mono().Color(p.MutedForeground).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			}
			renderToolStatus(p, t)
		})
		if row.Clicked() && !openedFile {
			ps.fold(key, open, row)
		}
		if open {
			ui.Column().FillWidth().MinWidth(0).PadSides(3, toolPadX, 6, toolIndent).Gap(8.125).Children(func() {
				a.renderToolDetail(p, ps, t, cwd)
			})
		}
		a.renderStrip(p, ps, t, 3, toolPadX, 6, toolIndent)
	})
}

func renderToolStatus(p theme.Palette, t *core.ToolCall) {
	switch {
	case !t.Done:
		ui.Spinner().Size(11.375, 11.375).Shrink(0)
	case t.IsError:
		ui.Icon(iconAlertCircle).Size(11.375, 11.375).Color(p.Destructive).Shrink(0)
	default:
		ui.Icon(iconCheck).Size(11.375, 11.375).Color(p.MutedForeground.WithAlpha(.7)).Shrink(0)
	}
}

// renderToolDetail draws what a call was given and what it gave back.
func (a *App) renderToolDetail(p theme.Palette, ps *paneState, t *core.ToolCall, cwd string) {
	d := transcript.ExtractToolDetail(t)
	if d.Code == "" && len(t.Input) == 0 {
		d.Code, d.Language, d.Fields = t.Command, "bash", t.Fields
	}
	diffs := toolDiffs(t)
	switch {
	case len(diffs) > 0:
		for i, diff := range diffs {
			if diff.FilePath != "" {
				ui.Row().FillWidth().MinWidth(0).Children(func() {
					a.renderFileLink(p, diff.FilePath, sessionFilePath(cwd, diff.FilePath), theme.FontMeta, gfx.WeightRegular)
				})
			}
			a.renderDiff(p, ps, t.ID+"/"+strconv.Itoa(i), diff)
		}
	case strings.TrimSpace(d.Code) != "":
		a.renderCode(p, ps, t.ID, d.Code, d.Language)
	case len(d.Todos) > 0:
		renderTodos(p, d.Todos)
	case len(d.Fields) > 0:
		renderFields(p, d.Fields)
	}
	if path := d.FilePath; path != "" && len(diffs) == 0 {
		if fileTool(t.Name) {
			ui.Row().FillWidth().MinWidth(0).Children(func() {
				a.renderFileLink(p, path, sessionFilePath(cwd, path), 11.5, gfx.WeightRegular)
			})
		} else {
			ui.Wrap(path).FontSize(11.5).LineHeight(17.25).Mono().Color(p.MutedForeground)
		}
	}
	if strings.TrimSpace(t.Result) != "" && (len(d.Todos) == 0 || t.IsError) {
		ink := p.MutedForeground
		if t.IsError {
			ink = p.Destructive
		}
		a.renderResult(p, ps, "result:"+t.ID, t.Result, ink)
	}
}

func renderTodos(p theme.Palette, todos []core.TodoItem) {
	ui.Column().FillWidth().Gap(4.875).Children(func() {
		for _, todo := range todos {
			icon, mark, ink := iconCircle, p.MutedForeground, p.Foreground
			switch todo.Status {
			case "completed":
				icon, ink = iconCircleCheck, p.MutedForeground
			case "in_progress":
				icon, mark = iconCircleDot, p.Foreground
			}
			ui.Row().FillWidth().Gap(6.5).Items(ui.Start).Children(func() {
				ui.Icon(icon).Size(11.375, 11.375).Color(mark).Shrink(0).MarginTop(2.5)
				text := ui.Wrap(todo.Content).FontSize(theme.FontControl).LineHeight(17.5).Color(ink).Grow(1).Shrink(1).MinWidth(0)
				if todo.Status == "completed" {
					text.Strike()
				}
			})
		}
	})
}

func renderFields(p theme.Palette, fields []core.ToolField) {
	ui.Column().FillWidth().MinWidth(0).Gap(3.25).Children(func() {
		for _, f := range fields {
			ui.Row().FillWidth().MinWidth(0).Gap(9.75).Items(ui.Start).Children(func() {
				ui.Text(f.Key).FontSize(12).LineHeight(19.5).Color(p.MutedForeground.WithAlpha(.8)).MinWidth(65).Shrink(0)
				ui.Wrap(f.Value).FontSize(12).LineHeight(19.5).Mono().Color(p.Foreground.WithAlpha(.85)).Grow(1).Shrink(1).MinWidth(0)
			})
		}
	})
}

// renderSubagent draws work given to a subagent, which stands on its own: what it
// is to do, and what it was told and answered once unfolded.
func (a *App) renderSubagent(p theme.Palette, ps *paneState, it core.ChatItem, width float32, cwd string) {
	t := it.Tool
	text := func(k string) string {
		s, _ := t.Input[k].(string)
		return strings.TrimSpace(s)
	}
	title, kind := text("description"), text("subagent_type")
	if title == "" {
		title = t.Summary
	}
	if title == "" {
		title = i18n.T("herdr.subagent.title", "Subagent")
	}
	if kind == "" {
		kind = t.Name
	}
	key := "agent:" + t.ID
	open := ps.unfolded(key, false)
	edge := p.Border.WithAlpha(.6)
	if t.IsError {
		edge = p.Destructive.WithAlpha(.35)
	}
	ui.Column().FillWidth().MinWidth(0).Radius(theme.RadiusComposer).Background(p.Card).Border(1, edge).Clip().Children(func() {
		ui.Key(key)
		b := ui.ButtonBase(title).FillWidth().MinWidth(0).Gap(11.375).Items(ui.Center).PadSides(9.75, 13, 9.75, 11.375).Hover(ui.Look{}.Background(p.Hover))
		b.Children(func() {
			badge, ink := iconCheck, p.Foreground.WithAlpha(.6)
			switch {
			case !t.Done:
				badge, ink = iconCircleDot, p.MutedForeground
			case t.IsError:
				badge, ink = iconAlertCircle, p.Destructive
			}
			renderTile(p, iconUsers, badge, ink)
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(title).FontSize(13.5).Weight(gfx.WeightMedium).Color(p.Foreground).Ellipsis().FillWidth().MinWidth(0)
				ui.Text(kind).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.MutedForeground).Ellipsis().MinWidth(0)
			})
			if !t.Done {
				renderWorkingDots(p.MutedForeground, 13)
			} else if took := core.FormatStepDuration(t.FinishedAt.Sub(t.StartedAt)); took != "" && !t.StartedAt.IsZero() {
				ui.Text(took).FontSize(11.5).Color(p.MutedForeground.WithAlpha(.75)).Shrink(0)
			}
			renderChevron(p, open, p.MutedForeground.WithAlpha(.5))
		})
		if b.Clicked() {
			ps.fold(key, open, b)
		}
		if !open {
			return
		}
		ui.Container().FillWidth().Height(1).Background(p.Border.WithAlpha(.55))
		ui.Column().FillWidth().MinWidth(0).PadSides(10, 12, 10, 12).Gap(10).Children(func() {
			if prompt := text("prompt"); prompt != "" {
				ui.Row().FillWidth().MinWidth(0).Gap(9).Children(func() {
					ui.Container().Width(2).FillHeight().Background(p.Border).Shrink(0)
					ui.Wrap(prompt).FontSize(theme.FontControl).LineHeight(19.4).MaxLines(12).Color(p.MutedForeground).Grow(1).Shrink(1).MinWidth(0)
				})
			}
			if report := strings.TrimSpace(t.Result); report != "" {
				a.renderMarkdown(p, ps, "report:"+t.ID, report, width-26, cwd, true)
			}
			a.renderStrip(p, ps, t, 0, 0, 0, 0)
		})
	})
}

// answered reports whether answer has label among those that were chosen:
// "question"="one, two".
func answered(answer, label string) bool {
	for _, before := range []string{`="`, `, `} {
		for _, after := range []string{`"`, `, `} {
			if strings.Contains(answer, before+label+after) {
				return true
			}
		}
	}
	return false
}

// renderQuestion draws what the CLI asked the user and what the answer was.
func (a *App) renderQuestion(p theme.Palette, t *core.ToolCall) {
	answer := strings.TrimSpace(t.Result)
	ui.Column().FillWidth().MinWidth(0).Radius(theme.RadiusCard).Border(1, p.Border.WithAlpha(.6)).Background(p.Card).PadSides(9.75, 13, 9.75, 13).Gap(6.5).Children(func() {
		found := false
		for _, q := range transcript.ParseAskQuestions(t.Input) {
			ui.Wrap(q.Question).FontSize(theme.FontBody).LineHeight(18.5).Weight(gfx.WeightMedium).Color(p.Foreground)
			for _, o := range q.Options {
				chosen := answered(answer, o.Label)
				found = found || chosen
				icon, ink := iconCircle, p.MutedForeground
				if chosen {
					icon, ink = iconCircleCheck, p.Foreground
				}
				ui.Row().FillWidth().MinWidth(0).Gap(6.5).Items(ui.Center).Children(func() {
					ui.Icon(icon).Size(11.375, 11.375).Color(ink).Shrink(0)
					ui.Text(o.Label).FontSize(theme.FontControl).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
				})
			}
		}
		if !found && answer != "" {
			ink := p.MutedForeground
			if t.IsError {
				ink = p.Destructive
			}
			ui.Wrap(answer).FontSize(12).LineHeight(17).MaxLines(4).Color(ink)
		}
	})
}

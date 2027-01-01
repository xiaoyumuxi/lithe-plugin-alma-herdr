package ui

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// An agent has its own transcript format and resume ID. Start a new session
// with the previous conversation as context, as in Alma's local handoff.
type handoff struct {
	open, busy, loading, advanced bool
	source                        core.Session
	targets                       []core.AgentKind
	agent                         core.AgentKind
	folder, note, problem         string
}

func (a *App) beginHandoff(source core.Session) {
	if a.handoff != nil && a.handoff.busy {
		return
	}
	h := &handoff{open: true, advanced: true, source: source, folder: sessionCwd(source)}
	a.handoff = h
	if h.folder == "" {
		h.folder = a.opts.Workspace
	}
	if installed, ok := a.backend.(interface{ InstalledAgents() []core.AgentKind }); ok {
		h.loading = true
		go func() {
			targets := installed.InstalledAgents()
			a.later(func() { h.setTargets(targets) })
		}()
	} else {
		h.setTargets(core.AllAgents())
	}
}

func (h *handoff) setTargets(agents []core.AgentKind) {
	h.loading = false
	for _, agent := range agents {
		if agent.HasChat() && agent != h.source.Agent {
			h.targets = append(h.targets, agent)
		}
	}
	if len(h.targets) > 0 {
		h.agent = h.targets[0]
	}
}

func (a *App) renderHandoff(p theme.Palette) {
	h := a.handoff
	if h == nil {
		return
	}
	title := i18n.T("lead.handoff.title", "Hand off")
	ui.Modal(&h.open, title, ui.ModalSpec{Width: 370, NoClose: true}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			switch {
			case h.loading:
				ui.Row().FillWidth().Height(58).Center().Children(func() { ui.Spinner().Size(16, 16) })
				return
			case len(h.targets) == 0:
				ui.Wrap(i18n.T("lithe.handoff.none", "Install another supported agent CLI, then try again.")).Color(p.MutedForeground)
				return
			}
			h.form(p)
			if h.problem != "" {
				ui.Wrap(h.problem).MaxLines(4).FontSize(theme.FontControl).Color(p.Destructive)
			}
		})
	}, func() {
		if handoffButton(p, i18n.T("common.cancel", "Cancel"), false, h.busy) {
			h.open = false
			return
		}
		label := i18n.T("lead.handoff.submit", "Hand off")
		if h.busy {
			label = i18n.T("lead.handoff.submitting", "Handing off…")
		}
		if handoffButton(p, label, true, h.busy || !h.agent.HasChat()) {
			a.startHandoff(h)
		}
	})
	if h.busy {
		h.open = true
	} else if !h.open {
		a.handoff = nil
	}
}

func (h *handoff) form(p theme.Palette) {
	field := func(label string, body func()) {
		ui.Column().FillWidth().Gap(6.5).Children(func() {
			ui.Text(label).FontSize(theme.FontControl).Weight(gfx.WeightSemibold).LineHeight(17).Color(p.Foreground)
			body()
		})
	}
	field(i18n.T("lead.handoff.agent", "Agent"), func() {
		ui.Flow().FillWidth().Gap(6.5).LineGap(6.5).Children(func() {
			for _, agent := range h.targets {
				label := agent.DisplayName()
				if agent == core.AgentClaude {
					label = "Claude Code"
				}
				ui.Key("to-" + string(agent))
				b := ui.ButtonBase(label).Height(28).PadX(10.5).Radius(8).Gap(6.5).Items(ui.Center).Shrink(0).Disabled(h.busy)
				ink := p.MutedForeground
				if h.agent == agent {
					ink = p.Foreground
					b.Border(1, p.Foreground.WithAlpha(.55)).Background(p.Muted.WithAlpha(.6))
				} else {
					b.Border(1, p.Border).Hover(ui.Look{}.Background(p.Muted.WithAlpha(.4)))
				}
				b.Children(func() {
					renderAgentMark(p, agent, 14, true)
					ui.Text(label).FontSize(theme.FontControl).Weight(gfx.WeightSemibold).Mono().Color(ink).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
				})
				if b.Clicked() {
					h.agent = agent
				}
			}
		})
	})
	field(i18n.T("lead.handoff.computer", "Computer"), func() {
		ui.Row().Self(ui.Start).Height(28).PadX(10.5).Items(ui.Center).Radius(8).Border(1, p.Foreground.WithAlpha(.55)).Background(p.Muted.WithAlpha(.6)).Children(func() {
			ui.Text(i18n.T("lead.handoff.thisComputer", "This computer")).FontSize(theme.FontControl).Weight(gfx.WeightSemibold).Color(p.Foreground)
		})
	})
	note := i18n.T("lead.handoff.note", "Note")
	field(note, func() {
		hint := i18n.T("lead.handoff.notePlaceholder", "Anything the next agent should know")
		ui.TextArea(&h.note, note, hint).FillWidth().Height(52).MinHeight(52).MaxHeight(52).FontSize(theme.FontControl).Radius(7).Shadow(gfx.ShadowNone).Disabled(h.busy)
	})
	label := i18n.T("lead.handoff.advanced", "Advanced")
	ui.Key("advanced")
	advanced := ui.ButtonBase(label).Self(ui.Start).Gap(5).Height(22).Items(ui.Center).Disabled(h.busy)
	advanced.Children(func() {
		over := ui.Look{}.Color(p.Foreground)
		renderChevron(p, h.advanced, p.MutedForeground).StateFrom(advanced).Hover(over)
		ui.Text(label).FontSize(theme.FontControl).Color(p.MutedForeground).StateFrom(advanced).Hover(over)
	})
	if advanced.Clicked() {
		h.advanced = !h.advanced
	}
	if h.advanced {
		folder := i18n.T("lead.handoff.folder", "Folder")
		field(folder, func() {
			ui.TextField(&h.folder, folder, folder).FillWidth().Height(26).Mono().FontSize(theme.FontControl).Radius(7).Shadow(gfx.ShadowNone).Disabled(h.busy)
		})
	}
}

func handoffButton(p theme.Palette, label string, submit, disabled bool) bool {
	bg, fg, hover := p.Muted.WithAlpha(.8), p.Foreground, p.Hover
	if submit {
		bg, fg, hover = theme.Hex("#389de8"), theme.Hex("#ffffff"), theme.Hex("#208bd6")
	}
	return ui.ButtonBase(label).Height(26).PadX(12).Center().Radius(theme.RadiusControl).Background(bg).Hover(ui.Look{}.Background(hover)).Disabled(disabled).Children(func() {
		ui.Text(label).FontSize(theme.FontControl).Weight(gfx.WeightSemibold).Color(fg)
	}).Clicked()
}

func (a *App) startHandoff(h *handoff) {
	if h.busy || !slices.Contains(h.targets, h.agent) {
		return
	}
	dir := strings.TrimSpace(h.folder)
	if !filepath.IsAbs(dir) {
		h.advanced = true
		h.problem = i18n.T("lithe.handoff.folder", "Enter the full path of the working folder.")
		return
	}
	if utf8.RuneCountInString(h.note) > 8000 {
		h.problem = i18n.T("lithe.handoff.length", "Shorten the note to 8,000 characters or fewer.")
		return
	}
	h.busy, h.problem = true, ""
	from, note := h.source, strings.TrimSpace(h.note)
	spec := core.LaunchSpec{Agent: h.agent, Cwd: filepath.Clean(dir), Title: from.DisplayTitle()}
	if spec.Cwd == filepath.Clean(sessionCwd(from)) {
		spec.WorkspaceID = from.WorkspaceID
	}
	var target core.Session
	var prompt string
	a.background(func(ctx context.Context) error {
		if _, ok := a.backend.Session(from.ID); !ok {
			return errors.New(i18n.T("lithe.handoff.gone", "Reopen the original conversation and try again."))
		}
		prompt = handoffPrompt(from, a.backend.ChatPage(from.ID, 240).Items, note)
		if prompt == "" {
			return errors.New(i18n.T("lithe.handoff.empty", "Add a note to hand off this empty conversation."))
		}
		var err error
		// The local PTY lives until the backend closes it. The brief's
		// timeout ends as soon as this background job returns.
		if err := ctx.Err(); err != nil {
			return err
		}
		target, err = a.backend.CreateSession(context.Background(), spec)
		if err != nil {
			return err
		}
		return a.backend.SendMessage(ctx, target.ID, prompt)
	}, func(err error) {
		h.busy = false
		if err != nil && a.opts.Failed != nil {
			a.opts.Failed("handoff", err)
		}
		if err != nil && target.ID == "" {
			h.open = true
			h.problem = err.Error()
			return
		}
		a.handoff = nil
		if a.selectedWorkspace != "" {
			a.selectedWorkspace = target.WorkspaceID
		}
		a.openSession(target.ID)
		a.SetViewMode(ViewChat)
		if err != nil {
			// The target exists already. Keep the brief there for retry in that session.
			ps := a.pane(target.ID)
			ps.draft, ps.focus = prompt, true
			a.showError(i18n.T("lithe.handoff.unsent", "Check the new agent and send the saved draft again. {{reason}}", "reason", err.Error()))
		}
	})
}

// Use the bounded excerpt variant of Alma's brief. Only conversation turns
// belong here, never the tool payloads, private reasoning or unsent queue.
func handoffPrompt(from core.Session, items []core.ChatItem, note string) string {
	const limit = 6000
	var lines []string
	used := 0
	for i := len(items) - 1; i >= 0 && len(lines) < 60; i-- {
		it := items[i]
		if it.Queued || it.Kind != core.ItemUser && it.Kind != core.ItemAssistant && it.Kind != core.ItemRecap {
			continue
		}
		speaker, text := "Assistant", it.Text
		switch it.Kind {
		case core.ItemUser:
			speaker = "User"
			text = sentText(text)
		case core.ItemRecap:
			speaker = "Summary"
			if it.Summary != "" {
				text = it.Summary
			}
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		line := "**" + speaker + ":** " + truncated(text, 1500)
		used += utf8.RuneCountInString(line) + 2
		if used > limit {
			break
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 && note == "" {
		return ""
	}
	slices.Reverse(lines)
	out := []string{"This conversation continues one handed off from " + from.Agent.DisplayName() + " — " + truncated(cleanSingleLine(from.DisplayTitle()), 180) + "."}
	if dir := sessionCwd(from); dir != "" {
		out = append(out, "Original working folder: "+dir)
	}
	if path := from.TranscriptPath; path != "" {
		out = append(out, "Original session file for reference: "+path)
	}
	if len(lines) > 0 {
		out = append(out, "", "## Where it stands", strings.Join(lines, "\n\n"))
	}
	if note != "" {
		out = append(out, "", "## What to do now", note)
	} else {
		out = append(out, "", "Continue from the last request in the conversation.")
	}
	return strings.Join(out, "\n")
}

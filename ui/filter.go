package ui

import (
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// The list has one button for what it shows and how it is sorted, so that it
// begins with the conversations. As in Alma's hds_filter.go.

// renderFilter draws that button. Its dot says that a conversation the list does
// not show waits for the user.
func (a *App) renderFilter(p theme.Palette, workspaces []core.Workspace) {
	pick := &a.workspaces
	waiting := waitingWorkspaces(a.backend.Sessions())
	chips := a.prefs.workspaceChips()
	ui.Key("list-filter")
	b := a.listButton(p, i18n.T("herdr.sidebar.filter", "Filter"), iconFilter, 26, 14)
	if pick.filter || a.selectedWorkspace != "" && !chips {
		b.Background(p.Hover)
	}
	for id := range waiting {
		if a.selectedWorkspace != "" && id != a.selectedWorkspace && !chips {
			b.Children(func() {
				ui.Container().Absolute().Right(3).Top(3).Children(func() { renderStatusDot(p.StatusBlocked, 6) })
			})
			break
		}
	}
	if b.Clicked() {
		*pick = workspacePicker{filter: !pick.filter, focus: true}
	}
	ui.Popover(b, &pick.filter, ui.PopoverSpec{
		Side: style.PopoverBottom, Align: ui.End, Offset: 5, Width: 240, Padding: 4, Radius: theme.RadiusPopup,
	}, func() {
		if !chips {
			if a.filterOption(p, "all", i18n.T("herdr.sidebar.wsAll", "All workspaces"), a.selectedWorkspace == "") {
				a.selectedWorkspace, pick.filter = "", false
			}
			a.renderWorkspacePanel(p, workspaces, waiting)
			ui.Container().FillWidth().Height(1).MarginY(4).Background(p.Border)
		}
		byWorkspace := a.prefs.byWorkspace()
		if a.filterOption(p, "by-status", i18n.T("herdr.sidebar.groupByStatus", "Group by status"), !byWorkspace) {
			a.prefs.setListStyle(chips, false)
			pick.filter = false
		}
		if a.filterOption(p, "by-workspace", i18n.T("herdr.sidebar.groupByWorkspace", "Group by workspace"), byWorkspace) {
			a.prefs.setListStyle(chips, true)
			pick.filter = false
		}
		ui.Container().FillWidth().Height(1).MarginY(4).Background(p.Border)
		if a.filterOption(p, "chips", i18n.T("lithe.sidebar.wsChips", "Show workspaces above the list"), chips) {
			a.prefs.setListStyle(!chips, byWorkspace)
			pick.filter = false
		}
	})
}

func (a *App) filterOption(p theme.Palette, key, label string, on bool) bool {
	ui.Key("filter-" + key)
	return ui.ButtonBase(label).FillWidth().Height(28).PadX(8).Gap(7).Radius(theme.RadiusRow).Items(ui.Center).
		Hover(ui.Look{}.Background(p.Hover)).Children(func() {
		ui.Text(label).FontSize(theme.FontControl).Color(p.Foreground).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if on {
			ui.Icon(iconCheck).Size(11.5, 11.5).Color(p.Foreground).Shrink(0)
		}
	}).Clicked()
}

// renderChosenWorkspace says over the list which workspace it is of, with a way
// to another one and back to all.
func (a *App) renderChosenWorkspace(p theme.Palette, workspaces []core.Workspace) {
	if a.selectedWorkspace == "" || len(workspaces) < 2 {
		return
	}
	title := ""
	for _, ws := range workspaces {
		if ws.ID == a.selectedWorkspace {
			title = ws.Title()
		}
	}
	if title == "" {
		return
	}
	ui.Key("ws-chosen")
	ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(2).Radius(theme.RadiusRow).Background(p.Foreground.WithAlpha(rowOn)).PadSides(0, 3, 0, 0).Children(func() {
		b := ui.ButtonBase(title).Grow(1).Shrink(1).MinWidth(0).FillHeight().PadX(8).Gap(6).Items(ui.Center).Justify(ui.Start).Children(func() {
			ui.Icon(iconFolder).Size(11.5, 11.5).Color(p.MutedForeground).Shrink(0)
			ui.Text(title).FontSize(theme.FontControl).Weight(550).Color(p.Foreground).Ellipsis().Shrink(1).MinWidth(0)
		})
		if b.Clicked() {
			a.workspaces = workspacePicker{filter: true, focus: true}
		}
		if a.listButton(p, i18n.T("herdr.sidebar.wsAll", "All workspaces"), iconX, 22, 11).Clicked() {
			a.selectedWorkspace = ""
		}
	})
}

// renderByWorkspace draws a section for each workspace with the conversations
// that are in none of the sections above, and returns how many those are.
func (a *App) renderByWorkspace(p theme.Palette, l listing, workspaces []core.Workspace, rows func([]core.Session, bool) func()) int {
	of := map[string][]core.Session{}
	n := 0
	for _, list := range l.days {
		for _, s := range list {
			of[s.WorkspaceID] = append(of[s.WorkspaceID], s)
			n++
		}
	}
	section := func(id, title string) {
		if list := of[id]; len(list) > 0 {
			a.renderSection(p, "ws "+id, title, len(list), false, false, rows(list, false))
			delete(of, id)
		}
	}
	for _, ws := range workspaces {
		section(ws.ID, ws.Title())
	}
	var rest []core.Session // of folders that are not in the list
	for _, list := range l.days {
		for _, s := range list {
			if of[s.WorkspaceID] != nil {
				rest = append(rest, s)
			}
		}
	}
	if len(rest) > 0 {
		a.renderSection(p, "ws-other", i18n.T("herdr.sidebar.earlier", "Earlier"), len(rest), false, false, rows(rest, false))
	}
	return n
}

func (p *prefs) workspaceChips() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.WorkspaceChips
}

func (p *prefs) byWorkspace() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.ByWorkspace
}

func (p *prefs) setListStyle(chips, byWorkspace bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.data.WorkspaceChips, p.data.ByWorkspace = chips, byWorkspace
	p.changed("list-style")
}

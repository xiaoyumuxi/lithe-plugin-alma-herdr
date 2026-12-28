package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

type usageCard struct {
	key                     string
	open, pinned, dismissed bool
	closing                 bool
}

func usageDuration(ms int) string {
	if ms < 1000 {
		return fmt.Sprintf("%d ms", ms)
	}
	if ms < 10000 {
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	}
	d := time.Duration(ms) * time.Millisecond
	if i18n.Current() == i18n.Chinese {
		seconds := int(d.Round(time.Second).Seconds())
		if seconds < 60 {
			return fmt.Sprintf("%d 秒", seconds)
		}
		if seconds < 3600 {
			return fmt.Sprintf("%d 分 %d 秒", seconds/60, seconds%60)
		}
		return fmt.Sprintf("%d 小时 %d 分", seconds/3600, seconds/60%60)
	}
	return core.FormatStepDuration(d)
}

func turnRate(u core.TurnUsage) string {
	if u.DurationMS <= 0 || u.Output <= 0 || u.MissingOutput {
		return ""
	}
	return fmt.Sprintf("%.1f", float64(u.Output)*1000/float64(u.DurationMS))
}

func usageSummary(u core.TurnUsage) string {
	var parts []string
	if u.DurationMS > 0 {
		parts = append(parts, usageDuration(u.DurationMS))
	}
	if rate := turnRate(u); rate != "" {
		parts = append(parts, rate+" tok/s")
	} else if u.MissingOutput && u.Input > 0 && u.DurationMS == 0 {
		parts = append(parts, thousands(u.Input)+" "+i18n.T("chat.messageMenu.inputTokens", "Input tokens"))
	} else if total := u.Input + u.Output; total > 0 && !u.MissingOutput {
		parts = append(parts, thousands(total)+" tokens")
	}
	return strings.Join(parts, " · ")
}

func usageRows(u core.TurnUsage) [][2]string {
	var rows [][2]string
	add := func(label, value string) {
		rows = append(rows, [2]string{label, value})
	}
	if u.Input+u.Output > 0 {
		add(i18n.T("chat.messageMenu.inputTokens", "Input tokens"), thousands(u.Input))
		if !u.MissingOutput {
			add(i18n.T("chat.messageMenu.outputTokens", "Output tokens"), thousands(u.Output))
		}
		if u.HasCacheRead {
			add(i18n.T("chat.messageMenu.cacheRead", "Cache read"), thousands(u.CacheRead))
			if u.Input > 0 {
				add(i18n.T("chat.messageMenu.cacheHitRate", "Cache hit rate"), fmt.Sprintf("%.1f%%", float64(u.CacheRead)*100/float64(u.Input)))
			}
		}
		if u.HasCacheWrite {
			add(i18n.T("chat.messageMenu.cacheWrite", "Cache write"), thousands(u.CacheWrite))
		}
		if !u.MissingOutput {
			add(i18n.T("chat.messageMenu.totalTokens", "Total tokens"), thousands(u.Input+u.Output))
		}
	}
	if u.FirstTokenMS > 0 {
		add(i18n.T("chat.messageMenu.timeToFirstToken", "Time to first token"), usageDuration(u.FirstTokenMS))
	}
	if u.DurationMS > 0 {
		add(i18n.T("chat.messageMenu.totalDuration", "Total duration"), usageDuration(u.DurationMS))
	}
	if rate := turnRate(u); rate != "" {
		add(i18n.T("chat.messageMenu.turnRate", "Turn avg. tok/s"), rate)
	}
	return rows
}

func (ps *paneState) renderUsage(p theme.Palette, key string, usage core.TurnUsage) {
	summary := usageSummary(usage)
	if summary == "" {
		return
	}
	ui.Key("usage-" + key)
	title := i18n.T("chat.messageMenu.usage", "Usage")
	anchor := ui.ButtonBase(title).Height(actionSize).Items(ui.Center).PadX(7).Radius(theme.RadiusPill).Background(p.Muted).Hover(ui.Look{}.Background(p.Hover))
	anchor.Children(func() { ui.Text(summary).Mono().FontSize(11).Weight(gfx.WeightMedium).Color(p.Foreground) })
	card := &ps.usageCard
	hover := anchor.StateWithin().Hovered

	if card.key == key && card.closing {
		// The dismiss layer still owns the pointer for this frame.
		card.closing = false
		ui.Canvas().RequestFrame()
		return
	}
	if anchor.Clicked() {
		dismiss := card.key == key && card.pinned
		*card = usageCard{key: key, open: !dismiss, pinned: !dismiss, dismissed: dismiss}
	} else if hover && !card.pinned && (card.key != key || !card.dismissed) {
		*card = usageCard{key: key, open: true}
	} else if !hover && card.key == key && !card.pinned {
		*card = usageCard{}
	}
	if card.key != key || !card.open {
		return
	}
	ui.Popover(anchor, &card.open, ui.PopoverSpec{Side: style.PopoverTop, Align: ui.Start, Width: 224, Padding: 10, Radius: theme.RadiusPopup, NoDismiss: !card.pinned, Instant: true}, func() {
		ui.Text(title).FontSize(theme.FontMeta).Weight(gfx.WeightSemibold).Color(p.MutedForeground).PadBottom(4)
		for _, row := range usageRows(usage) {
			ui.Row().FillWidth().Height(21).Items(ui.Center).Children(func() {
				ui.Text(row[0]).Grow(1).MinWidth(0).FontSize(12).Color(p.MutedForeground)
				ui.Text(row[1]).Mono().FontSize(12).Color(p.Foreground).Shrink(0)
			})
		}
	})
	if !card.open {
		card.pinned = false
		card.dismissed = true
		card.closing = true
	}
}

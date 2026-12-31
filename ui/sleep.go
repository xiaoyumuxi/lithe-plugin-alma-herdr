package ui

import (
	"strconv"
	"time"

	"github.com/vivaui/viva/ui"

	"alma-herdr/i18n"
)

// sleeper is a backend that ends the CLIs nobody has used for a while. The next
// message starts them again. As in Alma's settings under General.
type sleeper interface{ SetSleepAfter(time.Duration) }

const sleepDefault = 30 // minutes

var sleepChoices = []int{0, 15, 30, 60, 120, 240}

func (p *prefs) sleepMinutes() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch m := p.data.SleepMinutes; {
	case m < 0:
		return 0
	case m == 0:
		return sleepDefault
	default:
		return m
	}
}

func (p *prefs) setSleepMinutes(minutes int) {
	if minutes == 0 {
		minutes = -1
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.data.SleepMinutes = minutes
	p.changed("sleep")
}

func sleepLabel(minutes int) string {
	switch {
	case minutes == 0:
		return i18n.T("settings.general.agentSleep.off", "Off")
	case minutes%60 == 0:
		return i18n.T("settings.general.agentSleep.hours", "{{n}} h", "n", strconv.Itoa(minutes/60))
	default:
		return i18n.T("settings.general.agentSleep.minutes", "{{n}} min", "n", strconv.Itoa(minutes))
	}
}

func (a *App) applySleep() {
	if s, ok := a.backend.(sleeper); ok {
		s.SetSleepAfter(time.Duration(a.prefs.sleepMinutes()) * time.Minute)
	}
}

func (a *App) sleepMenu(m *ui.MenuItems) {
	if _, ok := a.backend.(sleeper); !ok {
		return
	}
	now := a.prefs.sleepMinutes()
	m.Sub(i18n.T("settings.general.agentSleep.title", "Put idle agents to sleep"), func(m *ui.MenuItems) {
		for _, minutes := range sleepChoices {
			if m.Item(sleepLabel(minutes)).Checked(minutes == now).Clicked() {
				a.prefs.setSleepMinutes(minutes)
				a.applySleep()
			}
		}
	}).Icon(iconMoon)
}

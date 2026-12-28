package ui

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

func (ps *paneState) appendDraft(text string) {
	if ps.draft != "" && !strings.HasSuffix(ps.draft, "\n\n") {
		ps.draft += "\n\n"
	}
	ps.draft += text
	ps.focus = true
	ps.nav = historyNav{}
	if ps.editor != nil {
		setText(ps.editor, ps.draft, utf8.RuneCountInString(ps.draft))
	}
}

func (a *App) replyMode(ps *paneState, id string) string {
	if mode, ok := ps.translations[id]; ok {
		return mode
	}
	return a.prefs.translateMode()
}

func (a *App) replyActions(p theme.Palette, ps *paneState, sess core.Session, b chatBlock, show bool) {
	key, end := b.key(), b.end
	ink := p.MutedForeground
	if b.items[0].MemoryCitations != "" {
		id := "memory:" + key
		brain := action(p, id, i18n.T("chat.messageMenu.memory", "Memory citations"), iconBrain, ink, show)
		if brain.Clicked() {
			ps.fold(id, ps.unfolded(id, false), brain)
		}
	}
	if sessionKey := prefsKey(sess); sessionKey != "" {
		a.reactionButton(p, ps, sessionKey+":"+key, show)
	}
	if !sess.External && action(p, "quote-"+key, i18n.T("chat.messageMenu.quote", "Quote reply"), iconReply, ink, show).Clicked() {
		ps.appendDraft("> " + strings.ReplaceAll(end.text, "\n", "\n> ") + "\n\n")
	}
	a.renderCopy(p, ps, key, end.text, show)
	if runtime.GOOS == "darwin" {
		a.speechButton(p, sess.ID+":"+key, end.text, show)
	}
	if a.opts.Translate != nil {
		active := a.replyMode(ps, key) != translateOriginal
		label, color := i18n.T("chat.messageMenu.translate", "Translate reply"), ink
		if active {
			label, color = i18n.T("chat.messageMenu.original", "Show original"), p.Primary
		}
		if action(p, "translate-"+key, label, iconLanguages, color, show || active).Clicked() {
			if ps.translations == nil {
				ps.translations = map[string]string{}
			}
			mode := translateBilingual
			if active {
				mode = translateOriginal
			}
			ps.translations[key] = mode
		}
	}
	if !sess.External && end.prompt != "" && action(p, "retry-"+key, i18n.T("chat.messageMenu.retryDraft", "Edit and retry"), iconRotateCw, ink, show).Clicked() {
		ps.appendDraft(end.prompt)
	}
	more := action(p, "more-"+key, i18n.T("chat.messageMenu.more", "More reply actions"), iconMore, ink, show)
	if more.Clicked() {
		ps.replyMenu, ps.menuOpen = key, true
	}
	if ps.replyMenu == key {
		ui.Menu(more, &ps.menuOpen, func(m *ui.MenuItems) {
			if end.prompt != "" && m.Item(i18n.T("chat.messageMenu.copyTurn", "Copy question and replies")).Clicked() {
				a.report(ui.SetClipboardText(end.prompt + "\n\n" + end.text))
			}
			if m.Item(i18n.T("chat.messageMenu.copyReply", "Copy last reply")).Clicked() {
				a.report(ui.SetClipboardText(b.items[0].Text))
			}
			if end.usage != (core.TurnUsage{}) && m.Item(i18n.T("chat.messageMenu.copyUsage", "Copy usage")).Clicked() {
				var lines []string
				for _, row := range usageRows(end.usage) {
					lines = append(lines, row[0]+"\t"+row[1])
				}
				a.report(ui.SetClipboardText(strings.Join(lines, "\n")))
			}
		})
	}
	renderMessageTime(p, end.at, show)
}

func (a *App) reactionButton(p theme.Palette, ps *paneState, key string, show bool) {
	current := a.prefs.reaction(key)
	label := i18n.T("chat.messageMenu.react", "React")
	var button ui.Box
	if current == "" {
		button = action(p, "react-"+key, label, iconSmile, p.MutedForeground, show)
	} else {
		ui.Key("react-" + key)
		button = ui.ButtonBase(label).Size(actionSize, actionSize).Center().Children(func() { ui.Text(current).FontSize(13) })
	}
	if button.Clicked() {
		ps.reactionMenu, ps.reactionOpen = key, true
	}
	if ps.reactionMenu == key {
		ui.Menu(button, &ps.reactionOpen, func(m *ui.MenuItems) {
			for _, emoji := range []string{"👍", "❤️", "😄", "🎉", "👎"} {
				if m.Item(emoji).Checked(current == emoji).Clicked() {
					a.prefs.react(key, emoji)
				}
			}
		})
	}
}

type speechPlayback struct {
	key    string
	cancel context.CancelFunc
}

func (a *App) stopSpeech() {
	if a.speech != nil {
		a.speech.cancel()
		a.speech = nil
	}
}

func (a *App) speechButton(p theme.Palette, key, text string, show bool) {
	playing := a.speech != nil && a.speech.key == key
	label, icon := i18n.T("chat.messageMenu.speak", "Read aloud"), iconVolume
	if playing {
		label, icon = i18n.T("chat.messageMenu.stopSpeech", "Stop reading"), iconSquare
	}
	if !action(p, "speech-"+key, label, icon, p.MutedForeground, show || playing).Clicked() {
		return
	}
	a.stopSpeech()
	if playing {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	playback := &speechPlayback{key, cancel}
	a.speech = playback
	go func() {
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/bin/say")
		cmd.Stdin = strings.NewReader(text)
		err := cmd.Run()
		a.later(func() {
			if a.speech == playback {
				a.speech = nil
				a.report(err)
			}
		})
	}()
}

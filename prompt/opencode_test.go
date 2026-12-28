package prompt

import (
	"strings"
	"testing"

	"alma-herdr/core"
)

func TestOpenCodeComposer(t *testing.T) {
	screen := `┃
┃  sample text
┃
┃  Build · Big Pickle OpenCode
╹▀▀▀▀▀▀▀▀▀
~/work  shift+tab agents  ctrl+p commands`
	if !ComposerReady(core.AgentOpenCode, screen) {
		t.Fatal("idle OpenCode composer not recognized")
	}
	if holds, known := ComposerHolds(screen, "sample text"); !known || !holds {
		t.Fatal("lost OpenCode paste")
	}
	busy := strings.ReplaceAll(screen, "ctrl+p commands", "esc interrupt")
	if status := ParseStatusLine(busy); status == nil || !status.Working {
		t.Fatal("missing active OpenCode turn")
	}
	for _, footer := range []string{"esc interrupt", "enter confirm  esc dismiss", ""} {
		if ComposerReady(core.AgentOpenCode, strings.ReplaceAll(screen, "ctrl+p commands", footer)) {
			t.Fatal(footer)
		}
	}
}

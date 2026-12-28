package prompt

import (
	"regexp"
	"strings"

	"alma-herdr/core"
)

// ComposerReady reports whether the screen shows the agent's own input box with
// nothing in front of it, so that text typed now becomes a message.
//
// It answers yes only when it recognizes the box. A dialog it cannot read must
// not count as ready: Enter would then pick whatever that dialog has selected,
// such as "Yes, I trust this folder".
func ComposerReady(agent core.AgentKind, screen string) bool {
	if ParsePromptForAgent(agent, screen) != nil || ScreenDialog(screen) {
		return false
	}
	if agent == core.AgentOpenCode {
		_, ok := openCodeComposer(blankHcNotes(strings.Split(StripAnsi(screen), "\n")))
		return ok
	}
	if InputBoxShows(screen) {
		return true
	}
	lines := blankHcNotes(strings.Split(StripAnsi(screen), "\n"))
	if InputBoxBelow(lines, -1) {
		return true
	}
	if agent == core.AgentPi {
		_, ok := piComposer(lines)
		return ok
	}
	return agent == core.AgentOmp && ompComposerRow(lines)
}

var (
	// "─── ↑ 3 more ───" is the edge of a box that shows only a part of its text.
	rePiEdge = regexp.MustCompile(`^─{3,}( [↑↓] \d+ more ─*)?$`)
	// "↑4 ↓4 0.0%/200k (auto)", or the folder in the line before it.
	rePiFooter = regexp.MustCompile(`(\d%|\?)/\d+(\.\d+)?[kM]\b|^(~|/|[A-Za-z]:\\)\S*( \(.+\))?$`)
	rePiHint   = regexp.MustCompile(`(?i)\besc(ape)?\b.*\b(cancel|close|back)\b`)
)

// piComposer is the text in pi's input box: what is between two rules, without a
// mark before it, over the folder and the use of the context. pi puts its dialogs
// in the same place; they have a "→" at the choice, or say how to cancel.
func piComposer(lines []string) (string, bool) {
	bottom, footer := -1, false
	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(lines[i])
		if !rePiEdge.MatchString(t) {
			footer = footer || bottom < 0 && rePiFooter.MatchString(t)
			if bottom >= 0 && (strings.HasPrefix(t, "→ ") || rePiHint.MatchString(t)) {
				return "", false
			}
			continue
		}
		if bottom >= 0 && i+1 < bottom {
			return bare(strings.Join(lines[i+1:bottom], "")), true
		}
		if bottom >= 0 || !footer {
			return "", false
		}
		bottom = i
	}
	return "", false
}

// OpenCode frames both user messages and the composer with a heavy left rail.
// Only the composer ends in the model row, lower edge and idle key hints.
func openCodeComposer(lines []string) (string, bool) {
	from, to, ok := openCodeBox(lines)
	if !ok {
		return "", false
	}
	return bare(strings.Join(lines[from:to], "")), true
}

// openCodeBox is the lines the composer's text is in.
func openCodeBox(lines []string) (from, to int, ok bool) {
	for i := len(lines) - 2; i >= 4; i-- {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "╹▀▀") {
			continue
		}
		footer := strings.ToLower(lines[i+1])
		if !strings.Contains(footer, "ctrl+p commands") || strings.Contains(footer, "interrupt") {
			return 0, 0, false
		}
		if !strings.Contains(lines[i-1], " · ") || strings.TrimSpace(lines[i-2]) != "┃" {
			return 0, 0, false
		}
		start := i - 3
		for start >= 0 && strings.HasPrefix(strings.TrimSpace(lines[start]), "┃") && !isOpenCodeChoice(lines[start]) {
			start--
		}
		if start+1 >= i-3 {
			return 0, 0, false
		}
		return start + 1, i - 2, true
	}
	return 0, 0, false
}

// isOpenCodeChoice reports whether line is a row of the list over the composer,
// which has an edge on both sides.
func isOpenCodeChoice(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "┃") && strings.HasSuffix(t, "┃") && len(t) > 2*len("┃")
}

// OpenCodeChoices is what OpenCode's list for "@" has, from the top, where its
// mark starts: paths, and the names of skills and subagents without the "@".
func OpenCodeChoices(screen string) []string {
	lines := blankHcNotes(strings.Split(StripAnsi(screen), "\n"))
	from, _, ok := openCodeBox(lines)
	if !ok {
		return nil
	}
	top := from
	for top > 0 && isOpenCodeChoice(lines[top-1]) {
		top--
	}
	var out []string
	for _, line := range lines[top:from] {
		row := strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "┃"))
		if name, ok := strings.CutPrefix(row, "@"); ok {
			row, _, _ = strings.Cut(name, " ")
		}
		out = append(out, row)
	}
	return out
}

// "GPT-6.3 Astra low · ~/Dev/demo", on Windows "~\Dev\demo" or "D:\demo"
var reCodexFooter = regexp.MustCompile(`\S · ([~/]|[A-Za-z]:\\)\S*(\s|$)`)

// codexComposerRow finds Codex's input line where it is drawn as a shaded block,
// without rules around it: a `›` row with the model and the folder below. In a
// dialog that mark stands before a numbered option, and the folder is gone.
func codexComposerRow(lines []string) int {
	footer := -1
	for i := len(lines) - 1; i >= 0; i-- {
		t := trimFrame(lines[i])
		if footer < 0 && reCodexFooter.MatchString(t) {
			footer = i
		}
		if strings.HasPrefix(t, "›") {
			if footer < 0 || !isPromptRow(t) || rePromptOption.MatchString(t) {
				return -1
			}
			return i
		}
	}
	return -1
}

// ompComposerRow finds omp's input line: a `╰─` row right under the band that
// starts with the π mark.
func ompComposerRow(lines []string) bool {
	for i := len(lines) - 1; i > 0; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		if t != "╰─" && !strings.HasPrefix(t, "╰─ ") {
			return false
		}
		return strings.HasPrefix(strings.TrimLeft(lines[i-1], " ╭─"), "π")
	}
	return false
}

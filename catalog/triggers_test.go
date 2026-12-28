package catalog

import (
	"slices"
	"testing"
)

func TestTriggerQueries(t *testing.T) {
	for _, tc := range []struct {
		sigil, text, query string
		at                 int
	}{
		{"@", "ask @code", "code", 4},
		{"@", "@", "", 0},
		{"@", "@agent-tools:te", "agent-tools:te", 0},
		{"@", "@ui/chat.go", "ui/chat.go", 0},
		{"@", "看看@ui", "ui", 6},
		{"@", "看，＠ui", "ui", 6},
		{"@", "mail me@example", "", -1},
		{"@", "@code-reviewer look", "", -1},
		{"$", "@x", "", -1},
		{"$", "run $dep", "dep", 4},
		{"$", "用￥dep", "dep", 3},
		{"$", "用＄部署", "部署", 3},
		{"$", "US$5", "", -1},
		{"/", "/x", "", -1},
	} {
		query, at, ok := MentionQueryOf(tc.sigil, tc.text)
		if ok != (tc.at >= 0) || ok && (query != tc.query || at != tc.at) {
			t.Errorf("%s in %q: %q at %d, %v", tc.sigil, tc.text, query, at, ok)
		}
	}
	for text, want := range map[string]int{"use /rev": 4, "用/rev": 3, "use /": -1, "a/b": -1, "see /Users/me": -1} {
		if _, at, ok := InlineSlashQuery(text); ok != (want >= 0) || ok && at != want {
			t.Errorf("a / in %q: at %d, %v", text, at, ok)
		}
	}
}

// Each CLI reads its own form only.
func TestTriggerTexts(t *testing.T) {
	for agent, want := range map[string]struct {
		file, spaced, skill string
		leads               bool
	}{
		"claude":   {"@a.go", `@"a b.go"`, "/deploy", true},
		"codex":    {"a.go", `"a b.go"`, "$deploy", false},
		"agy":      {"@a.go", "@a b.go", "/deploy", true},
		"pi":       {"@a.go", `@"a b.go"`, "/skill:deploy", true},
		"omp":      {"@a.go", `@"a b.go"`, "/skill:deploy", false},
		"opencode": {"@a.go", "@a b.go", "@deploy", false},
	} {
		skill, leads := SkillText(agent, "deploy")
		if file, spaced := FileText(agent, "a.go"), FileText(agent, "a b.go"); file != want.file || spaced != want.spaced || skill != want.skill || leads != want.leads {
			t.Errorf("%s: %q, %q, %q leading %v", agent, file, spaced, skill, leads)
		}
	}
	if c, o := SubagentText("claude", "tools:tester"), SubagentText("opencode", "explore"); c != "@agent-tools:tester" || o != "@explore" {
		t.Errorf("subagents: %q, %q", c, o)
	}
}

func TestMatchNames(t *testing.T) {
	list := []SlashCommand{
		{Name: "code-reviewer", Description: "Reviews code"},
		{Name: "tools:tester", Description: "Writes tests for the code"},
		{Name: "Explore", Description: "Explores a codebase"},
	}
	for query, want := range map[string][]string{
		"":          {"code-reviewer", "tools:tester", "Explore"},
		"te":        {"tools:tester"},
		"agent-exp": {"Explore"},
		"AGENT-":    {"code-reviewer", "tools:tester", "Explore"},
		"code":      {"code-reviewer"}, // and not what only its description says
	} {
		if got := namesOf(MatchSubagents("claude", list, query)); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", query, got, want)
		}
	}
	if got := MatchSubagents("opencode", list, "agent-exp"); got != nil {
		t.Errorf("OpenCode has no agent- in front: %+v", got)
	}
}

func namesOf(list []SlashCommand) []string {
	var out []string
	for _, c := range list {
		out = append(out, c.Name)
	}
	return out
}

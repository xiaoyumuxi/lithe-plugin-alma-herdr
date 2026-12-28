package runtime

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/pty"
)

// typeTo has a message typed into a CLI, and returns what the CLI got. After
// every input, react is told how often Enter was pressed so far and draws what
// the input box shows.
func typeTo(t *testing.T, agent core.AgentKind, text string, pause time.Duration, react func(enters int, box func(held string))) (sent bool, got []string) {
	t.Helper()
	rule := strings.Repeat("─", 40)
	mock := pty.NewMockPTY(agent, 80, 12)
	box := func(held string) {
		mock.SetScreen(strings.Join([]string{"", rule, "❯ " + held, rule, "  ? for shortcuts"}, "\n"))
	}
	box("")
	enters := 0
	mock.OnSend(func(in pty.MockInput) {
		got = append(got, fmt.Sprintf("%s %s", in.Kind, in.Text+strings.Join(in.Keys, "")))
		if in.Kind == pty.MockInputKeys {
			enters++
		}
		react(enters, box)
	})
	b := New(Config{KeyGroupPause: pause})
	t.Cleanup(func() { _ = b.Close() })
	sent, _ = b.typeMessage(mock, agent, outMessage{text: text}, func() { got = append(got, "entered") })
	return sent, got
}

func TestEnterIsPressedAgainWhileTheMessageIsInTheBox(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, text, held string }{
		{"text", "please have a look at the relay", "please have a look at the relay"},
		{"short text", "go on", "go on"},
		{"folded paste", strings.Repeat("line\n", 20), "[Pasted text #1 +20 lines]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sent, got := typeTo(t, core.AgentClaude, tc.text, 0, func(enters int, box func(string)) {
				if box(tc.held); enters == 2 {
					box(`Try "fix lint errors", or go on`)
				}
			})
			want := []string{"text " + tc.text, "entered", "keys enter", "keys enter"}
			if !sent || strings.Join(got, "|") != strings.Join(want, "|") {
				t.Fatalf("sent %v, typed %q", sent, got)
			}
		})
	}
}

// The first Enter comes while Codex still reads a long paste, and is a line
// break in it. The box is empty then, but the message has not been sent.
func TestEnterIsPressedAgainOnceASlowPasteIsThere(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("a line of a long message\n", 60)
	sent, got := typeTo(t, core.AgentClaude, text, 20*time.Millisecond, func(enters int, box func(string)) {
		if enters == 1 {
			time.AfterFunc(60*time.Millisecond, func() { box("[Pasted text #1 +60 lines]") })
		} else if enters == 2 {
			box("")
		}
	})
	if !sent || strings.Join(got[1:], "|") != "entered|keys enter|keys enter" {
		t.Fatalf("sent %v, typed %q", sent, got[1:])
	}
}

func TestAMessageThatNeverLeavesTheBoxIsNotSent(t *testing.T) {
	t.Parallel()
	sent, got := typeTo(t, core.AgentCodex, "please have a look at the relay", 0, func(_ int, box func(string)) { box("please have a look at the relay") })
	if sent || len(got) != 2+enterTries {
		t.Fatalf("sent %v, typed %q", sent, got)
	}
}

// Claude runs a command that is typed, and reads one that is pasted.
func TestACommandIsTypedAndEnteredOnce(t *testing.T) {
	t.Parallel()
	for agent, want := range map[core.AgentKind]string{
		core.AgentClaude: "typed /model opus|entered|keys enter",
		core.AgentPi:     "text /model opus|entered|keys enter",
	} {
		sent, got := typeTo(t, agent, "/model opus", 0, func(_ int, box func(string)) { box("/model opus") })
		if !sent || strings.Join(got, "|") != want {
			t.Errorf("%s: sent %v, typed %q", agent, sent, got)
		}
	}
	if _, got := typeTo(t, core.AgentClaude, "/Users/me/a.png is wrong", 0, func(int, func(string)) {}); got[0] != "text /Users/me/a.png is wrong" {
		t.Errorf("a path: typed %q", got)
	}
}

// The list that is open at the end of a name would take the Enter.
func TestABlankClosesTheListOfAName(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"look at @src/main.go":        "look at @src/main.go ",
		`look at @"my notes.md"`:      `look at @"my notes.md" `,
		"use $deploy":                 "use $deploy ",
		"then /skill:deploy":          "then /skill:deploy ",
		"/review @src/main.go":        "/review @src/main.go ",
		"/clear":                      "/clear",
		"/tmp/shot.png":               "/tmp/shot.png",
		"what is /tmp/shot.png":       "what is /tmp/shot.png",
		"mail me@example.com":         "mail me@example.com",
		"look at @src/main.go please": "look at @src/main.go please",
	} {
		if got := asTyped(text); got != want {
			t.Errorf("%q is typed %q, want %q", text, got, want)
		}
	}
}

// openCodeScreen is OpenCode with held in its box and choices in its list.
func openCodeScreen(held string, choices ...string) string {
	lines := []string{"", ""}
	for _, c := range choices {
		lines = append(lines, "┃ "+c+strings.Repeat(" ", max(0, 60-len(c)))+" ┃")
	}
	return strings.Join(append(lines, "┃", "┃  "+held, "┃", "┃  Build · fake", "╹▀▀▀▀▀▀▀▀▀▀▀▀", "  /work   ctrl+p commands"), "\n")
}

// OpenCode takes a file, a skill or a subagent only from its own list.
func TestOpenCodePicksNames(t *testing.T) {
	t.Parallel()
	mock := pty.NewMockPTY(core.AgentOpenCode, 80, 16)
	mock.SetScreen(openCodeScreen(""))
	var got []string
	mock.OnSend(func(in pty.MockInput) {
		what := in.Text + strings.Join(in.Keys, "")
		got = append(got, what)
		switch what {
		case "@src/my":
			mock.SetScreen(openCodeScreen(what, "src/my", "src/my file.go", "src/my file.go.txt"))
		case "@deploy":
			mock.SetScreen(openCodeScreen(what, "@deploy-all  Everything   skill", "@deploy  Ship it   skill"))
		case "tab":
			mock.SetScreen(openCodeScreen("picked"))
		case "enter":
			mock.SetScreen(openCodeScreen(""))
		default:
			mock.SetScreen(openCodeScreen(what, "readme.md"))
		}
	})
	b := New(Config{KeyGroupPause: 2 * time.Millisecond})
	t.Cleanup(func() { _ = b.Close() })
	sent, _ := b.typeMessage(mock, core.AgentOpenCode, outMessage{text: "read @src/my file.go, ask @nobody and @deploy"}, func() {})
	want := "read |@src/my|down|tab|, ask |@nobody| and |@deploy|down|tab|enter"
	if !sent || strings.Join(got, "|") != want {
		t.Errorf("sent %v, typed %q\nwant %q", sent, strings.Join(got, "|"), want)
	}
}

// The first Enter only completes a command of the user's own.
func TestOpenCodeCommandIsEnteredAgain(t *testing.T) {
	t.Parallel()
	for _, own := range []bool{true, false} {
		mock := pty.NewMockPTY(core.AgentOpenCode, 80, 16)
		mock.SetScreen(openCodeScreen(""))
		enters := 0
		mock.OnSend(func(in pty.MockInput) {
			if in.Kind != pty.MockInputKeys {
				mock.SetScreen(openCodeScreen(in.Text, in.Text+"  Say hello"))
			} else if enters++; own && enters == 1 {
				mock.SetScreen(openCodeScreen("/greet"))
			} else {
				mock.SetScreen(openCodeScreen(""))
			}
		})
		b := New(Config{KeyGroupPause: time.Millisecond})
		sent, _ := b.typeMessage(mock, core.AgentOpenCode, outMessage{text: "/greet"}, func() {})
		_ = b.Close()
		if want := map[bool]int{true: 2, false: 1}[own]; !sent || enters != want {
			t.Errorf("own %v: sent %v with %d Enters, want %d", own, sent, enters, want)
		}
	}
}

// What the CLI logs settles the message it was sent as.
func TestEchoOfASkillOrCommand(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tc := range []struct {
		agent core.AgentKind
		sent  string
		items []core.ChatItem
		left  int
	}{
		{core.AgentPi, "/skill:deploy now", []core.ChatItem{{ID: "a:skill", Kind: core.ItemNotice, Command: "input", Text: "/skill:deploy", Time: now}, {ID: "a", Kind: core.ItemUser, Text: "now", Time: now}}, 0},
		{core.AgentOpenCode, "/greet", []core.ChatItem{{ID: "a", Kind: core.ItemUser, Text: "Say hello", Time: now}}, 0},
		{core.AgentOpenCode, "/greet", []core.ChatItem{{ID: "a", Kind: core.ItemUser, Text: "before", Time: now.Add(-5 * time.Second)}}, 1},
		{core.AgentOpenCode, "hello", []core.ChatItem{{ID: "a", Kind: core.ItemUser, Text: "Say hello", Time: now}}, 0},
		{core.AgentOpenCode, "hey", []core.ChatItem{{ID: "a", Kind: core.ItemUser, Text: "Say hello", Time: now}}, 1},
	} {
		st := &sessionState{}
		st.session.Agent = tc.agent
		st.live.echoes = []core.ChatItem{{ID: "e", Kind: core.ItemUser, Text: tc.sent, Time: now}}
		st.dropEchoes(tc.items)
		if len(st.live.echoes) != tc.left {
			t.Errorf("%s %q after %q: %d left, want %d", tc.agent, tc.sent, tc.items[0].Text, len(st.live.echoes), tc.left)
		}
	}
}

package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"alma-herdr/catalog"
	"alma-herdr/core"
	"alma-herdr/transcript"
)

// TestNamesReachInstalledCLI sends what the composer writes for files, skills and
// subagents to the CLIs of this computer, and looks at what the model is asked.
// It is TestConversationWithInstalledCLI's kind: folders of their own, no login.
func TestNamesReachInstalledCLI(t *testing.T) {
	if os.Getenv("ALMA_HERDR_TEST_CLI") == "" {
		t.Skip("set ALMA_HERDR_TEST_CLI=1 to test with the installed CLIs")
	}
	const key = "sk-ant-test-0123456789abcdefghijklmnopqrstuvwxyz"
	const alpha, spaced, skill = "package probealpha", "package probespaced", "THE SKILL ITSELF"
	type message struct{ text, reaches string }
	for _, tc := range []struct {
		agent core.AgentKind
		args  []string
		env   []string
		says  func(file, spacedFile, skill string) []message
	}{
		{core.AgentClaude, nil, nil, func(file, spacedFile, skill1 string) []message {
			return []message{{"first look at " + file, alpha}, {"second look at " + spacedFile, spaced}, {skill1 + " with third", skill}, {"/greet fourth", "Say hi fourth"},
				{"fifth ask " + catalog.SubagentText("claude", "helper"), "fifth ask"}}
		}},
		{core.AgentCodex, nil, nil, func(file, spacedFile, skill1 string) []message {
			return []message{{"first look at " + file, "first look at src/alpha.go"}, {"second look at " + spacedFile, `second look at "src/my file.go"`}, {"third use " + skill1, skill}}
		}},
		{core.AgentOpenCode, []string{"--standalone"}, nil, func(file, spacedFile, skill1 string) []message {
			return []message{{"first look at " + file, alpha}, {"second look at " + spacedFile + " and tell", spaced}, {"third use " + skill1, skill}, {"/greet", "Say hi"},
				{"/greet fourth", "Say hi fourth"}, {"fifth: @nothing here", "fifth: @nothing here"}, {"sixth\nis\nlong\nenough " + file + " " + spacedFile, "sixth\nis\nlong\nenough"}}
		}},
		{core.AgentOmp, []string{"--no-extensions", "--model", "fk/fake"}, nil, func(file, spacedFile, skill1 string) []message {
			return []message{{"first look at " + file, alpha}, {"second look at " + spacedFile, spaced}, {"third use " + skill1, skill}, {skill1 + " fourth", "fourth"}}
		}},
		{core.AgentPi, []string{"--approve", "--model", "fk/fake"}, nil, func(file, spacedFile, skill1 string) []message {
			return []message{{"first look at " + file, "first look at @src/alpha.go"}, {"second look at " + spacedFile, "second look at @"}, {skill1 + " third", skill}, {skill1, skill}}
		}},
	} {
		t.Run(string(tc.agent), func(t *testing.T) {
			t.Parallel()
			if _, err := exec.LookPath(string(tc.agent)); err != nil {
				t.Skip(err)
			}
			home := cliHome(t)
			service := newModels(t)
			cwd := filepath.Join(home, "proj")
			models := `{"providers":{"fk":{"baseUrl":"` + service.URL + `/v1","apiKey":"x","api":"openai-completions","models":[{"id":"fake","name":"fake","contextWindow":200000,"maxTokens":4096,` +
				`"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0},"input":["text"],"reasoning":false}]}}}`
			skillFile := "---\nname: probe-skill\ndescription: Only when asked for\n---\n" + skill
			for path, text := range map[string]string{
				".claude/.claude.json": `{"hasCompletedOnboarding":true,"theme":"dark","customApiKeyResponses":{"approved":["` + key[len(key)-20:] + `"],"rejected":[]}}`,
				".codex/config.toml": "model = \"gpt-5.4\"\nmodel_provider = \"test\"\ncheck_for_update_on_startup = false\n[model_providers.test]\nname = \"test\"\nwire_api = \"responses\"\nenv_key = \"ANTHROPIC_API_KEY\"\nbase_url = \"" +
					service.URL + "/v1\"\n",
				".config/opencode/opencode.json":           `{"model":"fk/fake","providers":{"fk":{"name":"fk","package":"aisdk:@ai-sdk/openai-compatible","settings":{"apiKey":"x","baseURL":"` + service.URL + `/v1"},"models":{"fake":{"name":"fake"}}}}}`,
				".pi/agent/models.json":                    models,
				".omp/agent/models.json":                   models,
				".omp/agent/config.yml":                    "setupVersion: 3\n",
				"proj/src/alpha.go":                        alpha + "\n",
				"proj/src/my file.go":                      spaced + "\n",
				"proj/.claude/commands/greet.md":           "Say hi $ARGUMENTS",
				"proj/.claude/agents/helper.md":            "---\nname: helper\ndescription: Helps\n---\nHelp",
				"proj/.opencode/command/greet.md":          "---\ndescription: Say hello\n---\nSay hi $ARGUMENTS",
				"proj/.claude/skills/probe-skill/SKILL.md": skillFile,
				"proj/.agents/skills/probe-skill/SKILL.md": skillFile,
				"proj/.git/HEAD":                           "ref: refs/heads/main\n",
			} {
				path = filepath.Join(home, filepath.FromSlash(path))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			b := New(Config{DiscoverOptions: transcript.DiscoverOptions{HomeDir: home}, PollInterval: 100 * time.Millisecond, KeyGroupPause: -1, SettleDelay: -1})
			if err := b.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			defer func() {
				for _, s := range b.Sessions() {
					_ = b.sessions[s.ID].driver.Close()
				}
				_ = b.Close()
			}()
			ctx := context.Background()
			sess, err := b.CreateSession(ctx, core.LaunchSpec{Agent: tc.agent, Cwd: cwd, InitialPrompt: "hello there, model", Args: tc.args, Env: append([]string{
				"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
				"XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"), "XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
				"CLAUDE_CONFIG_DIR=" + filepath.Join(home, ".claude"), "CODEX_HOME=" + filepath.Join(home, ".codex"), "PI_CODING_AGENT_DIR=" + filepath.Join(home, "."+string(tc.agent), "agent"),
				"ANTHROPIC_BASE_URL=" + service.URL, "ANTHROPIC_API_KEY=" + key, "ANTHROPIC_AUTH_TOKEN=", "DISABLE_AUTOUPDATER=1",
				"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "NO_PROXY=127.0.0.1",
			}, tc.env...)})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if t.Failed() {
					t.Logf("the chat:\n%s\nthe screen:\n%s", texts(b.ChatPage(sess.ID, 0)), strings.Join(b.Terminal(sess.ID).Lines, "\n"))
				}
			}()
			asked := ""
			answered := func(reaches string, from int) {
				t.Helper()
				waitFor(t, "the model to get "+reaches, func() bool {
					now, _ := b.Session(sess.ID)
					if p := now.PendingPrompt; p != nil && fmt.Sprint(p.Options) != asked {
						asked = fmt.Sprint(p.Options)
						if yes := slices.IndexFunc(p.Options, func(o core.PromptOption) bool {
							return strings.HasPrefix(o.Label, "Yes") || strings.HasPrefix(o.Label, "Trust")
						}); yes >= 0 {
							if err := b.AnswerPrompt(ctx, sess.ID, core.PromptAnswer{OptionIndex: yes}); err != nil {
								t.Fatal(err)
							}
						}
					}
					return service.gotSince(from, reaches)
				})
				waitFor(t, "the end of the turn of "+reaches, func() bool {
					now, _ := b.Session(sess.ID)
					return now.Status != core.StatusWorking && now.PendingPrompt == nil
				})
			}
			answered("hello there, model", 0)
			name, _ := catalog.SkillText(string(tc.agent), "probe-skill")
			for _, m := range tc.says(catalog.FileText(string(tc.agent), "src/alpha.go"), catalog.FileText(string(tc.agent), "src/my file.go"), name) {
				from := service.count()
				if err := b.SendMessage(ctx, sess.ID, m.text); err != nil {
					t.Fatalf("%q: %v", m.text, err)
				}
				answered(m.reaches, from)
				waitFor(t, "one "+m.text+" in the chat", func() bool {
					b.mu.RLock()
					defer b.mu.RUnlock()
					return len(b.sessions[sess.ID].live.echoes) == 0
				})
			}
			t.Logf("the chat:\n%s", texts(b.ChatPage(sess.ID, 0)))
		})
	}
}

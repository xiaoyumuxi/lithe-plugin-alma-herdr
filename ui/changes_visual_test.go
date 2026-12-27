//go:build darwin && vivahead

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

func TestCaptureChanges(t *testing.T) {
	dir := os.Getenv("HERDR_SCREENSHOT_DIR")
	if dir == "" {
		t.Skip("set HERDR_SCREENSHOT_DIR to capture PNG screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const cwd = "/workspace/Application Support/relay/worktrees/retry-backoff/services/transport"
	const path = cwd + "/client/retry.go"
	file := "[retry.go](file://" + strings.ReplaceAll(path, " ", "%20") + ")"
	const start = "package client\n\nimport (\n\t\"context\"\n\t\"time\"\n)\n\nconst maxDelay = 30 * time.Second\n\nfunc retryDelay(attempt int) time.Duration {\n"
	const end = "}\n\nfunc wait(ctx context.Context, delay time.Duration) {\n\tselect {\n\tcase <-ctx.Done():\n\tcase <-time.After(delay):\n\t}\n}\n"
	for _, tc := range []struct {
		name  string
		mode  theme.Mode
		width int
	}{
		{"light", theme.ModeLight, 1150}, {"dark", theme.ModeDark, 1150}, {"narrow", theme.ModeLight, 665},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request, answer := "Limit retry delays to 30 seconds", "Capped the backoff in "+file+". `retry_test.go` passes.\n\nPR https://github.com/1lck/Lithe-IDEA/pull/3514 · [Timer docs](https://pkg.go.dev/time#Timer)"
			if tc.mode == theme.ModeLight {
				i18n.Use(i18n.Chinese)
				defer i18n.Use(i18n.English)
				request, answer = "把重试间隔的上限设为 30 秒", "已在 "+file+" 中限制重试间隔，`retry_test.go` 测试通过。\n\n已提交 https://github.com/1lck/Lithe-IDEA/pull/3514 · [定时器文档](https://pkg.go.dev/time#Timer)"
			}
			if tc.name == "dark" {
				answer += "\n\nCompare [retry.go](client/retry.go) with [retry.go](server/retry.go)."
			}
			backend := &scriptedBackend{DemoStore: NewDemoStore(), guard: -1,
				session: core.Session{ID: "s1", WorkspaceID: "ws", Cwd: cwd, Title: "Relay backoff", Agent: core.AgentClaude, Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true},
				items: []core.ChatItem{
					at("u1", core.ItemUser, 0, request),
					call("t1", 2, "Write", "client/retry_test.go", map[string]any{"content": "package client\n\nimport \"testing\"\n\nfunc TestRetry(t *testing.T) {\n\tif retryDelay(8) > maxDelay {\n\t\tt.Fatal(\"delay exceeds limit\")\n\t}\n}\n"}),
					call("t2", 3, "Edit", path, map[string]any{"file_path": path, "old_string": start + "\treturn time.Second << attempt\n" + end, "new_string": start + "\tif attempt >= 5 {\n\t\treturn maxDelay\n\t}\n\treturn time.Second << attempt\n" + end}),
					call("t3", 4, "Edit", "README.md", map[string]any{"file_path": "README.md", "old_string": "Retry every second.", "new_string": "Retry with exponential backoff, up to 30 seconds."}),
					at("a1", core.ItemAssistant, 8, answer),
				},
			}
			a := New(Options{Backend: backend, Mode: tc.mode, Width: tc.width, Height: 820, Title: "alma-herdr", PromptGuard: -1})
			defer a.Close()
			a.pane("s1").folds["changes:a1"] = true
			a.pane("s1").folds["changes:a1/"+path] = true
			s, err := headless.Open(a.Config(), nil, headless.Options{Scale: 2})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			settle(t, s)
			if err := s.Screenshot(filepath.Join(dir, tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			if tc.name == "light" {
				md := a.pane("s1").markdown["a1"]
				x, y := caretPoint(t, md, strings.Index(md.state.PlainText(), "retry.go")+2)
				if err := s.Move(x, y); err != nil {
					t.Fatal(err)
				}
				settle(t, s)
				if err := s.Advance(time.Second); err != nil {
					t.Fatal(err)
				}
				settle(t, s)
				if err := s.Screenshot(filepath.Join(dir, "hover.png")); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

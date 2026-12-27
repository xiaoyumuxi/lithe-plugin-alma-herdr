//go:build darwin && vivahead

package ui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// TestCaptureTranslationScreenshots renders the AI translation in bilingual and replace modes.
func TestCaptureTranslationScreenshots(t *testing.T) {
	dir := os.Getenv("HERDR_SCREENSHOT_DIR")
	if dir == "" {
		t.Skip("set HERDR_SCREENSHOT_DIR to capture PNG screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	i18n.Use(i18n.Chinese)
	defer i18n.Use(i18n.English)

	translations := map[string]string{
		"Inspecting the retry loop in client.go before editing.":                                                     "先检查 client.go 里的重试循环，再动手修改。",
		"Found it: the client handles `close` by clearing its state, and nothing ever opens a new socket. The plan:": "找到了：客户端在 `close` 时只清空状态，从来不会重新打开连接。计划如下：",
		"- `reconnect()` retries with capped exponential backoff — 1s doubling up to 30s, with jitter":               "- `reconnect()` 用有上限的指数退避重试：从 1 秒翻倍到 30 秒，带随机抖动",
		"- a socket that opens resets the delay":                                                                     "- 连接成功后重置等待时间",
		"- `close()` called by the app still stops for good":                                                         "- 应用调用 `close()` 时仍然彻底停止",
		"The retry loop now uses **exponential backoff** and keeps the existing tests green.":                        "重试循环现在使用**指数退避**，现有测试全部通过。",
	}
	translate := func(_ context.Context, _ string, prompt string) (string, error) {
		var blocks []string
		if err := json.Unmarshal([]byte(prompt), &blocks); err != nil {
			return "", err
		}
		out := make([]string, len(blocks))
		for i, block := range blocks {
			if translated, ok := translations[block]; ok {
				out[i] = translated
			} else {
				out[i] = block
			}
		}
		data, err := json.Marshal(out)
		return string(data), err
	}

	for _, tc := range []struct {
		name  string
		mode  theme.Mode
		style string
	}{
		{"translation-bilingual-light.png", theme.ModeLight, translateBilingual},
		{"translation-bilingual-dark.png", theme.ModeDark, translateBilingual},
		{"translation-replace-light.png", theme.ModeLight, translateTranslation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &scriptedBackend{
				DemoStore: NewDemoStore(),
				session: core.Session{
					ID: "s1", WorkspaceID: "ws", Title: "Relay backoff", Agent: core.AgentClaude,
					Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true,
				},
				items: []core.ChatItem{
					at("u1", core.ItemUser, 0, "Fix the retry loop"),
					at("th1", core.ItemThinking, 2, "Inspecting the retry loop in client.go before editing."),
					at("a1", core.ItemAssistant, 5, "Found it: the client handles `close` by clearing its state, and nothing ever opens a new socket. The plan:\n\n"+
						"- `reconnect()` retries with capped exponential backoff — 1s doubling up to 30s, with jitter\n"+
						"- a socket that opens resets the delay\n"+
						"- `close()` called by the app still stops for good"),
					at("a2", core.ItemAssistant, 20, "The retry loop now uses **exponential backoff** and keeps the existing tests green."),
				},
				guard: -1,
			}
			app := New(Options{
				Backend: backend, Mode: tc.mode, Width: 1240, Height: 780, Title: "alma-herdr",
				PromptGuard: -1, Translate: translate,
			})
			defer app.Close()
			app.pane("s1").folds["think:th1"] = true
			app.setTranslateMode(tc.style)
			sess, err := headless.Open(app.Config(), nil, headless.Options{Scale: 2})
			if err != nil {
				t.Fatalf("headless.Open: %v", err)
			}
			defer sess.Close()
			if err := sess.WaitFor(func(snapshot vapp.Snapshot) bool {
				thought, reply := false, false
				for _, label := range snapshot.Labels {
					thought = thought || strings.Contains(label.Value, "先检查 client.go")
					reply = reply || strings.Contains(label.Value, "指数退避")
				}
				return thought && reply
			}, 5*time.Second); err != nil {
				t.Fatalf("translation did not appear: %v; texts=%q", err, sess.Texts())
			}
			if err := sess.Rest(); err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(dir, tc.name)
			if err := sess.Screenshot(out); err != nil {
				t.Fatalf("Screenshot: %v", err)
			}
			t.Logf("captured %s", out)
		})
	}
}

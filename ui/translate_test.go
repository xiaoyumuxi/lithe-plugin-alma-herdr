package ui

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

func TestTranslationBlocksSkipCodeAndKeepMarkdown(t *testing.T) {
	source := "The total is summed in float64.\n\n```go\nsum := 0.0\n```\n\n- Read cart.go\n- Run go test\n\n## Result\nDone."
	blocks := splitTranslationBlocks(source)
	for i := range blocks {
		blocks[i].Key = translationCacheKey("zh-Hans", blocks[i].Text)
	}
	var texts []string
	for _, block := range blocks {
		texts = append(texts, block.Text)
	}
	want := []string{"The total is summed in float64.", "- Read cart.go", "- Run go test", "## Result", "Done."}
	if !slices.Equal(texts, want) {
		t.Fatalf("blocks = %v, want %v", texts, want)
	}
	lines := strings.Split(source, "\n")
	got := replaceTranslationBlocks(lines, blocks, map[string]string{
		translationCacheKey("zh-Hans", "The total is summed in float64."): "总数先用 float64 求和。",
	})
	if !strings.Contains(got, "总数先用 float64 求和。") || !strings.Contains(got, "```go\nsum := 0.0\n```") {
		t.Fatalf("replace = %q", got)
	}
}

func TestTranslationSkipsBlocksAlreadyInTheTargetLanguage(t *testing.T) {
	for _, tc := range []struct {
		text, target string
		want         bool
	}{
		{"The total is summed in float64 before rounding.", "zh-Hans", true},
		{"总数在舍入前用 float64 求和。", "zh-Hans", false},
		{"The total is summed in float64.", "en", false},
		{"```go\nsum := 0.0\n```", "zh-Hans", false},
		{"go test ./...", "zh-Hans", false},
	} {
		if got := translationShouldAsk(tc.text, tc.target); got != tc.want {
			t.Errorf("translationShouldAsk(%q, %s) = %v, want %v", tc.text, tc.target, got, tc.want)
		}
	}
}

func TestParseTranslationAnswer(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		count int
		want  []string
	}{
		{`["一","二"]`, 2, []string{"一", "二"}},
		{"```json\n[\"一\"]\n```", 1, []string{"一"}},
		{`Here: ["一"] done`, 1, []string{"一"}},
		{"一", 1, []string{"一"}},
	} {
		got, err := parseTranslationAnswer(tc.raw, tc.count)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("parseTranslationAnswer(%q, %d) = %v, %v; want %v", tc.raw, tc.count, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		raw   string
		count int
	}{
		{`["一"]`, 2}, {`[1]`, 1}, {``, 1},
	} {
		if got, err := parseTranslationAnswer(tc.raw, tc.count); err == nil {
			t.Errorf("parseTranslationAnswer(%q, %d) = %v, want an error", tc.raw, tc.count, got)
		}
	}
}

func TestTranslationButtonCyclesModes(t *testing.T) {
	i18n.Use(i18n.Chinese)
	defer i18n.Use(i18n.English)
	a, sess := openTestSession(t, Options{
		Mode: theme.ModeLight,
		Translate: func(context.Context, string, string) (string, error) {
			return "[]", nil
		},
	})
	for _, want := range []string{translateBilingual, translateTranslation, translateOriginal} {
		click(t, sess, "AI 翻译："+translateModeLabel(a.prefs.translateMode()))
		if got := a.prefs.translateMode(); got != want {
			t.Fatalf("mode after click = %q, want %q", got, want)
		}
	}
}

func TestNextTranslateModeCycles(t *testing.T) {
	if got := nextTranslateMode(translateOriginal); got != translateBilingual {
		t.Fatalf("from off = %q, want bilingual", got)
	}
	if got := nextTranslateMode(translateBilingual); got != translateTranslation {
		t.Fatalf("from bilingual = %q, want translation", got)
	}
	if got := nextTranslateMode(translateTranslation); got != translateOriginal {
		t.Fatalf("from translation = %q, want off", got)
	}
}

// A scripted conversation whose thinking and reply are translated in bilingual and replace modes.
func TestTranslationShowsInBilingualAndReplaceModes(t *testing.T) {
	i18n.Use(i18n.Chinese)
	defer i18n.Use(i18n.English)
	var mu sync.Mutex
	var sent [][]string
	translate := func(_ context.Context, _ string, prompt string) (string, error) {
		var blocks []string
		if err := json.Unmarshal([]byte(prompt), &blocks); err != nil {
			return "", err
		}
		mu.Lock()
		sent = append(sent, slices.Clone(blocks))
		mu.Unlock()
		out := make([]string, len(blocks))
		for i, block := range blocks {
			switch {
			case block == "Inspecting the retry loop in client.go before editing.":
				out[i] = "先检查 client.go 里的重试循环，再动手修改。"
			case strings.HasPrefix(block, "The retry loop now uses"):
				out[i] = "重试循环现在使用**指数退避**："
			case block == "Tests pass.":
				out[i] = "测试通过。"
			default:
				out[i] = block
			}
		}
		data, err := json.Marshal(out)
		return string(data), err
	}
	b := &scriptedBackend{
		DemoStore: NewDemoStore(),
		session: core.Session{
			ID: "s1", WorkspaceID: "ws", Title: "A conversation", Agent: core.AgentClaude,
			Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true,
		},
		items: []core.ChatItem{
			at("u1", core.ItemUser, 0, "Fix the retry loop"),
			at("th1", core.ItemThinking, 2, "Inspecting the retry loop in client.go before editing."),
			at("a1", core.ItemAssistant, 5, "The retry loop now uses **exponential backoff**:\n\n```go\nfunc backoff() {}\n```\n\nTests pass."),
		},
		guard: -1,
	}
	app, sess := openTestSession(t, Options{Backend: b, Mode: theme.ModeLight, PromptGuard: -1, Translate: translate})
	app.pane("s1").folds["think:th1"] = true
	app.setTranslateMode(translateBilingual)
	settle(t, sess)
	await(t, sess, "bilingual translation", func() bool {
		return sess.HasText("先检查 client.go 里的重试循环") && sess.HasText("测试通过。")
	})
	if !sess.HasText("Inspecting the retry loop") || !sess.HasText("The retry loop now uses") {
		t.Fatal("bilingual mode did not keep the originals")
	}
	mu.Lock()
	for _, batch := range sent {
		for _, block := range batch {
			if strings.Contains(block, "func backoff") {
				t.Errorf("a code block was sent for translation: %q", block)
			}
		}
	}
	mu.Unlock()

	app.setTranslateMode(translateTranslation)
	settle(t, sess)
	await(t, sess, "replace translation", func() bool { return sess.HasText("重试循环现在使用") })
	if sess.HasText("The retry loop now uses") {
		t.Fatal("replace mode still shows the original reply")
	}

	// Turning translation off shows the originals again.
	app.setTranslateMode(translateOriginal)
	settle(t, sess)
	if !sess.HasText("The retry loop now uses") {
		t.Fatal("turning translation off did not restore the original")
	}
}

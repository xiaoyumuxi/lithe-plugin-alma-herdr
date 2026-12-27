package ui

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/theme"
)

func TestTurnShowsEditBeforeUnchangedLines(t *testing.T) {
	const path = "client/retry.go"
	prefix := strings.Repeat("// unchanged\n", 400) + "\nfunc retry() int {\n"
	edit := call("edit", 1, "Edit", path, map[string]any{
		"file_path": path, "old_string": prefix + "    return 1\n}\n", "new_string": prefix + "    return 2\n}\n",
	})
	files := addChanges(nil, edit.Tool)
	if len(files) != 1 || files[0].add != 1 || files[0].del != 1 {
		t.Fatal("a single replacement should count as +1 -1 even in a long file")
	}
	backend := &scriptedBackend{
		DemoStore: NewDemoStore(), guard: -1,
		session: core.Session{ID: "s1", WorkspaceID: "ws", Agent: core.AgentClaude, Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true},
		items:   []core.ChatItem{at("user", core.ItemUser, 0, "Fix retry"), edit, at("reply", core.ItemAssistant, 2, "Done")},
	}
	_, sess := openTestSession(t, Options{Backend: backend, Mode: theme.ModeLight, PromptGuard: -1})
	settle(t, sess)
	for _, label := range []string{"Changed files", path} {
		if err := sess.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
		settle(t, sess)
	}
	if sess.HasText("// unchanged") || !sess.HasText("return 1") || !sess.HasText("return 2") {
		t.Fatalf("expected the replacement in the preview, got %q", sess.Texts())
	}
	if err := sess.ClickLabel("Show all 405 lines"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if !sess.HasText("// unchanged") {
		t.Fatal("full context missing after expansion")
	}
}

func TestReplyShowsGitHubReference(t *testing.T) {
	const dest = "https://github.com/1lck/Lithe-IDEA/pull/3514?diff=split#discussion"
	_, sess, md := openMarkdown(t, "PR "+dest+" · [Docs](https://example.org/docs)")
	const label = "1lck/Lithe-IDEA#3514"
	at := strings.Index(md.state.PlainText(), label)
	if at < 0 || md.state.Link(0) != dest || !sess.HasText("Docs") {
		t.Fatalf("expected short GitHub label and original target, got %q", sess.Texts())
	}
	x, y := caretPoint(t, md, at+2)
	if err := sess.Click(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if opened, ok := sess.Driver().LastOpenedURL(); !ok || opened != dest {
		t.Fatalf("clicked GitHub link opened %q, want %q", opened, dest)
	}
}

func TestClickChangedFileOpensWithoutTogglingDiff(t *testing.T) {
	cwd := t.TempDir()
	const path = "client/retry.go"
	target := filepath.Join(cwd, path)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("package client"), 0o644); err != nil {
		t.Fatal(err)
	}
	edit := call("edit", 1, "Edit", path, map[string]any{
		"file_path": path, "old_string": "package old", "new_string": "package client",
	})
	backend := &scriptedBackend{DemoStore: NewDemoStore(), guard: -1,
		session: core.Session{ID: "s1", Cwd: cwd, WorkspaceID: "ws", Agent: core.AgentClaude, Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true},
		items:   []core.ChatItem{at("user", core.ItemUser, 0, "Fix retry"), edit, at("reply", core.ItemAssistant, 2, "Done")},
	}
	for _, tc := range []struct {
		name     string
		clicks   []string
		expanded bool
	}{
		{"name", []string{"Changed files", "Open retry.go"}, false},
		{"expanded path", []string{"Changed files", path, "Open " + path}, true},
		{"tool summary", []string{"Edited 1 file", "Open " + path}, false},
		{"tool detail", []string{"Edited 1 file", "Edit " + path, "Open " + path}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, sess := openTestSession(t, Options{Backend: backend, Mode: theme.ModeLight, PromptGuard: -1})
			settle(t, sess)
			for _, label := range tc.clicks {
				if err := sess.ClickLabel(label); err != nil {
					t.Fatal(err)
				}
				settle(t, sess)
			}
			if got, ok := sess.Driver().LastOpenedPath(); !ok || got != target {
				t.Fatalf("opened %q, want %q", got, target)
			}
			if sess.HasText("package old") != tc.expanded {
				t.Fatal("opening a file toggled its diff")
			}
		})
	}
}

func TestMarkdownLocalFileLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Application Support", "ui", "composer_model.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package ui"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/")}).String()
	a, sess, md := openMarkdown(t, "Read ["+dest+"]("+dest+"#L12) and [the source]("+dest+").")
	plain := md.state.PlainText()
	if !strings.Contains(plain, "Read composer_model.go and the source.") {
		t.Fatalf("unexpected file labels %q", plain)
	}
	x, y := caretPoint(t, md, strings.Index(plain, "model"))
	if err := sess.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := sess.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if hint := a.chatPage.HoveredText().Text; hint != path+"#L12" {
		t.Fatalf("hovering the file showed %q, want %q", hint, path+"#L12")
	}
	if err := sess.Click(x, y); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if opened, ok := sess.Driver().LastOpenedPath(); !ok || opened != path {
		t.Fatalf("opened %q, want %q", opened, path)
	}
}

func TestDiffPreviewKeepsSeparateEditsAndChangedBlankLines(t *testing.T) {
	lines := computeLineDiff("start\r\nold\r\nnear\r\ncenter\r\nnext\r\nend\r\n", "start\nnew\nnear\ncenter\nnext\n\nend\n")
	preview, hidden := diffPreview(lines)
	var got []string
	for _, line := range preview {
		got = append(got, string(line.op)+line.text)
	}
	if !hidden || strings.Join(got, "|") != " start|-old|+new| near| …| next|+| end" {
		t.Fatalf("unexpected compact diff %q, hidden=%v", got, hidden)
	}
	if last := lines[len(lines)-1]; last.oldLine != 6 || last.newLine != 7 {
		t.Fatalf("wrong line numbers after insertion: %+v", last)
	}
}

func TestMarkdownFileNamesDisambiguateAndKeepCode(t *testing.T) {
	cwd := t.TempDir()
	items := []core.ChatItem{at("user", core.ItemUser, 0, "Update models")}
	for i, path := range []string{"prompt/model.go", "runtime/model.go", "client/retry.go"} {
		items = append(items, call(path, i+1, "Write", path, map[string]any{"content": "package client"}))
	}
	const message = "[model.go](prompt/model.go) and \x60runtime/model.go\x60, \x60retry.go\x60.\n\n" +
		"\x60model.go\x60 \x60[code](client/retry.go)\x60\n\n~~~\n[example](client/retry.go)\n~~~"
	backend := &scriptedBackend{DemoStore: NewDemoStore(), guard: -1,
		session: core.Session{ID: "s1", Cwd: cwd, WorkspaceID: "ws", Agent: core.AgentClaude, Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true},
		items:   append(items, at("reply", core.ItemAssistant, 5, message)),
	}
	a, sess := openTestSession(t, Options{Backend: backend, Mode: theme.ModeLight, PromptGuard: -1})
	settle(t, sess)
	md := a.pane("s1").markdown["reply"]
	plain := filepath.ToSlash(md.state.PlainText())
	for _, want := range []string{"prompt/model.go and runtime/model.go, retry.go.", "[code](client/retry.go)", "[example](client/retry.go)"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("missing %q in %q", want, plain)
		}
	}
	if len(md.files) != 3 || md.files[md.state.Link(2)].path != filepath.Join(cwd, "client", "retry.go") {
		t.Fatalf("unexpected file references %v", md.files)
	}
}

func TestMarkdownOnlyRewritesLocalFileTargets(t *testing.T) {
	const source = "![pic](client/photo.png) [site](https://file.invalid/0) [remote](file://server/file.go) [js](javascript:alert)"
	if got, links := prepareFileLinks(source, t.TempDir(), nil); got != source || len(links) != 0 {
		t.Fatalf("unexpected rewrite %q, %v", got, links)
	}
}

func TestMarkdownKeepsLabelsCodeAndOtherHosts(t *testing.T) {
	const issue = "https://github.com/org/repo/issues/42"
	const other = "https://github.com.example.org/org/repo/pull/42"
	_, _, md := openMarkdown(t, "[Fix details]("+issue+") "+other+" "+"`"+issue+"`")
	plain := md.state.PlainText()
	if !strings.Contains(plain, "Fix details") || !strings.Contains(plain, other) || !strings.Contains(plain, issue) || strings.Contains(plain, "repo#42") {
		t.Fatalf("labels or code changed in %q", plain)
	}
}

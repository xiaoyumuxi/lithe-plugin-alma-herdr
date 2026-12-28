package transcript

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"alma-herdr/core"
)

// What a CLI wrote is read the same at once and line by line, as it is written.
func readBothWays(t *testing.T, parser Parser, fixture string) []core.ChatItem {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), fixture)
	live := NewReader(parser, path)
	var merged []core.ChatItem
	for i, line := range bytes.SplitAfter(data, []byte("\n")) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write(line)
		_ = f.Close()
		read := live.Tail
		if i == 3 { // opened in the middle, and followed from there
			merged, read = nil, func() (*Page, error) { return live.ReadInitial(400) }
		}
		got, err := read()
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range got.Items {
			if at := slices.IndexFunc(merged, func(have core.ChatItem) bool { return have.ID == it.ID }); at >= 0 {
				merged[at] = it
			} else {
				merged = append(merged, it)
			}
		}
	}
	page, err := NewReader(parser, path).ReadInitial(400)
	if err != nil {
		t.Fatal(err)
	}
	said := func(items []core.ChatItem) (out []string) {
		for _, it := range items {
			s := string(it.Kind) + ": " + it.Text + "|" + it.Summary
			if it.Tool != nil {
				s += it.Tool.Result
			}
			out = append(out, s)
		}
		return out
	}
	if a, b := said(merged), said(page.Items); !slices.Equal(a, b) {
		t.Errorf("followed: %q\nat once: %q", a, b)
	}
	return page.Items
}

// The summary Codex writes for itself is inside the marker, and no reply.
func TestCodexCompactionSummary(t *testing.T) {
	var got []string
	for _, it := range readBothWays(t, &CodexParser{}, "codex-compacted.jsonl") {
		if it.Kind != core.ItemTool {
			got = append(got, string(it.Kind)+": "+it.Text+"|"+it.Summary)
		}
	}
	want := []string{
		"user: rename the helper|", "assistant: Renamed it.|",
		"notice: Context compacted|## Handoff summary\n\n- Goal: rename the helper.\n- Done: `a.txt` read.\n- Next: run the tests.",
		"user: run the tests|", "notice: Context compacted|## Handoff summary\n\nThe tests pass.", "assistant: All green.|",
		"notice: Context compacted|", "user: and now?|",
		"notice: Context compacted|A summary nobody wrote down as a reply.", "assistant: Nothing left to do.|",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A command run from a script has its output beside an empty result.
func TestClaudeScriptedOutput(t *testing.T) {
	var got []string
	for _, it := range readBothWays(t, &ClaudeParser{}, "claude-codemode.jsonl") {
		if it.Tool != nil {
			got = append(got, it.Tool.Result)
		}
	}
	want := []string{"✅ Sent /example/report.txt to the user", "ls: /example/none: No such file or directory", "built\n1 warning",
		"from content", "" /* a picture */, "", "" /* one output for two */, "" /* no command */, "", ""}
	if len(got) != len(want)+1 || !slices.Equal(got[:len(want)], want) || len(got[len(want)]) < 3000 {
		t.Errorf("got  %.600q\nwant %q and a long one", got, want)
	}
}

// omp logs a whole skill for the message that asked for it.
func TestOmpSkillPrompt(t *testing.T) {
	line := `{"type":"custom_message","customType":"skill-prompt","content":"[IMPORTANT: User invoked the \"deploy\" skill; follow its instructions.]\n\nTHE BODY\nUser: now","display":true,"details":{"name":"deploy","prompt":"/skill:deploy now","args":"now"},"id":"a","timestamp":"2026-12-28T05:40:28.528Z"}` + "\n"
	items := (&OmpParser{}).ParseLines([]byte(line), &ParseState{})
	if len(items) != 1 || items[0].Kind != core.ItemUser || items[0].Text != "/skill:deploy now" {
		t.Errorf("read as %+v", items)
	}
}

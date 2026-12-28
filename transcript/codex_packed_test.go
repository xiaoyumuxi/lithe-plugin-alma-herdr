package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// pack makes of a rollout what Codex makes of one it packs.
func pack(t *testing.T, path string) {
	t.Helper()
	plain, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+codexPacked, z.EncodeAll(plain, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// A conversation Codex packed is the same one as before, and as after it is
// unpacked again.
func TestPackedCodexRollout(t *testing.T) {
	home, cache := t.TempDir(), t.TempDir()
	was := codexUnpackedDir
	codexUnpackedDir = func() string { return cache }
	t.Cleanup(func() { codexUnpackedDir = was })

	const id = "019a0000-0000-7000-8000-000000000001"
	path := filepath.Join(home, ".codex", "sessions", "2026", "11", "02", "rollout-2026-11-02T10-00-00-"+id+".jsonl")
	lines := []string{`{"timestamp":"2026-11-02T10:00:00Z","type":"session_meta","payload":{"id":"` + id + `","cwd":"/work/app","source":"cli"}}`,
		`{"timestamp":"2026-11-02T10:00:01Z","type":"turn_context","payload":{"cwd":"/work/app","model":"gpt-6"}}`}
	for i := range 3000 {
		lines = append(lines, fmt.Sprintf(`{"timestamp":"2026-11-02T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"question %d %s"}]}}`, i, strings.Repeat("x", 200)))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	plain := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	pack(t, path)

	c := &CodexParser{}
	opts := DiscoverOptions{HomeDir: home}
	found, err := c.Discover(opts)
	if err != nil || len(found) != 1 || found[0].Path != path || found[0].SessionID != id || found[0].Cwd != "/work/app" {
		t.Fatalf("found %+v, %v", found, err)
	}
	if got := c.FindTranscript(id, "", opts); got != path {
		t.Errorf("looked up as %q", got)
	}
	r := NewReader(c, path)
	if settings, err := r.Brief(); err != nil || settings.Model != "gpt-6" {
		t.Errorf("settings %+v, %v", settings, err)
	}
	if made, _ := os.ReadDir(cache); len(made) != 0 {
		t.Errorf("the list alone unpacked %d", len(made))
	}
	page, err := r.ReadInitial(20)
	if err != nil || len(page.Items) == 0 || !page.HasMore || !strings.HasPrefix(page.Items[len(page.Items)-1].Text, "question 2999") {
		t.Fatalf("page %+v, %v", page, err)
	}
	if older, err := r.LoadOlder(20); err != nil || len(older.Items) == 0 {
		t.Errorf("older %+v, %v", older, err)
	}
	if head, err := r.ReadHead(3); err != nil || len(head) < 3 || !strings.HasPrefix(head[0].Text, "question 0") {
		t.Errorf("head %+v, %v", head, err)
	}
	if turns, err := (&Turns{}).Read(r); err != nil || len(turns) != 3000 {
		t.Errorf("%d turns, %v", len(turns), err)
	}
	if next, err := r.Tail(); err != nil || len(next.Items) != 0 {
		t.Errorf("tail %+v, %v", next, err)
	}

	// Resumed: Codex unpacked it and went on in the plain file.
	more := `{"timestamp":"2026-12-02T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"and now?"}]}}` + "\n"
	if err := os.WriteFile(path, []byte(plain+more), 0o600); err != nil {
		t.Fatal(err)
	}
	if next, err := r.Tail(); err != nil || len(next.Items) != 1 || next.Items[0].Text != "and now?" {
		t.Errorf("tail after it was resumed: %+v, %v", next, err)
	}
	if found, _ := c.Discover(opts); len(found) != 1 {
		t.Errorf("listed %d times while both files are there", len(found))
	}
}

func TestUnpackedCopiesAreTidied(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	for i := range codexUnpackedKept + 3 {
		own := filepath.Join(dir, fmt.Sprint(i))
		at := now.Add(-time.Duration(i) * time.Hour)
		if i == 1 {
			at = now.Add(-2 * codexUnpackedFor)
		}
		if err := os.Mkdir(own, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(own, at, at); err != nil {
			t.Fatal(err)
		}
	}
	tidyCodexUnpacked(dir, now)
	left, _ := os.ReadDir(dir)
	if len(left) != codexUnpackedKept || pathExists(filepath.Join(dir, "1")) || !pathExists(filepath.Join(dir, "0")) {
		t.Errorf("left %v", left)
	}
}

package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"alma-herdr/core"
	"alma-herdr/transcript"
)

// A conversation of Claude Desktop is followed but never written to, also when
// Desktop is not running it.
func TestDesktopConversationIsFollowedReadOnly(t *testing.T) {
	home := t.TempDir()
	org := filepath.Join(home, "Library", "Application Support", "Claude", "local-agent-mode-sessions", "a", "o")
	config := filepath.Join(org, "1c32059d", ".claude")
	project := filepath.Join(home, "demo")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	meta, err := json.Marshal(map[string]any{"cliSessionId": "cw-1", "title": "Tidy up", "userSelectedFolders": []string{project}})
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(org, "local_1c32059d-6707.json"), string(meta))
	write(filepath.Join(config, "projects", "session", "cw-1.jsonl"),
		`{"type":"user","uuid":"u1","timestamp":"2027-01-01T10:00:00Z","cwd":"/private/var/empty","message":{"role":"user","content":"hi"}}`+"\n")
	process := filepath.Join(config, "sessions", "1.json")
	write(process, fmt.Sprintf(`{"pid":%d,"sessionId":"cw-1","status":"busy"}`, os.Getpid()))

	b := New(Config{DiscoverOptions: transcript.DiscoverOptions{HomeDir: home}})
	defer b.Close()
	check := func(status core.AgentStatus) {
		t.Helper()
		if err := b.DiscoverNow(); err != nil {
			t.Fatal(err)
		}
		list := b.Sessions()
		if len(list) != 1 {
			t.Fatalf("%d sessions, want 1", len(list))
		}
		s := list[0]
		if s.Origin != transcript.ClaudeDesktop || !s.External || s.Status != status {
			t.Fatalf("origin %q external %v status %q, want %q", s.Origin, s.External, s.Status, status)
		}
		if s.Title != "Tidy up" || s.Cwd != project {
			t.Fatalf("title %q in %q", s.Title, s.Cwd)
		}
		if n := len(b.ChatPage(s.ID, 0).Items); n != 1 {
			t.Fatalf("%d items, want 1", n)
		}
		if err := b.SendMessage(context.Background(), s.ID, "hello"); err != ErrRunningElsewhere {
			t.Fatalf("SendMessage = %v, want ErrRunningElsewhere", err)
		}
		if err := b.Connect(context.Background(), s.ID); err != ErrRunningElsewhere {
			t.Fatalf("Connect = %v, want ErrRunningElsewhere", err)
		}
	}
	check(core.StatusWorking)
	if err := os.Remove(process); err != nil {
		t.Fatal(err)
	}
	check(core.StatusDone)
}

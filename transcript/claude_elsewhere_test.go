package transcript

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func coworkFixture(t *testing.T, home, app, record string, meta map[string]any) string {
	t.Helper()
	org := filepath.Join(home, filepath.FromSlash(app), coworkSessions, "account", "org")
	raw, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(org, "local_"+record+".json"), string(raw))
	// Desktop names the folder by the first part of the ID.
	path := filepath.Join(org, record[:8], ".claude", "projects", "session", meta["cliSessionId"].(string)+".jsonl")
	mustWrite(t, path, `{"type":"user","uuid":"u1","cwd":"/private/var/empty","gitBranch":"HEAD","timestamp":"2027-01-01T10:00:00Z","message":{"role":"user","content":"hi"}}`+"\n")
	return path
}

func TestClaudeConversationsKeptElsewhere(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "work", "demo")
	line := `{"type":"user","uuid":"u1","cwd":"/w","timestamp":"2027-01-01T10:00:00Z","message":{"role":"user","content":"hi"}}` + "\n"
	own := filepath.Join(home, ".claude", "projects", "-w", "own-1.jsonl")
	mustWrite(t, own, line)
	// A copy of the config folder has the same conversation again.
	mustWrite(t, filepath.Join(home, ".claude-backup", "projects", "-w", "own-1.jsonl"), line)
	work := filepath.Join(home, ".claude-work", "projects", "-w", "work-1.jsonl")
	mustWrite(t, work, line)
	named := coworkFixture(t, home, "Library/Application Support/Any Claude Build", "1c32059d-6707-442c", map[string]any{
		"cliSessionId": "cowork-1", "title": " Tidy up ", "userSelectedFolders": []string{project, "/other"}, "isArchived": true,
	})
	packaged := coworkFixture(t, home, "AppData/Local/Packages/Claude_x/LocalCache/Roaming/Claude", "2d32059d-6707-442c", map[string]any{
		"cliSessionId": "cowork-2",
	})
	// The data of an app that is not Claude is not looked into.
	coworkFixture(t, home, "Library/Application Support/Other", "3e32059d-6707-442c", map[string]any{"cliSessionId": "other"})

	p := NewClaudeParser()
	opts := DiscoverOptions{HomeDir: home}
	list, err := p.Discover(opts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]DiscoveredSession{}
	for _, s := range list {
		got[s.Path] = s
	}
	if len(list) != 4 {
		t.Fatalf("found %d conversations, want 4: %+v", len(list), list)
	}
	if s := got[own]; s.Origin != "" || s.Cwd != "/w" {
		t.Errorf("own conversation = %+v", s)
	}
	if s := got[work]; s.Origin != "~/.claude-work" || s.Cwd != "/w" {
		t.Errorf("conversation of another config folder = %+v", s)
	}
	if s := got[named]; s.Origin != ClaudeDesktop || s.Cwd != project || s.Title != "Tidy up" || !s.Archived {
		t.Errorf("Cowork conversation = %+v", s)
	}
	if s := got[packaged]; s.Origin != ClaudeDesktop || s.Cwd != "" || s.Archived {
		t.Errorf("Cowork conversation without a folder = %+v", s)
	}

	// Reading the transcript again keeps the project and the title of the record.
	r := NewReader(p, named)
	settings, err := r.Settings()
	if err != nil || settings.Cwd != project || settings.Title != "Tidy up" || settings.GitBranch != "" {
		t.Errorf("settings = %+v, %v", settings, err)
	}

	opts.Cwd = project
	if list, _ = p.Discover(opts); len(list) != 1 || list[0].Path != named {
		t.Errorf("conversations of the project = %+v", list)
	}
	opts.Cwd, opts.Since = "", time.Now().Add(time.Hour)
	if list, _ = p.Discover(opts); len(list) != 0 {
		t.Errorf("unchanged conversations are listed again: %+v", list)
	}
}

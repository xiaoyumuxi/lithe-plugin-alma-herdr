package runtime

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

func TestGoesOn(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339Nano) }
	goal := func(d time.Duration, rest string) string {
		return fmt.Sprintf(`{"type":"attachment","timestamp":%q,"attachment":{"type":"goal_status","condition":"tests pass"%s}}`, ago(d), rest)
	}
	use := func(d time.Duration, id, name, input string) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"content":[{"type":"tool_use","id":%q,"name":%q,"input":%s}]}}`, ago(d), id, name, input)
	}
	result := func(d time.Duration, id, text string, failed bool) string {
		return fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"content":[{"type":"tool_result","tool_use_id":%q,"is_error":%v,"content":%q}]}}`, ago(d), id, failed, text)
	}
	codex := func(status string) string {
		return fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"thread_goal_updated","goal":{"status":%q}}}`, ago(time.Hour), status)
	}
	mode := func(rest string) string {
		return fmt.Sprintf(`{"type":"mode_change","timestamp":%q,%s}`, ago(time.Hour), rest)
	}
	agy := func(kind, text string) string {
		return fmt.Sprintf(`{"type":%q,"created_at":%q,"content":%q}`, kind, ago(time.Hour), text)
	}
	const made = "Scheduled recurring job ab12 (every 5 minutes)"
	cron := []string{use(time.Hour, "c", "CronCreate", `{}`), result(time.Hour, "c", made, false)}

	for _, c := range []struct {
		name  string
		agent core.AgentKind
		lines []string
		want  bool
	}{
		{"nothing", core.AgentClaude, []string{`{"type":"user"}`, "not json"}, false},
		{"goal", core.AgentClaude, []string{goal(time.Hour, "")}, true},
		{"goal met", core.AgentClaude, []string{goal(2*time.Hour, ""), goal(time.Hour, `,"met":true`)}, false},
		{"goal left behind", core.AgentClaude, []string{goal(8*24*time.Hour, "")}, false},
		{"wakeup", core.AgentClaude, []string{use(5*time.Minute, "w", "ScheduleWakeup", `{"delaySeconds":1200}`)}, true},
		{"wakeup refused", core.AgentClaude, []string{use(5*time.Minute, "w", "ScheduleWakeup", `{"delaySeconds":1200}`), result(5*time.Minute, "w", "no", true)}, false},
		{"wakeup over", core.AgentClaude, []string{use(2*time.Hour, "w", "ScheduleWakeup", `{"delaySeconds":1200}`)}, false},
		{"loop stopped", core.AgentClaude, []string{use(5*time.Minute, "w", "ScheduleWakeup", `{"delaySeconds":1200}`), use(time.Minute, "x", "ScheduleWakeup", `{"stop":true}`)}, false},
		{"cron", core.AgentClaude, cron, true},
		{"cron deleted", core.AgentClaude, append(cron[:2:2], use(time.Minute, "d", "CronDelete", `{"id":"ab12"}`), result(time.Minute, "d", "ok", false)), false},
		{"cron carried on", core.AgentClaude, append(cron[:2:2], fmt.Sprintf(`{"type":"attachment","timestamp":%q,"attachment":{"type":"session_cron_carry","tasks":[]}}`, ago(time.Minute))), false},
		{"codex goal", core.AgentCodex, []string{codex("active")}, true},
		{"codex goal reached", core.AgentCodex, []string{codex("active"), codex("complete")}, false},
		{"omp goal", core.AgentOmp, []string{mode(`"mode":"goal","data":{"goal":{"status":"active"}}`)}, true},
		{"omp goal left", core.AgentOmp, []string{mode(`"mode":"goal"`), mode(`"mode":"default"`)}, false},
		{"agy cron", core.AgentAgy, []string{agy("GENERIC", "task id: t/1\nTask Description: Cron: */5")}, true},
		{"agy cron cancelled", core.AgentAgy, []string{agy("GENERIC", "task id: t/1\nTask Description: Cron: */5"), agy("GENERIC", `Task "t/1" cancelled.`)}, false},
	} {
		path := filepath.Join(t.TempDir(), "s.jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(c.lines, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := goesOn(c.agent, "s", path, now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if !goesOn(core.AgentClaude, "s", filepath.Join(t.TempDir(), "gone.jsonl"), now) {
		t.Error("a transcript that cannot be read counts as having no work")
	}
}

// Codex keeps its goals in a database, which is ahead of the transcript.
func TestCodexGoalInDatabase(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "sessions", "2026", "12", "31", "rollout-x.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "goals_1.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	if _, err := db.Exec(`CREATE TABLE thread_goals (thread_id TEXT, status TEXT, updated_at_ms INTEGER);
		INSERT INTO thread_goals VALUES ('a','active',?),('b','complete',?),('c','active',?)`,
		now.UnixMilli(), now.UnixMilli(), now.Add(-8*24*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"a": true, "b": false, "c": false, "d": false} {
		if got := goesOn(core.AgentCodex, id, path, now); got != want {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
	}
}

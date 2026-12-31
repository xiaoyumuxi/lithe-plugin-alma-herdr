package transcript

import (
	"path/filepath"
	"time"
)

// CodexGoalActive reports whether the thread of a rollout has a goal that Codex
// works towards and touched since. known is false when Codex keeps no goals where
// they can be read.
func CodexGoalActive(rollout, thread string, since time.Time) (active, known bool) {
	// <home>/sessions/YYYY/MM/DD/rollout-….jsonl
	home := filepath.Dir(rollout)
	for range 4 {
		home = filepath.Dir(home)
	}
	file := filepath.Join(home, "goals_1.sqlite")
	if !pathExists(file) {
		return false, false
	}
	db, err := openCodeDB(file)
	if err != nil {
		return false, false
	}
	defer db.Close()
	var count int
	err = db.QueryRow("SELECT count(*) FROM thread_goals WHERE thread_id = ? AND status = 'active' AND updated_at_ms > ?",
		thread, since.UnixMilli()).Scan(&count)
	return count > 0, err == nil
}

package runtime

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"alma-herdr/core"
	"alma-herdr/transcript"
)

// Work a CLI goes on with by itself although it looks idle: a goal it has not
// reached, or a round of a loop still to come. Both end with the CLI, so it is
// left running. As in Alma's electron/herdr/keep-going.ts.
const (
	goalStale     = 7 * 24 * time.Hour // a goal not checked for this long was left behind
	cronRecurring = 7 * 24 * time.Hour // Claude Code lets a recurring job go after this
	cronOnce      = 6 * time.Hour
	wakeupLongest = time.Hour
	wakeupSlack   = 10 * time.Minute
)

// ongoing is what the lines of a transcript leave to come.
type ongoing struct {
	goalAt  time.Time            // of the goal that is not reached; zero without one
	wakeup  time.Time            // when the next round of a loop is due
	jobs    map[string]time.Time // until when each scheduled job counts
	pending map[string]pendingJob
}

type pendingJob struct {
	name, job string
	at        time.Time
}

func (o *ongoing) any(now time.Time) bool {
	if !o.goalAt.IsZero() && now.Sub(o.goalAt) < goalStale || !o.wakeup.IsZero() && now.Before(o.wakeup.Add(wakeupSlack)) {
		return true
	}
	for _, until := range o.jobs {
		if now.Before(until) {
			return true
		}
	}
	return false
}

// goesOn reports whether the conversation in the transcript has such work. One
// that cannot be read counts as having some.
func goesOn(agent core.AgentKind, sessionID, path string, now time.Time) bool {
	o := ongoing{jobs: map[string]time.Time{}, pending: map[string]pendingJob{}}
	var fold func([]byte)
	switch agent {
	case core.AgentClaude:
		fold = o.claude
	case core.AgentCodex:
		if active, known := transcript.CodexGoalActive(path, sessionID, now.Add(-goalStale)); known {
			return active
		}
		fold = o.codex
	case core.AgentPi, core.AgentOmp:
		fold = o.pi
	case core.AgentAgy:
		fold = o.agy
	default:
		return false // OpenCode has neither
	}
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	for r := bufio.NewReaderSize(f, 1<<18); ; {
		line, err := r.ReadBytes('\n')
		fold(line)
		if err != nil {
			return o.any(now)
		}
	}
}

func hasAny(line []byte, marks ...string) bool {
	for _, m := range marks {
		if bytes.Contains(line, []byte(m)) {
			return true
		}
	}
	return false
}

func (o *ongoing) claude(raw []byte) {
	if !hasAny(raw, "goal_status", "ScheduleWakeup", "Cron", "session_cron_carry") && (len(o.pending) == 0 || !hasAny(raw, "tool_result")) {
		return
	}
	var line struct {
		Type       string
		Timestamp  time.Time
		Attachment struct {
			Type        string
			Met, Failed bool
			Condition   string
			Tasks       []struct {
				ID        string
				Recurring bool
			}
			Wakeup *struct{ ScheduledFor json.RawMessage }
		}
		Message struct{ Content json.RawMessage }
	}
	if json.Unmarshal(raw, &line) != nil {
		return
	}
	at := line.Timestamp
	until := func(recurring bool) time.Time {
		if recurring {
			return at.Add(cronRecurring)
		}
		return at.Add(cronOnce)
	}
	if line.Type == "attachment" {
		switch a := line.Attachment; a.Type {
		case "goal_status":
			o.goalAt = at
			if a.Met || a.Failed || a.Condition == "" {
				o.goalAt = time.Time{}
			}
		case "session_cron_carry": // what the session has, whatever was called before
			clear(o.jobs)
			for _, t := range a.Tasks {
				o.jobs[t.ID] = until(t.Recurring)
			}
			o.wakeup = time.Time{}
			if a.Wakeup != nil {
				o.wakeup = timeIn(a.Wakeup.ScheduledFor)
			}
		}
		return
	}
	var blocks []struct {
		Type, ID, Name string
		Input          struct {
			Stop         bool
			DelaySeconds float64
			ID           string
		}
		ToolUseID string `json:"tool_use_id"`
		IsError   bool   `json:"is_error"`
		Content   json.RawMessage
	}
	if json.Unmarshal(line.Message.Content, &blocks) != nil {
		return
	}
	for _, c := range blocks {
		switch {
		case c.Type == "tool_use" && c.Name == "ScheduleWakeup":
			o.wakeup = time.Time{}
			if !c.Input.Stop {
				o.wakeup = at.Add(min(max(time.Duration(c.Input.DelaySeconds*float64(time.Second)), time.Minute), wakeupLongest))
			}
			o.pending[c.ID] = pendingJob{name: c.Name}
		case c.Type == "tool_use" && (c.Name == "CronCreate" || c.Name == "CronDelete"):
			o.pending[c.ID] = pendingJob{name: c.Name, job: c.Input.ID, at: at}
		case c.Type == "tool_result":
			call, ok := o.pending[c.ToolUseID]
			delete(o.pending, c.ToolUseID)
			switch {
			case !ok:
			case call.name == "ScheduleWakeup":
				if c.IsError {
					o.wakeup = time.Time{}
				}
			case c.IsError:
			case call.name == "CronDelete":
				delete(o.jobs, call.job)
			default:
				if m := cronMade.FindSubmatch(c.Content); m != nil {
					o.jobs[strings.TrimSuffix(string(m[2]), ".")] = until(string(m[1]) == "recurring job")
				}
			}
		}
	}
}

var cronMade = regexp.MustCompile(`Scheduled (recurring job|one-shot task) ([^\s("\\]+)`)

// timeIn reads a time written as text or in Unix milliseconds.
func timeIn(raw json.RawMessage) time.Time {
	s := strings.Trim(string(raw), `"`)
	if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.UnixMilli(ms)
	}
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func (o *ongoing) codex(raw []byte) {
	if !hasAny(raw, "thread_goal_updated") {
		return
	}
	var line struct {
		Timestamp time.Time
		Payload   struct {
			Type string
			Goal struct{ Status string }
		}
	}
	if json.Unmarshal(raw, &line) == nil && line.Payload.Type == "thread_goal_updated" {
		o.goalAt = time.Time{}
		if line.Payload.Goal.Status == "active" {
			o.goalAt = line.Timestamp
		}
	}
}

func (o *ongoing) pi(raw []byte) {
	if !hasAny(raw, `"mode_change"`) {
		return
	}
	var line struct {
		Type, Mode string
		Timestamp  time.Time
		Data       struct{ Goal *struct{ Status string } }
	}
	if json.Unmarshal(raw, &line) == nil && line.Type == "mode_change" {
		o.goalAt = time.Time{}
		if line.Mode == "goal" && (line.Data.Goal == nil || line.Data.Goal.Status == "" || line.Data.Goal.Status == "active") {
			o.goalAt = line.Timestamp
		}
	}
}

var (
	agyStarted   = regexp.MustCompile(`task id: (\S+)\s*\nTask Description: Cron: `)
	agyCancelled = regexp.MustCompile(`(?m)^Task "([^"]+)" cancelled\.`)
	agyCompleted = regexp.MustCompile(`sender=(\S+) [^\n]*?content=Cron schedule completed`)
)

func (o *ongoing) agy(raw []byte) {
	if !hasAny(raw, "Task Description: Cron:", " cancelled.", "Cron schedule completed", "background tasks have been stopped") {
		return
	}
	var line struct {
		Type      string
		CreatedAt time.Time `json:"created_at"`
		Content   string
	}
	if json.Unmarshal(raw, &line) != nil {
		return
	}
	switch line.Type {
	case "GENERIC":
		if m := agyStarted.FindStringSubmatch(line.Content); m != nil {
			o.jobs[m[1]] = line.CreatedAt.Add(cronRecurring)
		} else if m := agyCancelled.FindStringSubmatch(line.Content); m != nil {
			delete(o.jobs, m[1])
		}
	case "SYSTEM_MESSAGE":
		if strings.Contains(line.Content, "[Notice] All your subagents and background tasks have been stopped") {
			clear(o.jobs)
		}
		for _, m := range agyCompleted.FindAllStringSubmatch(line.Content, -1) {
			delete(o.jobs, m[1])
		}
	}
}

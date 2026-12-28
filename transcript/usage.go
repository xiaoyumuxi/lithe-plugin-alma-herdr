package transcript

import (
	"fmt"

	"alma-herdr/core"
)

// The CLI can append usage after the last assistant message, even in a
// different Tail. Re-emit that message by ID with an immutable snapshot.
type turnUsage struct {
	stats    core.TurnUsage
	reply    *core.ChatItem
	started  bool
	total    int
	requests map[string]core.TurnUsage
	steps    []agyUsageStep
}

// A page starting mid-turn cannot account for earlier tool calls. Keep
// the byte and item offsets together so LoadOlder can recover that turn.
type pageBoundary struct{ offset, index int }

func (a *parseAccum) pushUser(state *ParseState, pos int, items ...core.ChatItem) {
	for _, item := range items {
		if item.Kind != core.ItemUser || item.Queued {
			continue
		}
		a.usage.publish(a)
		if state != nil && state.firstTurn == nil {
			state.firstTurn = &pageBoundary{pos, len(a.out)}
		}
		a.usage.begin()
		break
	}
	a.push(items...)
}

func usageState(state *ParseState) *turnUsage {
	if state == nil {
		return &turnUsage{}
	}
	return &state.turn
}

func (u *turnUsage) begin() {
	// Codex repeats the previous session counters on rate-limit refreshes.
	*u = turnUsage{started: true, total: u.total}
}

func (u *turnUsage) publish(acc *parseAccum) {
	if u.reply == nil || u.stats == (core.TurnUsage{}) {
		return
	}
	if u.reply.Usage != nil && *u.reply.Usage == u.stats {
		return
	}
	snapshot := u.stats
	u.reply.Usage = &snapshot
	if !acc.emitted[u.reply.ID] {
		acc.out = append(acc.out, u.reply)
		acc.emitted[u.reply.ID] = true
	}
}

func (u *turnUsage) codex(info map[string]any) {
	total := tokenInt(asMap(info["total_token_usage"])["total_tokens"])
	if total > 0 && total == u.total {
		return
	}
	if total > 0 {
		u.total = total
	}
	last := asMap(info["last_token_usage"])
	if !u.started || last == nil {
		return
	}
	next := core.TurnUsage{
		Input:         tokenInt(last["input_tokens"]),
		Output:        tokenInt(last["output_tokens"]),
		MissingOutput: last["output_tokens"] == nil,
		CacheRead:     tokenInt(last["cached_input_tokens"]),
		HasCacheRead:  last["cached_input_tokens"] != nil,
	}
	u.add(next)
}

// Claude, Pi, OMP and Antigravity report cached tokens separately from input.
func splitUsage(input, output, read, write any) core.TurnUsage {
	cached, created := tokenInt(read), tokenInt(write)
	return core.TurnUsage{
		Input:         tokenInt(input) + cached + created,
		Output:        tokenInt(output),
		MissingOutput: output == nil && (input != nil || read != nil || write != nil),
		CacheRead:     cached,
		CacheWrite:    created,
		HasCacheRead:  read != nil,
		HasCacheWrite: write != nil,
	}
}

func (u *turnUsage) add(next core.TurnUsage) {
	s := &u.stats
	s.Input += next.Input
	s.Output += next.Output
	s.CacheRead += next.CacheRead
	s.CacheWrite += next.CacheWrite
	s.HasCacheRead = s.HasCacheRead || next.HasCacheRead
	s.HasCacheWrite = s.HasCacheWrite || next.HasCacheWrite
	s.MissingOutput = s.MissingOutput || next.MissingOutput
}

func (u *turnUsage) claude(id string, usage map[string]any) {
	if !u.started || usage == nil {
		return
	}
	u.request(id, splitUsage(usage["input_tokens"], usage["output_tokens"], usage["cache_read_input_tokens"], usage["cache_creation_input_tokens"]))
}

func piUsage(usage map[string]any) core.TurnUsage {
	next := splitUsage(usage["input"], usage["output"], usage["cacheRead"], usage["cacheWrite"])
	// Split tool-call records can contain a synthetic one-token cache hit.
	if next.Output == 0 && next.Input == next.CacheRead && next.CacheRead <= 1 {
		return core.TurnUsage{}
	}
	return next
}

func (u *turnUsage) pi(id string, message map[string]any) {
	if !u.started {
		return
	}
	next := piUsage(asMap(message["usage"]))
	if next == (core.TurnUsage{}) {
		return
	}
	if len(u.requests) == 0 {
		u.stats.FirstTokenMS = tokenInt(message["ttft"])
	}
	u.request(id, next)
}

// A request may be emitted repeatedly with revised token counts. Pi and
// OMP can reuse responseId across distinct entries, so use the entry ID.
func (u *turnUsage) request(id string, next core.TurnUsage) {
	if id == "" {
		id = fmt.Sprintf("anonymous:%d", len(u.requests))
	}
	if u.requests == nil {
		u.requests = make(map[string]core.TurnUsage)
	}
	prev, seen := u.requests[id]
	if seen && prev == next {
		return
	}
	u.requests[id] = next
	if !seen || (prev.MissingOutput == next.MissingOutput && prev.HasCacheRead == next.HasCacheRead && prev.HasCacheWrite == next.HasCacheWrite) {
		next.Input -= prev.Input
		next.Output -= prev.Output
		next.CacheRead -= prev.CacheRead
		next.CacheWrite -= prev.CacheWrite
		u.add(next)
		return
	}
	// Rebuild only when a revision changes which fields are present.
	u.stats = core.TurnUsage{FirstTokenMS: u.stats.FirstTokenMS}
	for _, request := range u.requests {
		u.add(request)
	}
}

// A rewind can replace several planner steps from an earlier Tail.
type agyUsageStep struct {
	index  int
	before core.TurnUsage
}

func (u *turnUsage) agy(index int, step map[string]any) {
	if !u.started {
		return
	}
	for len(u.steps) > 0 {
		last := u.steps[len(u.steps)-1]
		if last.index < index {
			break
		}
		u.stats = last.before
		u.steps = u.steps[:len(u.steps)-1]
	}
	u.steps = append(u.steps, agyUsageStep{index, u.stats})
	u.add(splitUsage(step["input_tokens"], step["output_tokens"], step["cache_read_tokens"], step["cache_write_tokens"]))
}

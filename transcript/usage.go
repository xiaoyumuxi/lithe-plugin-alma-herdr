package transcript

import "alma-herdr/core"

// The CLI can append usage after the last assistant message, even in a
// different Tail. Re-emit that message by ID with an immutable snapshot.
type turnUsage struct {
	stats    core.TurnUsage
	reply    *core.ChatItem
	started  bool
	total    int
	requests map[string]core.TurnUsage
}

// A page starting mid-turn cannot account for earlier tool calls. Keep
// the byte and item offsets together so LoadOlder can recover that turn.
type pageBoundary struct{ offset, index int }

func (u *turnUsage) user(state *ParseState, pos, index int) {
	if state != nil && state.firstTurn == nil {
		state.firstTurn = &pageBoundary{pos, index}
	}
	u.begin()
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
	s := &u.stats
	s.Input += tokenInt(last["input_tokens"])
	s.Output += tokenInt(last["output_tokens"])
	s.CacheRead += tokenInt(last["cached_input_tokens"])
	s.HasCacheRead = s.HasCacheRead || last["cached_input_tokens"] != nil
}

func (u *turnUsage) claude(id string, usage map[string]any) {
	if !u.started || usage == nil {
		return
	}
	// Thinking, text and tool blocks can report the same request repeatedly.
	// The final block may revise its output count.
	next := core.TurnUsage{
		CacheRead:  tokenInt(usage["cache_read_input_tokens"]),
		CacheWrite: tokenInt(usage["cache_creation_input_tokens"]),
		Output:     tokenInt(usage["output_tokens"]),
	}
	next.Input = tokenInt(usage["input_tokens"]) + next.CacheRead + next.CacheWrite
	prev := u.requests[id]
	if id != "" {
		if u.requests == nil {
			u.requests = make(map[string]core.TurnUsage)
		}
		u.requests[id] = next
	}
	s := &u.stats
	s.Input += next.Input - prev.Input
	s.Output += next.Output - prev.Output
	s.CacheRead += next.CacheRead - prev.CacheRead
	s.CacheWrite += next.CacheWrite - prev.CacheWrite
	s.HasCacheRead = s.HasCacheRead || usage["cache_read_input_tokens"] != nil
	s.HasCacheWrite = s.HasCacheWrite || usage["cache_creation_input_tokens"] != nil
}

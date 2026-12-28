package transcript

import (
	"strings"
	"time"

	"alma-herdr/core"
)

func openCodeTime(data map[string]any, keys ...string) time.Time {
	for _, k := range keys {
		if ms := tokenInt(asMap(data["time"])[k]); ms > 0 {
			return time.UnixMilli(int64(ms))
		}
	}
	return time.Time{}
}

func openCodeUser(data map[string]any, parts []any) string {
	var text []string
	if s := strField(data, "text"); s != "" {
		text = append(text, s)
	}
	files := asSlice(data["files"])
	for _, raw := range parts {
		part := asMap(raw)
		switch strField(part, "type") {
		case "text":
			if !boolField(part, "synthetic") {
				text = append(text, strField(part, "text"))
			}
		case "file":
			files = append(files, part)
		}
	}
	for _, raw := range files {
		f := asMap(raw)
		name := firstNonEmpty(strField(f, "filename"), strField(f, "name"), strField(f, "path"), "file")
		text = append(text, "["+name+"]")
	}
	return strings.Join(text, "\n")
}

func (h *openCodeHistory) message(id, role string, data map[string]any, parts []any) {
	at := openCodeTime(data, "created")
	switch role {
	case "user":
		h.usage.begin()
		h.start = at
		h.settings.TurnOpenedAt = at
		h.reply = -1
		h.items = append(h.items, core.ChatItem{ID: id, Kind: core.ItemUser, Text: openCodeUser(data, parts), Time: at})
		return
	case "idle":
		h.settings.TurnOpenedAt = time.Time{}
		return
	case "assistant":
		h.settings.Model = firstNonEmpty(strField(asMap(data["model"]), "id"), strField(data, "modelID"), h.settings.Model)
	default:
		return
	}
	completed := openCodeTime(data, "completed")
	if data["error"] != nil || !completed.IsZero() && strField(data, "finish") != "tool-calls" {
		h.settings.TurnOpenedAt = time.Time{}
	}
	parts = append(parts, asSlice(data["content"])...)
	for i, raw := range parts {
		part := asMap(raw)
		if boolField(part, "synthetic") {
			continue
		}
		item := core.ChatItem{ID: blockID(id, i), Time: openCodeTime(part, "created", "start")}
		if item.Time.IsZero() {
			item.Time = at
		}
		switch strField(part, "type") {
		case "text", "reasoning":
			item.Text = strField(part, "text")
			if strings.TrimSpace(item.Text) == "" {
				continue
			}
			item.Streaming = completed.IsZero() && data["error"] == nil && i == len(parts)-1
			item.Kind = core.ItemThinking
			if strField(part, "type") == "text" {
				item.Kind = core.ItemAssistant
				h.reply = len(h.items)
			}
		case "tool":
			item.Kind = core.ItemTool
			item.Tool = openCodeTool(part, item.Time)
		default:
			continue
		}
		h.items = append(h.items, item)
	}
	if e := asMap(data["error"]); e != nil {
		text := firstNonEmpty(strField(asMap(e["data"]), "message"), strField(e, "message"), strField(e, "name"))
		h.items = append(h.items, core.ChatItem{ID: id + ":error", Kind: core.ItemNotice, Time: at, Text: text})
	}
	if !h.usage.started {
		return
	}
	tokens := asMap(data["tokens"])
	cache := asMap(tokens["cache"])
	next := splitUsage(tokens["input"], tokens["output"], cache["read"], cache["write"])
	h.usage.add(next)
	if next.Input > 0 {
		h.settings.ContextTokens = next.Input + next.Output
	}
	if first := openCodeTime(data, "firstToken"); h.usage.stats.FirstTokenMS == 0 && !at.IsZero() && first.After(at) {
		h.usage.stats.FirstTokenMS = int(first.Sub(at).Milliseconds())
	}
	if !h.start.IsZero() && completed.After(h.start) {
		h.usage.stats.DurationMS = int(completed.Sub(h.start).Milliseconds())
	}
	if h.reply >= 0 && h.usage.stats != (core.TurnUsage{}) {
		snapshot := h.usage.stats
		h.items[h.reply].Usage = &snapshot
	}
}

func openCodeTool(part map[string]any, at time.Time) *core.ToolCall {
	state := asMap(part["state"])
	name := firstNonEmpty(strField(part, "name"), strField(part, "tool"))
	if name == "shell" {
		name = "bash"
	}
	input := asMap(state["input"])
	for before, after := range map[string]string{"filePath": "file_path", "oldString": "old_string", "newString": "new_string"} {
		if v, ok := input[before]; ok {
			input[after] = v
			delete(input, before)
		}
	}
	tool := &core.ToolCall{ID: firstNonEmpty(strField(part, "callID"), strField(part, "id")), Name: capitalizeFirst(name), Input: input, StartedAt: at}
	enrichToolCall(tool)
	status := strField(state, "status")
	if status == "completed" || status == "error" {
		var output []string
		for _, raw := range asSlice(state["content"]) {
			if text := strField(asMap(raw), "text"); text != "" {
				output = append(output, text)
			}
		}
		result := firstNonEmpty(strField(state, "error"), strField(state, "output"), strings.Join(output, "\n"))
		done := openCodeTime(part, "completed")
		if done.IsZero() {
			done = openCodeTime(state, "end")
		}
		exit, _ := floatField(asMap(state["metadata"]), "exit")
		setToolResult(tool, result, nil, status == "error" || exit != 0, done)
	}
	return tool
}

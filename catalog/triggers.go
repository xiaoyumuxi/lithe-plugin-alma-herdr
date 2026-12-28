package catalog

// What "/", "@" and "$" start in the message box, and what a pick puts there.
// Every CLI has its own way to name a file, a skill or a subagent, and reads
// only that one in a message that was pasted. As tried with Claude Code 2.1.358,
// Codex 0.180.0, Antigravity 1.6.4, pi 1.12.0, omp 19.8.15 and OpenCode 2.6.7:
//
//	          file              skill                 subagent
//	claude    @a.go  @"a b.go"  /name, leading        @agent-name
//	codex     a.go   "a b.go"   $name                 -
//	agy       @a.go  @a b.go    /name, leading        -
//	pi        @a.go  @"a b.go"  /skill:name, leading  -
//	omp       @a.go  @"a b.go"  /skill:name           -
//	opencode  @a.go  @a b.go    @name                 @name

import (
	"regexp"
	"strings"
)

// A trigger counts at the start, after a blank, and right after Chinese or
// Japanese, which is written without blanks; an address like me@example.com has
// none. An input method for Chinese types "、" and "￥" on the keys of "/" and "$".
const beforeTrigger = `(^|[\s\x{2E80}-\x{10FFFF}])`

var (
	reSlashQuery   = regexp.MustCompile(`^[/／、]([\p{L}\p{N}_:.-]*)$`)
	reInlineSlash  = regexp.MustCompile(beforeTrigger + `[/／]([\p{L}\p{N}_:.-]+)$`)
	reMentionQuery = map[string]*regexp.Regexp{
		"$": regexp.MustCompile(beforeTrigger + `[$＄￥¥]([\p{L}\p{N}_:.-]*)$`),
		"@": regexp.MustCompile(beforeTrigger + `[@＠]([^\s@＠]*)$`),
	}
)

// SlashQuery is slashQuery; ok is false when text isn't just a command name.
func SlashQuery(text string) (string, bool) {
	m := reSlashQuery.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// MentionQueryOf is what is typed after sigil ("$" or "@") at the end of text,
// and the byte the sigil is at.
func MentionQueryOf(sigil, text string) (query string, at int, ok bool) {
	return queryAt(reMentionQuery[sigil], text)
}

// InlineSlashQuery is the same for a "/" inside a message.
func InlineSlashQuery(text string) (query string, at int, ok bool) {
	return queryAt(reInlineSlash, text)
}

func queryAt(re *regexp.Regexp, text string) (string, int, bool) {
	if re == nil {
		return "", 0, false
	}
	m := re.FindStringSubmatchIndex(text)
	if m == nil {
		return "", 0, false
	}
	return text[m[4]:m[5]], m[3], true
}

// SkillText is how a message to agent asks for a skill. leads says that the CLI
// takes it only as the first word, with the rest of the message after it.
func SkillText(agent, name string) (text string, leads bool) {
	switch agent {
	case "codex":
		return "$" + name, false
	case "opencode":
		return "@" + name, false
	case "omp":
		return "/skill:" + name, false
	case "pi":
		return "/skill:" + name, true
	}
	return "/" + name, true
}

// SubagentText is how a message to agent names a subagent. Claude Code's parser
// reads @agent-<name>, typed or pasted.
func SubagentText(agent, name string) string {
	if agent == "claude" {
		return "@agent-" + name
	}
	return "@" + name
}

// FileText is how a message to agent names a file of its folder.
func FileText(agent, path string) string {
	spaced := strings.ContainsAny(path, " \t")
	switch {
	case agent == "codex" && spaced:
		return `"` + path + `"`
	case agent == "codex":
		return path
	case spaced && agent != "agy" && agent != "opencode":
		return `@"` + path + `"`
	}
	return "@" + path
}

// ListsSkillsInline reports whether agent offers its skills after a "/" inside a
// message, and not only at its start.
func ListsSkillsInline(agent string) bool { return agent == "claude" || agent == "omp" }

// NamesSkillsWithAt reports whether agent's own "@" list has its skills too.
func NamesSkillsWithAt(agent string) bool { return agent == "codex" || agent == "opencode" }

// MatchNames is the list narrowed to the names that have query in them. A
// description matching a "@" or "$" that starts no name ("$5", "@param") would
// take the Return that sends.
func MatchNames(list []SlashCommand, query string) []SlashCommand {
	q := strings.ToLower(query)
	var out []SlashCommand
	for _, c := range MatchSlashCommands(list, q) {
		if strings.Contains(strings.ToLower(c.Name), q) {
			out = append(out, c)
		}
	}
	return out
}

// MatchSubagents is MatchNames for a query that may have Claude Code's "agent-"
// in front.
func MatchSubagents(agent string, list []SlashCommand, query string) []SlashCommand {
	if agent == "claude" && len(query) >= 6 && strings.EqualFold(query[:6], "agent-") {
		query = query[6:]
	}
	return MatchNames(list, query)
}

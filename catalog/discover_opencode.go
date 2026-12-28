package catalog

// OpenCode's commands, skills and subagents on disk, as OpenCode 2.6.7 finds
// them: in .opencode from the folder up to the repository's top, then in its
// config folder, whose opencode.json can hold them too.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// openCodeDirs is the folders OpenCode's own files are in, the first first.
func openCodeDirs(roots commandRoots) []string {
	var dirs []string
	if roots.cwd != "" {
		for _, dir := range ancestorsToRepoTop(roots.cwd) {
			dirs = append(dirs, filepath.Join(dir, ".opencode"))
		}
	}
	config := roots.xdgConfig
	if config == "" {
		config = filepath.Join(roots.home, ".config")
	}
	for _, dir := range []string{filepath.Join(config, "opencode"), filepath.Join(roots.home, ".opencode")} {
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// nestedFiles is the files under dir that match, by their path from it, down to
// depth folders.
func nestedFiles(dir, prefix string, depth int, match func(name string) bool) []namedFile {
	var out []namedFile
	for _, e := range listCommandDir(dir) {
		n := e.Name()
		if !utf8.ValidString(n) || strings.HasPrefix(n, ".") || n == "node_modules" {
			continue
		}
		if entryIsDir(dir, e) {
			if depth > 0 {
				out = append(out, nestedFiles(filepath.Join(dir, n), prefix+n+"/", depth-1, match)...)
			}
		} else if match(n) {
			out = append(out, namedFile{prefix + n, filepath.Join(dir, n)})
		}
	}
	return out
}

func isMarkdown(name string) bool { return strings.EqualFold(filepath.Ext(name), ".md") }

// openCodeEntry is a command or an agent of opencode.json.
type openCodeEntry struct {
	Description string `json:"description"`
	Mode        string `json:"mode"`
	Hidden      bool   `json:"hidden"`
	Disable     bool   `json:"disable"`
}

type openCodeConfig struct {
	Command  map[string]openCodeEntry `json:"command"`
	Commands map[string]openCodeEntry `json:"commands"`
	Agent    map[string]openCodeEntry `json:"agent"`
	Agents   map[string]openCodeEntry `json:"agents"`
}

// openCodeConfigs is the opencode.json of each folder and of the project. One
// with comments in it is passed over.
func openCodeConfigs(roots commandRoots) []openCodeConfig {
	dirs := openCodeDirs(roots)
	if roots.cwd != "" {
		dirs = append(ancestorsToRepoTop(roots.cwd), dirs...)
	}
	var out []openCodeConfig
	for _, dir := range dirs {
		for _, name := range []string{"opencode.json", "opencode.jsonc"} {
			var c openCodeConfig
			if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil && json.Unmarshal(b, &c) == nil {
				out = append(out, c)
			}
		}
	}
	return out
}

func sortedKeys(m map[string]openCodeEntry) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// firstOfName keeps the first of each name, and no more than a list may have.
type firstOfName struct {
	seen map[string]bool
	list []SlashCommand
}

func (f *firstOfName) add(c SlashCommand) {
	if c.Name == "" || f.seen[c.Name] || len(f.list) >= maxCommandEntries {
		return
	}
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	f.seen[c.Name] = true
	f.list = append(f.list, c)
}

// openCodeCommandList is the commands of the user and the project; one in a
// folder is typed as /folder/name.
func openCodeCommandList(roots commandRoots) []SlashCommand {
	var out firstOfName
	for _, dir := range openCodeDirs(roots) {
		for _, sub := range []string{"command", "commands"} {
			for _, f := range nestedFiles(filepath.Join(dir, sub), "", 3, isMarkdown) {
				_, desc, hint := describeCommand(commandHead(f.file))
				out.add(SlashCommand{Name: f.name[:len(f.name)-3], Description: desc, Hint: hint, Source: "command"})
			}
		}
	}
	for _, c := range openCodeConfigs(roots) {
		for _, m := range []map[string]openCodeEntry{c.Command, c.Commands} {
			for _, name := range sortedKeys(m) {
				out.add(SlashCommand{Name: name, Description: m[name].Description, Source: "command"})
			}
		}
	}
	return out.list
}

// openCodeSkills is OpenCode's skills: its own, then the .claude and .agents
// ones it reads too, the project's before the user's.
func openCodeSkills(roots commandRoots) []SlashCommand {
	var out firstOfName
	add := func(dir string) {
		for _, f := range nestedFiles(dir, "", 4, func(name string) bool { return name == "SKILL.md" }) {
			name, desc, _ := describeCommand(commandHead(f.file))
			if name == "" || !skillOwnName.MatchString(name) {
				name = filepath.Base(filepath.Dir(f.file))
			}
			out.add(SlashCommand{Name: name, Description: desc, Source: "skill"})
		}
	}
	for _, dir := range openCodeDirs(roots) {
		add(filepath.Join(dir, "skill"))
		add(filepath.Join(dir, "skills"))
	}
	var shared []string
	if roots.cwd != "" {
		shared = ancestorsToRepoTop(roots.cwd)
	}
	for _, dir := range append(shared, roots.home) {
		add(filepath.Join(dir, ".claude", "skills"))
		add(filepath.Join(dir, ".agents", "skills"))
	}
	return out.list
}

// openCodeBuiltinAgents are the subagents OpenCode comes with.
var openCodeBuiltinAgents = []SlashCommand{
	{Name: "general", Description: "Researches complex questions and runs multi-step tasks", Source: "agent"},
	{Name: "explore", Description: "Searches a codebase and answers questions about it, without changing it", Source: "agent"},
}

// openCodeAgents is the subagents OpenCode's "@" lists: those of the project and
// the user, but for primary and hidden ones, then its own.
func openCodeAgents(roots commandRoots) []SlashCommand {
	var out firstOfName
	off := map[string]bool{}
	add := func(name, desc, mode string, hidden bool) {
		if mode == "primary" || hidden {
			if !out.seen[name] {
				off[name] = true
			}
			return
		}
		if !off[name] {
			out.add(SlashCommand{Name: name, Description: desc, Source: "agent"})
		}
	}
	for _, dir := range openCodeDirs(roots) {
		for _, sub := range []string{"agent", "agents"} {
			for _, f := range nestedFiles(filepath.Join(dir, sub), "", 3, isMarkdown) {
				text := commandHead(f.file)
				_, desc, _ := describeCommand(text)
				add(f.name[:len(f.name)-3], desc, frontmatterValue(text, "mode"),
					frontmatterValue(text, "hidden") == "true" || frontmatterValue(text, "disable") == "true")
			}
		}
	}
	for _, c := range openCodeConfigs(roots) {
		for _, m := range []map[string]openCodeEntry{c.Agent, c.Agents} {
			for _, name := range sortedKeys(m) {
				add(name, m[name].Description, m[name].Mode, m[name].Hidden || m[name].Disable)
			}
		}
	}
	for _, a := range openCodeBuiltinAgents {
		add(a.Name, a.Description, "subagent", false)
	}
	return out.list
}

// frontmatterValue is the value of key in the frontmatter of text, on one line.
func frontmatterValue(text, key string) string {
	group, _, ok := frontmatter(text)
	if !ok {
		return ""
	}
	for _, line := range splitLines(group) {
		if k, v, ok := fieldLine(line); ok && strings.EqualFold(k, key) {
			return unquote(v)
		}
	}
	return ""
}

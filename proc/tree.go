package proc

import (
	"regexp"
	"strings"
	"time"
)

// Process is a process as the system's table has it.
type Process struct {
	ID, Parent int
	Age        time.Duration
	Command    string // with its arguments, but only its name on Windows
}

// startGrace is how long after a CLI its own helpers may start.
const startGrace = 60 * time.Second

// Helpers a CLI starts when it first needs them and keeps until it quits. That
// they run says nothing about work. As in Alma's server-go/internal/herdr/sleep.go.
var helper = regexp.MustCompile(`(?i)\bmcp\b|mcp[-_]server|[-_]mcp\b|language[-_]server|\blsp\b|caffeinate|statusline|code-mode-host|cua_node|fsmonitor--daemon run|ipykernel|^conhost\.exe$`)

// folders is cut from a command first: a dev server is no helper for being in a
// folder called my-mcp.
var folders = regexp.MustCompile(`[^\s=]*[/\\]`)

func isHelper(command string) bool {
	return strings.Contains(command, "__omp_worker_") || helper.MatchString(folders.ReplaceAllString(command, ""))
}

// Background returns what runs under the CLI root that would be lost with it: a
// dev server, a build, an agent of its own. It is what was started later than
// the CLI and is no helper, nor started by one.
func Background(all []Process, root int) (work []Process, ok bool) {
	children := make(map[int][]Process)
	var cli Process
	for _, p := range all {
		if p.ID == root {
			cli, ok = p, true
		} else {
			children[p.Parent] = append(children[p.Parent], p)
		}
	}
	if !ok {
		return nil, false
	}
	seen := map[int]bool{root: true}
	var visit func(parent Process)
	visit = func(parent Process) {
		for _, p := range children[parent.ID] {
			// An ID is used again: a parent that is younger is another process.
			if seen[p.ID] || p.Age > parent.Age+2*time.Second {
				continue
			}
			seen[p.ID] = true
			switch {
			case strings.Contains(p.Command, "__omp_worker_subagent"):
				work = append(work, p)
				continue
			case isHelper(p.Command), strings.HasSuffix(p.Command, "<defunct>"): // or over, and only not collected
				continue
			case p.Age < cli.Age-startGrace:
				work = append(work, p)
			}
			// What started with the CLI may be the CLI itself, behind the script
			// that npm installs.
			visit(p)
		}
	}
	visit(cli)
	return work, true
}

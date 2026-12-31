package proc

import (
	"os"
	"slices"
	"testing"
	"time"
)

func TestBackground(t *testing.T) {
	const cli = 100
	at := func(id, parent int, age time.Duration, command string) Process {
		return Process{ID: id, Parent: parent, Age: age, Command: command}
	}
	tree := func(more ...Process) []Process {
		return append([]Process{at(1, 0, 9*time.Hour, "init"), at(cli, 1, time.Hour, "node /usr/bin/claude")}, more...)
	}
	for _, c := range []struct {
		name string
		all  []Process
		want []int
	}{
		{"nothing", tree(at(7, 1, time.Minute, "npm run dev")), nil},
		{"started with the CLI", tree(at(101, cli, time.Hour-10*time.Second, "codex")), nil},
		{"a dev server", tree(at(101, cli, 10*time.Minute, "/bin/zsh -c npm run dev")), []int{101}},
		{"behind npm's script", tree(at(101, cli, time.Hour, "codex"), at(102, 101, time.Minute, "sleep 900")), []int{102}},
		{"helpers", tree(
			at(101, cli, time.Minute, "caffeinate -i -t 300"),
			at(102, cli, time.Minute, "node /opt/bin/playwright-mcp --headless"),
			at(103, 102, time.Second, "chrome --headless"),
			at(104, cli, time.Minute, "git fsmonitor--daemon run --detach"),
		), nil},
		{"a folder is not a name", tree(at(101, cli, time.Minute, "node /src/my-mcp/server.js")), []int{101}},
		{"an ID used again", tree(at(101, cli, 5*time.Hour, "postgres")), nil},
		{"over", tree(at(101, cli, time.Minute, "[sh] <defunct>")), nil},
		{"a subagent", tree(at(101, cli, time.Hour, "omp __omp_worker_subagent")), []int{101}},
		{"a worker", tree(at(101, cli, time.Minute, "omp __omp_worker_index")), nil},
	} {
		work, ok := Background(c.all, cli)
		var got []int
		for _, p := range work {
			got = append(got, p.ID)
		}
		if slices.Sort(got); !ok || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, got, ok, c.want)
		}
	}
	if _, ok := Background(tree(), 55); ok {
		t.Error("a CLI that is not there was found")
	}
}

func TestList(t *testing.T) {
	all, err := List()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(p Process) bool { return p.ID == os.Getpid() })
	if i < 0 {
		t.Fatal("this process is not in the list")
	}
	if p := all[i]; p.Parent != os.Getppid() || p.Command == "" || p.Age < 0 || p.Age > time.Hour {
		t.Errorf("this process is listed as %+v", p)
	}
}

//go:build unix

// Package proc asks about other processes, which every system answers its own way.
package proc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Alive reports whether the process runs.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// HideWindow keeps a console window from showing up for a command.
func HideWindow(*exec.Cmd) {}

// HoldsOpen reports whether another process has the file or folder open.
func HoldsOpen(path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "lsof", "-t", "--", path).Output()
	self := strconv.Itoa(os.Getpid())
	for pid := range strings.FieldsSeq(string(out)) {
		if pid != self {
			return true
		}
	}
	return false
}

// List returns every process there is.
func List() ([]Process, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,etime=,command=").Output()
	if err != nil {
		return nil, err
	}
	var all []Process
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		id, err := strconv.Atoi(f[0])
		parent, err2 := strconv.Atoi(f[1])
		age, ok := elapsed(f[2])
		if err != nil || err2 != nil || !ok {
			continue
		}
		all = append(all, Process{ID: id, Parent: parent, Age: age, Command: strings.Join(f[3:], " ")})
	}
	return all, nil
}

// elapsed reads the time ps gives as [[days-]hours:]minutes:seconds.
func elapsed(s string) (time.Duration, bool) {
	days, rest, ok := strings.Cut(s, "-")
	if !ok {
		days, rest = "0", s
	}
	total, err := strconv.Atoi(days)
	if err != nil {
		return 0, false
	}
	parts := strings.Split(rest, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	if len(parts) == 2 {
		parts = append([]string{"0"}, parts...)
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return 0, false
		}
		total = total*[]int{24, 60, 60}[i] + n
	}
	return time.Duration(total) * time.Second, true
}

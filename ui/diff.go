package ui

import (
	"strconv"
	"strings"

	"alma-herdr/core"
)

// diffLine is one line in a rendered red/green tool edit diff.
type diffLine struct {
	op      byte // ' ', '-', '+'
	oldLine int
	newLine int
	text    string
}

// buildToolDiffLines computes numbered diff lines from a ToolDiff (preferring
// OldString/NewString LCS diff, or parsing Unified diff when only Unified is set).
func buildToolDiffLines(d *core.ToolDiff) []diffLine {
	if d == nil {
		return nil
	}
	if d.OldString != "" || d.NewString != "" {
		return computeLineDiff(d.OldString, d.NewString)
	}
	if d.Unified != "" {
		return parseUnifiedDiff(d.Unified)
	}
	return nil
}

// untab widens tabs, which the text views draw as one space.
func untab(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

// computeLineDiff performs a clean LCS diff between oldS and newS.
func computeLineDiff(oldS, newS string) []diffLine {
	oldLines := splitDiffLines(oldS)
	newLines := splitDiffLines(newS)

	// Apply the LCS budget to the changed region, even in a long file.
	m, n := len(oldLines), len(newLines)
	out := make([]diffLine, 0, max(m, n))
	start := 0
	for start < min(m, n) && oldLines[start] == newLines[start] {
		start++
		out = append(out, diffLine{' ', start, start, oldLines[start-1]})
	}
	for m > start && n > start && oldLines[m-1] == newLines[n-1] {
		m--
		n--
	}
	out = appendChanges(out, oldLines[start:m], newLines[start:n], start)
	for i, line := range oldLines[m:] {
		out = append(out, diffLine{' ', m + i + 1, n + i + 1, line})
	}
	return out
}

func appendChanges(out []diffLine, oldLines, newLines []string, offset int) []diffLine {
	m, n := len(oldLines), len(newLines)
	if m == 0 || n == 0 || m > 120_000/n {
		for i, line := range oldLines {
			out = append(out, diffLine{'-', offset + i + 1, 0, line})
		}
		for i, line := range newLines {
			out = append(out, diffLine{'+', 0, offset + i + 1, line})
		}
		return out
	}
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	i, j := 0, 0
	for i < m || j < n {
		switch {
		case i < m && j < n && oldLines[i] == newLines[j]:
			out = append(out, diffLine{' ', offset + i + 1, offset + j + 1, oldLines[i]})
			i++
			j++
		case j == n || i < m && dp[i+1][j] >= dp[i][j+1]:
			out = append(out, diffLine{'-', offset + i + 1, 0, oldLines[i]})
			i++
		default:
			out = append(out, diffLine{'+', 0, offset + j + 1, newLines[j]})
			j++
		}
	}
	return out
}

// diffPreview keeps one adjacent nonblank context line and marks skipped gaps.
func diffPreview(lines []diffLine) ([]diffLine, bool) {
	const limit = 16
	preview := make([]diffLine, 0, min(len(lines), limit))
	last := -1
	hidden := false
	for i, line := range lines {
		if line.op == ' ' {
			adjacent := i > 0 && lines[i-1].op != ' ' || i+1 < len(lines) && lines[i+1].op != ' '
			if !adjacent || strings.TrimSpace(line.text) == "" {
				hidden = true
				continue
			}
		}
		if last >= 0 && last+1 < i {
			preview = append(preview, diffLine{op: ' ', text: "…"})
		}
		preview = append(preview, line)
		last = i
		if len(preview) >= limit {
			return preview[:limit], hidden || i+1 < len(lines)
		}
	}
	return preview, hidden
}

func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func parseUnifiedDiff(unified string) []diffLine {
	raw := strings.Split(strings.ReplaceAll(unified, "\r\n", "\n"), "\n")
	out := make([]diffLine, 0, len(raw))
	oldNum, newNum := 1, 1
	for _, line := range raw {
		if strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") {
			continue
		}
		if strings.HasPrefix(line, "@@") {
			if o, n, ok := parseHunkStart(line); ok {
				oldNum, newNum = o, n
			}
			continue
		}
		if line == "" {
			continue
		}
		switch line[0] {
		case '-':
			out = append(out, diffLine{op: '-', oldLine: oldNum, text: line[1:]})
			oldNum++
		case '+':
			out = append(out, diffLine{op: '+', newLine: newNum, text: line[1:]})
			newNum++
		case ' ':
			out = append(out, diffLine{op: ' ', oldLine: oldNum, newLine: newNum, text: line[1:]})
			oldNum++
			newNum++
		default:
			out = append(out, diffLine{op: ' ', oldLine: oldNum, newLine: newNum, text: line})
			oldNum++
			newNum++
		}
	}
	return out
}

func parseHunkStart(header string) (oldStart, newStart int, ok bool) {
	// Parse "@@ -a,b +c,d @@"
	parts := strings.Fields(header)
	if len(parts) < 3 {
		return 0, 0, false
	}
	parseNum := func(tok string) (int, bool) {
		tok = strings.TrimLeft(tok, "-+")
		if comma := strings.IndexByte(tok, ','); comma >= 0 {
			tok = tok[:comma]
		}
		v, err := strconv.Atoi(tok)
		return v, err == nil && v > 0
	}
	o, ok1 := parseNum(parts[1])
	n, ok2 := parseNum(parts[2])
	return o, n, ok1 && ok2
}

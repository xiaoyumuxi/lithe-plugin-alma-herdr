package runtime

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"alma-herdr/prompt"
	"alma-herdr/pty"
)

// A message that ends in a name the CLIs complete: "@src/main.go", "$deploy",
// `@"my notes.md"`, or a "/skill" inside of it.
var reEndsInName = regexp.MustCompile(`(?:^|\s)(?:[@$]\S*|@"[^"\n]*")$|\s/[\p{L}\p{N}_:-]+$`)

// asTyped is what goes into the input box for a message. While the list of a name
// is open, Enter picks from it and sends nothing; a blank closes it.
func asTyped(message string) string {
	if reEndsInName.MatchString(message) {
		return message + " "
	}
	return message
}

const (
	pickPauses = 10 // for OpenCode's list to come and to go, in key group pauses
	picksMax   = 12 // names looked up in one message; in pasted code "@" is common
)

var reOpenCodeName = regexp.MustCompile(`(?:^|\s)@[^\s@]`)

// typeOpenCodeNames puts a message with "@" in it into OpenCode's input box.
// OpenCode attaches a file, and starts a skill or a subagent, only when its name
// is picked from its own list; one that was pasted stays text. What is not in the
// list stays text here too.
func typeOpenCodeNames(driver pty.Driver, message string, pause time.Duration) error {
	rest := message
	for range picksMax {
		m := reOpenCodeName.FindStringIndex(rest)
		if m == nil {
			break
		}
		at := m[0] + strings.IndexByte(rest[m[0]:m[1]], '@')
		if at > 0 {
			if err := driver.SendText(rest[:at]); err != nil {
				return err
			}
			time.Sleep(pause)
			rest = rest[at:]
		}
		word := rest
		if end := strings.IndexFunc(rest, unicode.IsSpace); end >= 0 {
			word = rest[:end]
		}
		word = strings.TrimRight(word, ",.;:!?)]}\"'，。；：！？）】、”’")
		if utf8.RuneCountInString(word) < 2 {
			word = rest[:1]
		}
		if err := driver.Type(word); err != nil {
			return err
		}
		row, name := openCodeRow(driver, rest[1:], pause)
		if row < 0 {
			rest = rest[len(word):]
			continue
		}
		for range row {
			if err := driver.SendKeys("down"); err != nil {
				return err
			}
		}
		if err := driver.SendKeys("tab"); err != nil {
			return err
		}
		waitUntil(context.Background(), pickPauses*pause, func() bool { return len(prompt.OpenCodeChoices(driver.PlainText())) == 0 })
		rest = strings.TrimPrefix(rest[1+len(name):], " ") // the pick brought one
	}
	if rest == "" {
		return nil
	}
	return driver.SendText(rest)
}

// openCodeRow waits for the row of OpenCode's list that text starts with, and for
// the list to stand still. It is -1 when there is none.
func openCodeRow(driver pty.Driver, text string, pause time.Duration) (row int, name string) {
	row = -1
	waitUntil(context.Background(), pickPauses*pause, func() bool {
		was := row
		row, name = -1, ""
		for i, choice := range prompt.OpenCodeChoices(driver.PlainText()) {
			if len(choice) > len(name) && startsWithName(text, choice) {
				row, name = i, choice
			}
		}
		return row >= 0 && row == was
	})
	return row, name
}

// startsWithName reports whether text starts with name and not with a longer one.
func startsWithName(text, name string) bool {
	rest, ok := strings.CutPrefix(text, name)
	if !ok || strings.HasSuffix(name, "/") {
		return ok && (rest == "" || strings.HasPrefix(rest, " "))
	}
	next, _ := utf8.DecodeRuneInString(rest)
	return rest == "" || !unicode.IsLetter(next) && !unicode.IsDigit(next) && !strings.ContainsRune("/_-", next)
}

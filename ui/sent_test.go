package ui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"
)

func TestSentTextReadsTheSameWithItsLinks(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("the paths are those of Unix")
	}
	for _, c := range []struct {
		text  string
		links []string
	}{
		{"see https://example.com/a_b_c(d)?x=*1*&y=2, ok", []string{"https://example.com/a_b_c(d)?x=*1*&y=2"}},
		{"（见 https://example.com/x）。", []string{"https://example.com/x"}},
		{"open /Users/me/my_code/main.go: it fails", []string{"/Users/me/my_code/main.go"}},
		{`look at "/Users/me/My Files/a (1).txt" now`, []string{"/Users/me/My Files/a (1).txt"}},
		{"# not a heading\n\n    indented *stars* `tick` <b>bold</b> &amp; 1. one\n- /tmp/x/y.log\n> ~~q~~ [a](b) | c", []string{"/tmp/x/y.log"}},
		{"`/tmp/a/b` https://example.com", []string{"https://example.com"}},
		{"run /compact and a/b/c or 3/4/5", nil},
		{"no links *here*", nil},
	} {
		got := linkSent(c.text)
		if got.source == "" {
			if c.links != nil {
				t.Errorf("%q: no links, want %q", c.text, c.links)
			}
			continue
		}
		source, files := prepareFileLinks(got.source, "/work", nil)
		var doc markdown.Document
		doc.Parse(source)
		var text strings.Builder
		var links []string
		for i := range doc.Blocks {
			b := &doc.Blocks[i]
			if i > 0 || b.Kind != markdown.Paragraph {
				t.Errorf("%q: block %d is a %v, want one paragraph", c.text, i, b.Kind)
			}
			last := ""
			for _, s := range doc.Spans(b) {
				text.WriteString(s.Text)
				if s.Link != "" && s.Link != last {
					dest := s.Link
					if f, ok := files[dest]; ok {
						dest = f.path
					}
					links = append(links, dest)
				}
				last = s.Link
			}
		}
		if read := strings.ReplaceAll(text.String(), "\u00a0", " "); strings.TrimSpace(strings.ReplaceAll(read, "\n \n", "\n\n")) != strings.TrimSpace(c.text) {
			t.Errorf("%q reads %q", c.text, read)
		}
		for i := range links {
			links[i] = strings.NewReplacer("%28", "(", "%29", ")").Replace(links[i])
		}
		if !slices.Equal(links, c.links) {
			t.Errorf("%q: links %q, want %q", c.text, links, c.links)
		}
	}
}

// Cut up by what it escapes, an address would not read as the pull request it is.
func TestSentAddressIsOnePiece(t *testing.T) {
	const address = "https://github.com/example/alma/pull/212"
	var doc markdown.Document
	doc.Parse(linkSent("see " + address + " now").source)
	for _, s := range doc.Spans(&doc.Blocks[0]) {
		if s.Link == address && s.Text == address {
			return
		}
	}
	t.Error("the address is in pieces")
}

func TestSplitSkill(t *testing.T) {
	for _, c := range []struct{ text, name, rest string }{
		{"/review the last commit", "review", "the last commit"},
		{"$frontend-design", "frontend-design", ""},
		{"/plugin:skill a\nb", "plugin:skill", "a\nb"},
		{"/usr/bin/env is missing", "", "/usr/bin/env is missing"},
		{"$5 is too much", "", "$5 is too much"},
		{"please /review", "", "please /review"},
	} {
		if name, rest := splitSkill(c.text); name != c.name || rest != c.rest {
			t.Errorf("splitSkill(%q) = %q, %q; want %q, %q", c.text, name, rest, c.name, c.rest)
		}
	}
}

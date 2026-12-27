package ui

import (
	"strings"
	"testing"
)

func TestMarkdownHTMLBlocks(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"center div unwraps", `<div align="center"><b>Title</b></div>`, `**Title**`},
		{"p align right", `<p align=right>right side</p>`, `right side`},
		{"img is an image", `<img src="logo.png" alt="Logo" width="80">`, `![Logo](<logo.png#w=80>)`},
		{"br breaks the line", "<p>one<br>two<br/>three</p>", "one\\\ntwo\\\nthree"},
		{"a href is a link", `<p>see <a href="https://x.y/a b">the docs</a></p>`, `see [the docs](<https://x.y/a b>)`},
		{"unknown tags keep their text", `<foo-bar x=1>kept <blink>text</blink></foo-bar>`, `kept text`},
		{"script drops with its content", "<div>a<script>alert(1)</script>b<style>p{}</style></div>", `ab`},
		{"headings and markdown escaped", "<h2>Use *stars* and #tags</h2>", `## Use \*stars\* and \#tags`},
		{"list", "<ul><li>one</li><li>two</li></ul>", "- one\n\n- two"},
		{"summary bold", "<details><summary>More</summary>inside</details>", "**More**\n\ninside"},
		{"linked badges are images", `<p><a href="https://ci"><img src="b.svg" alt="CI"></a> <a href="x">text</a></p>`, `![CI](<b.svg>) [text](<x>)`},
		{"comments drop", "<!-- hidden --><p>shown</p>", `shown`},
		{"tags alone show nothing", `</div>`, ``},
	}
	for _, tc := range cases {
		if got := markdownHTML(tc.src); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestMarkdownHTMLInlineAndCode(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"img line", `<img src="../lithe-plugin-alma-herdr/.artifacts/translation/translation-bilingual-light.png" alt="Alma Herdr 插件双语翻译效果">`,
			`![Alma Herdr 插件双语翻译效果](<../lithe-plugin-alma-herdr/.artifacts/translation/translation-bilingual-light.png>)`},
		{"inline img", `before <img src="pic.png" alt="Pic"> after`, `before ![Pic](<pic.png>) after`},
		{"inline a", `see <a href="https://x.y">docs</a> now`, `see [docs](<https://x.y>) now`},
		{"inline br", `one<br>two`, "one\\\ntwo"},
		{"unknown tag drops", `a <custom-thing x=1>kept</custom-thing> b`, `a kept b`},
		{"autolink stays", `see <https://x.y> now`, `see <https://x.y> now`},
		{"inline code stays", "`<img src=\"pic.png\">`", "`<img src=\"pic.png\">`"},
		{"code fence stays", "```html\n<img src=\"pic.png\">\n```", "```html\n<img src=\"pic.png\">\n```"},
		{"plain markdown stays", "**bold** [link](x) *em*", "**bold** [link](x) *em*"},
	}
	for _, tc := range cases {
		if got := markdownHTML(tc.src); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestMarkdownHTMLReadmeBlock(t *testing.T) {
	src := "<div align=\"center\">\n" +
		"<img src=\"logo.png\" width=\"80\" alt=\"logo\">\n" +
		"<h1>Project Title</h1>\n" +
		"<p align=\"center\">A <b>bold</b> tagline<br>second line <a href=\"https://x.y\">docs</a></p>\n" +
		"</div>\n\n" +
		"Left paragraph that is long enough to tell where it starts\n"
	got := markdownHTML(src)
	for _, tag := range []string{"<div", "<img", "</", "<h1", "<p", "<a "} {
		if strings.Contains(got, tag) {
			t.Fatalf("HTML %q shows in %q", tag, got)
		}
	}
	for _, text := range []string{"![logo](<logo.png#w=80>)", "# Project Title", "**bold**", "tagline", "second line", "[docs](<https://x.y>)", "Left paragraph"} {
		if !strings.Contains(got, text) {
			t.Errorf("%q missing from %q", text, got)
		}
	}
}

package ui

import (
	"html"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// HTML that agents and READMEs write in replies: Viva's Markdown does not interpret HTML, so
// convert the tags readers see into Markdown before rendering. Ported from Alma's
// ui/markdown/htmlblock.go: containers unwrap, <img> is an image, <br> a line break, <a href> a
// link, headings, lists and rules their own Markdown, formatting tags their Markdown or plain
// text, and scripts, styles and similar tags drop with their content.

// htmlContainers unwrap: their content shows in their place.
var htmlContainers = map[string]bool{
	"div": true, "p": true, "center": true, "section": true, "article": true, "header": true, "footer": true,
	"main": true, "aside": true, "nav": true, "figure": true, "figcaption": true, "picture": true, "blockquote": true,
	"details": true, "table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true, "td": true, "th": true,
	"dl": true, "dt": true, "dd": true, "address": true, "hgroup": true, "body": true, "html": true, "pre": true,
}

// htmlBlockTags start a block of HTML when a line begins with one of them.
var htmlBlockTags = func() map[string]bool {
	m := map[string]bool{
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "hr": true, "ul": true, "ol": true,
		"li": true, "summary": true,
	}
	for name := range htmlContainers {
		m[name] = true
	}
	return m
}()

// htmlInlineMarkers are the formatting tags Viva's Markdown has a spelling for.
var htmlInlineMarkers = map[string]string{
	"b": "**", "strong": "**", "i": "*", "em": "*", "code": "`", "kbd": "`",
	"s": "~~", "del": "~~", "strike": "~~",
}

// htmlInline are formatting tags without a Markdown spelling: their text stays.
var htmlInline = map[string]bool{
	"b": true, "strong": true, "i": true, "em": true, "u": true, "ins": true, "s": true, "del": true, "strike": true,
	"code": true, "kbd": true, "samp": true, "mark": true, "sub": true, "sup": true, "small": true, "cite": true,
	"dfn": true, "var": true, "abbr": true, "q": true, "time": true, "big": true, "data": true, "bdi": true, "bdo": true,
	"span": true, "font": true,
}

// htmlDropped drop with their content.
var htmlDropped = map[string]bool{
	"script": true, "style": true, "head": true, "title": true, "template": true, "noscript": true, "iframe": true,
	"object": true, "svg": true, "math": true, "select": true, "textarea": true, "button": true,
}

// htmlElements are the other elements a paragraph's inline HTML drops, keeping their text.
var htmlElements = func() map[string]bool {
	m := map[string]bool{
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "hr": true, "ul": true, "ol": true,
		"li": true, "summary": true, "source": true, "video": true, "audio": true, "label": true, "caption": true,
		"colgroup": true, "col": true, "meta": true, "link": true, "picture": true, "track": true,
	}
	for k := range htmlContainers {
		m[k] = true
	}
	return m
}()

// htmlKnownTag reports whether name is a tag we convert or drop.
func htmlKnownTag(name string) bool {
	return name == "img" || name == "a" || name == "br" || htmlInline[name] || htmlDropped[name] ||
		htmlElements[name] || htmlBlockTags[name]
}

// htmlTag is a tag of an HTML block.
type htmlTag struct {
	name    string
	closing bool
	self    bool
	attrs   map[string]string
	raw     string
}

// htmlTokens splits s into text and tags; comments, doctypes and processing instructions drop.
func htmlTokens(s string) (out []any) {
	for len(s) > 0 {
		lt := strings.IndexByte(s, '<')
		if lt < 0 {
			out = append(out, s)
			break
		}
		if lt > 0 {
			out = append(out, s[:lt])
			s = s[lt:]
		}
		switch {
		case strings.HasPrefix(s, "<!--"):
			end := strings.Index(s, "-->")
			if end < 0 {
				return out
			}
			s = s[end+3:]
			continue
		case strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?"):
			end := strings.IndexByte(s, '>')
			if end < 0 {
				return out
			}
			s = s[end+1:]
			continue
		}
		t, n, ok := htmlParseTag(s)
		if !ok && strings.IndexByte(s, '>') < 0 {
			return out
		}
		if !ok {
			out = append(out, "<")
			s = s[1:]
			continue
		}
		out = append(out, t)
		s = s[n:]
	}
	return out
}

// htmlParseTag reads the tag s begins with, and its length.
func htmlParseTag(s string) (htmlTag, int, bool) {
	var t htmlTag
	i := 1
	if i < len(s) && s[i] == '/' {
		t.closing = true
		i++
	}
	start := i
	for i < len(s) && (htmlAlnum(s[i]) || s[i] == '-' || s[i] == ':') {
		i++
	}
	if i == start || !htmlAlpha(s[start]) {
		return t, 0, false
	}
	t.name = strings.ToLower(s[start:i])
	for i < len(s) {
		for i < len(s) && htmlSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			return t, 0, false
		}
		if s[i] == '>' {
			t.raw = s[:i+1]
			return t, i + 1, true
		}
		if s[i] == '/' {
			if i+1 < len(s) && s[i+1] == '>' {
				t.self = true
				t.raw = s[:i+2]
				return t, i + 2, true
			}
			i++
			continue
		}
		ks := i
		for i < len(s) && !htmlSpace(s[i]) && s[i] != '=' && s[i] != '>' && s[i] != '/' {
			i++
		}
		key := strings.ToLower(s[ks:i])
		for i < len(s) && htmlSpace(s[i]) {
			i++
		}
		val := ""
		if i < len(s) && s[i] == '=' {
			i++
			for i < len(s) && htmlSpace(s[i]) {
				i++
			}
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				q := s[i]
				end := strings.IndexByte(s[i+1:], q)
				if end < 0 {
					return t, 0, false
				}
				val = s[i+1 : i+1+end]
				i += end + 2
			} else {
				vs := i
				for i < len(s) && !htmlSpace(s[i]) && s[i] != '>' {
					i++
				}
				val = s[vs:i]
			}
		}
		if key != "" {
			if t.attrs == nil {
				t.attrs = map[string]string{}
			}
			t.attrs[key] = html.UnescapeString(val)
		}
	}
	return t, 0, false
}

func htmlAlpha(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' }
func htmlAlnum(b byte) bool { return htmlAlpha(b) || b >= '0' && b <= '9' }
func htmlSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' }

// htmlMdEscape escapes the characters Markdown would read as its syntax in HTML's text.
var htmlMdEscape = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "#", `\#`, "!", `\!`,
	"|", `\|`, "~", `\~`, "$", `\$`, "<", `\<`, ">", `\>`, "+", `\+`, "-", `\-`, "=", `\=`,
)

// markdownHTML converts the HTML blocks and inline tags of a Markdown source into Markdown.
// Fenced code blocks stay as they are.
func markdownHTML(source string) string {
	if !strings.Contains(source, "<") {
		return source
	}
	lines := strings.Split(source, "\n")
	var out []string
	fenceOn := false
	var fenceChar byte
	fenceLen := 0
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if fenceOn {
			out = append(out, line)
			if strings.HasPrefix(trimmed, strings.Repeat(string(fenceChar), fenceLen)) && strings.Trim(trimmed, string(fenceChar)) == "" {
				fenceOn = false
			}
			i++
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenceChar = trimmed[0]
			n := 0
			for n < len(trimmed) && trimmed[n] == fenceChar {
				n++
			}
			fenceLen = n
			fenceOn = true
			out = append(out, line)
			i++
			continue
		}
		if isHTMLBlockStart(line) {
			j := i
			var block []string
			for j < len(lines) && strings.TrimSpace(lines[j]) != "" {
				block = append(block, lines[j])
				j++
			}
			out = append(out, convertHTMLBlock(strings.Join(block, "\n")))
			i = j
			continue
		}
		out = append(out, convertInlineHTML(line))
		i++
	}
	return strings.Join(out, "\n")
}

// isHTMLBlockStart reports whether line begins a block of HTML.
func isHTMLBlockStart(line string) bool {
	t := strings.TrimSpace(line)
	if len(t) == 0 || t[0] != '<' {
		return false
	}
	if strings.HasPrefix(t, "<!--") || strings.HasPrefix(t, "<!") || strings.HasPrefix(t, "<?") {
		return true
	}
	tag, _, ok := htmlParseTag(t)
	return ok && htmlBlockTags[tag.name]
}

// convertHTMLBlock turns one block of HTML into Markdown.
func convertHTMLBlock(src string) string {
	var line strings.Builder
	prefix := ""
	var lines []string
	flushes := 0
	flushLine := func() {
		flushes++
		text := strings.TrimSpace(line.String())
		line.Reset()
		for strings.HasSuffix(text, "\\\n") {
			text = strings.TrimSpace(strings.TrimSuffix(text, "\\\n"))
		}
		if text != "" && htmlHasText(text) {
			lines = append(lines, prefix+text)
		}
		prefix = ""
	}
	var lists []string
	type link struct {
		href    string
		pos     int
		flushes int
	}
	var links []link
	drop := ""
	space := false
	for _, tok := range htmlTokens(src) {
		if text, ok := tok.(string); ok {
			if drop != "" {
				continue
			}
			words := strings.Fields(text)
			if len(words) == 0 {
				space = true
				continue
			}
			if (space || htmlSpace(text[0])) && line.Len() > 0 && !strings.HasSuffix(line.String(), "\n") {
				line.WriteByte(' ')
			}
			line.WriteString(htmlMdEscape.Replace(strings.Join(words, " ")))
			space = htmlSpace(text[len(text)-1])
			continue
		}
		t := tok.(htmlTag)
		if drop != "" {
			if t.closing && t.name == drop {
				drop = ""
			}
			continue
		}
		if htmlDropped[t.name] {
			if !t.closing && !t.self {
				drop = t.name
			}
			continue
		}
		if space && line.Len() > 0 {
			line.WriteByte(' ')
		}
		space = false
		switch {
		case t.name == "br":
			if line.Len() > 0 {
				line.WriteString("\\\n")
			}
		case t.name == "img":
			line.WriteString(htmlImageMarkdown(t))
		case t.name == "a":
			if t.closing {
				if len(links) > 0 {
					l := links[len(links)-1]
					links = links[:len(links)-1]
					s := line.String()
					switch {
					case l.href == "":
					case l.flushes == flushes && l.pos < len(s) && htmlImagesOnly.MatchString(s[l.pos+1:]):
						line.Reset()
						line.WriteString(s[:l.pos] + s[l.pos+1:])
					default:
						line.WriteString("](<" + strings.ReplaceAll(l.href, ">", "%3E") + ">)")
					}
				}
			} else if !t.self {
				href := strings.TrimSpace(t.attrs["href"])
				links = append(links, link{href: href, pos: line.Len(), flushes: flushes})
				if href != "" {
					line.WriteString("[")
				}
			}
		case htmlInlineMarkers[t.name] != "":
			line.WriteString(htmlInlineMarkers[t.name])
		case len(t.name) == 2 && t.name[0] == 'h' && t.name[1] >= '1' && t.name[1] <= '6':
			flushLine()
			if !t.closing {
				prefix = strings.Repeat("#", int(t.name[1]-'0')) + " "
			}
		case t.name == "hr":
			flushLine()
			lines = append(lines, "---")
		case t.name == "ul" || t.name == "ol":
			flushLine()
			if t.closing {
				if len(lists) > 0 {
					lists = lists[:len(lists)-1]
				}
			} else if !t.self {
				lists = append(lists, t.name)
			}
		case t.name == "li":
			flushLine()
			if !t.closing {
				marker := "- "
				if len(lists) > 0 && lists[len(lists)-1] == "ol" {
					marker = "1. "
				}
				prefix = strings.Repeat("   ", max(len(lists)-1, 0)) + marker
			}
		case t.name == "summary":
			if t.closing {
				line.WriteString("**")
				flushLine()
			} else {
				flushLine()
				line.WriteString("**")
			}
		case htmlContainers[t.name]:
			flushLine()
		case htmlInline[t.name] || htmlElements[t.name]:
			// Formatting without a Markdown spelling drops, keeping its text.
		}
	}
	flushLine()
	return strings.Join(lines, "\n\n")
}

// convertInlineHTML turns the HTML tags of a normal Markdown line into Markdown, leaving inline
// code spans and Markdown alone.
func convertInlineHTML(line string) string {
	if !strings.Contains(line, "<") {
		return line
	}
	var b strings.Builder
	type openLink struct{ href string }
	var links []openLink
	for i := 0; i < len(line); {
		c := line[i]
		if c == '`' {
			n := 1
			for i+n < len(line) && line[i+n] == '`' {
				n++
			}
			end := strings.Index(line[i+n:], strings.Repeat("`", n))
			if end < 0 {
				b.WriteString(line[i:])
				break
			}
			b.WriteString(line[i : i+n+end+n])
			i += n + end + n
			continue
		}
		if c != '<' {
			b.WriteByte(c)
			i++
			continue
		}
		if isAutolink(line[i:]) {
			b.WriteByte(c)
			i++
			continue
		}
		t, n, ok := htmlParseTag(line[i:])
		if !ok {
			b.WriteByte(c)
			i++
			continue
		}
		if !htmlKnownTag(t.name) {
			i += n // unknown tags drop, keeping their text
			continue
		}
		switch {
		case t.name == "img":
			b.WriteString(htmlImageMarkdown(t))
		case t.name == "br":
			b.WriteString("\\\n")
		case t.name == "a":
			if t.closing {
				if len(links) > 0 {
					l := links[len(links)-1]
					links = links[:len(links)-1]
					if l.href != "" {
						b.WriteString("](<" + strings.ReplaceAll(l.href, ">", "%3E") + ">)")
					}
				}
			} else if !t.self {
				href := strings.TrimSpace(t.attrs["href"])
				links = append(links, openLink{href: href})
				if href != "" {
					b.WriteByte('[')
				}
			}
		case htmlInlineMarkers[t.name] != "":
			b.WriteString(htmlInlineMarkers[t.name])
		}
		i += n
	}
	return b.String()
}

// htmlImageMarkdown is the Markdown of one <img>: the alt text and the source, with a numeric
// width kept as a #w= suffix that markdownImage scales the bitmap to.
func htmlImageMarkdown(t htmlTag) string {
	src := strings.TrimSpace(t.attrs["src"])
	if src == "" {
		return htmlMdEscape.Replace(t.attrs["alt"])
	}
	if w := htmlImageWidth(t); w > 0 {
		src += "#w=" + strconv.FormatFloat(float64(w), 'f', -1, 32)
	}
	return "![" + htmlMdEscape.Replace(t.attrs["alt"]) + "](<" + strings.ReplaceAll(src, ">", "%3E") + ">)"
}

// htmlImageWidth reads the pixel width attribute of an <img>, or 0.
func htmlImageWidth(t htmlTag) float32 {
	raw := strings.TrimSuffix(strings.TrimSpace(t.attrs["width"]), "px")
	if w, err := strconv.ParseFloat(raw, 32); err == nil && w > 0 {
		return float32(w)
	}
	return 0
}

// splitImageWidth separates the #w= width suffix htmlImageMarkdown adds from the source.
func splitImageWidth(dest string) (src string, width int) {
	if idx := strings.LastIndex(dest, "#w="); idx >= 0 {
		if w, err := strconv.ParseFloat(dest[idx+3:], 32); err == nil && w > 0 {
			return dest[:idx], max(1, int(math.Round(w)))
		}
	}
	return dest, 0
}

// isAutolink reports whether s starts with <scheme:...> or <user@host>, which Markdown keeps.
func isAutolink(s string) bool {
	end := strings.IndexByte(s, '>')
	if end < 0 {
		return false
	}
	body := s[1:end]
	if body == "" || strings.ContainsAny(body, " \t\n") {
		return false
	}
	return strings.Contains(body, "://") || strings.HasPrefix(body, "mailto:") || strings.Contains(body, "@")
}

// htmlHasText reports whether md has more than tags.
func htmlHasText(md string) bool {
	for _, tok := range htmlTokens(md) {
		if s, ok := tok.(string); ok && strings.TrimSpace(s) != "" {
			return true
		}
	}
	return false
}

// htmlImagesOnly matches the Markdown of images alone.
var htmlImagesOnly = regexp.MustCompile(`^\s*(?:!\[(?:\\.|[^\]\\])*\]\(<[^>]*>\)\s*)+$`)

// markdownImageRe matches the destination of one Markdown image.
var markdownImageRe = regexp.MustCompile(`!\[(?:\\.|[^\]\\])*\]\((?:<([^>]*)>|([^)\s]+))`)

// markdownImageDestinations are the images a reply draws inline from Markdown or HTML, so the
// pictures below it do not show them a second time.
func markdownImageDestinations(text string) map[string]bool {
	converted := markdownHTML(text)
	var out map[string]bool
	fenceOn := false
	var fenceChar byte
	fenceLen := 0
	for _, line := range strings.Split(converted, "\n") {
		trimmed := strings.TrimSpace(line)
		if fenceOn {
			if strings.HasPrefix(trimmed, strings.Repeat(string(fenceChar), fenceLen)) && strings.Trim(trimmed, string(fenceChar)) == "" {
				fenceOn = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenceChar = trimmed[0]
			fenceLen = 0
			for fenceLen < len(trimmed) && trimmed[fenceLen] == fenceChar {
				fenceLen++
			}
			fenceOn = true
			continue
		}
		for _, m := range markdownImageRe.FindAllStringSubmatch(line, -1) {
			dest := m[1]
			if dest == "" {
				dest = m[2]
			}
			if dest == "" {
				continue
			}
			if out == nil {
				out = map[string]bool{}
			}
			dest, _ = splitImageWidth(dest)
			out[dest] = true
			out[filepath.Clean(dest)] = true
		}
	}
	return out
}


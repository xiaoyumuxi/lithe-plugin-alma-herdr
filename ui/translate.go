package ui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"

	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// AI translation of the agent's thinking and replies. The mode is the user's choice, off by
// default; the target is the interface language. The blocks shown are sent to the host's
// configured AI provider through Options.Translate; code, commands and blocks already in the
// target language are skipped first.

const (
	translateOriginal    = ""
	translateTranslation = "translation"
	translateBilingual   = "bilingual"

	translationBatchBlocks = 12
	translationBatchBytes  = 8 << 10
	translationInflight    = 2
	translationPendingMax  = 256
	translationCachedMax   = 2048
	translationCachedTrim  = 512
	translationParsedMax   = 64
	translationParsedTrim  = 32
	translationRetryAfter  = 2 * time.Minute
	translationCallTimeout = 2 * time.Minute
	// translationMaxBlockBytes keeps one block well inside the host's 32 KiB prompt limit.
	translationMaxBlockBytes = 12 << 10
)

// translationStore belongs to the painting thread.
type translationStore struct {
	target     string
	generation uint64
	revision   uint64
	armed      bool
	queue      []translationQueueItem
	pending    map[string]bool
	got        map[string]string
	order      []string
	skip       map[string]bool
	failed     map[string]time.Time
	inflight   map[uint64]*translationFlight
	next       uint64
	lastLog    time.Time
	parsed     map[string]*translationParsed
	parsedKeys []string
}

type translationQueueItem struct {
	key, text string
}

type translationFlight struct {
	cancel context.CancelFunc
}

// translationParsed is the block split of one source text for one target language, with the
// translated views made for the store revision.
type translationParsed struct {
	lines     []string
	blocks    []translationBlock
	revision  uint64
	replace   string
	bilingual string
}

type translationBlock struct {
	Text       string
	Start, End int
	Indent     string
	Key        string
}

// translationResult is what a paint shows for one entry: in replace mode Text is the source with
// translated blocks in place of their originals, and in bilingual mode Text holds only the
// translated blocks, empty while none arrived.
type translationResult struct {
	Mode string
	Text string
}

func (s *translationStore) resetPending(cancel bool) {
	if cancel {
		for _, flight := range s.inflight {
			if flight != nil && flight.cancel != nil {
				flight.cancel()
			}
		}
	}
	s.inflight = map[uint64]*translationFlight{}
	s.pending = map[string]bool{}
	s.queue = nil
	s.armed = false
	s.generation++
	s.revision++
}

func normalizeTranslateMode(mode string) string {
	switch mode {
	case translateTranslation, translateBilingual:
		return mode
	}
	return translateOriginal
}

func nextTranslateMode(mode string) string {
	switch normalizeTranslateMode(mode) {
	case translateOriginal:
		return translateBilingual
	case translateBilingual:
		return translateTranslation
	}
	return translateOriginal
}

func translateModeLabel(mode string) string {
	switch normalizeTranslateMode(mode) {
	case translateBilingual:
		return i18n.T("herdr.translate.bilingual", "Bilingual")
	case translateTranslation:
		return i18n.T("herdr.translate.translation", "Translation")
	}
	return i18n.T("herdr.translate.original", "Original")
}

// setTranslateMode stores the mode and starts over when translation turns off.
func (a *App) setTranslateMode(mode string) {
	mode = normalizeTranslateMode(mode)
	if a.prefs.translateMode() == mode {
		return
	}
	a.prefs.setTranslateMode(mode)
	if mode == translateOriginal {
		a.translation.resetPending(true)
	}
	a.wake()
}

// translationSettings is the mode, target language code and its name in the prompt in force now.
func (a *App) translationSettings() (mode, target, name string) {
	mode = a.prefs.translateMode()
	if mode == translateOriginal || a.opts.Translate == nil {
		return translateOriginal, "", ""
	}
	if i18n.Current() == i18n.Chinese {
		return mode, "zh-Hans", "Simplified Chinese (简体中文)"
	}
	return mode, "en", "English"
}

// translationSystem is the instruction sent with a batch of blocks.
func translationSystem(targetName string) string {
	return "You translate chunks of an AI coding agent's thinking or reply into " + targetName + " for a reader who follows along while it is written. " +
		"Input: a JSON array of strings; each is one markdown block (a paragraph, a heading, a list item or a quote), in order. " +
		"Output: ONLY a JSON array of strings with the SAME length and order, each the translation of the input at that index. " +
		"Keep the markdown of each block: heading hashes, list markers and numbers, quote markers, **bold**, *italics* and links. " +
		"Keep HTML tags and their attributes (for example <img src=... alt=...>, <a href=...>, <br>) exactly as written. " +
		"Never translate anything inside `backticks`, file paths, URLs, command lines, flags, code identifiers, version numbers, error messages or log lines: copy them exactly. " +
		"Translate naturally, the way a senior engineer writes; keep technical terms that are usually left in English (API, commit, PR, token…). " +
		"If a block is already in " + targetName + ", return it unchanged. Never add notes, never merge or split blocks, no code fences around the output."
}

// translatedText returns the translation view of source, queueing blocks that are still missing
// when the entry is settled.
func (a *App) translatedText(source string, settled bool) translationResult {
	mode, target, _ := a.translationSettings()
	if mode == translateOriginal || source == "" {
		return translationResult{Mode: translateOriginal}
	}
	s := &a.translation
	if s.target != target {
		s.target = target
		s.resetPending(true)
	}
	if s.got == nil {
		s.got = map[string]string{}
	}
	if s.pending == nil {
		s.pending = map[string]bool{}
	}
	if s.skip == nil {
		s.skip = map[string]bool{}
	}
	if s.failed == nil {
		s.failed = map[string]time.Time{}
	}
	parsed := a.parsedTranslation(source, target)
	now := time.Now()
	added := false
	for i := range parsed.blocks {
		block := &parsed.blocks[i]
		if block.Key == "" {
			continue
		}
		if _, ok := s.got[block.Key]; ok {
			continue
		}
		if s.skip[block.Key] || s.pending[block.Key] {
			continue
		}
		if at, ok := s.failed[block.Key]; ok && now.Sub(at) < translationRetryAfter {
			continue
		}
		if !settled || len(s.queue) >= translationPendingMax {
			continue
		}
		s.pending[block.Key] = true
		s.queue = append(s.queue, translationQueueItem{key: block.Key, text: block.Text})
		added = true
	}
	if added && !s.armed {
		s.armed = true
		a.later(func() { a.flushTranslations() })
	}
	if parsed.revision != s.revision {
		parsed.replace = replaceTranslationBlocks(parsed.lines, parsed.blocks, s.got)
		parsed.bilingual = translatedBlocks(parsed.blocks, s.got)
		parsed.revision = s.revision
	}
	if mode == translateTranslation {
		return translationResult{Mode: mode, Text: parsed.replace}
	}
	return translationResult{Mode: mode, Text: parsed.bilingual}
}

// parsedTranslation is the cached block split of source for target.
func (a *App) parsedTranslation(source, target string) *translationParsed {
	s := &a.translation
	if s.parsed == nil {
		s.parsed = map[string]*translationParsed{}
	}
	cacheKey := translationCacheKey(target, source)
	if parsed := s.parsed[cacheKey]; parsed != nil {
		return parsed
	}
	blocks := splitTranslationBlocks(source)
	for i := range blocks {
		if len(blocks[i].Text) <= translationMaxBlockBytes && translationShouldAsk(blocks[i].Text, target) {
			blocks[i].Key = translationCacheKey(target, blocks[i].Text)
		}
	}
	parsed := &translationParsed{lines: strings.Split(source, "\n"), blocks: blocks, revision: ^uint64(0)}
	if len(s.parsed) >= translationParsedMax {
		trim := min(len(s.parsedKeys), translationParsedTrim)
		for _, key := range s.parsedKeys[:trim] {
			delete(s.parsed, key)
		}
		s.parsedKeys = append([]string(nil), s.parsedKeys[trim:]...)
	}
	s.parsed[cacheKey] = parsed
	s.parsedKeys = append(s.parsedKeys, cacheKey)
	return parsed
}

// translationCacheKey is the cache key of one block for one target language.
func translationCacheKey(target, text string) string {
	sum := sha256.Sum256([]byte(target + "\x00" + text))
	return hex.EncodeToString(sum[:12])
}

// flushTranslations sends the queued blocks, at most two batches at a time.
func (a *App) flushTranslations() {
	s := &a.translation
	s.armed = false
	mode, target, targetName := a.translationSettings()
	translate := a.opts.Translate
	if mode == translateOriginal || target == "" || translate == nil {
		if len(s.queue) > 0 || len(s.inflight) > 0 || len(s.pending) > 0 {
			s.target = ""
			s.resetPending(true)
		}
		return
	}
	if s.target != target {
		s.target = target
		s.resetPending(true)
	}
	if len(s.queue) == 0 {
		return
	}
	if s.inflight == nil {
		s.inflight = map[uint64]*translationFlight{}
	}
	now := time.Now()
	for len(s.inflight) < translationInflight && len(s.queue) > 0 {
		var texts, keys []string
		size := 0
		for len(s.queue) > 0 && len(texts) < translationBatchBlocks {
			item := s.queue[0]
			if len(texts) > 0 && size+len(item.text) > translationBatchBytes {
				break
			}
			s.queue = s.queue[1:]
			if _, ok := s.got[item.key]; ok {
				delete(s.pending, item.key)
				continue
			}
			if at, ok := s.failed[item.key]; ok && now.Sub(at) < translationRetryAfter {
				delete(s.pending, item.key)
				continue
			}
			texts = append(texts, item.text)
			keys = append(keys, item.key)
			size += len(item.text)
		}
		if len(texts) == 0 {
			continue
		}
		payload, err := json.Marshal(texts)
		if err != nil {
			for _, key := range keys {
				delete(s.pending, key)
				s.failed[key] = now
			}
			continue
		}
		id := s.next
		s.next++
		flight := &translationFlight{}
		s.inflight[id] = flight
		generation := s.generation
		ctx, cancel := context.WithTimeout(context.Background(), translationCallTimeout)
		flight.cancel = cancel
		system := translationSystem(targetName)
		go func() {
			text, callErr := translate(ctx, system, string(payload))
			var translations []string
			if callErr == nil {
				translations, callErr = parseTranslationAnswer(text, len(texts))
			}
			cancel()
			a.later(func() {
				s := &a.translation
				if s.inflight[id] != flight || s.generation != generation || s.target != target {
					return
				}
				delete(s.inflight, id)
				now := time.Now()
				for i, key := range keys {
					delete(s.pending, key)
					if callErr == nil && i < len(translations) {
						translation := strings.TrimSpace(translations[i])
						if translation == "" || translation == texts[i] {
							s.skip[key] = true
							continue
						}
						s.got[key] = translation
						s.order = append(s.order, key)
						s.revision++
						delete(s.failed, key)
						continue
					}
					s.failed[key] = now
				}
				if callErr != nil && !errors.Is(callErr, context.Canceled) {
					a.translationFailed(callErr)
				}
				if len(s.got) > translationCachedMax {
					trim := min(len(s.order), len(s.got)-translationCachedMax+translationCachedTrim)
					for _, key := range s.order[:trim] {
						delete(s.got, key)
					}
					s.order = append([]string(nil), s.order[trim:]...)
					s.revision++
				}
				a.flushTranslations()
			})
		}()
	}
}

// translationFailed records a failed batch at most once a minute.
func (a *App) translationFailed(err error) {
	s := &a.translation
	now := time.Now()
	if !s.lastLog.IsZero() && now.Sub(s.lastLog) < time.Minute {
		return
	}
	s.lastLog = now
	if a.opts.Failed != nil {
		a.opts.Failed("translate", err)
	}
}

// parseTranslationAnswer reads the model's JSON array, strictly as long as the blocks. A single
// block also accepts a plain answer when the model skipped the array.
func parseTranslationAnswer(raw string, count int) ([]string, error) {
	cleaned := strings.TrimSpace(raw)
	if strings.HasPrefix(cleaned, "```") {
		if _, body, ok := strings.Cut(cleaned, "\n"); ok {
			cleaned = strings.TrimSpace(body)
		}
	}
	cleaned = strings.TrimSpace(strings.TrimSuffix(cleaned, "```"))
	if cleaned == "" {
		return nil, errors.New("empty translation")
	}
	var parsed any
	err := json.Unmarshal([]byte(cleaned), &parsed)
	if err != nil {
		start, end := strings.IndexByte(cleaned, '['), strings.LastIndexByte(cleaned, ']')
		if start >= 0 && end > start {
			err = json.Unmarshal([]byte(cleaned[start:end+1]), &parsed)
		} else {
			err = errors.New("invalid translation")
		}
	}
	if err != nil {
		if count == 1 {
			return []string{cleaned}, nil
		}
		return nil, errors.New("invalid translation")
	}
	items, ok := parsed.([]any)
	if !ok {
		if count == 1 {
			if text, ok := parsed.(string); ok && strings.TrimSpace(text) != "" {
				return []string{strings.TrimSpace(text)}, nil
			}
		}
		return nil, errors.New("invalid translation")
	}
	if len(items) != count {
		return nil, errors.New("invalid translation")
	}
	out := make([]string, count)
	for i, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, errors.New("invalid translation")
		}
		out[i] = strings.TrimSpace(text)
	}
	return out, nil
}

// renderTranslatedMarkdown draws text as a translation under the original.
func (a *App) renderTranslatedMarkdown(p theme.Palette, ps *paneState, key, text string, width float32, cwd string, note bool) {
	a.renderMarkdownStyled(p, ps, key, text, width, cwd, note, true, nil)
}

// renderTranslatedSection marks the translation off with a quiet rule and the muted ink.
func (a *App) renderTranslatedSection(p theme.Palette, ps *paneState, key, text string, width float32, cwd string, note bool) {
	ui.Key("tr-" + key)
	ui.Row().FillWidth().Gap(9).Items(ui.Stretch).MarginTop(3.25).Children(func() {
		ui.Container().Width(2).Radius(theme.RadiusCode).Background(p.Border).Shrink(0)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
			a.renderTranslatedMarkdown(p, ps, key+":tr", text, width-11, cwd, note)
		})
	})
}

// renderTranslateButton draws the header's one-click switch: Original -> Bilingual -> Translation.
func (a *App) renderTranslateButton(p theme.Palette) {
	mode := a.prefs.translateMode()
	label := i18n.T("herdr.translate.button", "AI translation: {{mode}}", "mode", translateModeLabel(mode))
	ink := p.MutedForeground
	if mode != translateOriginal {
		ink = p.Primary
	}
	ui.Key("translate")
	b := ui.ButtonBase(label).Tooltip(label).Size(theme.IconButtonSize, theme.IconButtonSize).Radius(theme.RadiusRow).Center().Shrink(0).
		Hover(ui.Look{}.Background(p.Hover))
	b.Children(func() {
		ui.Icon(iconLanguages).Size(14, 14).Color(ink).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
	})
	if b.Clicked() {
		a.setTranslateMode(nextTranslateMode(mode))
	}
}

// replaceTranslationBlocks puts the translated blocks in place of their originals, keeping the
// original text where no translation arrived yet.
func replaceTranslationBlocks(lines []string, blocks []translationBlock, got map[string]string) string {
	out := append([]string(nil), lines...)
	changed := false
	for i := len(blocks) - 1; i >= 0; i-- {
		block := blocks[i]
		if block.Key == "" {
			continue
		}
		translated, ok := got[block.Key]
		if !ok {
			continue
		}
		replacement := strings.Split(indentTranslation(translated, block.Indent), "\n")
		out = append(out[:block.Start], append(replacement, out[block.End+1:]...)...)
		changed = true
	}
	if !changed {
		return strings.Join(lines, "\n")
	}
	return strings.Join(out, "\n")
}

// translatedBlocks joins the translations of blocks, keeping list items on separate lines.
func translatedBlocks(blocks []translationBlock, got map[string]string) string {
	var sb strings.Builder
	prevItem := false
	for _, block := range blocks {
		if block.Key == "" {
			continue
		}
		translated, ok := got[block.Key]
		if !ok || translated == "" {
			continue
		}
		item := block.Text != "" && strings.ContainsRune("-*+0123456789", rune(block.Text[0]))
		if sb.Len() > 0 {
			if item && prevItem {
				sb.WriteByte('\n')
			} else {
				sb.WriteString("\n\n")
			}
		}
		sb.WriteString(indentTranslation(translated, block.Indent))
		prevItem = item
	}
	return sb.String()
}

// indentTranslation puts text at indent on every line.
func indentTranslation(text, indent string) string {
	text = strings.TrimSpace(text)
	if indent == "" {
		return text
	}
	return indent + strings.ReplaceAll(text, "\n", "\n"+indent)
}

// Block splitting follows the markdown the agent writes: paragraphs, headings, list items and
// quotes are translated; code fences, tables, rules and HTML are left as they are.

type translationBlockKind int

const (
	translationPara translationBlockKind = iota
	translationHeading
	translationItem
	translationQuote
	translationSkip
)

var (
	translationFenceRe   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	translationHeadingRe = regexp.MustCompile(`^ {0,3}#{1,6}(\s|$)`)
	translationItemRe    = regexp.MustCompile(`^\s*([-*+]|\d{1,9}[.)])\s+\S`)
	translationQuoteRe   = regexp.MustCompile(`^ {0,3}>`)
	translationTableRe   = regexp.MustCompile(`^\s*\|`)
	translationHTMLRe    = regexp.MustCompile(`^\s*</?[A-Za-z][^>]*>\s*$`)
)

// isTranslationRule reports whether line is a markdown horizontal rule.
func isTranslationRule(line string) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) {
		return false
	}
	ch := line[i]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	n := 0
	for ; i < len(line); i++ {
		switch c := line[i]; {
		case c == ch:
			n++
		case c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v':
		default:
			return false
		}
	}
	return n >= 3
}

func translationBlockKindOf(line string) translationBlockKind {
	switch {
	case translationHeadingRe.MatchString(line):
		return translationHeading
	case isTranslationRule(line) || translationTableRe.MatchString(line) || translationHTMLRe.MatchString(line):
		return translationSkip
	case translationItemRe.MatchString(line):
		return translationItem
	case translationQuoteRe.MatchString(line):
		return translationQuote
	}
	return translationPara
}

// splitTranslationBlocks cuts source into the blocks translation sends and replaces.
func splitTranslationBlocks(source string) []translationBlock {
	lines := strings.Split(source, "\n")
	type run struct {
		kind       translationBlockKind
		start, end int
	}
	var out []translationBlock
	var cur *run
	var fence struct {
		ch  byte
		len int
		on  bool
	}
	closeCur := func() {
		if cur == nil {
			return
		}
		raw := strings.Join(lines[cur.start:cur.end+1], "\n")
		text := strings.TrimSpace(raw)
		if text != "" && cur.kind != translationSkip {
			first := lines[cur.start]
			indent := first[:len(first)-len(strings.TrimLeft(first, " \t"))]
			out = append(out, translationBlock{Text: text, Start: cur.start, End: cur.end, Indent: indent})
		}
		cur = nil
	}
	for i, line := range lines {
		if fence.on {
			if m := translationFenceRe.FindStringSubmatch(line); m != nil && m[1][0] == fence.ch && len(m[1]) >= fence.len && strings.TrimSpace(line) == m[1] {
				fence.on = false
			}
			continue
		}
		if m := translationFenceRe.FindStringSubmatch(line); m != nil {
			closeCur()
			fence.ch, fence.len, fence.on = m[1][0], len(m[1]), true
			continue
		}
		if strings.TrimSpace(line) == "" {
			closeCur()
			continue
		}
		kind := translationBlockKindOf(line)
		if cur != nil {
			joins := false
			switch kind {
			case translationPara:
				joins = cur.kind != translationHeading && cur.kind != translationSkip
			case translationQuote:
				joins = cur.kind == translationQuote
			case translationSkip:
				joins = cur.kind == translationSkip
			}
			if joins {
				cur.end = i
				continue
			}
			closeCur()
		}
		cur = &run{kind: kind, start: i, end: i}
	}
	closeCur()
	return out
}

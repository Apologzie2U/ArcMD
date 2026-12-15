// Package wiki finds the links between documents and the tags written in
// their text: [[Name]] links to the document named Name, as Obsidian's and
// Logseq's do, and #tag marks a document with a tag. Both are plain text in
// the document, so they survive Markdown and need no format of their own.
// The package has no dependency on the window or the document model.
package wiki

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Link is a [[target]] in a text. Start and End are the byte offsets of
// the whole link, brackets included; Target is the document's name, without
// an alias after "|" or a heading after "#", and Label what the link shows.
type Link struct {
	Start, End int
	Target     string
	Label      string
}

// htmlCommentSpans returns [start, end) byte intervals of closed <!-- ... -->
// HTML comments in text so comment blocks do not create backlinks or tags.
func htmlCommentSpans(text string) [][2]int {
	return htmlCommentSpansExcluding(text, nil)
}

func htmlCommentSpansExcluding(text string, skip [][2]int) [][2]int {
	if !strings.Contains(text, "<!--") {
		return nil
	}
	var out [][2]int
	for i := 0; i < len(text); {
		at := strings.Index(text[i:], "<!--")
		if at < 0 {
			break
		}
		start := i + at
		if skipTo, inside := inSpans(start, skip); inside {
			i = skipTo
			continue
		}
		end := strings.Index(text[start+4:], "-->")
		if end < 0 {
			break
		}
		stop := start + 4 + end + 3
		out = append(out, [2]int{start, stop})
		i = stop
	}
	return out
}

func normalizeSpans(spans [][2]int, limit int) [][2]int {
	if len(spans) == 0 || limit <= 0 {
		return nil
	}
	var valid [][2]int
	for _, sp := range spans {
		a, z := max(0, sp[0]), min(limit, sp[1])
		if a < z {
			valid = append(valid, [2]int{a, z})
		}
	}
	if len(valid) == 0 {
		return nil
	}
	sort.Slice(valid, func(i, j int) bool {
		if valid[i][0] != valid[j][0] {
			return valid[i][0] < valid[j][0]
		}
		return valid[i][1] < valid[j][1]
	})
	out := valid[:1]
	for _, sp := range valid[1:] {
		last := &out[len(out)-1]
		if sp[0] <= last[1] {
			if sp[1] > last[1] {
				last[1] = sp[1]
			}
		} else {
			out = append(out, sp)
		}
	}
	return out
}

func mergeSpans(a, b [][2]int) [][2]int {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 {
		return a
	}
	combined := make([][2]int, 0, len(a)+len(b))
	combined = append(combined, a...)
	combined = append(combined, b...)
	return normalizeSpans(combined, int(^uint(0)>>1))
}

func inSpans(pos int, spans [][2]int) (int, bool) {
	for _, sp := range spans {
		if pos < sp[0] {
			return 0, false
		}
		if pos < sp[1] {
			return sp[1], true
		}
	}
	return 0, false
}

func endsAt(pos int, spans [][2]int) bool {
	for _, sp := range spans {
		if sp[1] == pos {
			return true
		}
		if sp[0] > pos {
			return false
		}
	}
	return false
}

func nextSpanStart(pos int, spans [][2]int, limit int) int {
	for _, sp := range spans {
		if sp[0] > pos {
			if sp[0] < limit {
				return sp[0]
			}
			return limit
		}
	}
	return limit
}

func overlapsSpans(start, end int, spans [][2]int) bool {
	for _, sp := range spans {
		if sp[0] >= end {
			return false
		}
		if sp[1] > start {
			return true
		}
	}
	return false
}

// Links returns the links in text, in order. A link stays on one line and
// holds no brackets.
func Links(text string) []Link {
	return LinksExcluding(text, nil)
}

// LinksExcluding returns the links in text outside skip byte intervals.
func LinksExcluding(text string, skip [][2]int) []Link {
	normSkip := normalizeSpans(skip, len(text))
	comments := htmlCommentSpansExcluding(text, normSkip)
	excluded := mergeSpans(normSkip, comments)
	var out []Link
	for i := 0; i < len(text); {
		at := strings.Index(text[i:], "[[")
		if at < 0 {
			break
		}
		start := i + at
		if skipTo, inside := inSpans(start, excluded); inside {
			i = skipTo
			continue
		}
		rest := text[start+2:]
		end := strings.Index(rest, "]]")
		if end < 0 {
			break
		}
		inner := rest[:end]
		if strings.ContainsAny(inner, "[]\n") {
			// "[[a [[b]]": the link is the innermost.
			i = start + 1
			continue
		}
		stop := start + 2 + end + 2
		if overlapsSpans(start, stop, excluded) {
			i = stop
			continue
		}
		if start > 0 && text[start-1] == '!' {
			// Obsidian embeds ("![[...]]") attach files or blocks rather than linking notes.
			i = stop
			continue
		}
		target, label := Parse(inner)
		if target != "" {
			out = append(out, Link{Start: start, End: stop, Target: target, Label: label})
		}
		i = stop
	}
	return out
}

// Parse splits what is inside a link's brackets into the document's name
// and the label it shows: "Name|label", "Name#heading".
func Parse(inner string) (target, label string) {
	target, alias, hasAlias := strings.Cut(inner, "|")
	target, _, _ = strings.Cut(target, "#")
	target = strings.TrimSpace(target)
	label = target
	if hasAlias && strings.TrimSpace(alias) != "" {
		label = strings.TrimSpace(alias)
	}
	return target, label
}

// Same reports whether two names are the same document's: case and the
// spaces around them do not count.
func Same(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// LinksTo reports whether text links to the document named name.
func LinksTo(text, name string) bool {
	if !strings.Contains(text, "[[") {
		return false
	}
	for _, l := range Links(text) {
		if Same(l.Target, name) {
			return true
		}
	}
	return false
}

// ReferencesAny reports whether text contains a wikilink or note embed whose
// target matches any of names.
func ReferencesAny(text string, names ...string) bool {
	if len(names) == 0 || !strings.Contains(text, "[[") {
		return false
	}
	for _, l := range Links(text) {
		for _, name := range names {
			if name != "" && Same(l.Target, name) {
				return true
			}
		}
	}
	for _, emb := range Embeds(text) {
		for _, name := range names {
			if name != "" && Same(emb.Target, name) {
				return true
			}
		}
	}
	return false
}

// Rename makes the links to the document named from link to the one named
// to, keeping their aliases and headings, and reports whether any changed.
func Rename(text, from, to string) (string, bool) {
	return RenameMany(text, [][2]string{{from, to}})
}

// RenameMany rewrites wikilinks and note embeds matching any [from, to] pair in
// a single pass, keeping their aliases and headings, and reports whether any
// changed. Earlier pairs take precedence when targets overlap.
func RenameMany(text string, pairs [][2]string) (string, bool) {
	var valid [][2]string
	for _, p := range pairs {
		if p[0] == "" || p[1] == "" || Same(p[0], p[1]) {
			continue
		}
		valid = append(valid, p)
	}
	if len(valid) == 0 || !strings.Contains(text, "[[") {
		return text, false
	}
	links := Links(text)
	for _, embed := range Embeds(text) {
		links = append(links, Link{Start: embed.Start + 1, End: embed.End, Target: embed.Target})
	}
	sort.Slice(links, func(first, second int) bool { return links[first].Start < links[second].Start })
	var b strings.Builder
	last, changed := 0, false
	for _, l := range links {
		replacement := ""
		matched := false
		for _, p := range valid {
			if Same(l.Target, p[0]) {
				replacement = p[1]
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		inner := text[l.Start+2 : l.End-2]
		// Keep whatever follows the name: "#heading", "|alias".
		cut := len(inner)
		if i := strings.IndexAny(inner, "#|"); i >= 0 {
			cut = i
		}
		b.WriteString(text[last:l.Start])
		b.WriteString("[[" + replacement + inner[cut:] + "]]")
		last, changed = l.End, true
	}
	if !changed {
		return text, false
	}
	b.WriteString(text[last:])
	return b.String(), true
}

// Tag is a #tag in a text: Start and End are its byte offsets, the "#"
// included, and Name the tag without it.
type Tag struct {
	Start, End int
	Name       string
}

// tagRune reports whether r may be part of a tag's name: letters (Chinese
// included), digits, and _ - /.
func tagRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '/'
}

// Tags returns the tags in text, in order. A tag starts a line or follows a
// space or punctuation, so "C#" and "a#b" and URLs' fragments are none, and
// its name holds a letter, so "#1" is a number, not a tag.
func Tags(text string) []Tag {
	return TagsExcluding(text, nil)
}

// TagsExcluding returns the tags in text outside skip byte intervals.
func TagsExcluding(text string, skip [][2]int) []Tag {
	normSkip := normalizeSpans(skip, len(text))
	comments := htmlCommentSpansExcluding(text, normSkip)
	excluded := mergeSpans(normSkip, comments)
	var out []Tag
	for i := 0; i < len(text); {
		at := strings.IndexByte(text[i:], '#')
		if at < 0 {
			break
		}
		start := i + at
		if skipTo, inside := inSpans(start, excluded); inside {
			i = skipTo
			continue
		}
		i = start + 1
		if start > 0 && !endsAt(start, excluded) {
			// After a space or punctuation, as "。#旅行", but not after a
			// letter, a digit or a path ("C#", "a#b", "x/#frag").
			prev, _ := utf8.DecodeLastRuneInString(text[:start])
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) || strings.ContainsRune("/#&_.:=?-@\\`'\"", prev) {
				continue
			}
		}
		end := start + 1
		limit := nextSpanStart(start, excluded, len(text))
		letter := false
		for end < limit {
			r, n := utf8.DecodeRuneInString(text[end:])
			if !tagRune(r) {
				break
			}
			letter = letter || unicode.IsLetter(r)
			end += n
		}
		name := strings.TrimRight(text[start+1:end], "/-")
		if !letter || name == "" {
			continue
		}
		out = append(out, Tag{Start: start, End: start + 1 + len(name), Name: name})
		i = start + 1 + len(name)
	}
	return out
}

// TagNames returns the distinct tags of text, in the order first written,
// each as first spelled.
func TagNames(text string) []string {
	return TagNamesExcluding(text, nil)
}

// TagNamesExcluding returns the distinct tags in text outside skip byte intervals.
func TagNamesExcluding(text string, skip [][2]int) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range TagsExcluding(text, skip) {
		k := strings.ToLower(t.Name)
		if !seen[k] {
			seen[k] = true
			out = append(out, t.Name)
		}
	}
	return out
}

// MarkdownTags returns the tags in raw Markdown outside code blocks, math
// blocks, inline code, and code/kbd HTML elements.
func MarkdownTags(md string) []Tag {
	return TagsExcluding(md, MarkdownCodeSpans(md))
}

// MarkdownTagNames returns distinct tags in raw Markdown outside code and math.
func MarkdownTagNames(md string) []string {
	return TagNamesExcluding(md, MarkdownCodeSpans(md))
}

// MarkdownLinks returns [[links]] in raw Markdown outside code and math.
func MarkdownLinks(md string) []Link {
	return LinksExcluding(md, MarkdownCodeSpans(md))
}

// MarkdownCodeSpans returns sorted, merged [start, end) byte intervals of code
// blocks, math blocks, inline code spans, and <pre>/<code>/<kbd> elements in
// raw Markdown.
func MarkdownCodeSpans(md string) [][2]int {
	if !strings.ContainsAny(md, "`~$<") {
		return nil
	}
	var spans [][2]int
	addSpan := func(start, end int) {
		if end <= start {
			return
		}
		if n := len(spans); n > 0 && start <= spans[n-1][1] {
			if end > spans[n-1][1] {
				spans[n-1][1] = end
			}
			return
		}
		spans = append(spans, [2]int{start, end})
	}

	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceQuoteDepth := 0
	fenceStart := 0

	inMath := false
	mathQuoteDepth := 0
	mathStart := 0

	inComment := false
	inCodeTag := ""
	codeTagStart := 0

	for pos := 0; pos < len(md); {
		lineStart := pos
		nl := strings.IndexByte(md[pos:], '\n')
		var lineEnd int
		var nextPos int
		if nl >= 0 {
			lineEnd = pos + nl
			nextPos = lineEnd + 1
		} else {
			lineEnd = len(md)
			nextPos = len(md)
		}
		line := strings.TrimSuffix(md[lineStart:lineEnd], "\r")
		pos = nextPos

		if inFence {
			rest := line
			if fenceQuoteDepth > 0 {
				var gotDepth int
				gotDepth, rest = stripUpToQuotes(line, fenceQuoteDepth)
				if gotDepth < fenceQuoteDepth {
					addSpan(fenceStart, lineStart)
					inFence = false
					goto normalLine
				}
			}
			if isClosingFenceLine(rest, fenceChar, fenceLen) {
				addSpan(fenceStart, lineEnd)
				inFence = false
			}
			continue
		}

		if inMath {
			rest := line
			if mathQuoteDepth > 0 {
				var gotDepth int
				gotDepth, rest = stripUpToQuotes(line, mathQuoteDepth)
				if gotDepth < mathQuoteDepth {
					addSpan(mathStart, lineStart)
					inMath = false
					goto normalLine
				}
			}
			if strings.TrimSpace(rest) == "$$" {
				addSpan(mathStart, lineEnd)
				inMath = false
			}
			continue
		}

	normalLine:
		if !inComment && inCodeTag == "" {
			qDepth, afterQuotes := stripQuotePrefixes(line)
			if ch, n, ok := isOpeningFenceLine(afterQuotes); ok {
				inFence = true
				fenceChar = ch
				fenceLen = n
				fenceQuoteDepth = qDepth
				fenceStart = lineStart
				continue
			}
			tr := strings.TrimSpace(afterQuotes)
			if tr == "$$" {
				inMath = true
				mathQuoteDepth = qDepth
				mathStart = lineStart
				continue
			}
			if len(tr) >= 4 && strings.HasPrefix(tr, "$$") && strings.HasSuffix(tr, "$$") {
				addSpan(lineStart, lineEnd)
				continue
			}
		}

		for i := 0; i < len(line); {
			if inCodeTag != "" {
				if closeEnd, ok := findClosingCodeTag(line[i:], inCodeTag); ok {
					addSpan(codeTagStart, lineStart+i+closeEnd)
					inCodeTag = ""
					i += closeEnd
					continue
				}
				break
			}
			if inComment {
				end := strings.Index(line[i:], "-->")
				if end < 0 {
					break
				}
				inComment = false
				i += end + 3
				continue
			}
			if strings.HasPrefix(line[i:], "<!--") {
				inComment = true
				i += 4
				continue
			}
			if line[i] == '\\' && i+1 < len(line) && (line[i+1] == '`' || line[i+1] == '$') {
				i += 2
				continue
			}
			if strings.HasPrefix(line[i:], "$$") {
				if closeRel := strings.Index(line[i+2:], "$$"); closeRel >= 0 {
					end := i + 2 + closeRel + 2
					addSpan(lineStart+i, lineStart+end)
					i = end
					continue
				}
			}
			if line[i] == '`' {
				ticks := 1
				for i+ticks < len(line) && line[i+ticks] == '`' {
					ticks++
				}
				if closeRel := findExactBacktickRun(line[i+ticks:], ticks); closeRel >= 0 {
					end := i + ticks + closeRel + ticks
					addSpan(lineStart+i, lineStart+end)
					i = end
					continue
				}
				i += ticks
				continue
			}
			if line[i] == '<' {
				if tag, gt, selfClosing, ok := parseOpeningCodeTag(line[i:]); ok {
					afterOpen := i + gt + 1
					if selfClosing {
						addSpan(lineStart+i, lineStart+afterOpen)
						i = afterOpen
						continue
					}
					if closeEnd, closed := findClosingCodeTag(line[afterOpen:], tag); closed {
						addSpan(lineStart+i, lineStart+afterOpen+closeEnd)
						i = afterOpen + closeEnd
						continue
					}
					inCodeTag = tag
					codeTagStart = lineStart + i
					break
				}
			}
			i++
		}
	}

	if inFence {
		addSpan(fenceStart, len(md))
	}
	if inMath {
		addSpan(mathStart, len(md))
	}
	if inCodeTag != "" {
		addSpan(codeTagStart, len(md))
	}
	return spans
}

func stripQuotePrefixes(line string) (int, string) {
	depth := 0
	s := line
	for {
		i := 0
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < len(s) && s[i] == '>' {
			depth++
			s = s[i+1:]
			continue
		}
		return depth, s
	}
}

func stripUpToQuotes(line string, maxDepth int) (int, string) {
	depth := 0
	s := line
	for depth < maxDepth {
		i := 0
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < len(s) && s[i] == '>' {
			depth++
			s = s[i+1:]
			continue
		}
		break
	}
	return depth, s
}

func isOpeningFenceLine(line string) (byte, int, bool) {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return 0, 0, false
	}
	ch := line[i]
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	n := j - i
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.IndexByte(line[j:], '`') >= 0 {
		return 0, 0, false
	}
	return ch, n, true
}

func isClosingFenceLine(line string, ch byte, minLen int) bool {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	if j-i < minLen {
		return false
	}
	return strings.TrimSpace(line[j:]) == ""
}

func findExactBacktickRun(s string, count int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		if j-i == count {
			return i
		}
		i = j
	}
	return -1
}

func parseOpeningCodeTag(s string) (tag string, gt int, selfClosing bool, ok bool) {
	for _, cand := range []string{"pre", "code", "kbd"} {
		n := len(cand)
		if len(s) > n+1 && strings.EqualFold(s[1:1+n], cand) {
			next := s[1+n]
			if next == '>' || next == ' ' || next == '\t' || next == '/' {
				gtIdx := strings.IndexByte(s, '>')
				if gtIdx < 0 {
					return "", 0, false, false
				}
				self := gtIdx > 1 && s[gtIdx-1] == '/'
				return cand, gtIdx, self, true
			}
		}
	}
	return "", 0, false, false
}

func findClosingCodeTag(s, tag string) (end int, ok bool) {
	prefix := "</" + tag
	for i := 0; i <= len(s)-len(prefix)-1; i++ {
		if s[i] != '<' || s[i+1] != '/' {
			continue
		}
		if strings.EqualFold(s[i:i+len(prefix)], prefix) {
			j := i + len(prefix)
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			if j < len(s) && s[j] == '>' {
				return j + 1, true
			}
		}
	}
	return 0, false
}

// Open reports the start of an unfinished link before the end of text, as
// "see [[Pro", and what has been typed of its name: the editor offers the
// documents to complete it with. An embed's "![[" opens it too, with embed.
func Open(text string) (start int, typed string, embed bool, ok bool) {
	at := strings.LastIndex(text, "[[")
	if at < 0 {
		return 0, "", false, false
	}
	embed = at > 0 && text[at-1] == '!'
	typed = text[at+2:]
	if strings.ContainsAny(typed, "[]\n") || utf8.RuneCountInString(typed) > 60 {
		return 0, "", false, false
	}
	return at, typed, embed, true
}

// RenameTag renames the tag from, ignoring case, to to in text, and the
// tags under it with it: #工作/2026 follows #工作. A tag named to already
// is where from merges.
func RenameTag(text, from, to string) (string, bool) {
	from = strings.TrimPrefix(from, "#")
	to = strings.TrimPrefix(to, "#")
	if from == "" || to == "" {
		return text, false
	}
	var b strings.Builder
	last, changed := 0, false
	for _, t := range Tags(text) {
		name := t.Name
		rest := ""
		switch {
		case strings.EqualFold(name, from):
		case len(name) > len(from) && strings.EqualFold(name[:len(from)], from) && name[len(from)] == '/':
			rest = name[len(from):]
		default:
			continue
		}
		b.WriteString(text[last:t.Start])
		b.WriteString("#" + to + rest)
		last, changed = t.End, true
	}
	if !changed {
		return text, false
	}
	b.WriteString(text[last:])
	return b.String(), true
}

// ValidTag reports whether name can be a tag: what Tags reads as one whole.
func ValidTag(name string) bool {
	name = strings.TrimPrefix(name, "#")
	tags := Tags("#" + name)
	return len(tags) == 1 && tags[0].Name == name
}

// TagSlot maps a tag name deterministically into [0, count), grouping
// hierarchical subtags (#work/2026) with their root (#work) and folding case.
func TagSlot(name string, count int) int {
	if count <= 1 {
		return 0
	}
	s := strings.TrimSpace(strings.TrimPrefix(name, "#"))
	if root, _, ok := strings.Cut(s, "/"); ok && root != "" {
		s = root
	}
	s = strings.ToLower(s)
	var h uint64 = 14695981039346656037
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	// MurmurHash3 64-bit finalizer so short CJK/ASCII tags spread evenly.
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33
	return int(h % uint64(count))
}

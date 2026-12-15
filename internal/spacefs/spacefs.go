// Package spacefs is a read-only view of one space's documents for an
// agent that answers questions about them: every document is seen as
// Markdown, numbered by line, whatever its file format, and the tools an
// agent explores with (Glob, Grep, Read, Outline, Links, Overview) return
// text written for a model to read. Nothing here writes a file.
//
// A line of a page maps back to the top-level block it came from, so an
// answer that cites "path#L12" can open the document at that block.
//
// The package does not depend on the window: the app supplies how a file
// becomes a Page (the document model and Markdown export live above it),
// and the open documents' unsaved text as live pages.
package spacefs

import (
	"container/list"
	"errors"
	"fmt"
	"html"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/vault"
)

// Part is one top-level block's Markdown and the block's ID ("" when the
// file has no stable IDs, as Markdown files do not).
type Part struct {
	Block string
	Text  string
}

// Span is the lines of a page one top-level block takes, 1-based and
// inclusive. Index is the block's position among the top-level blocks,
// which finds it again when its ID changes, as a Markdown file's do each
// time it is read.
type Span struct {
	Block    string
	Index    int
	From, To int
}

// Page is a document as the agent reads it.
type Page struct {
	// Title is the page's first heading, or the file's name.
	Title      string
	Lines      []string
	PlainLines []string
	Spans      []Span
}

// Location describes a line range in human terms: the document's title, its
// enclosing section heading (if distinct from Title), a plain-text excerpt of
// the recalled passage, and the top-level block Span it maps to.
type Location struct {
	Title   string
	Section string
	Excerpt string
	From    int
	To      int
	Span    Span
	OK      bool
}

// PageOf joins the parts with blank lines, as Markdown export does, and
// keeps which lines each came from.
func PageOf(name string, parts []Part) *Page {
	p := &Page{Title: vault.Title(name)}
	seenContent := false
	prevEmpty := false
	for i, part := range parts {
		isEmpty := part.Text == ""
		if i > 0 {
			switch {
			case isEmpty:
			case prevEmpty:
				if seenContent {
					p.Lines = append(p.Lines, "")
				}
			default:
				p.Lines = append(p.Lines, "")
			}
		}
		lines := strings.Split(strings.TrimRight(part.Text, "\n"), "\n")
		from := len(p.Lines) + 1
		p.Lines = append(p.Lines, lines...)
		p.Spans = append(p.Spans, Span{Block: part.Block, Index: i, From: from, To: len(p.Lines)})
		if !isEmpty {
			seenContent = true
		}
		prevEmpty = isEmpty
	}
	p.PlainLines = make([]string, len(p.Lines))
	for i, l := range p.Lines {
		p.PlainLines[i] = stripInlineMarkup(l)
	}
	for _, l := range p.Lines {
		if t, ok := strings.CutPrefix(l, "# "); ok {
			if clean := strings.TrimSpace(stripInlineMarkup(t)); clean != "" {
				// A citation can outlive its page. Don't pin the full chapter
				// through a short heading sliced from a plain line.
				p.Title = strings.Clone(clean)
				break
			}
		}
	}
	return p
}

// Locate is the top-level block that holds line n, if any.
func (p *Page) Locate(n int) (Span, bool) {
	for _, s := range p.Spans {
		if n >= s.From && n <= s.To {
			return s, true
		}
		if n < s.From {
			// A blank line between blocks belongs to the one after it.
			return s, true
		}
	}
	return Span{}, false
}

// SectionAt returns the nearest Markdown heading at or above 1-based line n
// outside fenced code and math blocks.
func (p *Page) SectionAt(n int) string {
	if len(p.Lines) == 0 {
		return ""
	}
	limit := min(max(n, 1), len(p.Lines))
	fence := ""
	heading := ""
	for i := 0; i < limit; i++ {
		l := p.Lines[i]
		t := strings.TrimSpace(l)
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") {
			fence = t[:strings.IndexFunc(t+"x", func(r rune) bool { return r != '`' })]
			continue
		}
		if t == "$$" {
			fence = "$$"
			continue
		}
		if strings.HasPrefix(l, "#") {
			level := len(l) - len(strings.TrimLeft(l, "#"))
			if level >= 1 && level <= 6 && strings.HasPrefix(l[level:], " ") {
				if h := strings.TrimSpace(stripInlineMarkup(l[level:])); h != "" {
					heading = h
				}
			}
		}
	}
	return strings.Clone(heading)
}

// Describe summarizes lines [from, to] (1-based, inclusive) with their
// enclosing section heading and a clean plain-text excerpt.
func (p *Page) Describe(from, to int) Location {
	if p == nil || len(p.Lines) == 0 {
		title := ""
		if p != nil {
			title = p.Title
		}
		return Location{Title: title, From: from, To: to}
	}
	if from < 1 {
		from = 1
	}
	if to < from {
		to = from
	}
	clampedFrom := min(from, len(p.Lines))
	clampedTo := min(to, len(p.Lines))
	span, ok := p.Locate(clampedFrom)
	sec := p.SectionAt(clampedFrom)
	if strings.EqualFold(sec, p.Title) {
		sec = ""
	}
	var pieces []string
	collect := func(a, b int, skipHeadings bool) {
		for i := a; i <= b && i <= len(p.Lines); i++ {
			raw := strings.TrimSpace(p.Lines[i-1])
			if raw == "" || raw == "---" || strings.HasPrefix(raw, "```") || raw == "$$" {
				continue
			}
			if skipHeadings && strings.HasPrefix(raw, "#") {
				continue
			}
			clean := excerptLine(p.Lines[i-1])
			if clean != "" {
				pieces = append(pieces, clean)
			}
			if len(pieces) >= 2 {
				break
			}
		}
	}
	collect(clampedFrom, clampedTo, true)
	if len(pieces) == 0 && ok {
		collect(span.From, span.To, true)
	}
	if len(pieces) == 0 {
		// Cited a heading line directly: look right below the heading for context.
		collect(clampedFrom+1, min(len(p.Lines), clampedFrom+4), true)
	}
	if len(pieces) == 0 {
		collect(clampedFrom, clampedTo, false)
	}
	excerpt := strings.Join(pieces, " ")
	n := 0
	for i := range excerpt {
		if n == 96 {
			excerpt = strings.TrimSpace(excerpt[:i]) + "…"
			break
		}
		n++
	}
	return Location{
		Title:   p.Title,
		Section: sec,
		Excerpt: excerpt,
		From:    clampedFrom,
		To:      clampedTo,
		Span:    span,
		OK:      ok,
	}
}

var (
	htmlTagStripRe  = regexp.MustCompile(`<[^>]+>`)
	mdLinkStripRe   = regexp.MustCompile(`!?\[([^\[\]]*)\]\([^()\n]*\)`)
	wikiAliasRe     = regexp.MustCompile(`\[\[([^\[\]|]+)\|([^\[\]]+)\]\]`)
	wikiSimpleRe    = regexp.MustCompile(`\[\[([^\[\]]+)\]\]`)
	alertPrefixRe   = regexp.MustCompile(`^\[![A-Za-z]+\]\s*`)
	orderedMarkerRe = regexp.MustCompile(`^\d+[.)]\s+`)
	multiSpaceRe    = regexp.MustCompile(`\s+`)
	inlineMarkers   = strings.NewReplacer("**", "", "__", "", "~~", "", "==", "", "`", "")
)

func stripInlineMarkup(s string) string {
	// Reuse plain lines in both views instead of allocating a second
	// copy of the text and compiling a replacer for every line.
	if !strings.ContainsAny(s, "<&[*_~=`") {
		return s
	}
	out := htmlTagStripRe.ReplaceAllString(s, "")
	out = html.UnescapeString(out)
	out = mdLinkStripRe.ReplaceAllString(out, "$1")
	out = wikiAliasRe.ReplaceAllString(out, "$2")
	out = wikiSimpleRe.ReplaceAllString(out, "$1")
	return inlineMarkers.Replace(out)
}

func excerptLine(s string) string {
	t := strings.TrimSpace(s)
	for strings.HasPrefix(t, ">") {
		t = strings.TrimSpace(t[1:])
	}
	t = alertPrefixRe.ReplaceAllString(t, "")
	if strings.HasPrefix(t, "#") {
		lvl := len(t) - len(strings.TrimLeft(t, "#"))
		if lvl >= 1 && lvl <= 6 && strings.HasPrefix(t[lvl:], " ") {
			t = strings.TrimSpace(t[lvl:])
		}
	}
	switch {
	case strings.HasPrefix(t, "- [ ] "), strings.HasPrefix(t, "* [ ] "):
		t = "☐ " + t[6:]
	case strings.HasPrefix(t, "- [x] "), strings.HasPrefix(t, "- [X] "), strings.HasPrefix(t, "* [x] "), strings.HasPrefix(t, "* [X] "):
		t = "☑ " + t[6:]
	case strings.HasPrefix(t, "- "), strings.HasPrefix(t, "* "), strings.HasPrefix(t, "+ "):
		t = t[2:]
	default:
		t = orderedMarkerRe.ReplaceAllString(t, "")
	}
	if strings.HasPrefix(t, "|") && strings.HasSuffix(t, "|") {
		cells := strings.Split(strings.Trim(t, "|"), "|")
		var kept []string
		for _, cell := range cells {
			c := strings.TrimSpace(cell)
			if c != "" && strings.Trim(c, "-: ") != "" {
				kept = append(kept, c)
			}
		}
		t = strings.Join(kept, " · ")
	}
	t = stripInlineMarkup(t)
	return strings.TrimSpace(multiSpaceRe.ReplaceAllString(t, " "))
}

// Render turns a document file's content into a Page; name is the file's
// name, telling .arcmd from Markdown.
type Render func(name, content string) (*Page, error)

// Doc is a document of the space.
type Doc struct {
	Path     string
	Modified time.Time
	Size     int64
}

type cached struct {
	path string
	cost int64
	size int64
	mod  time.Time
	page *Page
	err  error
}

// A single overview or grep may read the whole space. Keep a working set of
// recently read pages, independently of live edits and any in-flight readers.
const (
	pageCacheBudget = 8 << 20
	pageCacheLimit  = 256
)

// Pages include two line indexes and block spans. Account for their backing
// arrays as well as text, since short paragraphs can cost more than the file.
// Plain lines may share text with Lines, so this is a conservative estimate.
func pageCost(p *Page, fileSize int64) int64 {
	if p == nil {
		return 0
	}
	var text, plain int64
	for _, s := range p.Lines {
		text += int64(len(s))
	}
	for _, s := range p.PlainLines {
		plain += int64(len(s))
	}
	cost := int64(cap(p.Lines)+cap(p.PlainLines))*16 + int64(cap(p.Spans))*40
	for _, s := range p.Spans {
		cost += int64(len(s.Block))
	}
	return cost + max(text, fileSize) + plain + int64(len(p.Title))
}

// FS is the documents of one space folder. It is safe for concurrent use:
// the agent reads on its own goroutine while the window updates the live
// pages.
type FS struct {
	Root   string
	render Render

	mu         sync.Mutex
	cache      map[string]*list.Element
	recent     list.List // *cached, most recently used first
	cacheBytes int64
	generation uint64
	live       map[string]*Page
	files      vault.Files
}

// New returns the view of the space folder at root.
func New(root string, render Render) *FS {
	return &FS{Root: root, render: render, cache: map[string]*list.Element{}}
}

// SetFiles limits this view to explicitly opened files. Passing an empty map
// gives an empty collection, not access to a directory. nil restores a folder.
func (f *FS) SetFiles(files map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !maps.Equal(f.files, files) || (f.files == nil) != (files == nil) {
		clear(f.cache)
		f.recent.Init()
		f.cacheBytes = 0
		f.generation++
	}
	f.files = maps.Clone(files)
}

func (f *FS) selection() vault.Files {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.files // immutable after SetFiles publishes it
}

func (f *FS) location(rel string) (string, string, error) {
	if files := f.selection(); files != nil {
		full, err := files.Resolve(rel)
		return filepath.Dir(full), filepath.Base(full), err
	}
	return f.Root, rel, nil
}

// SetLive replaces the pages of the documents open with unsaved edits, by
// path, which the tools read in place of the files.
func (f *FS) SetLive(pages map[string]*Page) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.live = pages
}

// Docs are the space's documents, in the vault's order, with their
// modification times. A folder that cannot be read is an error; files that
// cannot be stat'ed are left out.
func (f *FS) Docs() ([]Doc, error) {
	var list []vault.Doc
	var err error
	if files := f.selection(); files != nil {
		list = files.List()
	} else {
		list, err = vault.List(f.Root)
	}
	if err != nil {
		return nil, err
	}
	docs := make([]Doc, 0, len(list))
	for _, d := range list {
		root, rel, err := f.location(d.Path)
		if err != nil {
			continue
		}
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		docs = append(docs, Doc{Path: d.Path, Modified: info.ModTime(), Size: info.Size()})
	}
	f.mu.Lock()
	for _, p := range sortedKeys(f.live) {
		if !hasDoc(docs, p) {
			docs = append(docs, Doc{Path: p, Modified: time.Now()})
		}
	}
	f.mu.Unlock()
	return docs, nil
}

func hasDoc(docs []Doc, p string) bool {
	for _, d := range docs {
		if d.Path == p {
			return true
		}
	}
	return false
}

// ErrNotDocument is a path that is not one of the space's documents.
var ErrNotDocument = errors.New("not a document of this space")

func cleanRel(rel string) string {
	rel = strings.ReplaceAll(strings.TrimSpace(rel), `\`, "/")
	return strings.TrimPrefix(path.Clean("/"+rel), "/")
}

// Page reads the document at rel (slash-separated, relative to the
// space), its unsaved text when it is open with edits. Paths that leave the
// space, or are not documents, are refused.
func (f *FS) Page(rel string) (*Page, error) {
	rel = cleanRel(rel)
	if rel == "" || !vault.IsDocument(rel) || hidden(rel) {
		return nil, fmt.Errorf("%s: %w", rel, ErrNotDocument)
	}
	f.mu.Lock()
	if p := f.live[rel]; p != nil {
		f.mu.Unlock()
		return p, nil
	}
	generation := f.generation
	f.mu.Unlock()
	root, name, err := f.location(rel)
	if err != nil {
		return nil, err
	}
	abs, err := vault.Resolve(root, name)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s: no such document", rel)
		}
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", rel, ErrNotDocument)
	}
	f.mu.Lock()
	if elem := f.cache[rel]; elem != nil && generation == f.generation {
		c := elem.Value.(*cached)
		if c.size == info.Size() && c.mod.Equal(info.ModTime()) {
			f.recent.MoveToFront(elem)
			f.mu.Unlock()
			return c.page, c.err
		}
		f.evict(elem)
	}
	f.mu.Unlock()
	content, err := vault.Read(root, name)
	var page *Page
	if err == nil {
		page, err = f.render(rel, content)
	}
	// Text lines can slice the input string. Binary formats keep only
	// extracted text, even if the original contains many megabytes of images.
	backing := info.Size()
	if vault.IsPDF(name) || vault.IsEPUB(name) || vault.IsMDZ(name) {
		backing = 0
	}
	if cost := pageCost(page, backing); cost <= pageCacheBudget {
		f.mu.Lock()
		// A concurrent read may have populated the entry or SetFiles
		// may have switched to a different collection while we rendered.
		if generation == f.generation && f.cache[rel] == nil {
			for len(f.cache) >= pageCacheLimit || f.cacheBytes+cost > pageCacheBudget {
				f.evict(f.recent.Back())
			}
			f.cache[rel] = f.recent.PushFront(&cached{path: rel, cost: cost, size: info.Size(), mod: info.ModTime(), page: page, err: err})
			f.cacheBytes += cost
		}
		f.mu.Unlock()
	}
	return page, err
}

// evict removes one cached page with f.mu held.
func (f *FS) evict(elem *list.Element) {
	c := f.recent.Remove(elem).(*cached)
	delete(f.cache, c.path)
	f.cacheBytes -= c.cost
}

// hidden reports a path inside a hidden folder, as the space's own
// .arcmd history, which the vault never lists.
func hidden(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, ".") || seg == "node_modules" {
			return true
		}
	}
	return false
}

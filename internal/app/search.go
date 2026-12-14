package app

import (
	"bufio"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/database"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/mdz"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
)

// searchState is the command bar's full-text search: the index of every
// space's documents, and the hits last found, which the bar asks for
// every frame.
type searchState struct {
	index *search.Index
	// A pointer move or viewport resize does not change searchable text.
	overlay *search.Index
	// Footers and query results compare revisions so background documents
	// can reuse their results without keeping old workspace indexes alive.
	liveRevision uint64
	liveDocs     map[*document]liveStamp
	overlayReady bool
	// busy is set while a refresh runs, again when another was asked for
	// meanwhile.
	busy, again bool
	// writeSeq increments when an open document writes or reloads from disk;
	// indexedSeq records the writeSeq reflected by index.
	writeSeq, indexedSeq uint64
	// async refreshes on a goroutine, as the running app does; tests
	// refresh at once.
	async bool
	// hits were found for hitsKey.
	hits    []search.Hit
	hitsKey hitsKey
}

type liveStamp struct {
	revision uint64
	location place
}

type hitsKey struct {
	query        string
	liveRevision uint64
}

// extractText is the plain text a document file is searched by: its
// blocks' text, a line each, as the editor's find box sees it, and its
// page icon.
func extractText(name, content string) (search.Extracted, error) {
	if vault.IsPDF(name) {
		doc, err := pdfdoc.OpenBytes([]byte(content))
		if err != nil {
			return search.Extracted{}, nil
		}
		defer doc.Close()
		return search.Extracted{Text: doc.PlainText(200)}, nil
	}
	if vault.IsBook(name) {
		doc, err := bookdoc.OpenBytes(name, []byte(content))
		if err != nil {
			return search.Extracted{}, nil
		}
		defer doc.Close()
		return search.Extracted{Text: doc.PlainText(200)}, nil
	}
	if vault.IsMDZ(name) {
		arc, err := mdz.OpenBytes([]byte(content))
		if arc == nil {
			_ = err
			return search.Extracted{}, nil
		}
		defer arc.Close()
		return search.Extracted{Text: arc.PlainText(2 << 20)}, nil
	}
	if vault.IsWhiteboard(name) {
		scene, err := whiteboard.Decode(content)
		if err != nil {
			return search.Extracted{}, err
		}
		return search.Extracted{Text: scene.PlainText()}, nil
	}
	if vault.IsDatabase(name) {
		return extractDatabaseSearchText(name, content), nil
	}
	if strings.EqualFold(path.Ext(name), ".arcmd") {
		doc, err := model.Decode(content)
		if err != nil {
			return search.Extracted{}, err
		}
		text, codeSpans := doc.PlainTextAndCodeSpans()
		return search.Extracted{Text: text, Icon: doc.Icon, CodeSpans: codeSpans}, nil
	}
	text, icon, codeSpans := editor.ExtractMarkdownTextAndCodeSpans(content)
	if hasFrontmatterHeader(content) {
		if fm, _, hasFM, _ := database.SplitFrontmatter(content); hasFM && fm != nil && !fm.IsEmpty() {
			if fmText := extractFrontmatterSearchText(fm); fmText != "" {
				if text != "" {
					text += "\n" + fmText
				} else {
					text = fmText
				}
			}
		}
	}
	return search.Extracted{Text: text, Icon: icon, CodeSpans: codeSpans}, nil
}

func hasFrontmatterHeader(s string) bool {
	s = strings.TrimPrefix(s, "\xef\xbb\xbf")
	return strings.HasPrefix(s, "---\n") || strings.HasPrefix(s, "---\r\n")
}

const (
	largeMarkdownThreshold = 512 << 10
	maxIndexedPlainBytes   = 2 << 20
)

func extractDocumentFile(name, fullPath string, size int64) (search.Extracted, bool, error) {
	if vault.IsPDF(name) {
		doc, err := pdfdoc.Open(fullPath)
		if err != nil {
			return search.Extracted{}, true, nil
		}
		defer doc.Close()
		return search.Extracted{Text: doc.PlainText(200)}, true, nil
	}
	if vault.IsBook(name) {
		doc, err := bookdoc.Open(fullPath)
		if err != nil {
			return search.Extracted{}, true, nil
		}
		defer doc.Close()
		return search.Extracted{Text: doc.PlainText(200)}, true, nil
	}
	if vault.IsMDZ(name) {
		arc, err := mdz.Open(fullPath)
		if arc == nil {
			_ = err
			return search.Extracted{}, true, nil
		}
		defer arc.Close()
		return search.Extracted{Text: arc.PlainText(maxIndexedPlainBytes)}, true, nil
	}
	if vault.IsMarkdown(name) && size > largeMarkdownThreshold {
		ex, err := extractLargeMarkdownFile(fullPath)
		return ex, true, err
	}
	return search.Extracted{}, false, nil
}

func extractLargeMarkdownFile(fullPath string) (search.Extracted, error) {
	f, err := os.Open(fullPath)
	if err != nil {
		return search.Extracted{}, err
	}
	defer func() { _ = f.Close() }()

	r := bufio.NewReaderSize(f, 64<<10)
	var b strings.Builder
	var codeSpans [][2]int
	addSpan := func(start, end int) {
		if end <= start {
			return
		}
		if n := len(codeSpans); n > 0 && start <= codeSpans[n-1][1] {
			if end > codeSpans[n-1][1] {
				codeSpans[n-1][1] = end
			}
			return
		}
		codeSpans = append(codeSpans, [2]int{start, end})
	}
	var fmBuf strings.Builder
	inFM := false
	firstLine := true
	icon := ""

	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceQuoteDepth := 0
	fenceSpanStart := -1

	inMath := false
	mathQuoteDepth := 0
	mathSpanStart := -1

	flushSpan := func(spanStart *int) {
		if *spanStart >= 0 {
			addSpan(*spanStart, b.Len())
			*spanStart = -1
		}
	}

	emitLine := func(s string) int {
		if s == "" {
			return b.Len()
		}
		rem := maxIndexedPlainBytes - b.Len()
		if rem <= 0 {
			return b.Len()
		}
		if len(s) > rem {
			for rem > 0 && !utf8.RuneStart(s[rem]) {
				rem--
			}
			s = s[:rem]
		}
		start := b.Len()
		b.WriteString(s)
		b.WriteByte('\n')
		return start
	}

	for b.Len() < maxIndexedPlainBytes {
		line, readErr := r.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if firstLine {
				firstLine = false
				trimmed = strings.TrimPrefix(trimmed, "\xef\xbb\xbf")
				if trimmed == "---" {
					inFM = true
					fmBuf.WriteString("---\n")
					if readErr != nil {
						break
					}
					continue
				}
			} else if inFM {
				fmBuf.WriteString(trimmed)
				fmBuf.WriteByte('\n')
				if trimmed == "---" || trimmed == "..." {
					inFM = false
					if fm, _, hasFM, _ := database.SplitFrontmatter(fmBuf.String()); hasFM && fm != nil {
						if ic, ok := fm.Get("icon"); ok {
							icon = strings.TrimSpace(ic.Scalar)
						}
						if fmText := extractFrontmatterSearchText(fm); fmText != "" {
							b.WriteString(fmText)
							b.WriteByte('\n')
						}
					}
				} else if fmBuf.Len() > 64<<10 {
					inFM = false
				}
				if readErr != nil {
					break
				}
				continue
			}

			cleaned := stripDataURIs(trimmed)
			if inFence {
				contentLine := cleaned
				if fenceQuoteDepth > 0 {
					var gotDepth int
					gotDepth, contentLine = stripLargeUpToQuotes(cleaned, fenceQuoteDepth)
					if gotDepth < fenceQuoteDepth {
						flushSpan(&fenceSpanStart)
						inFence = false
						goto normalLargeLine
					}
				}
				if isLargeClosingFence(contentLine, fenceChar, fenceLen) {
					flushSpan(&fenceSpanStart)
					inFence = false
					goto nextLargeLine
				}
				if contentLine != "" {
					start := emitLine(contentLine)
					if fenceSpanStart < 0 {
						fenceSpanStart = start
					}
				}
				goto nextLargeLine
			}
			if inMath {
				contentLine := cleaned
				if mathQuoteDepth > 0 {
					var gotDepth int
					gotDepth, contentLine = stripLargeUpToQuotes(cleaned, mathQuoteDepth)
					if gotDepth < mathQuoteDepth {
						flushSpan(&mathSpanStart)
						inMath = false
						goto normalLargeLine
					}
				}
				if strings.TrimSpace(contentLine) == "$$" {
					flushSpan(&mathSpanStart)
					inMath = false
					goto nextLargeLine
				}
				if contentLine != "" {
					start := emitLine(contentLine)
					if mathSpanStart < 0 {
						mathSpanStart = start
					}
				}
				goto nextLargeLine
			}

		normalLargeLine:
			if cleaned != "" {
				qDepth, afterQuotes := stripLargeQuotePrefixes(cleaned)
				if ch, n, ok := isLargeOpeningFence(afterQuotes); ok {
					inFence = true
					fenceChar = ch
					fenceLen = n
					fenceQuoteDepth = qDepth
					fenceSpanStart = -1
					goto nextLargeLine
				}
				tr := strings.TrimSpace(afterQuotes)
				if tr == "$$" {
					inMath = true
					mathQuoteDepth = qDepth
					mathSpanStart = -1
					goto nextLargeLine
				}
				start := emitLine(cleaned)
				emittedLen := b.Len() - start - 1
				if emittedLen > 0 {
					if len(tr) >= 4 && strings.HasPrefix(tr, "$$") && strings.HasSuffix(tr, "$$") {
						addSpan(start, start+emittedLen)
					} else {
						for _, sp := range inlineCodeByteSpans(cleaned) {
							a := min(emittedLen, sp[0])
							z := min(emittedLen, sp[1])
							if a < z {
								addSpan(start+a, start+z)
							}
						}
					}
				}
			}
		}
	nextLargeLine:
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return search.Extracted{}, readErr
		}
	}
	if inFence {
		flushSpan(&fenceSpanStart)
	}
	if inMath {
		flushSpan(&mathSpanStart)
	}
	raw := b.String()
	text := strings.TrimSpace(raw)
	if len(codeSpans) > 0 {
		leadTrim := len(raw) - len(strings.TrimLeftFunc(raw, unicode.IsSpace))
		var adjusted [][2]int
		for _, sp := range codeSpans {
			a := max(0, sp[0]-leadTrim)
			z := min(len(text), sp[1]-leadTrim)
			if a < z {
				if n := len(adjusted); n > 0 && a <= adjusted[n-1][1] {
					if z > adjusted[n-1][1] {
						adjusted[n-1][1] = z
					}
				} else {
					adjusted = append(adjusted, [2]int{a, z})
				}
			}
		}
		codeSpans = adjusted
	}
	return search.Extracted{Text: text, Icon: icon, CodeSpans: codeSpans}, nil
}

func stripLargeQuotePrefixes(line string) (int, string) {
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

func stripLargeUpToQuotes(line string, maxDepth int) (int, string) {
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

func isLargeOpeningFence(line string) (byte, int, bool) {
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

func isLargeClosingFence(line string, ch byte, minLen int) bool {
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

func inlineCodeByteSpans(line string) [][2]int {
	if !strings.ContainsRune(line, '`') && !strings.Contains(line, "$$") {
		return nil
	}
	var out [][2]int
	for i := 0; i < len(line); {
		if line[i] == '\\' && i+1 < len(line) && (line[i+1] == '`' || line[i+1] == '$') {
			i += 2
			continue
		}
		if strings.HasPrefix(line[i:], "$$") {
			if closeRel := strings.Index(line[i+2:], "$$"); closeRel >= 0 {
				end := i + 2 + closeRel + 2
				out = append(out, [2]int{i, end})
				i = end
				continue
			}
		}
		if line[i] == '`' {
			ticks := 1
			for i+ticks < len(line) && line[i+ticks] == '`' {
				ticks++
			}
			closeRel := -1
			for k := i + ticks; k < len(line); {
				if line[k] != '`' {
					k++
					continue
				}
				m := k
				for m < len(line) && line[m] == '`' {
					m++
				}
				if m-k == ticks {
					closeRel = k - (i + ticks)
					break
				}
				k = m
			}
			if closeRel >= 0 {
				end := i + ticks + closeRel + ticks
				out = append(out, [2]int{i, end})
				i = end
				continue
			}
			i += ticks
			continue
		}
		i++
	}
	return out
}

func stripDataURIs(line string) string {
	idx := strings.Index(line, "data:")
	if idx < 0 {
		return line
	}
	var out strings.Builder
	s := line
	for {
		i := strings.Index(s, "data:")
		if i < 0 {
			out.WriteString(s)
			break
		}
		out.WriteString(s[:i])
		rest := s[i:]
		end := strings.IndexAny(rest, ") \t\"'>")
		if end < 0 {
			break
		}
		s = rest[end:]
	}
	return out.String()
}

func extractFrontmatterSearchText(fm *database.FrontmatterDoc) string {
	if fm == nil || fm.IsEmpty() {
		return ""
	}
	var out []string
	skipKey := false
	for _, rawLine := range strings.Split(fm.Format(), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if len(rawLine) > 0 && rawLine[0] != ' ' && rawLine[0] != '\t' {
			if k, v, ok := strings.Cut(trimmed, ":"); ok {
				key := database.UnquoteFrontmatterKey(k)
				switch key {
				case "icon", "cover", "coverY", "goal":
					skipKey = true
				case model.HeadingNumberingKey, model.ListNumberingKey:
					_, skipKey = fm.Bool(key)
				default:
					skipKey = false
				}
				if skipKey {
					continue
				}
				val := strings.Trim(strings.TrimSpace(v), `"'`)
				if val != "" && val != "[]" && val != "null" && val != "~" {
					out = append(out, val)
				}
				continue
			}
		}
		if skipKey {
			continue
		}
		item := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
		item = strings.Trim(item, `"'`)
		if strings.HasPrefix(item, "[[") && strings.HasSuffix(item, "]]") && len(item) > 4 {
			item = item[2 : len(item)-2]
		}
		if item != "" {
			out = append(out, item)
		}
	}
	return strings.Join(out, "\n")
}

func (a *App) searchCachePath() string {
	if a.cfg.ConfigDir == "" {
		return ""
	}
	return filepath.Join(a.cfg.ConfigDir, "search-cache.bin")
}

// refreshSearch reads the spaces' documents into the index again, only
// the files changed since. The bar shows title matches meanwhile, and the
// text hits when it is done.
func (a *App) refreshSearch() {
	s := &a.search
	if s.busy {
		s.again = true
		return
	}
	roots := make([]search.Root, 0, len(a.state.Spaces))
	for _, sp := range a.state.Spaces {
		r := search.Root{Space: sp.ID, Path: sp.Root}
		if sp.IsExternal() {
			r.Files = vault.Files(maps.Clone(sp.ExternalFiles))
			if r.Files == nil {
				r.Files = vault.Files{}
			}
		}
		roots = append(roots, r)
	}
	prev := s.index
	snapSeq := s.writeSeq
	cachePath := a.searchCachePath()
	s.busy = true
	done := func(ix *search.Index) {
		changed := s.index != ix
		s.index, s.indexedSeq, s.busy = ix, snapSeq, false
		if changed {
			s.invalidateOverlay()
			a.modelChanged()
		}
		if s.again {
			s.again = false
			a.refreshSearch()
		}
	}
	post := a.runAsync
	if post == nil && a.win != nil {
		post = a.win.Update
	}
	if !s.async || post == nil {
		ix, _ := search.RefreshToCache(prev, roots, cachePath, extractText, extractDocumentFile)
		done(ix)
		return
	}
	go func() {
		ix, changed := search.RefreshToCache(prev, roots, cachePath, extractText, extractDocumentFile)
		if changed && ix != nil && ix.Len() >= 100 {
			debug.FreeOSMemory()
		}
		post(func() { done(ix) })
	}()
}

// textHits are the documents holding the query, the open one searched as
// it is now, edits included.
func (a *App) textHits(query string) []search.Hit {
	s := &a.search
	ix := a.liveIndex()
	k := hitsKey{query: query, liveRevision: s.liveRevision}
	if k != s.hitsKey {
		s.hits, s.hitsKey = ix.SearchMulti(query, nil, searchLimit), k
	}
	return s.hits
}

// searchLimit is how many documents the bar lists for their text.
const searchLimit = 5

// plainText is the document's text as search sees it, kept for the
// revision.
func (d *document) plainText() string {
	text, _ := d.plainTextAndCodeSpans()
	return text
}

func (d *document) plainTextAndCodeSpans() (string, [][2]int) {
	if d.isPDF() {
		if !d.plainKnown {
			if d.pdf != nil && d.pdf.Doc != nil {
				d.plain = d.pdf.Doc.PlainText(200)
			}
			d.plainCodeSpans = nil
			d.plainKnown = true
		}
		return d.plain, d.plainCodeSpans
	}
	if d.isBook() {
		if !d.plainKnown {
			if d.book != nil && d.book.Doc != nil {
				d.plain = d.book.Doc.PlainText(200)
			}
			d.plainCodeSpans = nil
			d.plainKnown = true
		}
		return d.plain, d.plainCodeSpans
	}
	if d.isMDZ() {
		if !d.plainKnown {
			if d.mdz != nil && d.mdz.archive != nil {
				d.plain = d.mdz.archive.PlainText(2 << 20)
			}
			d.plainCodeSpans = nil
			d.plainKnown = true
		}
		return d.plain, d.plainCodeSpans
	}
	if d.isWhiteboard() {
		if rev := d.board.Revision(); !d.plainKnown || rev != d.plainRev {
			d.plain, d.plainCodeSpans, d.plainRev, d.plainKnown = d.board.Scene.PlainText(), nil, rev, true
		}
		return d.plain, d.plainCodeSpans
	}
	if d.isDatabase() {
		if rev := d.dbView.Store.Revision(); !d.plainKnown || rev != d.plainRev {
			d.plain = databasePlainText(d.dbView.Store)
			d.plainCodeSpans = nil
			d.plainRev, d.plainKnown = rev, true
		}
		return d.plain, d.plainCodeSpans
	}
	if d.sourceHasPendingEdits() {
		if !d.sourcePlainKnown || d.sourcePlainVer != d.sourceVersion {
			text, _, spans := editor.ExtractMarkdownTextAndCodeSpans(d.preview)
			d.sourcePlain, d.sourcePlainCodeSpans, d.sourcePlainVer, d.sourcePlainKnown = text, spans, d.sourceVersion, true
		}
		return d.sourcePlain, d.sourcePlainCodeSpans
	}
	if rev := d.ed.Revision(); !d.plainKnown || rev != d.plainRev {
		text, spans := d.ed.Doc.PlainTextAndCodeSpans()
		d.plain, d.plainCodeSpans, d.plainRev, d.plainKnown = text, spans, rev, true
	}
	return d.plain, d.plainCodeSpans
}

// openAnywhere opens the document at rel of the space with the ID,
// entering that space unless the document is a favorite, which opens
// where the window is. It reports whether the document is now open, and
// passes shown on to openIn.
func (a *App) openAnywhere(id, rel string, shown ...func(*document)) bool {
	sp := a.state.Get(id)
	if sp == nil {
		return false
	}
	if a.paneNavigation && a.split != nil {
		a.openIn(sp, rel, shown...)
		return a.doc != nil && a.doc.space == sp && a.doc.rel == rel
	}
	if sp != a.state.ActiveSpace() && !a.state.IsFavorite(id, rel) {
		a.switchSpaceOnly(id)
		if sp != a.state.ActiveSpace() {
			return false
		}
	} else if sp != a.state.ActiveSpace() && !a.canEnter(sp.Root) {
		return false
	}
	a.openIn(sp, rel, shown...)
	return a.doc != nil && a.doc.space == sp && a.doc.rel == rel
}

// openAtText opens a document the bar found text in, with the find box on
// that text.
func (a *App) openAtText(id, rel, query string) {
	a.openAtTextTerm(id, rel, query, "")
}

func (a *App) openAtTextTerm(id, rel, query, term string) {
	if !a.openAnywhere(id, rel) || a.doc.loadErr != nil {
		return
	}
	if a.doc.isDatabase() {
		needle := strings.TrimSpace(term)
		if needle == "" {
			needle = strings.TrimSpace(query)
		}
		if needle != "" {
			a.doc.dbView.SearchQuery.Set(needle)
			a.doc.dbView.SearchOpen.Set(true)
		}
		return
	}
	if a.doc.isPDF() {
		needle := strings.TrimSpace(term)
		if needle == "" {
			needle = strings.TrimSpace(query)
		}
		if needle != "" {
			a.doc.pdf.FindText(needle)
		}
		return
	}
	if a.doc.isBook() {
		needle := strings.TrimSpace(term)
		if needle == "" {
			needle = strings.TrimSpace(query)
		}
		if needle != "" {
			a.doc.book.FindText(needle)
		}
		return
	}
	if a.doc.isMDZ() {
		needle := strings.TrimSpace(term)
		if needle == "" {
			needle = strings.TrimSpace(query)
		}
		if needle != "" && a.doc.mdz.archive != nil {
			low := strings.ToLower(needle)
			for _, p := range a.doc.mdz.pages {
				if md, err := a.doc.mdz.archive.ReadMarkdown(p); err == nil && strings.Contains(strings.ToLower(md), low) {
					a.doc.mdz.openPage(p, true, "")
					break
				}
			}
			if ed := a.doc.mdz.activeEditor(); ed != nil {
				ed.FindText(needle)
			}
		}
		return
	}
	if a.doc.isWhiteboard() {
		needle := strings.ToLower(strings.TrimSpace(term))
		if needle == "" {
			needle = strings.ToLower(strings.TrimSpace(query))
		}
		if needle != "" {
			for _, el := range a.doc.board.Scene.Elements {
				if el == nil {
					continue
				}
				if strings.Contains(strings.ToLower(el.Text), needle) || strings.Contains(strings.ToLower(el.Name), needle) || strings.Contains(strings.ToLower(el.Link), needle) {
					a.doc.board.RevealElement(el.ID)
					break
				}
			}
		}
		return
	}
	if a.doc.source {
		a.doc.toggleMode()
	}
	a.doc.ed.FindTextWithFallback(strings.TrimSpace(query), term)
}

// docHint is where a document is, for the bar: its folder, and its space
// when that is not the active one.
func (a *App) docHint(id, rel string) string {
	if sp := a.state.Get(id); sp.IsExternal() {
		return shortPath(filepath.Dir(sp.ExternalFiles[rel]))
	}
	var parts []string
	if active := a.state.ActiveSpace(); active == nil || active.ID != id {
		if sp := a.state.Get(id); sp != nil {
			parts = append(parts, sp.Name)
		}
	}
	if dir := path.Dir(rel); dir != "." {
		parts = append(parts, dir)
	}
	return strings.Join(parts, " / ")
}

// recentPlaces are the documents last shown, newest first, without the
// open one, at most n.
func (a *App) recentPlaces(n int) []place {
	var out []place
	seen := map[place]bool{}
	if a.doc != nil {
		seen[place{a.doc.space.ID, a.doc.rel}] = true
	}
	for i := len(a.history) - 1; i >= 0 && len(out) < n; i-- {
		p := a.history[i]
		if seen[p] || a.state.Get(p.space) == nil {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func (a *App) syncSavedSearch(d *document) {
	if d == nil || d.savedWrites == d.notedWrites {
		return
	}
	d.notedWrites = d.savedWrites
	a.search.writeSeq++
	d.savedSeq = a.search.writeSeq
	a.refreshSearch()
}

func (s *searchState) invalidateOverlay() {
	s.overlayReady = false
	s.liveDocs = nil
	s.overlay = nil
}

func (a *App) liveIndex() *search.Index {
	s := &a.search
	visible := map[*document]bool{}
	for _, d := range a.visibleDocuments() {
		visible[d] = true
	}
	var docs []*document
	unchanged := s.overlayReady
	for _, d := range a.residentDocuments() {
		if d.loadErr != nil {
			continue
		}
		indexed := s.index.Has(d.space.ID, d.rel)
		stale := d.savedSeq > s.indexedSeq
		if !d.dirty() && !stale && (indexed || !visible[d]) {
			continue
		}
		docs = append(docs, d)
		stamp := liveStamp{docSearchRevision(d), place{d.space.ID, d.rel}}
		if previous, ok := s.liveDocs[d]; !ok || previous != stamp {
			unchanged = false
		}
	}
	if unchanged && len(docs) == len(s.liveDocs) {
		return s.overlay
	}
	s.liveDocs = make(map[*document]liveStamp, len(docs))
	live := make([]search.Live, 0, len(docs))
	for _, d := range docs {
		s.liveDocs[d] = liveStamp{docSearchRevision(d), place{d.space.ID, d.rel}}
		text, spans := d.plainTextAndCodeSpans()
		live = append(live, search.Live{Space: d.space.ID, Path: d.rel, Text: text, CodeSpans: spans})
	}
	s.overlay, s.overlayReady = s.index.WithLive(live), true
	s.liveRevision++
	return s.overlay
}

func docSearchRevision(d *document) uint64 {
	if d == nil {
		return 0
	}
	if d.isDatabase() {
		return d.dbView.Store.Revision()
	}
	if d.isWhiteboard() {
		return d.board.Revision()
	}
	return d.ed.Revision() + d.sourceVersion
}

func extractDatabaseSearchText(name, content string) search.Extracted {
	db, err := database.DecodeDatabaseMarkdown(content)
	if err != nil {
		return search.Extracted{Text: vault.Title(name)}
	}
	var lines []string
	if strings.TrimSpace(db.Title) != "" {
		lines = append(lines, db.Title)
	} else {
		lines = append(lines, vault.Title(name))
	}
	if desc := strings.TrimSpace(db.Description); desc != "" {
		lines = append(lines, desc)
	}
	for _, p := range db.Properties {
		if strings.TrimSpace(p.Name) != "" {
			lines = append(lines, p.Name)
		}
		for _, opt := range p.Options {
			if strings.TrimSpace(opt.Name) != "" {
				lines = append(lines, opt.Name)
			}
		}
	}
	for _, v := range db.Views {
		if strings.TrimSpace(v.Name) != "" {
			lines = append(lines, v.Name)
		}
	}
	for _, r := range db.InlineRows {
		if r == nil {
			continue
		}
		if r.Title != "" {
			lines = append(lines, r.Title)
		}
		for _, p := range db.Properties {
			if p.Type == database.PropTitle {
				continue
			}
			if s := database.FormatValue(p, r.ValueFor(p)); s != "" {
				lines = append(lines, s)
			}
		}
		if r.Body != "" {
			lines = append(lines, r.Body)
		}
	}
	const snapStart = "<!-- arcmd-db:snapshot:start -->"
	const snapEnd = "<!-- arcmd-db:snapshot:end -->"
	if sIdx := strings.Index(content, snapStart); sIdx >= 0 {
		rest := content[sIdx+len(snapStart):]
		if eIdx := strings.Index(rest, snapEnd); eIdx >= 0 {
			rest = rest[:eIdx]
		}
		if txt := strings.TrimSpace(rest); txt != "" {
			lines = append(lines, txt)
		}
	}
	return search.Extracted{Text: strings.Join(lines, "\n"), Icon: db.Icon}
}

func databasePlainText(store *database.Store) string {
	if store == nil {
		return ""
	}
	db := store.Database()
	if db == nil {
		return ""
	}
	var lines []string
	if strings.TrimSpace(db.Title) != "" {
		lines = append(lines, db.Title)
	}
	if desc := strings.TrimSpace(db.Description); desc != "" {
		lines = append(lines, desc)
	}
	for _, p := range db.Properties {
		if p.Name != "" {
			lines = append(lines, p.Name)
		}
	}
	for _, v := range db.Views {
		if v.Name != "" {
			lines = append(lines, v.Name)
		}
	}
	for _, rec := range store.Records() {
		if rec == nil {
			continue
		}
		var parts []string
		if rec.Title != "" {
			parts = append(parts, rec.Title)
		}
		for _, p := range db.Properties {
			if p.Type == database.PropTitle {
				continue
			}
			if s := database.FormatValue(p, rec.ValueFor(p)); s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) > 0 {
			lines = append(lines, strings.Join(parts, " "))
		}
	}
	return strings.Join(lines, "\n")
}

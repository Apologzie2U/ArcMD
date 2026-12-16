package document

import (
	"slices"
	"strings"
)

type Snapshot struct {
	Doc           *Document
	Anchor, Caret int
	Typing        Style
	Explicit      bool
}

// Engine applies structural changes atomically and owns one history for every
// paragraph, table cell and column. Snapshots never alias mutable documents.
type Engine struct {
	ReadOnly             bool // Session reading lock; does not change the stored document.
	depth                int
	Doc                  *Document
	Anchor, Caret        int
	Typing               Style
	Explicit             bool
	version, revision    uint64
	undo, redo           []historyEntry
	indexDoc             *Document
	indexRevision        uint64
	leaves               []Leaf
	leafIDs              map[string]int
	containerIDs         map[string]*Block
	cellPos              map[string]cellCoord
	unitIndex, byteIndex offsetIndex
	hiddenDoc            *Document
	hiddenRevision       uint64
	hidden               map[string]string
	toggleFolds          map[string]bool // View overrides for authored toggle defaults, keyed by block ID.
	textChange           TextChange
	nextTxID             uint64
	nextHistoryID        uint64
	nextTxSubID          uint64
	preeditLeafID        string
	preeditStart         int
	preeditEnd           int
	txListeners          []txListenerEntry
	// OnChange schedules observers after a content or selection change.
	OnChange           func()
	OnBeforeChange     func()
	OnBeforeLeafChange func(id string, runs []Run)
}

func (e *Engine) changed() {
	e.revision++
	if e.OnChange != nil {
		e.OnChange()
	}
}

func (e *Engine) notifyBeforeChange() {
	e.OnBeforeLeafChange = nil
	if fn := e.OnBeforeChange; fn != nil {
		e.OnBeforeChange = nil
		fn()
	}
}

func (e *Engine) notifyBeforeLeafChange(id string, runs []Run) {
	if fn := e.OnBeforeLeafChange; fn != nil {
		fn(id, runs)
		return
	}
	e.notifyBeforeChange()
}

func NewEngine(doc *Document) *Engine { return &Engine{Doc: doc.Clone()} }

// NewEngineOwned takes exclusive ownership of doc without cloning it. Callers
// must not alias or mutate doc outside the returned Engine.
func NewEngineOwned(doc *Document) *Engine { return &Engine{Doc: doc} }
func (e *Engine) Version() uint64          { return e.version }
func (e *Engine) Revision() uint64         { return e.revision }
func (e *Engine) CanUndo() bool            { return len(e.undo) > 0 }
func (e *Engine) CanRedo() bool            { return len(e.redo) > 0 }
func (e *Engine) Positions() (int, int)    { return e.Anchor, e.Caret }
func (e *Engine) Capture() Snapshot {
	return Snapshot{e.Doc.Clone(), e.Anchor, e.Caret, e.Typing, e.Explicit}
}

func (e *Engine) restoreSnapshot(s Snapshot) {
	e.notifyBeforeChange()
	e.Doc, e.Anchor, e.Caret = s.Doc.Clone(), s.Anchor, s.Caret
	e.Typing, e.Explicit = s.Typing, s.Explicit
	e.changed()
}

func (e *Engine) Restore(s Snapshot) {
	beforeRev, beforeVer := e.revision, e.version
	var beforeDoc *Document
	if e.hasTxListeners() && e.Doc != nil {
		beforeDoc = e.Doc.Clone()
	}
	e.restoreSnapshot(s)
	var afterDoc *Document
	if e.hasTxListeners() && e.Doc != nil {
		afterDoc = e.Doc.Clone()
	}
	e.emitTx(TxEvent{
		Kind:           TxReplaceDocument,
		BeforeRevision: beforeRev,
		AfterRevision:  e.revision,
		BeforeVersion:  beforeVer,
		AfterVersion:   e.version,
		BeforeDoc:      beforeDoc,
		AfterDoc:       afterDoc,
	})
}

func (e *Engine) SetSelection(a, z int) {
	clamp := func(at int) int {
		leaf := e.LeafAt(max(0, at))
		text := leaf.Block.Text()
		return leaf.Start + Len(text[:ByteOffset(text, max(0, at-leaf.Start))])
	}
	a, z = clamp(a), clamp(z)
	changed := e.Anchor != a || e.Caret != z || e.Explicit
	e.Anchor, e.Caret, e.Explicit = a, z, false
	if changed && e.OnChange != nil {
		e.OnChange()
	}
}

func (e *Engine) Edit(change func()) {
	if e.ReadOnly {
		return
	}
	if e.depth > 0 {
		change()
		return
	}
	e.depth++
	defer func() { e.depth--; e.indexDoc = nil }()
	e.notifyBeforeChange()
	beforeRev, beforeVer := e.revision, e.version
	before := e.Capture()
	change()
	dropStrayColors(e.Doc.Blocks)
	if SameDocument(before.Doc, e.Doc) {
		return
	}
	histID := e.recordUndo(historyEntry{state: before})
	e.version++
	e.changed()
	var afterDoc *Document
	if e.hasTxListeners() && e.Doc != nil {
		afterDoc = e.Doc.Clone()
	}
	e.emitTx(TxEvent{
		HistoryID:      histID,
		Kind:           TxCommit,
		BeforeRevision: beforeRev,
		AfterRevision:  e.revision,
		BeforeVersion:  beforeVer,
		AfterVersion:   e.version,
		BeforeDoc:      before.Doc,
		AfterDoc:       afterDoc,
	})
}

// dropStrayColors clears the color of blocks no longer callouts, as a
// callout turned into another kind, so every edit leaves a valid document.
func dropStrayColors(blocks []*Block) {
	for _, b := range blocks {
		if b.Kind != "image" {
			b.ImageWidth = 0
			b.ImageHeight = 0
		}
		if b.Kind != "numbered" {
			b.Start = 0
		}
		if b.Kind != "footnote" {
			b.NoteLabel = ""
		}
		if b.Kind != "callout" {
			b.Color, b.Emoji = "", ""
		}
		if b.Background != "" && !AllowsBackground(b.Kind) {
			b.Background = ""
		}
		if !canHoldFold(b) {
			b.Folded = false
		}
		if b.Kind == "table" {
			normalizeSpans(b)
		}
		if len(b.Comments) > 0 && (len(b.Children) > 0 || b.Kind == "code" || b.Kind == "raw" || b.Kind == "math" || b.Kind == "rule" || b.Kind == "image") {
			b.Comments = nil
		}
		if len(b.Children) > 0 || !AllowsInlineComments(b.Kind) {
			hasInlineImg := false
			for _, r := range b.Runs {
				if !r.Image.IsZero() {
					hasInlineImg = true
					break
				}
			}
			if hasInlineImg {
				cleaned := make([]Run, 0, len(b.Runs))
				for _, r := range b.Runs {
					if !r.Image.IsZero() {
						if r.Image.Alt != "" {
							cleaned = append(cleaned, Run{Text: r.Image.Alt, Style: r.Style})
						}
						continue
					}
					cleaned = append(cleaned, r)
				}
				b.Runs = Compact(cleaned)
			}
		}
		dropStrayColors(b.Children)
	}
}

// SetColor colors the callout id, or the callout holding the caret when id
// is empty; it does nothing to other blocks or with an unknown color.
func (e *Engine) SetColor(id, color string) {
	if !validCalloutColor(color) {
		return
	}
	if id == "" {
		id = e.LeafAt(e.Caret).Block.ID
	}
	e.Edit(func() {
		if parent, index := e.find(id); parent != nil && (*parent)[index].Kind == "callout" {
			(*parent)[index].Color = color
		}
	})
}

// SetBlockBackground fills the text block id (or the caret's block when id is
// empty) with a color from TextHighlights, or clears it when background is "".
// Table cells use SetCellBackground instead.
func (e *Engine) SetBlockBackground(id, background string) {
	if background != "" && !oneOf(background, TextHighlights) {
		return
	}
	if id == "" {
		id = e.LeafAt(e.Caret).Block.ID
	}
	e.Edit(func() {
		if parent, index := e.find(id); parent != nil && AllowsBlockBackground((*parent)[index].Kind) {
			(*parent)[index].Background = background
		}
	})
}

// SetEmoji gives callout id an emoji icon; "" goes back to its color's.
func (e *Engine) SetEmoji(id, emoji string) {
	e.Edit(func() {
		if parent, index := e.find(id); parent != nil && (*parent)[index].Kind == "callout" && len(emoji) <= 32 {
			(*parent)[index].Emoji = emoji
		}
	})
}

// SetLanguage sets the fence language of code block id, as one undo step.
func (e *Engine) SetLanguage(id, language string) {
	e.Edit(func() {
		if parent, index := e.find(id); parent != nil && (*parent)[index].Kind == "code" {
			(*parent)[index].Language = language
		}
	})
}

func (e *Engine) Undo() {
	if e.ReadOnly {
		return
	}
	if !e.CanUndo() {
		return
	}
	beforeRev, beforeVer := e.revision, e.version
	entry := e.undo[len(e.undo)-1]
	redoEntry := e.captureHistory(entry.blockID)
	redoEntry.txID = entry.txID
	if entry.hasEditRange {
		redoEntry.hasEditRange = true
		redoEntry.editStart = entry.editStart
		redoEntry.editEnd = entry.editStart + entry.insertLen
		redoEntry.insertLen = entry.editEnd - entry.editStart
	}
	e.redo = append(e.redo, redoEntry)
	var beforeDoc *Document
	if entry.blockID == "" && e.hasTxListeners() && e.Doc != nil {
		beforeDoc = e.Doc.Clone()
	}
	leafID, beforeText, afterText := e.restoreHistory(entry)
	e.undo = e.undo[:len(e.undo)-1]
	e.version++
	var afterDoc *Document
	if entry.blockID == "" && e.hasTxListeners() && e.Doc != nil {
		afterDoc = e.Doc.Clone()
	}
	e.emitTx(TxEvent{
		HistoryID:      entry.txID,
		Kind:           TxUndo,
		BeforeRevision: beforeRev,
		AfterRevision:  e.revision,
		BeforeVersion:  beforeVer,
		AfterVersion:   e.version,
		LeafID:         leafID,
		BeforeText:     beforeText,
		AfterText:      afterText,
		HasEditRange:   redoEntry.hasEditRange,
		EditStart:      redoEntry.editStart,
		EditEnd:        redoEntry.editEnd,
		InsertLen:      redoEntry.insertLen,
		BeforeDoc:      beforeDoc,
		AfterDoc:       afterDoc,
	})
}

func (e *Engine) Redo() {
	if e.ReadOnly {
		return
	}
	if !e.CanRedo() {
		return
	}
	beforeRev, beforeVer := e.revision, e.version
	entry := e.redo[len(e.redo)-1]
	undoEntry := e.captureHistory(entry.blockID)
	undoEntry.txID = entry.txID
	if entry.hasEditRange {
		undoEntry.hasEditRange = true
		undoEntry.editStart = entry.editStart
		undoEntry.editEnd = entry.editStart + entry.insertLen
		undoEntry.insertLen = entry.editEnd - entry.editStart
	}
	e.undo = append(e.undo, undoEntry)
	var beforeDoc *Document
	if entry.blockID == "" && e.hasTxListeners() && e.Doc != nil {
		beforeDoc = e.Doc.Clone()
	}
	leafID, beforeText, afterText := e.restoreHistory(entry)
	e.redo = e.redo[:len(e.redo)-1]
	e.version++
	var afterDoc *Document
	if entry.blockID == "" && e.hasTxListeners() && e.Doc != nil {
		afterDoc = e.Doc.Clone()
	}
	e.emitTx(TxEvent{
		HistoryID:      entry.txID,
		Kind:           TxRedo,
		BeforeRevision: beforeRev,
		AfterRevision:  e.revision,
		BeforeVersion:  beforeVer,
		AfterVersion:   e.version,
		LeafID:         leafID,
		BeforeText:     beforeText,
		AfterText:      afterText,
		HasEditRange:   undoEntry.hasEditRange,
		EditStart:      undoEntry.editStart,
		EditEnd:        undoEntry.editEnd,
		InsertLen:      undoEntry.insertLen,
		BeforeDoc:      beforeDoc,
		AfterDoc:       afterDoc,
	})
}

func styleAtRange(runs []Run, start, a, z int) Style {
	at := min(a, z)
	position := start
	for i, run := range runs {
		runStart := position
		position += Len(run.Text)
		if position > at || a == z && position == z {
			s := run.Style
			if a == z && s.Link != "" {
				atLinkStart := at == runStart && (i == 0 || runs[i-1].Style.Link != s.Link)
				atLinkEnd := at == position && (i+1 >= len(runs) || runs[i+1].Style.Link != s.Link)
				if !run.Image.IsZero() || atLinkStart || atLinkEnd {
					s.Link = ""
				}
			}
			return s
		}
	}
	return Style{}
}

func intersectStyle(a, b Style) Style {
	out := Style{
		NoMath:    a.NoMath && b.NoMath,
		Bold:      a.Bold && b.Bold,
		Italic:    a.Italic && b.Italic,
		Underline: a.Underline && b.Underline,
		Strike:    a.Strike && b.Strike,
		Code:      a.Code && b.Code,
		Kbd:       a.Kbd && b.Kbd,
	}
	if a.Script == b.Script {
		out.Script = a.Script
	}
	if a.Link == b.Link {
		out.Link = a.Link
	}
	if a.Color == b.Color {
		out.Color = a.Color
	}
	if a.Highlight == b.Highlight {
		out.Highlight = a.Highlight
	}
	if a.Annotation == b.Annotation {
		out.Annotation = a.Annotation
		if a.AnnotationColor == b.AnnotationColor {
			out.AnnotationColor = a.AnnotationColor
		}
	}
	return out
}

func accumulateRangeStyle(runs []Run, leafStart, lo, hi int, out Style, seen bool) (Style, bool) {
	position := leafStart
	for _, run := range runs {
		runStart := position
		position += Len(run.Text)
		if position == runStart || position <= lo || runStart >= hi {
			continue
		}
		if !seen {
			out, seen = run.Style, true
		} else {
			out = intersectStyle(out, run.Style)
		}
		if out == (Style{}) {
			return Style{}, true
		}
	}
	return out, seen
}

func (e *Engine) CurrentStyle() Style {
	if e.Anchor == e.Caret {
		if e.Explicit {
			return e.Typing
		}
		leaf := e.LeafAt(e.Caret)
		return styleAtRange(leaf.Block.Runs, leaf.Start, e.Anchor, e.Caret)
	}
	a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
	e.ensureIndex()
	firstIdx := e.unitIndex.containing(a)
	lastIdx := e.unitIndex.containing(z)
	var out Style
	seen := false
	for i := firstIdx; i <= lastIdx; i++ {
		leaf := e.leafAtIndex(i)
		lo, hi := max(a, leaf.Start), min(z, leaf.End)
		if hi <= lo {
			continue
		}
		out, seen = accumulateRangeStyle(leaf.Block.Runs, leaf.Start, lo, hi, out, seen)
		if seen && out == (Style{}) {
			return Style{}
		}
	}
	if !seen {
		return Style{}
	}
	return out
}

func (e *Engine) Replace(a, z int, text string) {
	if e.ReadOnly {
		return
	}
	if e.replaceText(a, z, text) {
		return
	}
	e.Edit(func() { e.replace(a, z, text); e.autoformat(text) })
}

// ReplaceLiteral replaces [a, z) with text without running Markdown prefix
// autoformatting, preserving literal prefixes after an explicit rollback.
func (e *Engine) ReplaceLiteral(a, z int, text string) {
	if e.ReadOnly {
		return
	}
	if e.replaceTextLiteral(a, z, text) {
		return
	}
	e.Edit(func() { e.replace(a, z, text) })
}

// PreviewReplace updates the display document during IME composition. The
// input adapter retains the committed snapshot and creates history on commit.
func (e *Engine) PreviewReplace(a, z int, text string) {
	if e.ReadOnly {
		return
	}
	if e.replaceTextMode(a, z, text, false) {
		return
	}
	e.notifyBeforeChange()
	e.replace(a, z, text)
	e.changed()
}

func (e *Engine) currentStyleIn(leaf Leaf, a, z int) Style {
	if e.Explicit {
		return e.Typing
	}
	return styleAtRange(leaf.Block.Runs, leaf.Start, a, z)
}

func (e *Engine) replace(a, z int, text string) {
	a, z = max(0, min(a, z)), max(0, max(a, z))
	e.rebuildIndex()
	first := e.leafAtIndex(e.unitIndex.containing(a))
	last := e.leafAtIndex(e.unitIndex.containing(z))
	left, right := first.Block.Text(), last.Block.Text()
	a = first.Start + Len(left[:ByteOffset(left, a-first.Start)])
	z = last.Start + Len(right[:ByteOffset(right, z-last.Start)])
	style := e.currentStyleIn(first, a, z)
	style.NoMath = false
	normText := strings.ReplaceAll(text, "\r\n", "\n")
	before := SliceRuns(first.Block.Runs, 0, a-first.Start)
	after := SliceRuns(last.Block.Runs, z-last.Start, last.End-last.Start)
	runs := Compact(append(append(before, Run{Text: normText, Style: style}), after...))
	var mergedComments []InlineComment
	if first.Block == last.Block {
		mergedComments = ShiftComments(first.Block.Comments, a-first.Start, z-first.Start, Len(normText), Len(blockText(runs)))
	} else {
		leftC := SliceComments(first.Block.Comments, 0, a-first.Start)
		rightC := SliceComments(last.Block.Comments, z-last.Start, last.End-last.Start)
		mergedComments = MergeComments(leftC, (a-first.Start)+Len(normText), rightC)
	}
	if first.Parent != last.Parent || first.Block != last.Block && first.Block.Kind == "cell" {
		if a == 0 && z == max(0, e.unitIndex.prefix(len(e.leaves))-1) {
			e.Doc.Blocks = []*Block{NewBlock("paragraph", "")}
			first = e.Doc.Leaves()[0]
			first.Block.Runs = runs
			first.Block.Comments = mergedComments
		} else {
			e.replaceAcross(a, z, normText, style)
			return
		}
	} else {
		if first.Block != last.Block && a == first.Start && (isRule(first.Block) || isMedia(first.Block) || isWhiteboardBlockLang(first.Block)) {
			// A rule or attachment selected whole goes with the selection
			// rather than taking the text after it.
			first.Block.Kind, first.Block.URL, first.Block.Language, first.Block.ImageWidth, first.Block.ImageHeight = "paragraph", "", "", 0, 0
		}
		first.Block.Runs = runs
		first.Block.Comments = mergedComments
		*first.Parent = append((*first.Parent)[:first.Index+1], (*first.Parent)[last.Index+1:]...)
	}
	splitBlocks := false
	// Code, preserved source and cells retain internal newlines. Paragraph
	// separators split blocks and carry the marks on each side of the caret.
	if first.Block.Kind != "code" && first.Block.Kind != "cell" && first.Block.Kind != "raw" && first.Block.Kind != "math" {
		split := splitRunsByNewline(runs)
		if len(split) > 1 {
			splitBlocks = true
			if first.Block.Kind == "heading" && normText == "\n" {
				// The new paragraph takes its bold state from the text moved
				// into it. An empty body starts in regular type.
				style.Bold = len(after) > 0 && after[0].Style.Bold
			}
			var splitComments [][]InlineComment
			if len(mergedComments) > 0 {
				splitComments = SplitCommentsByNewline(blockText(runs), mergedComments)
			}
			blocks := make([]*Block, 0, len(split))
			for i, lineRuns := range split {
				block := first.Block.Clone()
				if i == 0 && first.Block.Kind == "toggle" {
					e.setToggleFolded(block, false)
				}
				if i > 0 || runsHasText(lineRuns) || slices.ContainsFunc(lineRuns, Run.IsImage) {
					block.RawSpacer = false
				}
				if i > 0 {
					block.ID = NewID()
					block.Checked = false
					block.Start = 0
					block.Folded = false
					if first.Block.Kind == "toggle" {
						block.Indent = min(12, first.Block.Indent+1)
					}
					if first.Block.Kind == "heading" || !runsHasText(lineRuns) {
						block.Background = ""
					}
					if block.Kind != "bullet" && block.Kind != "numbered" && block.Kind != "task" && block.Kind != "quote" {
						block.Kind, block.Level = "paragraph", 0
					}
				}
				block.Runs = lineRuns
				if i < len(splitComments) {
					block.Comments = splitComments[i]
					if len(block.Comments) > 0 {
						block.RawSpacer = false
					}
				} else {
					block.Comments = nil
				}
				blocks = append(blocks, block)
			}
			parent, index := e.find(first.Block.ID)
			if parent != nil {
				*parent = append(append(append([]*Block(nil), (*parent)[:index]...), blocks...), (*parent)[index+1:]...)
			}
		}
	}
	if !splitBlocks && (runsHasText(runs) || slices.ContainsFunc(runs, Run.IsImage) || len(mergedComments) > 0) {
		first.Block.RawSpacer = false
	}
	caret := a + Len(normText)
	e.Anchor, e.Caret = caret, caret
	e.applyTypingAfterReplace(normText, style, splitBlocks)
}

func (e *Engine) applyTypingAfterReplace(text string, style Style, splitBlocks bool) {
	switch {
	case text == "":
		e.Typing, e.Explicit = Style{}, false
	case splitBlocks || strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\u2028"):
		next := exitCapsuleStyle(style)
		if next == (Style{}) {
			e.Typing, e.Explicit = Style{}, false
		} else {
			e.Typing, e.Explicit = next, true
		}
	default:
		e.Typing, e.Explicit = style, true
	}
}

func exitCapsuleStyle(s Style) Style {
	s.Kbd = false
	s.Code = false
	s.Script = ""
	s.Link = ""
	return s
}

func insertCommentsAt(existing []InlineComment, at int, inserted []InlineComment) []InlineComment {
	out := make([]InlineComment, 0, len(existing)+len(inserted))
	i := 0
	for i < len(existing) && existing[i].Offset <= at {
		out = append(out, existing[i])
		i++
	}
	for _, c := range inserted {
		out = append(out, InlineComment{Offset: c.Offset + at, Text: c.Text})
	}
	out = append(out, existing[i:]...)
	return out
}

// splitRunsByNewline splits a compacted run slice on '\n' in a single O(N) pass,
// matching repeated SliceRuns over newline-delimited ranges.
func splitRunsByNewline(runs []Run) [][]Run {
	var out [][]Run
	var cur []Run
	for _, run := range runs {
		if !run.Image.IsZero() {
			cur = append(cur, run)
			continue
		}
		rest := run.Text
		for {
			idx := strings.IndexByte(rest, '\n')
			if idx < 0 {
				if rest != "" {
					cur = append(cur, Run{Text: rest, Style: run.Style})
				}
				break
			}
			if idx > 0 {
				cur = append(cur, Run{Text: rest[:idx], Style: run.Style})
			}
			out = append(out, Compact(cur))
			cur = nil
			rest = rest[idx+1:]
		}
	}
	out = append(out, Compact(cur))
	return out
}

func orderedListPrefix(s string) (int, bool) {
	if len(s) < 3 || len(s) > 8 || !strings.HasSuffix(s, ". ") {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s)-2; i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	if n < 1 || n > 999999 {
		return 0, false
	}
	return n, true
}

func isOrderedListPrefix(s string) bool {
	_, ok := orderedListPrefix(s)
	return ok
}

func leadingHeadingPrefix(s string) (level, prefixBytes int, ok bool) {
	if strings.ContainsAny(s, "\r\n") {
		return 0, 0, false
	}
	lead := 0
	for lead < len(s) && s[lead] == ' ' {
		lead++
	}
	if lead > 3 {
		return 0, 0, false
	}
	hashes := 0
	for lead+hashes < len(s) && s[lead+hashes] == '#' {
		hashes++
	}
	if hashes < 1 || hashes > 6 || lead+hashes >= len(s) || s[lead+hashes] != ' ' {
		return 0, 0, false
	}
	return hashes, lead + hashes + 1, true
}

func canAutoformatKind(kind string) bool {
	switch kind {
	case "paragraph", "bullet", "numbered", "task", "quote", "heading":
		return true
	default:
		return false
	}
}

func needsAutoformatCheck(kind string, blockOffset int, text string) bool {
	if !canAutoformatKind(kind) {
		return false
	}
	if text == " " && blockOffset <= 10 {
		return true
	}
	if blockOffset == 0 {
		if _, _, ok := leadingHeadingPrefix(text); ok {
			return true
		}
	}
	return false
}

func parseBlockAutoformatPrefix(prefix string) (kind string, level, listNum int, checked bool) {
	switch prefix {
	case "# ", "## ", "### ", "#### ", "##### ", "###### ":
		return "heading", len(prefix) - 1, 0, false
	case "- ", "* ", "+ ":
		return "bullet", 0, 0, false
	case "> ":
		return "quote", 0, 0, false
	case "[] ", "[ ] ", "【】 ", "【 】 ":
		return "task", 0, 0, false
	case "[x] ", "[X] ", "【x】 ", "【X】 ":
		return "task", 0, 0, true
	case "``` ":
		return "code", 0, 0, false
	case "$$ ":
		return "math", 0, 0, false
	default:
		if n, ok := orderedListPrefix(prefix); ok {
			return "numbered", 0, n, false
		}
		return "", 0, 0, false
	}
}

func (e *Engine) autoformat(inserted string) {
	if e.Anchor != e.Caret {
		return
	}
	leaf := e.LeafAt(e.Caret)
	b := leaf.Block
	if !canAutoformatKind(b.Kind) {
		return
	}
	var prefixUnits int
	if inserted == " " {
		prefixUnits = e.Caret - leaf.Start
		if prefixUnits <= 0 || prefixUnits > 11 {
			return
		}
	} else {
		_, prefBytes, ok := leadingHeadingPrefix(inserted)
		if !ok || e.Caret-leaf.Start != Len(inserted) {
			return
		}
		prefixUnits = Len(inserted[:prefBytes])
	}
	for _, r := range SliceRuns(b.Runs, 0, prefixUnits) {
		if r.Style.Code || r.Style.Kbd || r.Style.Link != "" || !r.Image.IsZero() {
			return
		}
	}
	full := b.Text()
	rawPrefix := full[:ByteOffset(full, prefixUnits)]
	lead := len(rawPrefix) - len(strings.TrimLeft(rawPrefix, " "))
	if lead > 3 {
		return
	}
	prefix := rawPrefix[lead:]
	kind, level, listNum, checked := parseBlockAutoformatPrefix(prefix)
	if kind == "" {
		return
	}
	oldKind := b.Kind
	switch oldKind {
	case "heading":
		// Keep literal numbered titles such as "1. 引言" inside headings.
		if kind == "numbered" {
			return
		}
	case "bullet", "numbered", "quote":
		if kind == oldKind {
			return
		}
	case "task":
		if kind == "task" && checked == b.Checked {
			return
		}
	}
	rest := SliceRuns(b.Runs, prefixUnits, leaf.End-leaf.Start)
	if kind == "code" || kind == "math" {
		var plain strings.Builder
		for _, r := range rest {
			if !r.Image.IsZero() {
				plain.WriteString(r.Image.Alt)
				continue
			}
			plain.WriteString(r.Text)
		}
		if s := plain.String(); s != "" {
			rest = []Run{{Text: s}}
		} else {
			rest = nil
		}
	} else {
		rest = Compact(rest)
		if len(rest) == 0 {
			rest = nil
		}
	}
	if !AllowsInlineComments(kind) {
		b.Comments = nil
	} else {
		b.Comments = SliceComments(b.Comments, prefixUnits, leaf.End-leaf.Start)
	}
	if !AllowsBackground(kind) {
		b.Background = ""
	}
	if oldKind != kind && !(isListKind(oldKind) && isListKind(kind)) {
		b.Folded = false
	}
	b.RawSpacer = false
	b.Kind, b.Level, b.Checked, b.Runs = kind, level, checked, rest
	if kind == "numbered" {
		if parent, idx := e.find(b.ID); parent != nil {
			prevNum, adjacent := PreviousListNumber(*parent, idx)
			switch {
			case listNum > 1 && (!adjacent || listNum != prevNum+1):
				b.Start = listNum
			case listNum == 1 && adjacent && prevNum > 0:
				b.Start = 1
			default:
				b.Start = 0
			}
		} else if listNum > 1 {
			b.Start = listNum
		}
	} else {
		b.Start = 0
	}
	newCaret := max(leaf.Start, e.Caret-prefixUnits)
	e.Anchor, e.Caret = newCaret, newCaret
}

func (e *Engine) Enter(soft bool) {
	if soft {
		e.Replace(min(e.Anchor, e.Caret), max(e.Anchor, e.Caret), "\u2028")
		return
	}
	leaf := e.LeafAt(e.Caret)
	if e.enterMath(leaf) || e.enterCodeFence(leaf) || e.enterMermaidExit(leaf) || e.enterRawExit(leaf) || e.enterPipeTable(leaf) {
		return
	}
	if e.Anchor == e.Caret && leaf.Block.Kind == "paragraph" && leaf.Start == leaf.End && leaf.Owner != leaf.Block.ID && leaf.Index+1 == len(*leaf.Parent) {
		if quote := enclosingQuote(e.BlockByID(leaf.Owner), leaf.Parent); quote != nil {
			// Enter on the final empty line continues writing outside the quote.
			e.Edit(func() {
				parent, i := e.find(quote.ID)
				quote.Children = quote.Children[:leaf.Index]
				leaf.Block.Indent = quote.Indent
				if len(quote.Children) == 0 {
					(*parent)[i] = leaf.Block
				} else {
					*parent = slices.Insert(*parent, i+1, leaf.Block)
				}
				e.FocusBlock(leaf.Block.ID)
			})
			return
		}
	}
	if (leaf.Block.Kind == "image" || isWhiteboardBlockLang(leaf.Block)) && leaf.Parent != nil {
		e.Edit(func() {
			next := NewBlock("paragraph", "")
			next.Indent = leaf.Block.Indent
			*leaf.Parent = append((*leaf.Parent)[:leaf.Index+1], append([]*Block{next}, (*leaf.Parent)[leaf.Index+1:]...)...)
			e.FocusBlock(next.ID)
		})
		return
	}
	if !soft && e.Anchor == e.Caret && leaf.Block.Text() == "" && (leaf.Block.Kind == "bullet" || leaf.Block.Kind == "numbered" || leaf.Block.Kind == "task" || leaf.Block.Kind == "quote" || leaf.Block.Kind == "toggle") {
		if (leaf.Block.Kind == "bullet" || leaf.Block.Kind == "numbered" || leaf.Block.Kind == "task") && leaf.Block.Indent > 0 {
			e.Indent(-1)
			return
		}
		e.SetKind("paragraph", 0)
		return
	}
	if b := leaf.Block; b.Kind == "toggle" && e.Anchor == e.Caret && e.Caret == leaf.End && leaf.Owner == b.ID {
		e.enterToggle(b)
		return
	}
	// Inserting a sibling keeps the heading's text, marks and bookmark ID together.
	if leaf.Block.Kind == "heading" && e.Anchor == e.Caret && e.Caret == leaf.Start && leaf.Start < leaf.End {
		e.Edit(func() {
			p := NewBlock("paragraph", "")
			p.Indent = leaf.Block.Indent
			*leaf.Parent = slices.Insert(*leaf.Parent, leaf.Index, p)
			// The new paragraph may now belong to a preceding folded section.
			e.Reveal(p.ID)
			e.SetSelection(leaf.Start, leaf.Start)
		})
		return
	}
	// On a fresh title-only page (e.g. Cmd+N's [heading, empty paragraph]),
	// pressing Enter at the end of the title moves into the waiting empty body
	// paragraph instead of inserting a duplicate and pushing an invisible blank
	// paragraph to the end of the file.
	if !soft && !e.ReadOnly && leaf.Block.Kind == "heading" && !leaf.Block.Folded &&
		e.Anchor == e.Caret && e.Caret == leaf.End &&
		leaf.Parent == &e.Doc.Blocks && leaf.Index == 0 && len(*leaf.Parent) == 2 {
		if next := (*leaf.Parent)[1]; next.Kind == "paragraph" && !next.RawSpacer && next.Text() == "" &&
			!slices.ContainsFunc(next.Runs, Run.IsImage) && len(next.Comments) == 0 &&
			next.Indent == 0 && next.Align == "" && next.Background == "" && len(next.Children) == 0 {
			e.FocusBlock(next.ID)
			return
		}
	}
	a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
	first := e.LeafAt(a)
	if first.Block.Kind == "code" && e.LeafAt(z).Block.ID == first.Block.ID && !isWhiteboardBlockLang(first.Block) {
		text := first.Block.Text()
		ba := ByteOffset(text, a-first.Start)
		bz := ByteOffset(text, z-first.Start)
		lineStart := 0
		if nl := strings.LastIndexByte(text[:ba], '\n'); nl >= 0 {
			lineStart = nl + 1
		}
		indentEnd := lineStart
		for indentEnd < ba && (text[indentEnd] == ' ' || text[indentEnd] == '\t') {
			indentEnd++
		}
		indent := text[lineStart:indentEnd]
		replaceFrom := a
		if indentEnd == ba && indent != "" && (bz == len(text) || text[bz] == '\n' || text[bz] == '\r') {
			replaceFrom = first.Start + Len(text[:lineStart])
		}
		e.Replace(replaceFrom, z, "\n"+indent)
		return
	}
	e.Replace(a, z, "\n")
}

func enclosingQuote(owner *Block, children *[]*Block) *Block {
	if owner.Kind == "blockquote" && &owner.Children == children {
		return owner
	}
	for _, child := range owner.Children {
		if q := enclosingQuote(child, children); q != nil {
			return q
		}
	}
	return nil
}

// OpenToggle gives the toggle id an empty line of content, indented under
// it, unless it has content already, keeping the caret in its title.
func (e *Engine) OpenToggle(id string) {
	parent, index := e.find(id)
	if e.ReadOnly || parent == nil || (*parent)[index].Kind != "toggle" {
		return
	}
	b := (*parent)[index]
	if index+1 < len(*parent) && (*parent)[index+1].Indent > b.Indent {
		if e.IsFolded(b) {
			e.setFolded(b, false)
		}
		return
	}
	e.Edit(func() {
		e.setToggleFolded(b, false)
		inner := NewBlock("paragraph", "")
		inner.Indent = min(12, b.Indent+1)
		*parent = append(append(append([]*Block(nil), (*parent)[:index+1]...), inner), (*parent)[index+1:]...)
	})
}

// enterToggle starts a line after the end of toggle b, as Notion's: inside
// it, indented, when it is open; after what it hides when it is folded.
func (e *Engine) enterToggle(b *Block) {
	e.Edit(func() {
		parent, index := e.find(b.ID)
		if parent == nil {
			return
		}
		next := NewBlock("paragraph", "")
		next.Indent = min(12, b.Indent+1)
		at := index + 1
		if e.IsFolded(b) {
			next.Indent = b.Indent
			at += foldReach(*parent, index)
		}
		*parent = append(append(append([]*Block(nil), (*parent)[:at]...), next), (*parent)[at:]...)
		e.FocusBlock(next.ID)
	})
}

func clearRawSpacers(blocks []*Block) {
	for _, b := range blocks {
		if b == nil {
			continue
		}
		b.RawSpacer = false
		clearRawSpacers(b.Children)
	}
}

// Fragment captures selected structure for ArcMD's clipboard representation.
func (e *Engine) Fragment() *Document {
	a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
	if a == 0 && z == Len(e.Doc.PlainText()) {
		out := e.Doc.Clone()
		clearRawSpacers(out.Blocks)
		return out
	}
	out := New()
	out.Blocks = nil
	leaves := e.Doc.Leaves()
	whole := map[string]*Block{}
	for _, block := range e.Doc.Blocks {
		if len(block.Children) == 0 {
			continue
		}
		start, end := -1, -1
		for _, leaf := range leaves {
			if leaf.Owner == block.ID {
				if start < 0 {
					start = leaf.Start
				}
				end = leaf.End
			}
		}
		if start >= a && end <= z {
			whole[block.ID] = block
		}
	}
	if len(whole) == 0 {
		firstLeaf, lastLeaf := e.LeafAt(a), e.LeafAt(z)
		if firstLeaf.Block != nil && lastLeaf.Block != nil &&
			firstLeaf.Block != lastLeaf.Block &&
			firstLeaf.Block.Kind == "cell" && lastLeaf.Block.Kind == "cell" &&
			firstLeaf.Owner != "" && firstLeaf.Owner == lastLeaf.Owner {
			if table, r0, c0, ok0 := e.Doc.CellAt(firstLeaf.Block.ID); ok0 {
				if _, r1, c1, ok1 := e.Doc.CellAt(lastLeaf.Block.ID); ok1 {
					cr := Expand(table, CellRange{Row0: min(r0, r1), Col0: min(c0, c1), Row1: max(r0, r1), Col1: max(c0, c1)})
					sub := sliceTableRange(table, cr)
					if sub != nil {
						out.Blocks = []*Block{sub}
						dropStrayColors(out.Blocks)
						clearRawSpacers(out.Blocks)
						return out
					}
				}
			}
		}
	}
	copied := map[string]bool{}
	for _, leaf := range leaves {
		if leaf.End <= a || leaf.Start >= z {
			continue
		}
		if block := whole[leaf.Owner]; block != nil {
			if !copied[leaf.Owner] {
				out.Blocks = append(out.Blocks, block.Clone())
				copied[leaf.Owner] = true
			}
			continue
		}
		b := leaf.Block.Clone()
		b.Runs = SliceRuns(b.Runs, max(0, a-leaf.Start), min(z, leaf.End)-leaf.Start)
		b.Comments = SliceComments(leaf.Block.Comments, max(0, a-leaf.Start), min(z, leaf.End)-leaf.Start)
		b.RawSpacer = false
		if b.Kind == "cell" || a > leaf.Start || z < leaf.End {
			b.Kind = "paragraph"
			b.Level, b.NoteLabel, b.ImageWidth, b.ImageHeight, b.URL = 0, "", 0, 0, ""
			b.Background, b.ColSpan, b.RowSpan = "", 0, 0
			b.Align, b.VAlign, b.Indent, b.Checked, b.Language, b.MapList = "", "", 0, false, "", nil
		}
		out.Blocks = append(out.Blocks, b)
	}
	dropStrayColors(out.Blocks)
	clearRawSpacers(out.Blocks)
	if len(out.Blocks) == 0 {
		out.Blocks = []*Block{NewBlock("paragraph", "")}
	}
	return out
}

// Paste inserts a rich fragment in a single transaction, generating fresh IDs.
func (e *Engine) Paste(fragment *Document) {
	e.Edit(func() {
		fragment = e.pastedNotes(fragment)
		a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
		leaf := e.LeafAt(a)
		// A formula remains a block even when it is the only copied item.
		if len(fragment.Blocks) == 1 && len(fragment.Blocks[0].Children) == 0 && (fragment.Blocks[0].Kind == "paragraph" || isVerbatim(leaf.Block) || leaf.Block.Kind == "cell") {
			insert := fragment.Blocks[0]
			if isVerbatim(leaf.Block) && slices.ContainsFunc(insert.Runs, Run.IsImage) {
				e.replace(a, z, insert.VisibleText())
				return
			}
			replaceWhole := leaf.Block.Kind == "paragraph" && a == leaf.Start && z == leaf.End
			e.replace(a, z, insert.Text())
			for _, target := range e.Doc.Leaves() {
				start, end := max(a, target.Start), min(a+Len(insert.Text()), target.End)
				if end <= start {
					continue
				}
				runs := target.Block.Runs
				middle := SliceRuns(insert.Runs, start-a, end-a)
				target.Block.Runs = Compact(append(append(SliceRuns(runs, 0, start-target.Start), middle...), SliceRuns(runs, end-target.Start, target.End-target.Start)...))
				if replaceWhole && insert.Align != "" && target.Block.Kind == "paragraph" {
					target.Block.Align = insert.Align
				}
				if replaceWhole && insert.Background != "" && target.Block.Kind == "paragraph" {
					target.Block.Background = insert.Background
				}
				if len(insert.Comments) > 0 {
					midC := SliceComments(insert.Comments, start-a, end-a)
					if len(midC) > 0 {
						target.Block.Comments = insertCommentsAt(target.Block.Comments, start-target.Start, midC)
					}
				}
			}
			return
		}
		if leaf.Block.Kind == "cell" {
			if len(fragment.Blocks) == 1 && fragment.Blocks[0].Kind == "table" {
				if e.pasteTableIntoCell(leaf.Block.ID, fragment.Blocks[0]) {
					return
				}
			}
			e.replace(a, z, fragment.VisiblePlainText())
			return
		}
		e.replace(a, z, "")
		leaf = e.LeafAt(e.Caret)
		split := e.Caret - leaf.Start
		prefix := SliceRuns(leaf.Block.Runs, 0, split)
		suffix := SliceRuns(leaf.Block.Runs, split, leaf.End-leaf.Start)
		var prefixComments, suffixComments []InlineComment
		if len(prefix) > 0 && len(suffix) > 0 {
			prefixComments, suffixComments = SplitCommentsAt(leaf.Block.Comments, split)
		} else if len(prefix) > 0 {
			prefixComments = SliceComments(leaf.Block.Comments, 0, split)
		} else if len(suffix) > 0 {
			suffixComments = SliceComments(leaf.Block.Comments, split, leaf.End-leaf.Start)
		}
		inToggleHeader := leaf.Block.Kind == "toggle"
		targetIndent := leaf.Block.Indent
		if inToggleHeader {
			targetIndent = min(12, leaf.Block.Indent+1)
		}
		var blocks []*Block
		if inToggleHeader || len(prefix) > 0 {
			b := leaf.Block.Clone()
			b.Runs = prefix
			b.Comments = prefixComments
			if inToggleHeader {
				e.setToggleFolded(b, false)
			}
			blocks = append(blocks, b)
		}
		minIndent := 0
		if targetIndent > 0 && len(fragment.Blocks) > 0 {
			minIndent = fragment.Blocks[0].Indent
			for _, block := range fragment.Blocks[1:] {
				if block.Indent < minIndent {
					minIndent = block.Indent
				}
			}
		}
		var fresh func(*Block)
		fresh = func(b *Block) {
			b.ID = NewID()
			for _, child := range b.Children {
				fresh(child)
			}
		}
		for _, block := range fragment.Blocks {
			b := block.Clone()
			fresh(b)
			if targetIndent > 0 {
				b.Indent = min(12, max(0, b.Indent-minIndent+targetIndent))
			}
			blocks = append(blocks, b)
		}
		// Keep the last editable leaf before adding the destination's suffix.
		// Containers can end in nested leaves or merged-over table cells.
		leaves := (&Document{Blocks: blocks}).Leaves()
		last := leaves[len(leaves)-1].Block.ID
		if len(suffix) > 0 {
			b := NewBlock("paragraph", "")
			b.Indent = targetIndent
			b.Runs = suffix
			b.Comments = suffixComments
			blocks = append(blocks, b)
		}
		parent, index := e.find(leaf.Block.ID)
		*parent = append(append(append([]*Block(nil), (*parent)[:index]...), blocks...), (*parent)[index+1:]...)
		for _, target := range e.Doc.Leaves() {
			if target.Block.ID == last {
				e.SetSelection(target.End, target.End)
				break
			}
		}
	})
}

func (e *Engine) setBlockKind(b *Block, kind string, level int) {
	if b.Kind != kind {
		switch {
		case kind == "toggle":
			// Start closed on disk but open for editing.
			b.Folded = true
			e.setToggleFolded(b, false)
		case b.Kind == "toggle":
			b.Folded = false
		}
	}
	b.Kind, b.Level = kind, level
}

func (e *Engine) SetKind(kind string, level int) {
	e.Edit(func() {
		a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
		for _, leaf := range e.Doc.Leaves() {
			if leaf.End < a || leaf.Start > z || leaf.Block.Kind == "cell" {
				continue
			}
			e.setBlockKind(leaf.Block, kind, level)
			leaf.Block.URL = ""
			if kind != "numbered" {
				leaf.Block.Start = 0
			}
			if !AllowsInlineComments(kind) {
				leaf.Block.Comments = nil
			}
		}
	})
}

func (e *Engine) Toggle(mark string) {
	if e.ReadOnly {
		return
	}
	style := e.CurrentStyle()
	if mark == "highlight" {
		next := "light-yellow"
		if style.Highlight != "" {
			next = ""
		}
		apply := func(s *Style) {
			s.Highlight = next
		}
		if e.Anchor == e.Caret {
			apply(&style)
			e.Typing, e.Explicit = style, true
			return
		}
		e.applyFormat(apply)
		return
	}
	get := func(s *Style) *bool {
		switch mark {
		case "bold":
			return &s.Bold
		case "italic":
			return &s.Italic
		case "underline":
			return &s.Underline
		case "strike":
			return &s.Strike
		case "kbd":
			return &s.Kbd
		default:
			return &s.Code
		}
	}
	on := !*get(&style)
	apply := func(s *Style) {
		*get(s) = on
		if on {
			switch mark {
			case "kbd":
				s.Code = false
			case "code":
				s.Kbd = false
			}
		}
	}
	if e.Anchor == e.Caret {
		apply(&style)
		e.Typing, e.Explicit = style, true
		return
	}
	e.applyFormat(apply)
}

// SetTextColor colors the selection's text, or what is typed next at a
// collapsed caret: color and highlight replace the current ones unless
// nil; "" clears one.
func (e *Engine) SetTextColor(color, highlight *string) {
	if e.ReadOnly {
		return
	}
	change := func(s *Style) {
		if color != nil {
			s.Color = *color
		}
		if highlight != nil {
			s.Highlight = *highlight
		}
	}
	if e.Anchor == e.Caret {
		style := e.CurrentStyle()
		change(&style)
		e.Typing, e.Explicit = style, true
		return
	}
	e.applyFormat(change)
}

// SetAnnotation draws a hand-drawn mark on the selection, or on what is
// typed next at a collapsed caret: variant is one of Annotations, or ""
// to take the mark away; color one of TextColors, or "" for the variant's
// own.
func (e *Engine) SetAnnotation(variant, color string) {
	if e.ReadOnly {
		return
	}
	if variant == "" {
		color = ""
	}
	change := func(s *Style) { s.Annotation, s.AnnotationColor = variant, color }
	if e.Anchor == e.Caret {
		style := e.CurrentStyle()
		change(&style)
		e.Typing, e.Explicit = style, true
		return
	}
	e.applyFormat(change)
}

func (e *Engine) SetLink(url string) {
	e.applyFormat(func(s *Style) { s.Link = url })
}

func clearInlineStyle(s *Style) {
	*s = Style{NoMath: s.NoMath}
}

// ClearFormatting strips all inline formatting (bold, italic, underline,
// strikethrough, inline code, keycap, script, link, text color, highlight and
// hand-drawn annotations) from the selection while keeping block structure and
// Markdown dollar-escape semantics intact. At a collapsed caret, it resets the
// active typing style to plain text.
func (e *Engine) ClearFormatting() {
	if e.ReadOnly {
		return
	}
	if e.Anchor == e.Caret {
		e.Typing, e.Explicit = Style{}, true
		return
	}
	e.applyFormat(clearInlineStyle)
	e.Typing, e.Explicit = Style{}, false
}

func (e *Engine) applyFormat(change func(*Style)) {
	if e.ReadOnly {
		return
	}
	if e.depth == 0 {
		a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
		first := e.LeafAt(a)
		if z <= first.End && a >= first.Start {
			if z > a {
				runs := first.Block.Runs
				localA, localZ := a-first.Start, z-first.Start
				middle := SliceRuns(runs, localA, localZ)
				for i := range middle {
					change(&middle[i].Style)
				}
				next := Compact(append(append(SliceRuns(runs, 0, localA), middle...), SliceRuns(runs, localZ, first.End-first.Start)...))
				if !slices.Equal(runs, next) {
					e.notifyBeforeLeafChange(first.Block.ID, runs)
					i := e.leafIDs[first.Block.ID]
					entry := historyEntry{
						state:     Snapshot{Anchor: e.Anchor, Caret: e.Caret, Typing: e.Typing, Explicit: e.Explicit},
						blockID:   first.Block.ID,
						runs:      slices.Clone(runs),
						comments:  slices.Clone(first.Block.Comments),
						rawSpacer: first.Block.RawSpacer,
					}
					first.Block.Runs = next
					e.recordUndo(entry)
					e.version++
					txt := first.Block.Text()
					e.publishTextChange(i, txt, txt)
				}
			}
			return
		}
	}
	e.Edit(func() { e.format(change) })
}

func (e *Engine) format(change func(*Style)) {
	a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
	for _, leaf := range e.Doc.Leaves() {
		start, end := max(a, leaf.Start)-leaf.Start, min(z, leaf.End)-leaf.Start
		if end <= start {
			continue
		}
		runs := leaf.Block.Runs
		middle := SliceRuns(runs, start, end)
		for i := range middle {
			change(&middle[i].Style)
		}
		leaf.Block.Runs = Compact(append(append(SliceRuns(runs, 0, start), middle...), SliceRuns(runs, end, leaf.End-leaf.Start)...))
	}
}

func (e *Engine) find(id string) (*[]*Block, int) {
	var walk func(*[]*Block) (*[]*Block, int)
	walk = func(blocks *[]*Block) (*[]*Block, int) {
		for i, b := range *blocks {
			if b.ID == id {
				return blocks, i
			}
			if p, j := walk(&b.Children); p != nil {
				return p, j
			}
		}
		return nil, 0
	}
	return walk(&e.Doc.Blocks)
}

func (e *Engine) FocusBlock(id string) {
	for _, leaf := range e.Doc.Leaves() {
		if leaf.Block.ID == id || leaf.Owner == id {
			e.SetSelection(leaf.Start, leaf.Start)
			return
		}
	}
}

func (e *Engine) Insert(block *Block) {
	e.Edit(func() {
		leaf := e.LeafAt(e.Caret)
		parent, index := e.find(leaf.Owner)
		owner := (*parent)[index]
		if leaf.Block.Kind == "paragraph" && leaf.Block.Text() == "" && leaf.Block.ID == leaf.Owner {
			if owner.Indent > 0 && block.Indent == 0 {
				block.Indent = owner.Indent
			}
			(*parent)[index] = block
		} else if owner.Kind == "toggle" {
			if e.IsFolded(owner) {
				if owner.Indent > 0 && block.Indent == 0 {
					block.Indent = owner.Indent
				}
				index += 1 + foldReach(*parent, index)
			} else {
				if block.Indent == 0 {
					block.Indent = min(12, owner.Indent+1)
				}
				index++
			}
			*parent = append(append(append([]*Block(nil), (*parent)[:index]...), block), (*parent)[index:]...)
		} else {
			if owner.Indent > 0 && block.Indent == 0 {
				block.Indent = owner.Indent
			}
			index++
			*parent = append(append(append([]*Block(nil), (*parent)[:index]...), block), (*parent)[index:]...)
		}
		e.FocusBlock(block.ID)
	})
}

// InsertAt puts blocks among the top-level blocks before the one at index
// (clamped; len for the end), as one step of the history, and puts the
// caret on the last. An empty document's only paragraph gives way to
// them.
func (e *Engine) InsertAt(index int, blocks ...*Block) {
	if len(blocks) == 0 {
		return
	}
	e.Edit(func() {
		top := &e.Doc.Blocks
		if len(*top) == 1 && (*top)[0].Kind == "paragraph" && (*top)[0].Text() == "" && len((*top)[0].Children) == 0 {
			*top = nil
		}
		index = max(0, min(index, len(*top)))
		*top = append(append(append([]*Block(nil), (*top)[:index]...), blocks...), (*top)[index:]...)
		e.FocusBlock(blocks[len(blocks)-1].ID)
	})
}

func (e *Engine) DeleteBlock(id string) {
	e.RemoveBlock(id, false)
}

// RemoveBlock deletes block id from its parent slice (top-level or column) and
// moves the caret to the preceding block's end when backward is true, or
// focuses the replacement/next block otherwise.
func (e *Engine) RemoveBlock(id string, backward bool) {
	e.Edit(func() {
		if cols, _, colIdx, _ := e.findBlockInColumns(id); cols != nil && IsImageRow(cols) {
			if _, unwrappedAt, _, ok := e.detachBlockForMove(id); ok {
				if unwrappedAt >= 0 {
					e.FocusBlock(e.Doc.Blocks[unwrappedAt].ID)
					return
				}
				nextCol := min(colIdx, len(cols.Children)-1)
				e.FocusBlock(cols.Children[nextCol].Children[0].ID)
				return
			}
		}
		parent, index := e.find(id)
		if parent == nil {
			return
		}
		if parent != &e.Doc.Blocks {
			switch (*parent)[index].Kind {
			case "row", "cell", "column":
				return
			}
		}
		*parent = append((*parent)[:index], (*parent)[index+1:]...)
		if len(*parent) == 0 {
			*parent = []*Block{NewBlock("paragraph", "")}
		}
		if backward && index > 0 {
			e.caretAtEnd((*parent)[index-1])
			return
		}
		e.FocusBlock((*parent)[min(index, len(*parent)-1)].ID)
	})
}

func (e *Engine) MoveBlock(id string, to int) {
	e.Edit(func() {
		parent, index := e.find(id)
		if parent != &e.Doc.Blocks {
			return
		}
		to = max(0, min(to, len(*parent)-1))
		b := (*parent)[index]
		*parent = append((*parent)[:index], (*parent)[index+1:]...)
		*parent = append(append(append([]*Block(nil), (*parent)[:to]...), b), (*parent)[to:]...)
		e.FocusBlock(id)
	})
}

func (e *Engine) Duplicate(id string) {
	parent, index := e.find(id)
	if parent == nil {
		return
	}
	block := (*parent)[index].Clone()
	var fresh func(*Block)
	fresh = func(b *Block) {
		b.ID = NewID()
		for _, child := range b.Children {
			fresh(child)
		}
	}
	fresh(block)
	e.FocusBlock(id)
	e.Insert(block)
}

func (e *Engine) ToggleTask(id string) {
	e.Edit(func() {
		if parent, index := e.find(id); parent != nil {
			b := (*parent)[index]
			b.Checked = !b.Checked
		}
	})
}

// BlockSlice returns the sibling slice holding block id and its index in that slice.
func (e *Engine) BlockSlice(id string) ([]*Block, int) {
	parent, index := e.find(id)
	if parent == nil {
		return nil, -1
	}
	return *parent, index
}

// SetListStart sets the explicit starting/override number (1..999999, or 0 for
// automatic sequential numbering) on numbered list block id.
func (e *Engine) SetListStart(id string, start int) {
	if e.ReadOnly {
		return
	}
	if start < 0 {
		start = 0
	} else if start > 999999 {
		start = 999999
	}
	e.Edit(func() {
		parent, index := e.find(id)
		if parent == nil {
			return
		}
		b := (*parent)[index]
		if b.Kind != "numbered" {
			return
		}
		b.Start = start
	})
}

// ContinueListNumbering makes numbered list block id continue from the nearest
// preceding numbered list item at the same indent level.
func (e *Engine) ContinueListNumbering(id string) {
	if e.ReadOnly {
		return
	}
	e.Edit(func() {
		parent, index := e.find(id)
		if parent == nil {
			return
		}
		b := (*parent)[index]
		if b.Kind != "numbered" {
			return
		}
		prevNum, adjacent := PreviousListNumber(*parent, index)
		if adjacent {
			b.Start = 0
			return
		}
		if prevNum > 0 {
			next := prevNum + 1
			if next > 999999 {
				next = 999999
			}
			b.Start = next
		}
	})
}

func (e *Engine) Align(align string) {
	e.Edit(func() { e.LeafAt(e.Caret).Block.Align = align })
}

func isWhiteboardBlockLang(b *Block) bool {
	if b.Kind != "code" {
		return false
	}
	lang := strings.TrimSpace(b.Language)
	return strings.EqualFold(lang, "excalidraw") || strings.EqualFold(lang, "whiteboard")
}

func (e *Engine) Indent(delta int) {
	a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
	e.Edit(func() {
		if a == z {
			b := e.LeafAt(a).Block
			if b.Kind != "cell" {
				b.Indent = max(0, min(12, b.Indent+delta))
			}
			return
		}
		seen := map[string]bool{}
		for _, leaf := range e.Doc.Leaves() {
			if leaf.End < a || leaf.Start > z {
				continue
			}
			if leaf.Start == z && leaf.Start > a {
				continue
			}
			if leaf.Block.Kind == "cell" || seen[leaf.Block.ID] {
				continue
			}
			seen[leaf.Block.ID] = true
			leaf.Block.Indent = max(0, min(12, leaf.Block.Indent+delta))
		}
	})
}

// IndentCode indents or outdents lines within a single code or raw block.
// Forward Tab only handles multi-line selections (returning false otherwise so
// the caller inserts a literal tab); backward Shift+Tab handles both collapsed
// carets and selections.
func (e *Engine) IndentCode(remove bool) bool {
	if e.ReadOnly {
		return false
	}
	a, z := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
	leaf := e.LeafAt(a)
	if (leaf.Block.Kind != "code" && leaf.Block.Kind != "raw") || e.LeafAt(z).Block.ID != leaf.Block.ID || isWhiteboardBlockLang(leaf.Block) {
		return false
	}
	text := leaf.Block.Text()
	localA, localZ := a-leaf.Start, z-leaf.Start
	ba, bz := ByteOffset(text, localA), ByteOffset(text, localZ)
	if !remove && (a == z || !strings.ContainsRune(text[ba:bz], '\n')) {
		return false
	}
	firstLineStart := 0
	if nl := strings.LastIndexByte(text[:ba], '\n'); nl >= 0 {
		firstLineStart = nl + 1
	}
	effectiveBZ := bz
	if bz > ba && text[bz-1] == '\n' && bz-1 >= firstLineStart {
		effectiveBZ = bz - 1
	}

	type lineEdit struct {
		uLine int
		rem   int
	}
	var edits []lineEdit
	linePos := firstLineStart
	for linePos <= effectiveBZ {
		lineEnd := len(text)
		if nl := strings.IndexByte(text[linePos:], '\n'); nl >= 0 {
			lineEnd = linePos + nl
		}
		uLine := Len(text[:linePos])
		if !remove {
			edits = append(edits, lineEdit{uLine: uLine})
		} else {
			rem := 0
			if strings.HasPrefix(text[linePos:lineEnd], "\t") {
				rem = 1
			} else {
				for rem < 4 && linePos+rem < lineEnd && text[linePos+rem] == ' ' {
					rem++
				}
			}
			if rem > 0 {
				edits = append(edits, lineEdit{uLine: uLine, rem: rem})
			}
		}
		if lineEnd >= len(text) {
			break
		}
		linePos = lineEnd + 1
	}
	if len(edits) == 0 {
		return true
	}

	runs := leaf.Block.Runs
	blockLen := leaf.End - leaf.Start
	var out []Run
	prev := 0
	newA, newZ := localA, localZ
	for _, ed := range edits {
		if ed.uLine > prev {
			out = append(out, SliceRuns(runs, prev, ed.uLine)...)
		}
		if !remove {
			out = append(out, Run{Text: "\t"})
			if localA > ed.uLine {
				newA++
			}
			if localZ > ed.uLine {
				newZ++
			}
			prev = ed.uLine
		} else {
			newA -= min(ed.rem, max(0, localA-ed.uLine))
			newZ -= min(ed.rem, max(0, localZ-ed.uLine))
			prev = ed.uLine + ed.rem
		}
	}
	if prev < blockLen {
		out = append(out, SliceRuns(runs, prev, blockLen)...)
	}

	newAnchor, newCaret := leaf.Start+newA, leaf.Start+newZ
	if e.Anchor > e.Caret {
		newAnchor, newCaret = newCaret, newAnchor
	}
	if e.depth > 0 {
		leaf.Block.Runs = Compact(out)
		e.Anchor, e.Caret = newAnchor, newCaret
		return true
	}
	return e.ReplaceBlockRuns(leaf.Block.ID, out, newAnchor, newCaret, e.Typing, e.Explicit)
}

func (e *Engine) ResizeTable(rows bool, delta int) {
	e.Edit(func() {
		leaf := e.LeafAt(e.Caret)
		parent, index := e.find(leaf.Owner)
		if parent == nil {
			return
		}
		table := (*parent)[index]
		if table.Kind != "table" {
			return
		}
		if rows {
			if delta > 0 && len(table.Children) > 0 {
				line := Table(1, len(table.Children[0].Children)).Children[0]
				inheritRowAlignment(table, len(table.Children)-1, line)
				table.Children = append(table.Children, line)
			} else if delta <= 0 && len(table.Children) > 1 {
				table.Children = table.Children[:len(table.Children)-1]
			}
		} else {
			for _, row := range table.Children {
				if delta > 0 {
					row.Children = append(row.Children, NewBlock("cell", ""))
				} else if len(row.Children) > 1 {
					row.Children = row.Children[:len(row.Children)-1]
				}
			}
			table.Widths = nil
		}
		e.FocusBlock(table.ID)
	})
}

func tableCellAnchor(table *Block, row, col int) *Block {
	if table == nil || row < 0 || row >= len(table.Children) || col < 0 || col >= len(table.Children[row].Children) {
		return nil
	}
	for r := 0; r <= row; r++ {
		tr := table.Children[r]
		for c := 0; c <= col && c < len(tr.Children); c++ {
			cell := tr.Children[c]
			cols, rows := Span(cell)
			if r <= row && row < r+rows && c <= col && col < c+cols {
				return cell
			}
		}
	}
	return table.Children[row].Children[col]
}

func inheritRowAlignment(table *Block, refRow int, line *Block) {
	if table == nil || refRow < 0 || refRow >= len(table.Children) || line == nil {
		return
	}
	for ci, cell := range line.Children {
		if src := tableCellAnchor(table, refRow, ci); src != nil {
			cell.Align = src.Align
			cell.VAlign = src.VAlign
		}
	}
}

// TableInsert adds an empty row (rows) or column to table id before line
// at, which may be the count to append; the caret moves into the new line.
func (e *Engine) TableInsert(id string, rows bool, at int) {
	e.Edit(func() {
		parent, index := e.find(id)
		if parent == nil || (*parent)[index].Kind != "table" {
			return
		}
		table := (*parent)[index]
		focus := ""
		if rows {
			if len(table.Children) == 0 {
				return
			}
			at = max(0, min(at, len(table.Children)))
			line := Table(1, len(table.Children[0].Children)).Children[0]
			inheritRowAlignment(table, max(0, at-1), line)
			shiftSpans(table, rows, at, 1)
			table.Children = append(table.Children[:at:at], append([]*Block{line}, table.Children[at:]...)...)
			focus = line.Children[0].ID
		} else {
			shiftSpans(table, rows, at, 1)
			at = max(0, min(at, len(table.Children[0].Children)))
			for i, row := range table.Children {
				cell := NewBlock("cell", "")
				row.Children = append(row.Children[:at:at], append([]*Block{cell}, row.Children[at:]...)...)
				if i == 0 {
					focus = cell.ID
				}
			}
			if len(table.Widths) > 0 {
				// The new column takes an average share.
				sum := float32(0)
				for _, w := range table.Widths {
					sum += w
				}
				avg := sum / float32(len(table.Widths))
				table.Widths = append(table.Widths[:at:at], append([]float32{avg}, table.Widths[at:]...)...)
			}
		}
		e.FocusBlock(focus)
	})
}

// TableDelete removes row (rows) or column at from table id; removing its
// last row or column removes the table.
func (e *Engine) TableDelete(id string, rows bool, at int) {
	e.Edit(func() {
		parent, index := e.find(id)
		if parent == nil || (*parent)[index].Kind != "table" {
			return
		}
		table := (*parent)[index]
		count := len(table.Children)
		if !rows {
			count = len(table.Children[0].Children)
		}
		if at < 0 || at >= count {
			return
		}
		if count == 1 {
			e.removeTop(index, true)
			return
		}
		shiftSpans(table, rows, at, -1)
		if rows {
			table.Children = append(table.Children[:at:at], table.Children[at+1:]...)
		} else {
			for _, row := range table.Children {
				row.Children = append(row.Children[:at:at], row.Children[at+1:]...)
			}
			if len(table.Widths) > at {
				table.Widths = append(table.Widths[:at:at], table.Widths[at+1:]...)
			}
		}
		e.FocusBlock(table.ID)
	})
}

func (e *Engine) SetWidths(id string, widths []float32) {
	if e.ReadOnly {
		return
	}
	e.Edit(func() {
		if parent, index := e.find(id); parent != nil {
			if len(widths) == 0 {
				(*parent)[index].Widths = nil
				return
			}
			(*parent)[index].Widths = append([]float32(nil), widths...)
		}
	})
}

package editor

import (
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// imageLabelStart finds an unescaped image opener in the current line of prose.
// While typing an inline code example, even the closing backtick may be absent.
func imageLabelStart(s string) int {
	if !strings.Contains(s, "![") {
		return -1
	}
	start := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 < len(s) && isMarkdownASCIIPunct(s[i+1]) {
				i++
			}
		case '`':
			next, ok := scanMarkdownBackticks(s, i)
			if !ok {
				return start
			}
			i = next - 1
		case '\n':
			start = -1
		case '!':
			if strings.HasPrefix(s[i:], "![") {
				if z, ok := scanMarkdownBracketSpan(s, i+1); ok {
					start = i
					i = z
				}
			}
		case '<':
			if strings.HasPrefix(s[i:], "<!--") {
				z := strings.Index(s[i+4:], "-->")
				if z < 0 {
					return -1
				}
				i += z + 6
			}
		}
	}
	return start
}

// typedImageRuns uses the Markdown importer's URL rules and changes only the
// completed image span. All editor positions outside the parser are UTF-16.
func (e *Editor) typedImageRuns(l document.Leaf, end int) (start int, runs []document.Run) {
	if !document.AllowsInlineComments(l.Block.Kind) || e.Composing() || e.inlineMath.blockID != "" {
		return 0, nil
	}
	before := e.slice(l.Start, end)
	if !strings.HasSuffix(before, ")") {
		return 0, nil
	}
	i := imageLabelStart(before)
	if i < 0 {
		return 0, nil
	}
	src := before[i:]
	if strings.ContainsAny(src, "\n\u2028") {
		return 0, nil
	}
	md, _ := rewriteImageDestinations(src)
	in, _, ok := reparseBlockInlineSource(md, nil)
	if !ok || len(in) == 0 || in[0].Kind != parser.Image || in[0].Next != len(in) || !validImportedImageSrc(in[0].Dest) {
		return 0, nil
	}
	start = end - document.Len(src)
	a, z := start-l.Start, end-l.Start
	middle := document.SliceRuns(l.Block.Runs, a, z)
	if hasForbiddenSpan(middle) || hasInlineImageRun(middle) {
		return 0, nil
	}
	for _, c := range l.Block.Comments {
		if c.Offset > a && c.Offset < z {
			return 0, nil
		}
	}
	alt, width := parseMarkdownImageAlt(parser.PlainText(in[1:]))
	img := document.InlineImage{URL: in[0].Dest, Alt: alt, Width: width}
	runs = document.SliceRuns(l.Block.Runs, 0, a)
	runs = append(runs, document.InlineImageRun(img, middle[0].Style))
	return start, append(runs, document.SliceRuns(l.Block.Runs, z, l.End-l.Start)...)
}

func (e *Editor) compileTypedImage(end int) {
	if e.ReadOnly {
		return
	}
	l := e.LeafAt(end)
	start, runs := e.typedImageRuns(l, end)
	if runs == nil {
		return
	}
	// A pointer or arrow may already have moved the selection past the pair.
	remap := func(at int) int {
		if at <= start {
			return at
		}
		return start + 1 + max(0, at-end)
	}
	e.shiftPairs(ui.TextInputRange{Start: start, End: end}, 1)
	e.Engine.ReplaceBlockRuns(l.Block.ID, runs, remap(e.Anchor), remap(e.Caret), e.CurrentStyle(), true)
	e.sync()
	e.pairRevision = e.Revision()
	e.smartBack = smartRollback{}
}

type imagePairSnapshot struct {
	doc *document.Document
	rev uint64
}

// An auto-inserted ')' completes the saved Markdown even while the writer is
// still editing the path. Autosave must leave the live text and caret alone.
func (e *Editor) Committed() *document.Document {
	p, ok := e.pendingImagePair()
	if !ok {
		return e.Buffer.Committed()
	}
	if p.image.doc != nil && (p.image.rev == e.Revision() || e.Composing()) {
		return p.image.doc
	}
	l := e.LeafAt(p.end)
	start, runs := e.typedImageRuns(l, p.end+1)
	if runs == nil {
		p.image.doc = nil
		return e.Buffer.Committed()
	}
	comments := document.ShiftComments(l.Block.Comments, start-l.Start, p.end+1-l.Start, 1, runsU16Len(runs))
	snapshot := e.Doc.Clone()
	replaceBlockLeafByID(snapshot.Blocks, l.Block.ID, runs, comments)
	p.image.doc, p.image.rev = snapshot, e.Revision()
	return snapshot
}

func (e *Editor) pendingImagePair() (autoPair, bool) {
	if e.pairRevision == e.Revision() {
		for _, p := range e.pairs {
			if p.image != nil {
				return p, true
			}
		}
	}
	return autoPair{}, false
}

func (e *Editor) inImageDestination(a, z int) bool {
	p, ok := e.pendingImagePair()
	return ok && p.start < a && z <= p.end
}

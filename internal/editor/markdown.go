package editor

import (
	"fmt"
	"html"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo/ui/markdown/parser"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type importedChunk struct {
	from, to    int
	raw         string
	sepBefore   string
	isEmptyPara bool
}

type parsedMarkdown struct {
	doc            *document.Document
	rawFrontmatter string
	bodyOffset     int
	chunks         []importedChunk
	blockSpans     map[*document.Block][2]int
}

// ImportMarkdown adapts Markdown (with GFM, TeX math, YAML frontmatter and
// semantic HTML extensions) to the native document tree. The original text is
// retained in ImportSource so unedited blocks preserve their author formatting.
func ImportMarkdown(source string) *document.Document {
	doc := parseMarkdownSource(source).doc
	doc.RestoreLegacyChapterHeadings()
	return doc
}

// ExtractMarkdownText extracts plain block text and the page icon for search
// indexing without building a Markdown AST, allocating unique block IDs, or
// retaining ImportSource.
func ExtractMarkdownText(source string) (text, icon string) {
	text, icon, _ = extractMarkdownPlainWithSpans(source)
	return text, icon
}

// ExtractMarkdownTextAndCodeSpans extracts plain block text, the page icon, and
// sorted [start, end) byte intervals covering code blocks, math blocks, inline
// code spans, and <pre>/<code>/<kbd> elements.
func ExtractMarkdownTextAndCodeSpans(source string) (text, icon string, codeSpans [][2]int) {
	return extractMarkdownPlainWithSpans(source)
}

type rawSpan struct {
	block *document.Block
	start int
	end   int
}

const arcmdMarkdownExtensions = (parser.Default &^ (parser.ExtAlerts | parser.ExtMentions | parser.ExtReferences)) | parser.ExtDollarMath

// maxExplicitBlankLines caps synthesized blank-line paragraphs per contiguous
// whitespace run so untrusted Markdown or HTML with megabytes of line breaks
// cannot exhaust memory or stall 120 Hz layout.
const maxExplicitBlankLines = 1024

func clampBlankCount(n int) int {
	return min(max(0, n), maxExplicitBlankLines)
}

func parseMarkdownSource(source string) parsedMarkdown {
	return parseMarkdownSourceMode(source, false, false)
}

func parseMarkdownWithSpans(source string) parsedMarkdown {
	parsed := parseMarkdownSourceMode(source, false, true)
	parsed.doc.RestoreLegacyChapterHeadings()
	return parsed
}

func parseMarkdownSourceMode(source string, forSearch, captureSpans bool) parsedMarkdown {
	result := document.New()
	result.Blocks = nil
	if !forSearch {
		result.ImportSource = source
	}

	text, rawFM, fm, icon, cover, coverY, goal, headingNumbering, listNumbering := splitFrontmatter(source)
	bodyOffset := len(source) - len(text)
	result.Frontmatter = fm
	result.Icon = icon
	result.Cover = cover
	if cover != "" {
		result.CoverY = coverY
	}
	result.Goal = goal
	result.HeadingNumbering = headingNumbering
	result.ListNumbering = listNumbering

	parsed, parseText, bracketEdits := parseMarkdownWithBracketMathGuard(text)

	nextID := func() string {
		if forSearch {
			return ""
		}
		return document.NewID()
	}

	var topSpans []rawSpan
	var blockSpans map[*document.Block][2]int
	if captureSpans {
		blockSpans = make(map[*document.Block][2]int)
	}
	recordSpan := func(blk *document.Block, start, end int) {
		if blockSpans == nil || blk == nil || start < 0 {
			return
		}
		start = min(start, len(parseText))
		end = min(max(end, start), len(parseText))
		blockSpans[blk] = [2]int{start, end}
	}
	var tailItem document.ListPlacement
	explicitLeft := make(map[*document.Block]bool)

	var blocks func(int, string, int) []*document.Block
	blocks = func(parent int, context string, indent int) []*document.Block {
		var out []*document.Block
		listEnd := -1
		for index := range parsed.Children(parent) {
			node := parsed.Block(index)
			endOff := node.End
			startCount := len(out)
			previousListEnd := listEnd
			listEnd = -1
			b := &document.Block{ID: nextID(), Kind: "paragraph", Indent: indent}
			switch node.Kind {
			case parser.Paragraph, parser.Heading:
				origIn := parsed.Inlines(index)
				in, raw, inSrc := rescuedBlockInlines(parsed, index)
				if node.Kind == parser.Paragraph && context == "" {
					if img, ok := tryImportInlineImageBlock(in, explicitLeft); ok && indent == 0 {
						out = append(out, img)
						recordSpan(img, node.Start, node.End)
						if !forSearch && parent == 0 {
							topSpans = append(topSpans, rawSpan{img, node.Start, node.End})
						}
						continue
					}
					if split := splitFloatingImageParagraph(in, inSrc, indent, nextID, explicitLeft); len(split) > 0 {
						out = append(out, split...)
						if blockSpans != nil {
							for k := startCount; k < len(out); k++ {
								recordSpan(out[k], node.Start, node.End)
							}
						}
						if !forSearch && parent == 0 {
							for k := startCount; k < len(out); k++ {
								s, e := -1, -1
								if k == startCount {
									s = node.Start
								}
								if k == len(out)-1 {
									e = node.End
								}
								topSpans = append(topSpans, rawSpan{out[k], s, e})
							}
						}
						continue
					}
					if split := splitObsidianImageParagraph(parseText, node.Start, node.End, origIn, indent, nextID, explicitLeft); len(split) > 0 {
						out = append(out, split...)
						if blockSpans != nil {
							for k := startCount; k < len(out); k++ {
								recordSpan(out[k], node.Start, node.End)
							}
						}
						if !forSearch && parent == 0 && len(out) > startCount {
							for k := startCount; k < len(out); k++ {
								s, e := -1, -1
								if k == startCount {
									s = node.Start
								}
								if k == len(out)-1 {
									e = node.End
								}
								topSpans = append(topSpans, rawSpan{out[k], s, e})
							}
						}
						continue
					}
				}
				b.Runs, b.Comments = importResolvedInlines(in, raw, inSrc, document.Style{}, "\u2028")
				// ATX content omits trailing whitespace and optional closing hashes.
				// Keep the full source span, and restore only editable whitespace.
				if node.Kind == parser.Heading && parseText[node.Start] == '#' && parsed.LineCount(index) == 1 {
					line, offset := parsed.Line(index, 0)
					contentEnd := offset + len(line)
					endOff = contentEnd
					for endOff < len(parseText) && parseText[endOff] != '\r' && parseText[endOff] != '\n' {
						endOff++
					}
					suffix := parseText[contentEnd:endOff]
					if line != "" && strings.Trim(suffix, " \t") == "" {
						raw += suffix
					}
				}
				// The inline parser trims a block's last line. Interior hard and
				// soft breaks have already been interpreted in the runs above.
				if tail := raw[len(strings.TrimRight(raw, " \t")):]; tail != "" {
					b.Runs = document.Compact(append(b.Runs, document.Run{Text: tail}))
				}
				if context != "" && (parsed.Block(parent).Kind != parser.Item || index == parent+1) {
					b.Kind = context
				}
				if node.Kind == parser.Heading {
					b.Kind, b.Level = "heading", node.Level
				}
				if len(in) > 0 && in[0].Kind == parser.Image && in[0].Next == len(in) && validImportedImageSrc(in[0].Dest) {
					alt, width := parseMarkdownImageAlt(parser.PlainText(in[1:]))
					b.Kind, b.URL = "image", strings.TrimSpace(in[0].Dest)
					b.ImageWidth = width
					b.Runs = []document.Run{{Text: alt}}
					b.Comments = nil
				}
			case parser.Quote:
				children := blocks(index, "paragraph", indent)
				if quoteStartsWithRawAlert(parseText, parsed, index) {
					if color, emoji, align, ok := alertMetadata(children); ok {
						for _, child := range children {
							if len(child.Children) > 0 || (child.Kind != "quote" && child.Kind != "paragraph") {
								continue
							}
							child.Kind, child.Color, child.Emoji = "callout", color, emoji
							child.Background = ""
							if align != "" {
								child.Align = align
							}
						}
						if len(children) > 1 && children[0].Kind == "callout" && children[0].Text() == "" {
							if len(children[0].Comments) == 0 {
								children = children[1:]
							} else if len(children[1].Children) == 0 && document.AllowsInlineComments(children[1].Kind) {
								children[1].Comments = document.MergeComments(children[0].Comments, 0, children[1].Comments)
								children = children[1:]
							}
						}
					} else {
						children = quotedBlocks(children, b.ID, indent)
					}
				} else {
					children = quotedBlocks(children, b.ID, indent)
				}
				resolvedEnd, spanOK := resolveContainerSpanEnd(parsed, index, node.End)
				if blockSpans != nil {
					for _, child := range children {
						if sp, ok := blockSpans[child]; ok {
							sp[0] = expandQuoteLineStart(parseText, node.Start, sp[0])
							blockSpans[child] = sp
						} else if spanOK {
							recordSpan(child, node.Start, resolvedEnd)
						}
					}
				}
				out = append(out, children...)
				if !forSearch && parent == 0 && spanOK {
					for k := startCount; k < len(out); k++ {
						s, e := -1, -1
						if k == startCount {
							s = node.Start
						}
						if k == len(out)-1 {
							e = resolvedEnd
						}
						topSpans = append(topSpans, rawSpan{out[k], s, e})
					}
				}
				continue
			case parser.List:
				kind := "bullet"
				if node.Ordered {
					kind = "numbered"
				}
				listResolvedEnd, listSpanOK := resolveContainerSpanEnd(parsed, index, node.End)
				segStartIdx := startCount
				segStartOff := node.Start
				prevItemEnd := -1
				emitListSeg := func(endOff int) {
					if forSearch || parent != 0 || !listSpanOK || len(out) <= segStartIdx || endOff < segStartOff {
						return
					}
					for k := segStartIdx; k < len(out); k++ {
						s, e := -1, -1
						if k == segStartIdx {
							s = segStartOff
						}
						if k == len(out)-1 {
							e = endOff
						}
						topSpans = append(topSpans, rawSpan{out[k], s, e})
					}
				}
				firstItem := true
				for item := range parsed.Children(index) {
					it := parsed.Block(item)
					itemEnd, itemSpanOK := resolveContainerSpanEnd(parsed, item, it.End)
					if !forSearch && parent == 0 && listSpanOK && prevItemEnd >= 0 && it.Start >= prevItemEnd && len(out) > segStartIdx {
						gap := parseText[prevItemEnd:it.Start]
						if nl, ok := countWhitespaceNewlines(gap); ok && nl >= 3 {
							emitListSeg(prevItemEnd)
							count := clampBlankCount(nl - 2)
							var blankOffs []int
							if blockSpans != nil {
								blankOffs = blankLineByteOffsets(parseText, prevItemEnd, it.Start, 2, count)
							}
							for bi := range count {
								blank := &document.Block{ID: nextID(), Kind: "paragraph", Runs: []document.Run{{Text: ""}}}
								out = append(out, blank)
								if bi < len(blankOffs) {
									recordSpan(blank, blankOffs[bi], blankOffs[bi])
								}
							}
							segStartIdx = len(out)
							segStartOff = it.Start
						}
					}
					itemKind := kind
					if it.Task != parser.NoTask {
						itemKind = "task"
					}
					depth := indent
					if parsed.Block(parent).Kind == parser.Item {
						depth++
					}
					d := min(12, depth)
					// The last source item can be empty and therefore absent from out.
					tailItem = document.ListPlacement{Depth: d, Item: it.Next == item+1}
					children := blocks(item, itemKind, d)
					if len(children) > 0 && children[0].Kind == "blockquote" {
						// A quote opening an item still needs the outer list marker.
						marker := &document.Block{ID: nextID(), Kind: itemKind, Indent: d}
						recordSpan(marker, it.Start, parsed.Block(item+1).Start)
						children = slices.Insert(children, 0, marker)
					}
					if blockSpans != nil && len(children) > 0 {
						if sp, ok := blockSpans[children[0]]; ok {
							if it.Start <= sp[0] && it.Start >= 0 && sp[0] <= len(parseText) && !strings.ContainsRune(parseText[it.Start:sp[0]], '\n') {
								sp[0] = it.Start
								blockSpans[children[0]] = sp
							}
						} else {
							recordSpan(children[0], it.Start, itemEnd)
						}
					}
					if len(children) > 0 {
						if !forSearch && !isList(children[0].Kind) && children[0].Indent == d && children[0].MapList == nil {
							children[0].MapList = &document.ListPlacement{Depth: d, Item: true}
						}
						for _, child := range children[1:] {
							if child.Indent != d || child.MapList != nil {
								continue
							}
							if !forSearch {
								child.MapList = &document.ListPlacement{Depth: d}
							}
							if child.Kind == "math" || child.Kind == "paragraph" || child.Kind == "blockquote" {
								child.Indent = min(12, d+1)
							}
						}
					}
					for _, child := range children {
						if child.Kind == "task" && child.Indent == d {
							child.Checked = it.Task == parser.Checked
						}
					}
					if node.Ordered && len(children) > 0 && children[0].Kind == "numbered" && children[0].Indent == d {
						switch {
						case it.Number > 1 && (firstItem || !hasAdjacentNumberedItem(out, d)):
							// Keep the written start when the flattened list has a break.
							children[0].Start = min(it.Number, 999999)
						case firstItem && hasAdjacentNumberedItem(out, d):
							children[0].Start = 1
						}
					}
					firstItem = false
					out = append(out, children...)
					if !forSearch && parent == 0 && itemSpanOK && len(children) > 0 && itemEnd >= it.Start && itemEnd <= len(parseText) {
						rawItem := strings.TrimRight(parseText[it.Start:itemEnd], "\r\n")
						if rawItem != "" {
							prevItemEnd = it.Start + len(rawItem)
						} else {
							prevItemEnd = -1
						}
					} else {
						prevItemEnd = -1
					}
				}
				listEnd = node.End
				emitListSeg(listResolvedEnd)
				continue
			case parser.FootnoteDefinition:
				b.Kind, b.NoteLabel = "footnote", node.Label()
				u16Len := 0
				for i, child := range blocks(index, "", 0) {
					if i > 0 {
						b.Runs = append(b.Runs, document.Run{Text: "\u2028"})
						u16Len++
					}
					if len(child.Comments) > 0 {
						b.Comments = document.MergeComments(b.Comments, u16Len, child.Comments)
					}
					b.Runs = append(b.Runs, child.Runs...)
					u16Len += runsU16Len(child.Runs)
				}
			case parser.CodeBlock:
				if !forSearch && node.Fenced && previousListEnd >= 0 && previousListEnd <= node.Start &&
					strings.Trim(parseText[previousListEnd:node.Start], " \t\r") == "\n" {
					placement := tailItem
					b.MapList = &placement
				}
				b.Kind, b.Language = "code", node.Language()
				b.Runs = []document.Run{{Text: strings.TrimSuffix(parsed.Lines(index), "\n")}}
			case parser.ThematicBreak:
				b.Kind = "rule"
				b.Runs = []document.Run{{Text: ""}}
			case parser.Table:
				b.Kind, b.Runs = "table", nil
				for row := range parsed.Children(index) {
					tr := &document.Block{ID: nextID(), Kind: "row"}
					if blockSpans != nil {
						rn := parsed.Block(row)
						rEnd := rn.End
						if rEnd > rn.Start && rEnd <= len(parseText) && parseText[rEnd-1] != '\n' {
							for rEnd < len(parseText) && parseText[rEnd] != '\n' && parseText[rEnd] != '\r' {
								rEnd++
							}
						}
						recordSpan(tr, rn.Start, rEnd)
					}
					col := 0
					for cell := range parsed.Children(row) {
						runs, comments := importBlockInlines(parsed, cell, document.Style{}, "\n")
						td := &document.Block{
							ID:       nextID(),
							Kind:     "cell",
							Runs:     runs,
							Comments: comments,
						}
						if col < len(node.Align) {
							switch node.Align[col] {
							case parser.AlignCenter:
								td.Align = "center"
							case parser.AlignRight:
								td.Align = "right"
							}
						}
						if blockSpans != nil {
							cn := parsed.Block(cell)
							recordSpan(td, cn.Start, cn.End)
						}
						tr.Children = append(tr.Children, td)
						col++
					}
					b.Children = append(b.Children, tr)
				}
			case parser.MathBlock:
				if parsed.Block(parent).Kind == parser.Item && index == parent+1 {
					// The marker needs its own block when the formula opens the item.
					marker := &document.Block{ID: nextID(), Kind: context, Indent: indent}
					out = append(out, marker)
					recordSpan(marker, parsed.Block(parent).Start, node.Start)
				}
				b.Kind = "math"
				b.Runs = []document.Run{{Text: strings.TrimSpace(parsed.Lines(index))}}
			default:
				rawStart := mapBracketGuardOrigOffset(node.Start, bracketEdits)
				rawEnd := mapBracketGuardOrigOffset(node.End, bracketEdits)
				raw := NormalizeLineEndings(text[rawStart:rawEnd], LineEndingLF)
				if hbs, ok := tryImportHTMLBlocks(raw, indent, explicitLeft); ok && len(hbs) > 0 {
					if context != "" && len(hbs) == 1 && hbs[0].Kind == "paragraph" && strings.HasPrefix(strings.TrimSpace(raw), "<!--") {
						hbs[0].Kind = context
					}
					out = append(out, hbs...)
					if blockSpans != nil {
						recordHTMLBlockSpans(blockSpans, hbs, parseText, node.Start, node.End)
					}
					if !forSearch && parent == 0 {
						if len(hbs) == 1 {
							topSpans = append(topSpans, rawSpan{hbs[0], node.Start, node.End})
						} else {
							topSpans = append(topSpans, rawSpan{hbs[0], node.Start, -1})
							for _, mid := range hbs[1 : len(hbs)-1] {
								topSpans = append(topSpans, rawSpan{mid, -1, -1})
							}
							topSpans = append(topSpans, rawSpan{hbs[len(hbs)-1], -1, node.End})
						}
					}
					continue
				}
				b.Kind = "raw"
				b.Runs = []document.Run{{Text: raw}}
			}
			out = append(out, b)
			if (!forSearch && parent == 0) || blockSpans != nil {
				includeSpan := true
				switch node.Kind {
				case parser.Heading:
					if node.Start < len(parseText) && parseText[node.Start] != '#' {
						endOff = extendSetextUnderline(parseText, endOff)
					}
				case parser.MathBlock:
					includeSpan = !node.Open
				case parser.CodeBlock:
					if node.Fenced && node.Open {
						includeSpan = false
					}
				case parser.Table:
					// mygo's parser.Table End can stop before the trailing " |" on the last row.
					if endOff > node.Start && endOff <= len(parseText) && parseText[endOff-1] != '\n' {
						for endOff < len(parseText) && parseText[endOff] != '\n' && parseText[endOff] != '\r' {
							endOff++
						}
					}
				}
				if blockSpans != nil {
					recordSpan(b, node.Start, endOff)
				}
				if !forSearch && parent == 0 && includeSpan {
					topSpans = append(topSpans, rawSpan{b, node.Start, endOff})
				}
			}
		}
		return out
	}

	rawBlocks := blocks(0, "", 0)
	if len(bracketEdits) > 0 {
		for i := range topSpans {
			if topSpans[i].start >= 0 {
				topSpans[i].start = mapBracketGuardOrigOffset(topSpans[i].start, bracketEdits)
			}
			if topSpans[i].end >= 0 {
				topSpans[i].end = mapBracketGuardOrigOffset(topSpans[i].end, bracketEdits)
			}
		}
		for blk, sp := range blockSpans {
			blockSpans[blk] = [2]int{
				mapBracketGuardOrigOffset(sp[0], bracketEdits),
				mapBracketGuardOrigOffset(sp[1], bracketEdits),
			}
		}
	}
	structured, chunks := buildStructuredBlocks(rawBlocks, topSpans, text, forSearch, explicitLeft, blockSpans)
	result.Blocks = structured
	if len(result.Blocks) == 0 {
		if !forSearch {
			if nl, ok := countWhitespaceNewlines(text); ok && nl >= 3 {
				count := clampBlankCount(nl - 1)
				var blankOffs []int
				if blockSpans != nil {
					blankOffs = blankLineByteOffsets(text, 0, len(text), 0, count)
				}
				result.Blocks = make([]*document.Block, count)
				for i := range count {
					result.Blocks[i] = document.NewBlock("paragraph", "")
					if i < len(blankOffs) {
						recordSpan(result.Blocks[i], blankOffs[i], blankOffs[i])
					}
				}
			}
		}
		if len(result.Blocks) == 0 {
			fallback := document.NewBlock("paragraph", NormalizeLineEndings(strings.TrimRight(text, "\r\n"), LineEndingLF))
			result.Blocks = []*document.Block{fallback}
			recordSpan(fallback, 0, len(text))
		}
		chunks = nil
	}
	if blockSpans != nil && bodyOffset > 0 {
		for blk, sp := range blockSpans {
			blockSpans[blk] = [2]int{sp[0] + bodyOffset, sp[1] + bodyOffset}
		}
	}
	return parsedMarkdown{doc: result, rawFrontmatter: rawFM, bodyOffset: bodyOffset, chunks: chunks, blockSpans: blockSpans}
}

// countWhitespaceNewlines reports whether s consists exclusively of ASCII
// spaces, tabs, and line breaks, returning the number of line breaks (\n or
// \r\n counted as one).
func countWhitespaceNewlines(s string) (int, bool) {
	n := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r':
		case '\n':
			n++
		default:
			return 0, false
		}
	}
	return n, true
}

func trimmedSpanEnd(text string, start, end int) int {
	if end < 0 || end > len(text) {
		return -1
	}
	if start < 0 {
		start = 0
	}
	if end < start {
		return -1
	}
	raw := strings.TrimRight(text[start:end], "\r\n")
	return start + len(raw)
}

func insertBlankParagraphsBetween(blocks []*document.Block, spanStart, spanEnd map[*document.Block]int, text string, indent int, blockSpans map[*document.Block][2]int) []*document.Block {
	if spanStart == nil || len(blocks) < 2 {
		return blocks
	}
	var out []*document.Block
	prevEnd := -1
	prevGroupEndOut := -1
	for i := 0; i < len(blocks); {
		s, hasStart := spanStart[blocks[i]]
		if !hasStart || s < 0 {
			out = append(out, blocks[i])
			i++
			continue
		}
		j := i
		e := spanEnd[blocks[i]]
		for e < 0 && j+1 < len(blocks) {
			j++
			e = spanEnd[blocks[j]]
		}
		if blocks[i].Kind == "toggle" {
			for j+1 < len(blocks) && blocks[j+1].Indent > blocks[i].Indent {
				j++
				if endJ := spanEnd[blocks[j]]; endJ > e {
					e = endJ
				}
			}
		}
		if e >= s && e <= len(text) {
			raw := strings.TrimRight(text[s:e], "\r\n")
			if raw != "" {
				if prevEnd >= 0 && prevGroupEndOut == len(out) && s >= prevEnd {
					gap := text[prevEnd:s]
					if nl, ok := countWhitespaceNewlines(gap); ok && nl >= 3 {
						count := clampBlankCount(nl - 2)
						var blankOffs []int
						if blockSpans != nil {
							blankOffs = blankLineByteOffsets(text, prevEnd, s, 2, count)
						}
						for bi := range count {
							p := document.NewBlock("paragraph", "")
							p.Indent = indent
							out = append(out, p)
							if bi < len(blankOffs) {
								blockSpans[p] = [2]int{blankOffs[bi], blankOffs[bi]}
							}
						}
					}
				}
				out = append(out, blocks[i:j+1]...)
				prevEnd = s + len(raw)
				prevGroupEndOut = len(out)
				i = j + 1
				continue
			}
		}
		out = append(out, blocks[i:j+1]...)
		i = j + 1
	}
	return out
}

// buildStructuredBlocks resolves multi-block HTML wrappers (columns, details,
// aligned containers), restores explicit extra blank lines (N >= 3 newlines ->
// N - 2 empty paragraphs), and tracks source byte ranges for top-level chunks.
func buildStructuredBlocks(blocks []*document.Block, spans []rawSpan, text string, forSearch bool, explicitLeft map[*document.Block]bool, blockSpans map[*document.Block][2]int) ([]*document.Block, []importedChunk) {
	var spanStart, spanEnd map[*document.Block]int
	if !forSearch {
		spanStart = make(map[*document.Block]int, len(spans))
		spanEnd = make(map[*document.Block]int, len(spans))
		for _, s := range spans {
			spanStart[s.block] = s.start
			spanEnd[s.block] = s.end
		}
	}

	blocks = importDatabaseViews(blocks, spanStart, spanEnd, blockSpans)
	blocks = importColumns(blocks, spanStart, spanEnd, explicitLeft, text, blockSpans)
	blocks = importDetails(blocks, spanStart, spanEnd, text, blockSpans)
	wrapped := make(map[*document.Block]bool)
	blocks = importAlignedWrappers(blocks, spanStart, spanEnd, explicitLeft, wrapped)
	normalizeWrappedNumberedStarts(blocks, wrapped)

	if forSearch {
		return blocks, nil
	}
	var outBlocks []*document.Block
	var chunks []importedChunk
	prevEnd, prevChunkEndOut := -1, -1
	sawFirstChunk := false
	for i := 0; i < len(blocks); {
		s, ok := spanStart[blocks[i]]
		if !ok || s < 0 {
			outBlocks = append(outBlocks, blocks[i])
			i++
			continue
		}
		j := i
		e := spanEnd[blocks[i]]
		for e < 0 && j+1 < len(blocks) {
			j++
			e = spanEnd[blocks[j]]
		}
		// A toggle's span extends through its indented body blocks.
		if blocks[i].Kind == "toggle" {
			for j+1 < len(blocks) && blocks[j+1].Indent > blocks[i].Indent {
				j++
				if endJ := spanEnd[blocks[j]]; endJ > e {
					e = endJ
				}
			}
		}
		if e >= s && e <= len(text) {
			raw := strings.TrimRight(text[s:e], "\r\n")
			if raw != "" {
				var sepBefore string
				if !sawFirstChunk {
					sawFirstChunk = true
					if len(outBlocks) == 0 && s > 0 {
						if nl, ok := countWhitespaceNewlines(text[:s]); ok && nl > 0 {
							count := clampBlankCount(nl)
							var blankOffs []int
							if blockSpans != nil {
								blankOffs = blankLineByteOffsets(text, 0, s, 0, count)
							}
							for bi := range count {
								idx := len(outBlocks)
								p := document.NewBlock("paragraph", "")
								outBlocks = append(outBlocks, p)
								if bi < len(blankOffs) {
									blockSpans[p] = [2]int{blankOffs[bi], blankOffs[bi]}
								}
								chunks = append(chunks, importedChunk{from: idx, to: idx + 1, isEmptyPara: true})
							}
						}
					}
				} else if prevEnd >= 0 && prevChunkEndOut == len(outBlocks) && s >= prevEnd {
					gap := text[prevEnd:s]
					if nl, ok := countWhitespaceNewlines(gap); ok && nl > 0 {
						if nl >= 3 {
							count := clampBlankCount(nl - 2)
							var blankOffs []int
							if blockSpans != nil {
								blankOffs = blankLineByteOffsets(text, prevEnd, s, 2, count)
							}
							for bi := range count {
								idx := len(outBlocks)
								p := document.NewBlock("paragraph", "")
								outBlocks = append(outBlocks, p)
								if bi < len(blankOffs) {
									blockSpans[p] = [2]int{blankOffs[bi], blankOffs[bi]}
								}
								chunks = append(chunks, importedChunk{from: idx, to: idx + 1, isEmptyPara: true})
							}
						} else {
							sepBefore = NormalizeLineEndings(gap, LineEndingLF)
						}
					}
				}
				fromIdx := len(outBlocks)
				outBlocks = append(outBlocks, blocks[i:j+1]...)
				toIdx := len(outBlocks)
				if toIdx-fromIdx == 1 && isPlainEmptyParagraph(outBlocks[fromIdx]) {
					outBlocks[fromIdx].RawSpacer = true
				}
				chunks = append(chunks, importedChunk{from: fromIdx, to: toIdx, raw: raw, sepBefore: sepBefore})
				prevEnd = s + len(raw)
				prevChunkEndOut = toIdx
				i = j + 1
				continue
			}
		}
		outBlocks = append(outBlocks, blocks[i:j+1]...)
		i = j + 1
	}
	// Preserve explicit extra trailing blank lines at EOF (N >= 3 -> N - 2),
	// leaving standard single \n and \n\n (including "# Title\n\n") untouched.
	if prevEnd >= 0 && prevEnd < len(text) && prevChunkEndOut == len(outBlocks) {
		if nl, ok := countWhitespaceNewlines(text[prevEnd:]); ok && nl >= 3 {
			count := clampBlankCount(nl - 2)
			var blankOffs []int
			if blockSpans != nil {
				blankOffs = blankLineByteOffsets(text, prevEnd, len(text), 2, count)
			}
			for bi := range count {
				p := document.NewBlock("paragraph", "")
				outBlocks = append(outBlocks, p)
				if bi < len(blankOffs) {
					blockSpans[p] = [2]int{blankOffs[bi], blankOffs[bi]}
				}
			}
		}
	}
	return outBlocks, chunks
}

func splitFrontmatter(source string) (body, rawFM, userFM, icon, cover string, coverY float64, goal int, headingNumbering, listNumbering bool) {
	if !strings.HasPrefix(source, "---\n") && !strings.HasPrefix(source, "---\r\n") {
		return source, "", "", "", "", 0, 0, false, false
	}
	lines := strings.SplitAfter(source, "\n")
	end := len(lines[0])
	closed := false
	var fmLines []string
	for _, line := range lines[1:] {
		end += len(line)
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" || trimmed == "..." {
			closed = true
			break
		}
		fmLines = append(fmLines, strings.TrimRight(line, "\r\n"))
	}
	if !closed {
		return source, "", "", "", "", 0, 0, false, false
	}
	rawFM = strings.TrimRight(source[:end], "\r\n")
	body = source[end:]
	// Strip up to one leading blank line separating frontmatter from the body.
	if strings.HasPrefix(body, "\r\n") {
		body = body[2:]
	} else if strings.HasPrefix(body, "\n") {
		body = body[1:]
	}

	var kept []string
	var parsedCoverY float64
	for _, line := range fmLines {
		if len(line) > 0 && line[0] != ' ' && line[0] != '\t' {
			if k, v, ok := strings.Cut(line, ":"); ok {
				key := strings.TrimSpace(k)
				val := unquoteYAMLScalar(strings.TrimSpace(v))
				switch key {
				case "icon":
					if val != "" && len(val) <= 32 && !strings.ContainsAny(val, "\n\r") {
						icon = val
						continue
					}
				case "cover":
					if val != "" && document.ValidCover(val) {
						cover = val
						continue
					}
				case "coverY":
					if y, err := strconv.ParseFloat(val, 64); err == nil && y >= -1 && y <= 1 {
						parsedCoverY = y
						continue
					}
				case "goal":
					if g, err := strconv.Atoi(val); err == nil && g > 0 && g <= 1000000 {
						goal = g
						continue
					}
				}
			}
		}
		kept = append(kept, line)
	}
	if cover != "" {
		coverY = parsedCoverY
	}
	userFM = strings.TrimRight(strings.Join(kept, "\n"), "\r\n")
	if strings.Contains(userFM, document.HeadingNumberingKey) || strings.Contains(userFM, document.ListNumberingKey) {
		metadata, _, _, _ := database.SplitFrontmatter("---\n" + userFM + "\n---")
		var hasHeadings, hasLists bool
		headingNumbering, hasHeadings = metadata.Bool(document.HeadingNumberingKey)
		listNumbering, hasLists = metadata.Bool(document.ListNumberingKey)
		if hasHeadings {
			metadata.DeleteKeepingComments(document.HeadingNumberingKey)
		}
		if hasLists {
			metadata.DeleteKeepingComments(document.ListNumberingKey)
		}
		if hasHeadings || hasLists {
			userFM = metadata.Format()
		}
	}
	return body, rawFM, userFM, icon, cover, coverY, goal, headingNumbering, listNumbering
}

func unquoteYAMLScalar(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func formatYAMLScalar(s string) string {
	if s == "" {
		return `""`
	}
	needsQuote := strings.TrimSpace(s) != s ||
		strings.ContainsAny(s, "\n\r\t#\"'") ||
		strings.Contains(s, ": ") ||
		strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") ||
		strings.HasPrefix(s, "&") || strings.HasPrefix(s, "*") ||
		strings.HasPrefix(s, "!") || strings.HasPrefix(s, "%") ||
		strings.HasPrefix(s, "@") || strings.HasPrefix(s, "`")
	if needsQuote {
		return strconv.Quote(s)
	}
	return s
}

func exportFrontmatter(doc *document.Document) string {
	var lines []string
	if doc.Icon != "" {
		lines = append(lines, "icon: "+formatYAMLScalar(doc.Icon))
	}
	if doc.Cover != "" {
		lines = append(lines, "cover: "+formatYAMLScalar(doc.Cover))
		if doc.CoverY != 0 {
			lines = append(lines, "coverY: "+strconv.FormatFloat(doc.CoverY, 'f', -1, 64))
		}
	}
	if doc.Goal > 0 {
		lines = append(lines, "goal: "+strconv.Itoa(doc.Goal))
	}
	if strings.TrimSpace(doc.Frontmatter) != "" {
		lines = append(lines, strings.TrimRight(doc.Frontmatter, "\r\n"))
	}
	var fm string
	if len(lines) > 0 {
		fm = "---\n" + strings.Join(lines, "\n") + "\n---"
	}
	if doc.HeadingNumbering || strings.Contains(doc.Frontmatter, document.HeadingNumberingKey) {
		fm = strings.TrimRight(updateNumberingMarkdown(fm, document.HeadingNumberingKey, doc.HeadingNumbering), "\r\n")
	}
	if doc.ListNumbering || strings.Contains(doc.Frontmatter, document.ListNumberingKey) {
		fm = strings.TrimRight(updateNumberingMarkdown(fm, document.ListNumberingKey, doc.ListNumbering), "\r\n")
	}
	return fm
}

// Only the reserved entry is owned by the numbering command. Updating the
// original mapping keeps unrelated page settings and user metadata verbatim.
func updateNumberingMarkdown(source, key string, enabled bool) string {
	if enabled && (strings.HasPrefix(source, "\n") || strings.HasPrefix(source, "\r\n")) {
		// Reserve the blank separator consumed by SplitFrontmatter, so removing
		// this new frontmatter later restores all the body's leading blank lines.
		source = source[:strings.IndexByte(source, '\n')+1] + source
	}
	return database.ApplyFrontmatter(source, func(fm *database.FrontmatterDoc) {
		if _, valid := fm.Bool(key); !enabled && !valid {
			return // Preserve an unrecognized value until numbering is enabled.
		}
		fm.DeleteKeepingComments(key)
		if enabled {
			fm.Set(key, database.FMValue{Kind: database.FMBool, Bool: true})
		}
	})
}

func parseMarkdownImageAlt(alt string) (string, float32) {
	idx := strings.LastIndexByte(alt, '|')
	if idx < 0 {
		return alt, 0
	}
	wStr := strings.TrimSpace(alt[idx+1:])
	if wStr == "" {
		return alt, 0
	}
	w, err := strconv.Atoi(wStr)
	if err != nil || w <= 0 || w > 10000 {
		return alt, 0
	}
	return alt[:idx], float32(w)
}

func tryImportInlineImageBlock(in []parser.Inline, explicitLeft map[*document.Block]bool) (*document.Block, bool) {
	if len(in) == 0 {
		return nil, false
	}
	if in[0].Kind == parser.HTML && in[0].Next == len(in) {
		if b, ok := parseSingleImgTag(in[0].Text, ""); ok {
			if b.Align == "left" && explicitLeft != nil {
				explicitLeft[b] = true
			}
			return b, true
		}
	}
	if img, align, end, ok := matchInlinePictureSequence(in, 0, len(in)); ok && end == len(in) {
		b := inlineImageToBlock(img, align, "")
		if b.Align == "left" && explicitLeft != nil {
			explicitLeft[b] = true
		}
		return b, true
	}
	return nil, false
}

// splitFloatingImageParagraph turns a paragraph starting with a left- or
// right-aligned HTML <img> (or <picture>) followed by text (such as MDZip's
// floated image export) into a standalone aligned image block plus the
// remaining paragraph.
func splitFloatingImageParagraph(in []parser.Inline, inSrc string, indent int, nextID func() string, explicitLeft map[*document.Block]bool) []*document.Block {
	if len(in) < 2 {
		return nil
	}
	var img document.InlineImage
	var align string
	nextIdx := 0
	if in[0].Kind == parser.HTML {
		if parsedImg, parsedAlign, ok := parseInlineImgHTMLToken(in[0].Text); ok {
			img, align, nextIdx = parsedImg, parsedAlign, max(1, in[0].Next)
		}
	}
	if nextIdx == 0 {
		if parsedImg, parsedAlign, end, ok := matchInlinePictureSequence(in, 0, len(in)); ok && end < len(in) {
			img, align, nextIdx = parsedImg, parsedAlign, end
		}
	}
	if nextIdx == 0 || (align != "left" && align != "right") || nextIdx >= len(in) {
		return nil
	}
	runs, comments := importRunsAndCommentsWithBreak(in[nextIdx:], inSrc, document.Style{}, "\u2028")
	runs, comments = trimLeadingSpaceAndBreaks(runs, comments)
	if len(runs) == 0 && len(comments) == 0 {
		return nil
	}
	imgBlock := inlineImageToBlock(img, align, "")
	imgBlock.ID = nextID()
	imgBlock.Indent = indent
	if imgBlock.Align == "left" && explicitLeft != nil {
		explicitLeft[imgBlock] = true
	}
	if len(runs) == 0 {
		runs = []document.Run{{Text: ""}}
	}
	para := &document.Block{
		ID:       nextID(),
		Kind:     "paragraph",
		Indent:   indent,
		Runs:     runs,
		Comments: comments,
	}
	return []*document.Block{imgBlock, para}
}

func trimLeadingSpaceAndBreaks(runs []document.Run, comments []document.InlineComment) ([]document.Run, []document.InlineComment) {
	for len(runs) > 0 {
		if runs[0].IsImage() {
			break
		}
		trimmed := strings.TrimLeft(runs[0].Text, " \t\r\n\u2028")
		if diff := document.Len(runs[0].Text) - document.Len(trimmed); diff > 0 {
			runs[0].Text = trimmed
			comments = document.ShiftComments(comments, 0, diff, 0, runsU16Len(runs))
		}
		if runs[0].Text == "" {
			runs = runs[1:]
			continue
		}
		break
	}
	return document.Compact(runs), comments
}

func inlineImageToBlock(img document.InlineImage, imgAlign, containerAlign string) *document.Block {
	b := document.NewBlock("image", img.Alt)
	b.URL = img.URL
	b.ImageWidth = img.Width
	b.ImageHeight = img.Height
	if containerAlign != "" {
		b.Align = containerAlign
	} else if imgAlign != "" {
		b.Align = imgAlign
	}
	return b
}

func overlapsProtectedInline(in []parser.Inline, start, end int) bool {
	for _, item := range in {
		switch item.Kind {
		case parser.Code, parser.Math, parser.HTML:
			if item.End > start && item.Start < end {
				return true
			}
		}
	}
	return false
}

func isObsidianImageExt(target string) bool {
	if isWhiteboardURL(target) || IsPDFURL(target) || IsBookURL(target) {
		return true
	}
	ext := strings.ToLower(path.Ext(target))
	base := path.Base(target)
	if base == "" || base == "." || base == ".." || len(base) <= len(ext) {
		return false
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".avif", ".ico", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func parseObsidianSizeSpec(s string) (float32, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if idx := strings.IndexAny(s, "xX×"); idx >= 0 {
		wStr := strings.TrimSpace(s[:idx])
		_, sepLen := utf8.DecodeRuneInString(s[idx:])
		hStr := strings.TrimSpace(s[idx+sepLen:])
		w, wErr := strconv.Atoi(wStr)
		h, hErr := strconv.Atoi(hStr)
		if wErr != nil || hErr != nil || w <= 0 || w > 10000 || h <= 0 || h > 10000 {
			return 0, false
		}
		return float32(w), true
	}
	w, err := strconv.Atoi(s)
	if err != nil || w <= 0 || w > 10000 {
		return 0, false
	}
	return float32(w), true
}

func parseObsidianImageEmbed(line string) (url, alt string, width float32, ok bool) {
	s := strings.TrimSpace(line)
	if !strings.HasPrefix(s, "![[") || !strings.HasSuffix(s, "]]") {
		return "", "", 0, false
	}
	inner := s[3 : len(s)-2]
	if _, _, section := wiki.ParseSectionRef(inner); section {
		ref, label, _ := strings.Cut(inner, "|")
		return strings.TrimSpace(ref), strings.TrimSpace(label), 0, true
	}
	if inner == "" || strings.ContainsAny(inner, "[]\r\n") {
		return "", "", 0, false
	}
	parts := strings.Split(inner, "|")
	target, frag, hasFrag := strings.Cut(parts[0], "#")
	target = strings.TrimSpace(target)
	if target == "" || strings.ContainsRune(target, '\x00') || hasURLControlChars(target) {
		return "", "", 0, false
	}
	if strings.HasPrefix(target, `\\`) || strings.HasPrefix(target, "//") {
		return "", "", 0, false
	}
	switch {
	case isWindowsImagePath(target):
		// Keep Windows drive absolute image path as-is (e.g. ![[C:\dir\中文-图.png]]).
	case strings.ContainsRune(target, ':'):
		return "", "", 0, false
	case strings.HasPrefix(target, "/") && isImageFileExt(target) && !isWhiteboardURL(target):
		// Preserve leading '/' for POSIX absolute image paths (e.g. ![[/Users/.../中文-图.png]]).
		target = strings.ReplaceAll(target, `\`, "/")
		if strings.HasPrefix(target, "//") {
			return "", "", 0, false
		}
	default:
		target = strings.ReplaceAll(target, `\`, "/")
		target = strings.TrimLeft(target, "/")
		if target == "" || !isObsidianImageExt(target) {
			return "", "", 0, false
		}
	}
	if hasFrag && (IsPDFURL(target) || IsBookURL(target)) {
		frag = strings.TrimSpace(frag)
		if frag != "" {
			target = target + "#" + frag
		}
	}
	rest := parts[1:]
	if len(rest) > 0 {
		if w, isSize := parseObsidianSizeSpec(rest[len(rest)-1]); isSize {
			width = w
			rest = rest[:len(rest)-1]
		}
	}
	alt = strings.TrimSpace(strings.Join(rest, "|"))
	return target, alt, width, true
}

func splitObsidianImageParagraph(text string, start, end int, in []parser.Inline, indent int, nextID func() string, explicitLeft map[*document.Block]bool) []*document.Block {
	raw := strings.TrimRight(text[start:end], "\r\n")
	if !strings.Contains(raw, "![[") {
		return nil
	}
	var blocks []*document.Block
	var prose []string
	matched := false
	flushProse := func() {
		if len(prose) == 0 {
			return
		}
		snippet := strings.Join(prose, "\n")
		prose = prose[:0]
		sub, _, _ := parseMarkdownWithBracketMathGuard(snippet)
		for cIdx := range sub.Children(0) {
			cNode := sub.Block(cIdx)
			switch cNode.Kind {
			case parser.Paragraph, parser.Heading:
				cIn, raw, cSrc := rescuedBlockInlines(sub, cIdx)
				if cNode.Kind == parser.Paragraph {
					if img, ok := tryImportInlineImageBlock(cIn, explicitLeft); ok && indent == 0 {
						blocks = append(blocks, img)
						continue
					}
					if len(cIn) > 0 && cIn[0].Kind == parser.Image && cIn[0].Next == len(cIn) && validImportedImageSrc(cIn[0].Dest) {
						alt, width := parseMarkdownImageAlt(parser.PlainText(cIn[1:]))
						blocks = append(blocks, &document.Block{
							ID:         nextID(),
							Kind:       "image",
							Indent:     indent,
							URL:        strings.TrimSpace(cIn[0].Dest),
							ImageWidth: width,
							Runs:       []document.Run{{Text: alt}},
						})
						continue
					}
				}
				runs, comments := importResolvedInlines(cIn, raw, cSrc, document.Style{}, "\u2028")
				b := &document.Block{
					ID:       nextID(),
					Kind:     "paragraph",
					Indent:   indent,
					Runs:     runs,
					Comments: comments,
				}
				if cNode.Kind == parser.Heading {
					b.Kind, b.Level = "heading", cNode.Level
				}
				blocks = append(blocks, b)
			case parser.ThematicBreak:
				blocks = append(blocks, &document.Block{ID: nextID(), Kind: "rule", Indent: indent, Runs: []document.Run{{Text: ""}}})
			case parser.MathBlock:
				blocks = append(blocks, &document.Block{ID: nextID(), Kind: "math", Indent: indent, Runs: []document.Run{{Text: strings.TrimSpace(sub.Lines(cIdx))}}})
			default:
				rawChunk := snippet[cNode.Start:cNode.End]
				if hbs, ok := tryImportHTMLBlocks(rawChunk, indent, explicitLeft); ok && len(hbs) > 0 {
					blocks = append(blocks, hbs...)
				} else {
					blocks = append(blocks, &document.Block{ID: nextID(), Kind: "raw", Indent: indent, Runs: []document.Run{{Text: rawChunk}}})
				}
			}
		}
	}

	for pos := 0; pos <= len(raw); {
		nl := strings.IndexByte(raw[pos:], '\n')
		var line string
		nextPos := len(raw) + 1
		if nl >= 0 {
			line = raw[pos : pos+nl]
			nextPos = pos + nl + 1
		} else {
			line = raw[pos:]
		}
		trimmedRight := strings.TrimSuffix(line, "\r")
		absStart, absEnd := start+pos, start+pos+len(trimmedRight)
		if !overlapsProtectedInline(in, absStart, absEnd) {
			if imgURL, alt, width, ok := parseObsidianImageEmbed(trimmedRight); ok {
				flushProse()
				matched = true
				blocks = append(blocks, &document.Block{
					ID:         nextID(),
					Kind:       "image",
					Indent:     indent,
					URL:        imgURL,
					ImageWidth: width,
					Runs:       []document.Run{{Text: alt}},
				})
				pos = nextPos
				continue
			}
		}
		prose = append(prose, trimmedRight)
		pos = nextPos
		if nl < 0 {
			break
		}
	}
	if !matched {
		return nil
	}
	flushProse()
	return blocks
}

// hasHTMLTagPrefix skips parsing only for non-matches. Even a matching prefix
// (e.g. "<picture-frame>" for "<picture") still needs full HTML validation.
func hasHTMLTagPrefix(raw, prefix string) bool {
	return len(raw) >= len(prefix) && strings.EqualFold(raw[:len(prefix)], prefix)
}

func parseSingleImgTag(raw, align string) (*document.Block, bool) {
	img, imgAlign, ok := parseInlineImgHTMLToken(raw)
	if !ok {
		return nil, false
	}
	return inlineImageToBlock(img, imgAlign, align), true
}

func parseInlineImgHTMLToken(raw string) (document.InlineImage, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if !hasHTMLTagPrefix(trimmed, "<img") {
		return document.InlineImage{}, "", false
	}
	ctx := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(trimmed), ctx)
	if err != nil || len(nodes) != 1 || nodes[0].Type != xhtml.ElementNode || nodes[0].DataAtom != atom.Img {
		return document.InlineImage{}, "", false
	}
	return parseHTMLInlineImage(nodes[0])
}

func parseSinglePictureTag(raw, align string) (*document.Block, bool) {
	trimmed := strings.TrimSpace(raw)
	if !hasHTMLTagPrefix(trimmed, "<picture") {
		return nil, false
	}
	ctx := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(trimmed), ctx)
	if err != nil || len(nodes) != 1 || nodes[0].Type != xhtml.ElementNode || nodes[0].DataAtom != atom.Picture {
		return nil, false
	}
	img, imgAlign, ok := parsePictureInlineImage(nodes[0])
	if !ok {
		return nil, false
	}
	return inlineImageToBlock(img, imgAlign, align), true
}

func hasInlineImageDescendant(n *xhtml.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == xhtml.ElementNode && (n.DataAtom == atom.Img || n.DataAtom == atom.Picture) {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hasInlineImageDescendant(c) {
			return true
		}
	}
	return false
}

// tryImportLeadingImgHTMLBlock handles CommonMark type-7 HTML blocks opened by
// a single <img> tag on line 1 followed immediately (no blank line) by prose or
// more images, such as MDZip's floated `<img align="right">\nParagraph` or
// consecutive `<img ...>\n<img ...>` lines.
func tryImportLeadingImgHTMLBlock(trimmed string, baseIndent int, explicitLeft map[*document.Block]bool) ([]*document.Block, bool) {
	nl := strings.IndexByte(trimmed, '\n')
	if nl < 0 {
		return nil, false
	}
	firstLine := strings.TrimSpace(trimmed[:nl])
	rest := strings.TrimLeft(trimmed[nl+1:], " \t\r\n")
	if rest == "" {
		return nil, false
	}
	imgBlock, ok := parseSingleImgTag(firstLine, "")
	if !ok {
		return nil, false
	}
	if imgBlock.Align == "left" || imgBlock.Align == "right" {
		imgBlock.Indent = baseIndent
		if imgBlock.Align == "left" && explicitLeft != nil {
			explicitLeft[imgBlock] = true
		}
		sub := parseMarkdownSource(rest).doc
		if sub == nil || len(sub.Blocks) == 0 {
			return nil, false
		}
		for _, sb := range sub.Blocks {
			sb.Indent = min(12, sb.Indent+baseIndent)
		}
		return append([]*document.Block{imgBlock}, sub.Blocks...), true
	}
	// Non-floated leading <img> followed by more inline content/images: re-parse
	// as a single Markdown paragraph by neutralizing CommonMark's type-7 rule.
	ctx := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(trimmed), ctx)
	if err != nil {
		return nil, false
	}
	wrap := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, n := range nodes {
		wrap.AppendChild(n)
	}
	if hasBlockElementChild(wrap) || hasUnsupportedInlineMedia(wrap) {
		return nil, false
	}
	sub := parser.New(arcmdMarkdownExtensions)
	sub.Set("<span></span>" + trimmed)
	paraIdx := -1
	count := 0
	for idx := range sub.Children(0) {
		count++
		if sub.Block(idx).Kind == parser.Paragraph {
			paraIdx = idx
		}
	}
	if count != 1 || paraIdx < 0 {
		return nil, false
	}
	runs, comments := importBlockInlines(sub, paraIdx, document.Style{}, "\u2028")
	if len(runs) == 0 {
		return nil, false
	}
	b := document.NewBlock("paragraph", "")
	b.Indent = baseIndent
	b.Runs = runs
	b.Comments = comments
	return []*document.Block{b}, true
}

// tryImportLeadingCommentParagraph converts a CommonMark type-2 HTML block
// consisting of one or more leading comments followed by single-line inline
// prose (such as "<!-- note -->Visible") into a paragraph with preserved hidden
// inline comments, while leaving standalone comment blocks and block/media HTML
// untouched as raw blocks.
func tryImportLeadingCommentParagraph(trimmed string, baseIndent int) (*document.Block, bool) {
	if !strings.HasPrefix(trimmed, "<!--") || isHTMLCommentBlock(trimmed) {
		return nil, false
	}
	rest := trimmed
	for strings.HasPrefix(rest, "<!--") {
		end := strings.Index(rest[4:], "-->")
		if end < 0 {
			return nil, false
		}
		rest = strings.TrimLeft(rest[4+end+3:], " \t")
	}
	if rest == "" || strings.ContainsAny(rest, "\r\n") {
		return nil, false
	}
	ctx := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(rest), ctx)
	if err != nil {
		return nil, false
	}
	wrap := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, n := range nodes {
		wrap.AppendChild(n)
	}
	if hasBlockElementChild(wrap) || hasUnsupportedInlineMedia(wrap) {
		return nil, false
	}
	sub := parser.New(parser.Default | parser.ExtDollarMath)
	sub.Set("<span></span>" + trimmed)
	paraIdx := -1
	count := 0
	for idx := range sub.Children(0) {
		count++
		if sub.Block(idx).Kind == parser.Paragraph {
			paraIdx = idx
		}
	}
	if count != 1 || paraIdx < 0 {
		return nil, false
	}
	runs, comments := importBlockInlines(sub, paraIdx, document.Style{}, "\u2028")
	if len(comments) == 0 {
		return nil, false
	}
	b := document.NewBlock("paragraph", "")
	b.Indent = baseIndent
	b.Runs = runs
	b.Comments = comments
	if len(b.Runs) == 0 {
		b.Runs = []document.Run{{Text: ""}}
	}
	return b, true
}

func tryImportHTMLBlocks(raw string, baseIndent int, explicitLeft map[*document.Block]bool) ([]*document.Block, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	// Structural multi-block wrappers are handled by importDatabaseViews / importColumns / importDetails / importAlignedWrappers.
	if isDatabaseOpenComment(trimmed) || isDatabaseCloseComment(trimmed) || isDatabaseEmbedText(trimmed) {
		return nil, false
	}
	if detailsOpen.MatchString(trimmed) || detailsClose.MatchString(trimmed) ||
		columnsOpenRe.MatchString(trimmed) || columnOpenRe.MatchString(trimmed) || divCloseRe.MatchString(trimmed) ||
		centerCloseRe.MatchString(trimmed) {
		return nil, false
	}
	if _, _, _, _, ok := parseAlignedWrapperOpen(trimmed); ok {
		return nil, false
	}
	if b, ok := parseSingleImgTag(trimmed, ""); ok {
		b.Indent = baseIndent
		if b.Align == "left" && explicitLeft != nil {
			explicitLeft[b] = true
		}
		return []*document.Block{b}, true
	}
	if b, ok := parseSinglePictureTag(trimmed, ""); ok {
		b.Indent = baseIndent
		if b.Align == "left" && explicitLeft != nil {
			explicitLeft[b] = true
		}
		return []*document.Block{b}, true
	}
	if hbs, ok := tryImportLeadingImgHTMLBlock(trimmed, baseIndent, explicitLeft); ok {
		return hbs, true
	}
	if b, ok := tryImportLeadingCommentParagraph(trimmed, baseIndent); ok {
		return []*document.Block{b}, true
	}

	ctx := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(trimmed), ctx)
	if err != nil {
		return nil, false
	}
	var elems []*xhtml.Node
	for _, n := range nodes {
		if n.Type == xhtml.TextNode && strings.TrimSpace(n.Data) == "" {
			continue
		}
		if n.Type != xhtml.ElementNode {
			return nil, false
		}
		elems = append(elems, n)
	}
	if len(elems) == 0 {
		return nil, false
	}
	// Bare standalone <br> spacer lines (common inside README <div align="center">).
	allBareBr := true
	for _, el := range elems {
		if el.DataAtom != atom.Br || len(el.Attr) > 0 {
			allBareBr = false
			break
		}
	}
	if allBareBr {
		b := document.NewBlock("paragraph", strings.Repeat("\u2028", len(elems)-1))
		b.Indent = baseIndent
		return []*document.Block{b}, true
	}
	// Multi-element inline image/link rows parsed by CommonMark as an HTML block
	// (e.g. multiple multi-line <a href="..."><img ...></a> elements).
	if len(elems) > 1 {
		hasImg := false
		allInline := true
		for _, el := range elems {
			switch el.DataAtom {
			case atom.Img, atom.Picture, atom.A, atom.Br:
				if hasBlockElementChild(el) || hasUnsupportedInlineMedia(el) {
					allInline = false
				}
				if hasInlineImageDescendant(el) {
					hasImg = true
				}
			default:
				allInline = false
			}
		}
		if allInline && hasImg {
			runs, comments := parseInlineHTMLNodeSlice(nodes, document.Style{}, "\u2028", false)
			if len(runs) > 0 {
				b := document.NewBlock("paragraph", "")
				b.Indent = baseIndent
				b.Runs = runs
				b.Comments = comments
				return []*document.Block{b}, true
			}
		}
		return nil, false
	}
	el := elems[0]
	switch el.DataAtom {
	case atom.A:
		if !hasInlineImageDescendant(el) || hasBlockElementChild(el) || hasUnsupportedInlineMedia(el) {
			return nil, false
		}
		runs, comments := parseInlineHTMLNodeSlice(elems, document.Style{}, "\u2028", false)
		if len(runs) == 0 {
			return nil, false
		}
		b := document.NewBlock("paragraph", "")
		b.Indent = baseIndent
		b.Runs = runs
		b.Comments = comments
		return []*document.Block{b}, true
	case atom.Hr:
		b := document.NewBlock("rule", "")
		b.Indent = baseIndent
		return []*document.Block{b}, true
	case atom.Table:
		if tb := tableOfMode(el, true); tb != nil {
			tb.Indent = baseIndent
			return []*document.Block{tb}, true
		}
	case atom.Div:
		if attr(el, "class") != "" {
			return nil, false
		}
		align := parseBlockAlign(el)
		bg := parseBlockBackground(el)
		if align == "" && bg == "" {
			return nil, false
		}
		return importAlignedHTMLContainer(el, align, bg, baseIndent, explicitLeft)
	case atom.Center:
		return importAlignedHTMLContainer(el, "center", parseBlockBackground(el), baseIndent, explicitLeft)
	case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		align, explicit := parseBlockAlignExplicit(el)
		ind, hasInd := parseBlockIndent(el)
		bg := parseBlockBackground(el)
		if bg == "" && el.DataAtom == atom.P {
			if img := singleChildImg(el); img != nil {
				if b, ok := imgNodeToBlock(img, align); ok {
					b.Indent = min(12, baseIndent+ind)
					if explicit && align == "" && explicitLeft != nil {
						explicitLeft[b] = true
					}
					return []*document.Block{b}, true
				}
			}
		}
		if !explicit && !hasInd && bg == "" {
			return nil, false
		}
		if hasBlockElementChild(el) || hasUnsupportedInlineMedia(el) {
			return nil, false
		}
		kind, level := "paragraph", 0
		if el.DataAtom != atom.P {
			kind = "heading"
			level = int(el.Data[1] - '0')
		}
		b := document.NewBlock(kind, "")
		b.Level = level
		b.Align = align
		b.Indent = min(12, baseIndent+ind)
		b.Background = bg
		b.Runs, b.Comments = parseInlineHTMLNodesWithBreak(el, document.Style{}, "\u2028")
		if len(b.Runs) == 0 {
			b.Runs = []document.Run{{Text: ""}}
		}
		if explicit && align == "" && explicitLeft != nil {
			explicitLeft[b] = true
		}
		return []*document.Block{b}, true
	}
	return nil, false
}

func importAlignedHTMLContainer(el *xhtml.Node, align, bg string, baseIndent int, explicitLeft map[*document.Block]bool) ([]*document.Block, bool) {
	if bg == "" {
		if img := singleChildImg(el); img != nil {
			if b, ok := imgNodeToBlock(img, align); ok {
				b.Indent = baseIndent
				if align == "" && explicitLeft != nil {
					explicitLeft[b] = true
				}
				return []*document.Block{b}, true
			}
		}
	}
	if !hasBlockElementChild(el) {
		if hasUnsupportedInlineMedia(el) {
			return nil, false
		}
		b := document.NewBlock("paragraph", "")
		b.Align = align
		b.Indent = baseIndent
		b.Background = bg
		b.Runs, b.Comments = parseInlineHTMLNodesWithBreak(el, document.Style{}, "\u2028")
		if len(b.Runs) == 0 {
			b.Runs = []document.Run{{Text: ""}}
		}
		if align == "" && explicitLeft != nil {
			explicitLeft[b] = true
		}
		return []*document.Block{b}, true
	}
	var out []*document.Block
	var inlineBuf []*xhtml.Node
	flushInline := func() {
		if len(inlineBuf) == 0 {
			return
		}
		runs, comments := parseInlineHTMLNodeSlice(inlineBuf, document.Style{}, "\u2028", false)
		inlineBuf = nil
		if len(runs) == 0 && len(comments) == 0 {
			return
		}
		if len(runs) == 0 {
			runs = []document.Run{{Text: ""}}
		}
		b := document.NewBlock("paragraph", "")
		b.Align = align
		b.Indent = baseIndent
		b.Background = bg
		b.Runs = runs
		b.Comments = comments
		if align == "" && explicitLeft != nil {
			explicitLeft[b] = true
		}
		out = append(out, b)
	}
	for c := el.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case xhtml.TextNode:
			if strings.TrimSpace(c.Data) == "" && len(inlineBuf) == 0 {
				continue
			}
			inlineBuf = append(inlineBuf, c)
		case xhtml.CommentNode:
			if len(inlineBuf) == 0 {
				out = append(out, document.NewBlock("raw", "<!--"+c.Data+"-->"))
			} else {
				inlineBuf = append(inlineBuf, c)
			}
		case xhtml.ElementNode:
			switch c.DataAtom {
			case atom.Hr:
				flushInline()
				b := document.NewBlock("rule", "")
				b.Indent = baseIndent
				out = append(out, b)
			case atom.Img, atom.Picture:
				if hasUnsupportedInlineMedia(c) {
					return nil, false
				}
				if bg != "" || len(inlineBuf) > 0 || hasAdjacentInlineSibling(c.NextSibling) {
					inlineBuf = append(inlineBuf, c)
					continue
				}
				flushInline()
				var b *document.Block
				var ok bool
				if c.DataAtom == atom.Picture {
					b, ok = pictureNodeToBlock(c, align)
				} else {
					b, ok = imgNodeToBlock(c, align)
				}
				if !ok {
					return nil, false
				}
				b.Indent = baseIndent
				if (align == "" || b.Align == "left") && explicitLeft != nil {
					explicitLeft[b] = true
				}
				out = append(out, b)
			case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
				flushInline()
				if hasBlockElementChild(c) {
					return nil, false
				}
				childAlign, explicit := parseBlockAlignExplicit(c)
				if !explicit {
					childAlign = align
				}
				ind, _ := parseBlockIndent(c)
				childBg := parseBlockBackground(c)
				if childBg == "" {
					childBg = bg
				}
				if c.DataAtom == atom.P && childBg == "" {
					if img := singleChildImg(c); img != nil {
						if b, ok := imgNodeToBlock(img, childAlign); ok {
							b.Indent = min(12, baseIndent+ind)
							if childAlign == "" && explicitLeft != nil {
								explicitLeft[b] = true
							}
							out = append(out, b)
							continue
						}
					}
				}
				if hasUnsupportedInlineMedia(c) {
					return nil, false
				}
				kind, level := "paragraph", 0
				if c.DataAtom != atom.P {
					kind = "heading"
					level = int(c.Data[1] - '0')
				}
				b := document.NewBlock(kind, "")
				b.Level = level
				b.Align = childAlign
				b.Indent = min(12, baseIndent+ind)
				b.Background = childBg
				b.Runs, b.Comments = parseInlineHTMLNodesWithBreak(c, document.Style{}, "\u2028")
				if len(b.Runs) == 0 {
					b.Runs = []document.Run{{Text: ""}}
				}
				if childAlign == "" && explicitLeft != nil {
					explicitLeft[b] = true
				}
				out = append(out, b)
			case atom.Div:
				if attr(c, "class") != "" {
					return nil, false
				}
				flushInline()
				childAlign, explicit := parseBlockAlignExplicit(c)
				if !explicit {
					childAlign = align
				}
				childBg := parseBlockBackground(c)
				if childBg == "" {
					childBg = bg
				}
				sub, ok := importAlignedHTMLContainer(c, childAlign, childBg, baseIndent, explicitLeft)
				if !ok {
					return nil, false
				}
				out = append(out, sub...)
			case atom.Center:
				flushInline()
				childBg := parseBlockBackground(c)
				if childBg == "" {
					childBg = bg
				}
				sub, ok := importAlignedHTMLContainer(c, "center", childBg, baseIndent, explicitLeft)
				if !ok {
					return nil, false
				}
				out = append(out, sub...)
			case atom.Table:
				flushInline()
				tb := tableOfMode(c, true)
				if tb == nil {
					return nil, false
				}
				tb.Indent = baseIndent
				out = append(out, tb)
			case atom.Span, atom.Mark, atom.Font,
				atom.B, atom.Strong, atom.I, atom.Em, atom.Cite, atom.Var, atom.Dfn,
				atom.U, atom.Ins, atom.S, atom.Del, atom.Strike,
				atom.Sup, atom.Sub, atom.Code, atom.Kbd, atom.Samp, atom.Tt,
				atom.A, atom.Small, atom.Abbr, atom.Q, atom.Br:
				if hasBlockElementChild(c) || hasUnsupportedInlineMedia(c) {
					return nil, false
				}
				inlineBuf = append(inlineBuf, c)
			default:
				return nil, false
			}
		}
	}
	flushInline()
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func hasAdjacentInlineSibling(n *xhtml.Node) bool {
	for c := n; c != nil; c = c.NextSibling {
		switch c.Type {
		case xhtml.TextNode:
			if strings.TrimSpace(c.Data) == "" {
				continue
			}
			return true
		case xhtml.ElementNode:
			switch c.DataAtom {
			case atom.Img, atom.Picture, atom.Span, atom.Mark, atom.Font,
				atom.B, atom.Strong, atom.I, atom.Em, atom.Cite, atom.Var, atom.Dfn,
				atom.U, atom.Ins, atom.S, atom.Del, atom.Strike,
				atom.Sup, atom.Sub, atom.Code, atom.Kbd, atom.Samp, atom.Tt,
				atom.A, atom.Small, atom.Abbr, atom.Q, atom.Br:
				return true
			default:
				return false
			}
		default:
			continue
		}
	}
	return false
}

func singleChildImg(el *xhtml.Node) *xhtml.Node {
	var found *xhtml.Node
	for c := el.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.TextNode && strings.TrimSpace(c.Data) == "" {
			continue
		}
		if c.Type == xhtml.ElementNode && (c.DataAtom == atom.Img || c.DataAtom == atom.Picture) && found == nil {
			found = c
			continue
		}
		return nil
	}
	return found
}

func imgNodeToBlock(img *xhtml.Node, align string) (*document.Block, bool) {
	if img != nil && img.DataAtom == atom.Picture {
		return pictureNodeToBlock(img, align)
	}
	parsed, imgAlign, ok := parseHTMLInlineImage(img)
	if !ok {
		return nil, false
	}
	return inlineImageToBlock(parsed, imgAlign, align), true
}

func pictureNodeToBlock(pic *xhtml.Node, align string) (*document.Block, bool) {
	parsed, imgAlign, ok := parsePictureInlineImage(pic)
	if !ok {
		return nil, false
	}
	return inlineImageToBlock(parsed, imgAlign, align), true
}

func parseBlockBackground(el *xhtml.Node) string {
	if bg := attr(el, "data-bg"); validStyleName(bg, document.TextHighlights) {
		return bg
	}
	props := parseCSSProps(attr(el, "style"))
	if len(props) == 0 {
		return ""
	}
	raw := props["background-color"]
	if raw == "" {
		raw = props["background"]
	}
	return matchBackgroundCSS(raw)
}

func parseBlockIndent(el *xhtml.Node) (int, bool) {
	if raw := strings.TrimSpace(attr(el, "data-indent")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 12 {
			return n, n > 0
		}
	}
	props := parseCSSProps(attr(el, "style"))
	ml := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(props["margin-left"])), "px")
	if ml != "" {
		if v, err := strconv.ParseFloat(ml, 64); err == nil && v >= 16 {
			return min(12, int((v+12)/24)), true
		}
	}
	return 0, false
}

type runAccumulator struct {
	runs   []document.Run
	has    bool
	style  document.Style
	buf    strings.Builder
	u16Len int
}

func (a *runAccumulator) add(text string, style document.Style) {
	if text == "" {
		return
	}
	a.u16Len += document.Len(text)
	if !a.has {
		a.has = true
		a.style = style
		a.buf.WriteString(text)
		return
	}
	if a.style == style {
		a.buf.WriteString(text)
		return
	}
	a.runs = append(a.runs, document.Run{Text: a.buf.String(), Style: a.style})
	a.buf.Reset()
	a.style = style
	a.buf.WriteString(text)
}

func (a *runAccumulator) addImage(img document.InlineImage, style document.Style) {
	if img.URL == "" {
		return
	}
	if a.has {
		a.runs = append(a.runs, document.Run{Text: a.buf.String(), Style: a.style})
		a.has = false
		a.buf.Reset()
	}
	a.runs = append(a.runs, document.InlineImageRun(img, style))
	a.u16Len += document.Len(document.InlineImagePlaceholder)
}

func (a *runAccumulator) lastIsImage() bool {
	return !a.has && len(a.runs) > 0 && a.runs[len(a.runs)-1].IsImage()
}

func (a *runAccumulator) finish() []document.Run {
	if a.has {
		a.runs = append(a.runs, document.Run{Text: a.buf.String(), Style: a.style})
		a.has = false
		a.buf.Reset()
	}
	if len(a.runs) == 0 {
		return nil
	}
	return slices.Clip(a.runs)
}

func importRuns(in []parser.Inline, base document.Style) []document.Run {
	runs, _ := importRunsAndComments(in, base)
	return runs
}

func importRunsAndComments(in []parser.Inline, base document.Style) ([]document.Run, []document.InlineComment) {
	return importRunsAndCommentsWithBreak(in, "", base, "\u2028")
}

func needsDollarMathRescue(in []parser.Inline) bool {
	for _, node := range in {
		if node.Kind == parser.Text && strings.ContainsRune(node.Text, '$') {
			return true
		}
		if node.Kind == parser.Math && strings.ContainsRune(node.Text, '\n') {
			return true
		}
	}
	return false
}

func countLinksAndImages(in []parser.Inline) int {
	n := 0
	for _, node := range in {
		if node.Kind == parser.Link || node.Kind == parser.Image {
			n++
		}
	}
	return n
}

func blockInlineSource(parsed *parser.Document, index int) string {
	var raw string
	if parsed.LineCount(index) == 1 {
		raw, _ = parsed.Line(index, 0)
	} else {
		raw = strings.TrimSuffix(parsed.Lines(index), "\n")
	}
	if parsed.Block(index).Kind == parser.TableCell && strings.Contains(raw, `\|`) {
		raw = strings.ReplaceAll(raw, `\|`, "|")
	}
	return raw
}

func stripSyntheticSpanPrefix(in []parser.Inline) []parser.Inline {
	if len(in) >= 2 &&
		in[0].Kind == parser.HTML && in[0].Text == "<span>" && in[0].Next == 1 &&
		in[1].Kind == parser.HTML && in[1].Text == "</span>" && in[1].Next == 2 {
		out := make([]parser.Inline, len(in)-2)
		for i := range out {
			item := in[i+2]
			if item.Next >= 2 {
				item.Next -= 2
			}
			out[i] = item
		}
		return out
	}
	return in
}

func reparseBlockInlineSource(raw string, baseline []parser.Inline) ([]parser.Inline, string, bool) {
	sub := parser.New(arcmdMarkdownExtensions)
	sub.Set("<span></span>" + raw)
	paraIdx := -1
	count := 0
	for idx := range sub.Children(0) {
		count++
		if sub.Block(idx).Kind == parser.Paragraph {
			paraIdx = idx
		}
	}
	if count != 1 || paraIdx < 0 {
		return nil, "", false
	}
	subIn := stripSyntheticSpanPrefix(slices.Clone(sub.Inlines(paraIdx)))
	if countLinksAndImages(subIn) < countLinksAndImages(baseline) {
		return nil, "", false
	}
	return subIn, sub.Source(), true
}

// rescuedBlockInlines returns the block's inline AST, its raw block content,
// and the source string that inline Start/End offsets index into, rescuing
// local Markdown image destinations containing unescaped spaces or Windows
// backslash paths before CommonMark's strict link-destination rules drop or
// unescape them.
func rescuedBlockInlines(parsed *parser.Document, index int) ([]parser.Inline, string, string) {
	in := parsed.Inlines(index)
	raw, changed := rewriteImageDestinations(blockInlineSource(parsed, index))
	if changed {
		if subIn, subSrc, ok := reparseBlockInlineSource(raw, in); ok {
			return subIn, raw, subSrc
		}
	}
	return in, raw, parsed.Source()
}

func isRescuableLocalMediaDest(dest string) bool {
	trimmed := strings.TrimSpace(dest)
	if trimmed == "" || strings.ContainsAny(trimmed, "<>\r\n\x00") || strings.Contains(trimmed, "](") {
		return false
	}
	if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, `\\`) {
		return false
	}
	low := strings.ToLower(trimmed)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return false
	}
	if !validImportedImageSrc(trimmed) {
		return false
	}
	if strings.HasPrefix(trimmed, "/") || isWindowsDrivePath(trimmed) || strings.HasPrefix(low, "file:") {
		return isImageFileExt(trimmed)
	}
	return isImageFileExt(trimmed) || IsPDFURL(trimmed) || IsBookURL(trimmed) || isWhiteboardURL(trimmed)
}

func scanMarkdownBracketSpan(s string, start int) (int, bool) {
	if start >= len(s) || s[start] != '[' {
		return 0, false
	}
	depth := 1
	for i := start + 1; i < len(s); {
		switch s[i] {
		case '\\':
			if i+1 < len(s) && isMarkdownASCIIPunct(s[i+1]) {
				i += 2
				continue
			}
			i++
		case '`':
			end, _ := scanMarkdownBackticks(s, i)
			i = end
		case '<':
			if end, ok := scanMarkdownAngleSpan(s, i); ok {
				i = end
				continue
			}
			i++
		case '[':
			depth++
			i++
		case ']':
			depth--
			if depth == 0 {
				return i, true
			}
			i++
		case '\n':
			if i+1 < len(s) && s[i+1] == '\n' {
				return 0, false
			}
			i++
		default:
			i++
		}
	}
	return 0, false
}

func scanMarkdownImageParen(s string, openParen int) (int, bool) {
	if openParen >= len(s) || s[openParen] != '(' {
		return 0, false
	}
	depth := 1
	var quote byte
	for i := openParen + 1; i < len(s); {
		ch := s[i]
		if ch == '\n' || ch == '\r' {
			return 0, false
		}
		if quote != 0 {
			if ch == '\\' && i+1 < len(s) && isMarkdownASCIIPunct(s[i+1]) {
				i += 2
				continue
			}
			if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		switch ch {
		case '"', '\'':
			if i > openParen+1 && (s[i-1] == ' ' || s[i-1] == '\t') {
				quote = ch
			}
		case '(':
			depth++
			if depth > 32 {
				return 0, false
			}
		case ')':
			depth--
			if depth == 0 {
				return i, true
			}
		}
		i++
	}
	return 0, false
}

func splitTrailingMarkdownImageTitle(inner string) (dest, title string) {
	n := len(inner)
	if n < 3 {
		return inner, ""
	}
	q := inner[n-1]
	if q != '"' && q != '\'' {
		return inner, ""
	}
	for i := n - 2; i >= 1; i-- {
		if inner[i] != q {
			continue
		}
		// Ensure this quote is not backslash-escaped.
		bs := 0
		for k := i - 1; k >= 0 && inner[k] == '\\'; k-- {
			bs++
		}
		if bs%2 == 1 {
			continue
		}
		if inner[i-1] != ' ' && inner[i-1] != '\t' {
			return inner, ""
		}
		cand := strings.TrimRight(inner[:i], " \t")
		if cand != "" && isRescuableLocalMediaDest(cand) {
			return cand, " " + inner[i:]
		}
		return inner, ""
	}
	return inner, ""
}

// rewriteImageDestinations wraps local Markdown image destinations containing
// unescaped spaces (e.g. ![alt](/Users/x/中文 - 图.png)) or Windows backslash
// paths (e.g. ![alt](C:\dir\-图.png)) in CommonMark <...> syntax for re-parsing
// without altering the stored ImportSource.
func rewriteImageDestinations(raw string) (string, bool) {
	if !strings.Contains(raw, "![") || !strings.Contains(raw, "](") {
		return raw, false
	}
	var out strings.Builder
	changed := false
	last := 0
	for i := 0; i < len(raw); {
		switch raw[i] {
		case '\\':
			if i+1 < len(raw) && (raw[i+1] == '(' || raw[i+1] == '[') {
				endDelim := `\)`
				if raw[i+1] == '[' {
					endDelim = `\]`
				}
				if k := strings.Index(raw[i+2:], endDelim); k > 0 {
					i = i + 2 + k + 2
					continue
				}
			}
			if i+1 < len(raw) && isMarkdownASCIIPunct(raw[i+1]) {
				i += 2
				continue
			}
			i++
		case '`':
			end, _ := scanMarkdownBackticks(raw, i)
			i = end
		case '<':
			if end, ok := scanMarkdownAngleSpan(raw, i); ok {
				i = end
				continue
			}
			i++
		case '$':
			if strings.HasPrefix(raw[i:], "$$") {
				if k := strings.Index(raw[i+2:], "$$"); k >= 0 && strings.Trim(raw[i+2:i+2+k], " \t\n") != "" {
					i = i + 2 + k + 2
					continue
				}
			} else if z, ok := scanMarkdownInlineDollar(raw, i); ok {
				i = z + 1
				continue
			}
			i++
		case '!':
			if i+1 < len(raw) && raw[i+1] == '[' {
				if closeBracket, ok := scanMarkdownBracketSpan(raw, i+1); ok && closeBracket+1 < len(raw) && raw[closeBracket+1] == '(' {
					openParen := closeBracket + 1
					j := openParen + 1
					for j < len(raw) && (raw[j] == ' ' || raw[j] == '\t') {
						j++
					}
					if j < len(raw) && raw[j] == '<' {
						// Preserve backslashes in angle-bracketed Windows drive paths (e.g. <C:\dir\-图.png>).
						if closeAngle := strings.IndexByte(raw[j+1:], '>'); closeAngle > 0 {
							angleEnd := j + 1 + closeAngle
							inner := raw[j+1 : angleEnd]
							if !strings.ContainsAny(inner, "<\r\n") && isWindowsImagePath(inner) && strings.ContainsRune(inner, '\\') {
								if !changed {
									out.Grow(len(raw) + 16)
									changed = true
								}
								out.WriteString(raw[last : j+1])
								out.WriteString(strings.ReplaceAll(inner, `\`, `\\`))
								out.WriteByte('>')
								last = angleEnd + 1
								i = angleEnd + 1
								continue
							}
						}
					} else if closeParen, ok := scanMarkdownImageParen(raw, openParen); ok {
						rawInner := strings.TrimRight(raw[j:closeParen], " \t")
						destPart, titlePart := splitTrailingMarkdownImageTitle(rawInner)
						needsSpaceWrap := strings.ContainsAny(destPart, " \t")
						needsWinEscape := isWindowsDrivePath(destPart) && strings.ContainsRune(destPart, '\\')
						if (needsSpaceWrap || needsWinEscape) && isRescuableLocalMediaDest(destPart) {
							escaped := destPart
							if isWindowsDrivePath(destPart) {
								escaped = strings.ReplaceAll(destPart, `\`, `\\`)
							}
							if !changed {
								out.Grow(len(raw) + 16)
								changed = true
							}
							out.WriteString(raw[last : openParen+1])
							out.WriteByte('<')
							out.WriteString(escaped)
							out.WriteByte('>')
							out.WriteString(titlePart)
							out.WriteByte(')')
							last = closeParen + 1
							i = closeParen + 1
							continue
						}
					}
				}
			}
			i++
		default:
			i++
		}
	}
	if !changed {
		return raw, false
	}
	out.WriteString(raw[last:])
	return out.String(), true
}

// importBlockInlines imports a block's inline AST after local image and math rescue.
func importBlockInlines(parsed *parser.Document, index int, base document.Style, hardBreak string) ([]document.Run, []document.InlineComment) {
	in, raw, inSrc := rescuedBlockInlines(parsed, index)
	return importResolvedInlines(in, raw, inSrc, base, hardBreak)
}

// importResolvedInlines reconciles the already rescued AST and source with
// ArcMD's single-dollar math rules, including digit-starting formulas.
func importResolvedInlines(in []parser.Inline, raw, inSrc string, base document.Style, hardBreak string) ([]document.Run, []document.InlineComment) {
	if !needsDollarMathRescue(in) || !strings.ContainsRune(raw, '$') {
		return importRunsAndCommentsWithBreak(in, inSrc, base, hardBreak)
	}
	rewritten, tag, formulas := rewriteInlineDollarMath(raw)
	if rewritten == raw {
		return importRunsAndCommentsWithBreak(in, inSrc, base, hardBreak)
	}
	subIn, subSrc, ok := reparseBlockInlineSource(rewritten, in)
	if !ok {
		return importRunsAndCommentsWithBreak(in, inSrc, base, hardBreak)
	}
	for i := range subIn {
		if subIn[i].Kind == parser.Math && strings.HasPrefix(subIn[i].Text, tag) && strings.HasSuffix(subIn[i].Text, "X") {
			idStr := subIn[i].Text[len(tag) : len(subIn[i].Text)-1]
			if id, err := strconv.Atoi(idStr); err == nil && id >= 0 && id < len(formulas) {
				subIn[i].Text = formulas[id]
			}
		}
	}
	return importRunsAndCommentsWithBreak(subIn, subSrc, base, hardBreak)
}

func isMarkdownASCIIPunct(c byte) bool {
	return (c >= '!' && c <= '/') || (c >= ':' && c <= '@') || (c >= '[' && c <= '`') || (c >= '{' && c <= '~')
}

func scanMarkdownBackticks(s string, start int) (int, bool) {
	n := 0
	for start+n < len(s) && s[start+n] == '`' {
		n++
	}
	for j := start + n; j < len(s); {
		if s[j] != '`' {
			j++
			continue
		}
		m := 0
		for j+m < len(s) && s[j+m] == '`' {
			m++
		}
		if m == n {
			return j + m, true
		}
		j += m
	}
	return start + n, false
}

func scanMarkdownAngleSpan(s string, start int) (int, bool) {
	if start+2 >= len(s) || s[start] != '<' {
		return 0, false
	}
	if strings.HasPrefix(s[start:], "<!--") {
		if end := strings.Index(s[start+4:], "-->"); end >= 0 {
			return start + 4 + end + 3, true
		}
		return 0, false
	}
	c := s[start+1]
	isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	if !isAlpha && c != '/' && c != '?' && c != '!' {
		return 0, false
	}
	// Autolink: <scheme:...> or <user@host> without whitespace or nested '<'.
	if isAlpha {
		hasColonOrAt := false
		for j := start + 1; j < len(s); j++ {
			ch := s[j]
			if ch == '>' {
				if hasColonOrAt && j > start+2 {
					return j + 1, true
				}
				break
			}
			if ch == ' ' || ch == '\t' || ch == '\n' || ch == '<' {
				break
			}
			if ch == ':' || ch == '@' {
				hasColonOrAt = true
			}
		}
	}
	// HTML tag: <tag ...> or </tag>, disallowing unquoted '$' or '<'.
	var quote byte
	for j := start + 1; j < len(s); j++ {
		ch := s[j]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '>', '\n':
			if ch == '>' {
				return j + 1, true
			}
			return 0, false
		case '<', '$':
			return 0, false
		}
	}
	return 0, false
}

func scanMarkdownLinkDest(s string, start int) (int, bool) {
	if start+2 >= len(s) || s[start] != ']' || s[start+1] != '(' {
		return 0, false
	}
	j := start + 2
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	if j < len(s) && s[j] == '\n' {
		j++
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
	}
	if j >= len(s) {
		return 0, false
	}
	if s[j] == '<' {
		j++
		for j < len(s) && s[j] != '>' {
			if s[j] == '\n' || s[j] == '<' {
				return 0, false
			}
			if s[j] == '\\' && j+1 < len(s) {
				j += 2
				continue
			}
			j++
		}
		if j >= len(s) {
			return 0, false
		}
		j++
	}
	depth := 1
	var quote byte
	for j < len(s) {
		ch := s[j]
		if ch == '\\' && j+1 < len(s) && isMarkdownASCIIPunct(s[j+1]) {
			j += 2
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else if ch == '\n' && j+1 < len(s) && s[j+1] == '\n' {
				return 0, false
			}
			j++
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j + 1, true
			}
		case '\n':
			if j+1 < len(s) && s[j+1] == '\n' {
				return 0, false
			}
		}
		j++
	}
	return 0, false
}

func scanMarkdownBareURL(s string, start int) (int, bool) {
	if start > 0 {
		pr, _ := utf8.DecodeLastRuneInString(s[:start])
		if unicode.IsLetter(pr) || unicode.IsDigit(pr) {
			return 0, false
		}
	}
	if !strings.HasPrefix(s[start:], "https://") && !strings.HasPrefix(s[start:], "http://") && !strings.HasPrefix(s[start:], "www.") {
		return 0, false
	}
	j := start
	for j < len(s) {
		r, n := utf8.DecodeRuneInString(s[j:])
		if unicode.IsSpace(r) || r == '<' || r == '>' || r == '"' || r == '\'' || r == ')' {
			break
		}
		j += n
	}
	return j, j > start
}

func scanMarkdownInlineDollar(s string, open int) (int, bool) {
	if open < 0 || open+1 >= len(s) || s[open] != '$' || s[open+1] == '$' || (open > 0 && s[open-1] == '$') {
		return 0, false
	}
	first, _ := utf8.DecodeRuneInString(s[open+1:])
	if unicode.IsSpace(first) {
		return 0, false
	}
	z := open + 1
	for z < len(s) && s[z] != '\n' {
		if s[z] == '\\' {
			_, rn := utf8.DecodeRuneInString(s[min(z+1, len(s)):])
			z += 1 + rn
			continue
		}
		if s[z] == '$' {
			break
		}
		z++
	}
	if z >= len(s) || s[z] != '$' || z == open+1 {
		return 0, false
	}
	last, _ := utf8.DecodeLastRuneInString(s[open+1 : z])
	if unicode.IsSpace(last) || z+1 < len(s) && (s[z+1] >= '0' && s[z+1] <= '9' || s[z+1] == '$') {
		return 0, false
	}
	return z, true
}

func rewriteInlineDollarMath(raw string) (rewritten, tag string, formulas []string) {
	tag = "ARCMDMATH"
	for strings.Contains(raw, tag) {
		tag += "X"
	}
	var out strings.Builder
	out.Grow(len(raw) + 16)
	for i := 0; i < len(raw); {
		switch raw[i] {
		case '\\':
			if i+1 < len(raw) && (raw[i+1] == '(' || raw[i+1] == '[') {
				endDelim := `\)`
				if raw[i+1] == '[' {
					endDelim = `\]`
				}
				if k := strings.Index(raw[i+2:], endDelim); k > 0 {
					end := i + 2 + k + 2
					out.WriteString(raw[i:end])
					i = end
					continue
				}
			}
			if i+1 < len(raw) && isMarkdownASCIIPunct(raw[i+1]) {
				out.WriteString(raw[i : i+2])
				i += 2
				continue
			}
			out.WriteByte('\\')
			i++
		case '`':
			end, _ := scanMarkdownBackticks(raw, i)
			out.WriteString(raw[i:end])
			i = end
		case '<':
			if end, ok := scanMarkdownAngleSpan(raw, i); ok {
				out.WriteString(raw[i:end])
				i = end
				continue
			}
			out.WriteByte('<')
			i++
		case ']':
			if end, ok := scanMarkdownLinkDest(raw, i); ok {
				out.WriteString(raw[i:end])
				i = end
				continue
			}
			out.WriteByte(']')
			i++
		case 'h', 'w':
			if end, ok := scanMarkdownBareURL(raw, i); ok {
				out.WriteString(raw[i:end])
				i = end
				continue
			}
			out.WriteByte(raw[i])
			i++
		case '$':
			if strings.HasPrefix(raw[i:], "$$") {
				if k := strings.Index(raw[i+2:], "$$"); k >= 0 && strings.Trim(raw[i+2:i+2+k], " \t\n") != "" {
					end := i + 2 + k + 2
					out.WriteString(raw[i:end])
					i = end
					continue
				}
				// Unmatched run of multiple '$': escape so mygo keeps them literal.
				for i < len(raw) && raw[i] == '$' {
					out.WriteString(`\$`)
					i++
				}
				continue
			}
			if z, ok := scanMarkdownInlineDollar(raw, i); ok {
				id := len(formulas)
				formulas = append(formulas, raw[i+1:z])
				out.WriteByte('$')
				out.WriteString(tag)
				out.WriteString(strconv.Itoa(id))
				out.WriteString("X$")
				i = z + 1
				continue
			}
			out.WriteString(`\$`)
			i++
		default:
			out.WriteByte(raw[i])
			i++
		}
	}
	return out.String(), tag, formulas
}

func addNoMathText(acc *runAccumulator, s string, style document.Style) {
	if !strings.ContainsRune(s, '$') {
		style.NoMath = false
		acc.add(s, style)
		return
	}
	plain := style
	plain.NoMath = false
	noMath := style
	noMath.NoMath = true
	pos := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '$' {
			if i > pos {
				acc.add(s[pos:i], plain)
			}
			acc.add("$", noMath)
			pos = i + 1
		}
	}
	if pos < len(s) {
		acc.add(s[pos:], plain)
	}
}

func isPictureOpenTag(raw string) bool {
	raw = strings.TrimSpace(raw)
	if !hasHTMLTagPrefix(raw, "<picture") {
		return false
	}
	z := xhtml.NewTokenizer(strings.NewReader(raw))
	return z.Next() == xhtml.StartTagToken && z.Token().DataAtom == atom.Picture
}

func isPictureCloseTag(raw string) bool {
	raw = strings.TrimSpace(raw)
	if !hasHTMLTagPrefix(raw, "</picture") {
		return false
	}
	z := xhtml.NewTokenizer(strings.NewReader(raw))
	return z.Next() == xhtml.EndTagToken && z.Token().DataAtom == atom.Picture
}

// matchInlinePictureSequence matches <picture>...</picture> spanning one or more
// inline parser nodes starting at in[start] and returns the resolved image and
// the exclusive end index.
func matchInlinePictureSequence(in []parser.Inline, start, stop int) (document.InlineImage, string, int, bool) {
	if start >= stop || in[start].Kind != parser.HTML || !isPictureOpenTag(in[start].Text) {
		return document.InlineImage{}, "", 0, false
	}
	var raw strings.Builder
	raw.WriteString(in[start].Text)
	for j := max(start+1, in[start].Next); j < stop; {
		n := in[j]
		next := min(stop, max(j+1, n.Next))
		switch n.Kind {
		case parser.HTML:
			raw.WriteString(n.Text)
			if isPictureCloseTag(n.Text) {
				ctx := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"}
				nodes, err := xhtml.ParseFragment(strings.NewReader(raw.String()), ctx)
				if err == nil && len(nodes) == 1 && nodes[0].Type == xhtml.ElementNode && nodes[0].DataAtom == atom.Picture {
					if img, align, ok := parsePictureInlineImage(nodes[0]); ok {
						return img, align, next, true
					}
				}
				return document.InlineImage{}, "", 0, false
			}
		case parser.SoftBreak:
			raw.WriteByte('\n')
		case parser.Text:
			if strings.TrimSpace(n.Text) != "" {
				return document.InlineImage{}, "", 0, false
			}
			raw.WriteString(n.Text)
		default:
			return document.InlineImage{}, "", 0, false
		}
		j = next
	}
	return document.InlineImage{}, "", 0, false
}

// nextInlineIsImage reports whether the next meaningful inline token starting
// at in[start:stop] is an inline image (directly or wrapped in a link / HTML
// inline tag), used to collapse soft breaks between stacked badge lines into a
// horizontal space like CommonMark/GitHub rendering.
func nextInlineIsImage(in []parser.Inline, start, stop int) bool {
	for j := start; j < stop; {
		n := in[j]
		next := min(stop, max(j+1, n.Next))
		switch n.Kind {
		case parser.Image:
			return validImportedImageSrc(n.Dest)
		case parser.Link:
			return nextInlineIsImage(in, j+1, next)
		case parser.HTML:
			if _, _, ok := parseInlineImgHTMLToken(n.Text); ok {
				return true
			}
			if _, _, _, ok := matchInlinePictureSequence(in, j, stop); ok {
				return true
			}
			z := xhtml.NewTokenizer(strings.NewReader(strings.TrimSpace(n.Text)))
			tt := z.Next()
			if tt == xhtml.StartTagToken {
				switch z.Token().DataAtom {
				case atom.A, atom.Span, atom.Strong, atom.B, atom.Em, atom.I, atom.Sub, atom.Sup:
					j = next
					continue
				}
			}
			return false
		case parser.Text:
			if strings.TrimSpace(n.Text) == "" {
				j = next
				continue
			}
			return false
		default:
			return false
		}
	}
	return false
}

func importRunsAndCommentsWithBreak(in []parser.Inline, inSrc string, base document.Style, hardBreak string) ([]document.Run, []document.InlineComment) {
	if len(in) == 0 {
		return nil, nil
	}
	var acc runAccumulator
	acc.runs = make([]document.Run, 0, min(len(in), 8))
	var comments []document.InlineComment
	var walk func(int, int, document.Style)
	walk = func(start, stop int, initial document.Style) {
		style := initial
		var stack []htmlStyleFrame
		hlOpen := false
		hlPrev := ""
		hlDepth := 0
		for i := start; i < stop; {
			node := in[i]
			end := min(stop, max(i+1, node.Next))
			if node.Kind == parser.HTML {
				if img, _, ok := parseInlineImgHTMLToken(node.Text); ok {
					acc.addImage(img, style)
					i = end
					continue
				}
				if img, _, picEnd, ok := matchInlinePictureSequence(in, i, stop); ok {
					acc.addImage(img, style)
					i = picEnd
					continue
				}
				if handled, emit, comment := applyInlineHTMLToken(node.Text, &stack, &style, hardBreak); handled {
					if comment != "" {
						comments = append(comments, document.InlineComment{Offset: acc.u16Len, Text: comment})
					}
					acc.add(emit, style)
					i = end
					continue
				}
				acc.add(node.Text, style)
				i = end
				continue
			}
			next := style
			switch node.Kind {
			case parser.Strong:
				next.Bold = true
			case parser.Emphasis:
				next.Italic = true
			case parser.Strikethrough:
				next.Strike = true
			case parser.Link:
				if safeLinkURL(node.Dest) {
					next.Link = strings.TrimSpace(node.Dest)
				}
			case parser.Code:
				if !next.Kbd {
					next.Code = true
				}
			}
			if end > i+1 && node.Kind != parser.Image {
				walk(i+1, end, next)
			} else if node.Kind == parser.Text && !next.Code && !next.Kbd {
				s := node.Text
				esc := textNodeEscapedEquals(node, inSrc)
				if hlOpen {
					if len(stack) == hlDepth {
						if closeIdx := findCrossHighlightCloser(s, esc, i > start); closeIdx >= 0 {
							if closeIdx > 0 {
								addNoMathText(&acc, s[:closeIdx], next)
							}
							style.Highlight = hlPrev
							hlOpen = false
							next.Highlight = hlPrev
							s = s[closeIdx+2:]
							esc = sliceEscaped(esc, closeIdx+2)
						} else {
							addNoMathText(&acc, s, next)
							i = end
							continue
						}
					} else {
						addNoMathText(&acc, s, next)
						i = end
						continue
					}
				}
				tail, tailEsc := writeHighlightSyntaxTail(&acc, s, esc, next)
				if tail != "" {
					if openIdx := findCrossHighlightOpener(tail, tailEsc, end < stop && canStartCrossHighlight(in[end])); openIdx >= 0 && hasCrossHighlightCloser(in, inSrc, end, stop, stack, style) {
						if openIdx > 0 {
							addNoMathText(&acc, tail[:openIdx], next)
						}
						hlPrev = style.Highlight
						hlOpen = true
						hlDepth = len(stack)
						if style.Highlight == "" {
							style.Highlight = "light-yellow"
						}
						next.Highlight = style.Highlight
						if openIdx+2 < len(tail) {
							addNoMathText(&acc, tail[openIdx+2:], next)
						}
					} else {
						addNoMathText(&acc, tail, next)
					}
				}
			} else {
				text := node.Text
				switch node.Kind {
				case parser.LineBreak:
					text = hardBreak
				case parser.SoftBreak:
					if acc.lastIsImage() && nextInlineIsImage(in, end, stop) {
						text = " "
					} else {
						text = "\n"
					}
				case parser.FootnoteRef:
					text = "[^" + node.Text + "]"
				case parser.Math:
					body := strings.TrimSpace(strings.ReplaceAll(node.Text, "\n", " "))
					if body == "" {
						body = node.Text
					}
					text = "$" + body + "$"
				case parser.Image:
					if validImportedImageSrc(node.Dest) {
						alt, width := parseMarkdownImageAlt(parser.PlainText(in[i+1 : end]))
						acc.addImage(document.InlineImage{URL: node.Dest, Alt: alt, Width: width}, next)
						i = end
						continue
					}
					text = "![" + parser.PlainText(in[i+1:end]) + "](" + node.Dest + ")"
				}
				acc.add(text, next)
			}
			i = end
		}
	}
	walk(0, len(in), base)
	return acc.finish(), comments
}

// splitHighlightSyntax parses Obsidian/Textus ==highlight== spans in plain text
// without touching equality comparisons like "a == b" or "===".
func splitHighlightSyntax(s string, style document.Style) []document.Run {
	var acc runAccumulator
	writeHighlightSyntax(&acc, s, style)
	return acc.finish()
}

func writeHighlightSyntax(acc *runAccumulator, s string, style document.Style) {
	if tail, _ := writeHighlightSyntaxTail(acc, s, nil, style); tail != "" {
		addNoMathText(acc, tail, style)
	}
}

func isEscapedAt(escaped []bool, idx int) bool {
	return idx >= 0 && idx < len(escaped) && escaped[idx]
}

func sliceEscaped(escaped []bool, start int) []bool {
	if len(escaped) == 0 || start >= len(escaped) {
		return nil
	}
	return escaped[start:]
}

func textNodeEscapedEquals(node parser.Inline, inSrc string) []bool {
	if inSrc == "" || node.Start < 0 || node.End > len(inSrc) || node.Start > node.End {
		return nil
	}
	return escapedEqualsMask(inSrc[node.Start:node.End], node.Text)
}

// escapedEqualsMask maps each byte offset in a parsed Text node that came from
// a Markdown backslash escape (\=) or HTML entity (&#61;/&equals;) so literal
// escaped "==" survives MyGo's adjacent-text merge without being highlighted.
func escapedEqualsMask(nodeSrc, text string) []bool {
	if nodeSrc == "" || nodeSrc == text || !strings.Contains(text, "==") {
		return nil
	}
	var mask []bool
	i, k := 0, 0
	for i < len(nodeSrc) && k < len(text) {
		switch c := nodeSrc[i]; {
		case c == '\\' && i+1 < len(nodeSrc) && isMarkdownASCIIPunct(nodeSrc[i+1]) && text[k] == nodeSrc[i+1]:
			if nodeSrc[i+1] == '=' {
				if mask == nil {
					mask = make([]bool, len(text))
				}
				mask[k] = true
			}
			i += 2
			k++
		case c == '&':
			if n, lit := parser.Entity(nodeSrc[i:]); n > 0 && strings.HasPrefix(text[k:], lit) {
				for off := 0; off < len(lit); off++ {
					if lit[off] == '=' {
						if mask == nil {
							mask = make([]bool, len(text))
						}
						mask[k+off] = true
					}
				}
				i += n
				k += len(lit)
				continue
			}
			if nodeSrc[i] != text[k] {
				return nil
			}
			i++
			k++
		default:
			if nodeSrc[i] != text[k] {
				return nil
			}
			i++
			k++
		}
	}
	if k != len(text) {
		return nil
	}
	return mask
}

func writeHighlightSyntaxTail(acc *runAccumulator, s string, escaped []bool, style document.Style) (string, []bool) {
	if !strings.Contains(s, "==") {
		return s, escaped
	}
	pos := 0
	for i := 0; i+3 < len(s); i++ {
		if s[i] != '=' || s[i+1] != '=' || isEscapedAt(escaped, i) || isEscapedAt(escaped, i+1) {
			continue
		}
		if (i > 0 && s[i-1] == '=') || (i+2 < len(s) && (s[i+2] == '=' || s[i+2] == ' ' || s[i+2] == '\t' || s[i+2] == '\n')) {
			continue
		}
		closeIdx := -1
		scanEnd := len(s)
		for j := i + 2; j+1 < len(s); j++ {
			if s[j] == '\n' {
				scanEnd = j
				break
			}
			if s[j] == '=' && s[j+1] == '=' {
				if isEscapedAt(escaped, j) || isEscapedAt(escaped, j+1) || s[j-1] == ' ' || s[j-1] == '\t' || s[j-1] == '=' || (j+2 < len(s) && s[j+2] == '=') {
					continue
				}
				closeIdx = j
				break
			}
		}
		if closeIdx < 0 {
			i = scanEnd
			continue
		}
		if i > pos {
			addNoMathText(acc, s[pos:i], style)
		}
		inner := s[i+2 : closeIdx]
		hl := style
		if hl.Highlight == "" {
			hl.Highlight = "light-yellow"
		}
		addNoMathText(acc, inner, hl)
		pos = closeIdx + 2
		i = closeIdx + 1
	}
	return s[pos:], sliceEscaped(escaped, pos)
}

func canStartCrossHighlight(next parser.Inline) bool {
	return next.Kind != parser.LineBreak && next.Kind != parser.SoftBreak
}

func findCrossHighlightOpener(s string, escaped []bool, allowAtEnd bool) int {
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '=' || s[i+1] != '=' || isEscapedAt(escaped, i) || isEscapedAt(escaped, i+1) {
			continue
		}
		if i > 0 && s[i-1] == '=' {
			continue
		}
		if i+2 < len(s) {
			if s[i+2] == '=' || s[i+2] == ' ' || s[i+2] == '\t' || s[i+2] == '\n' {
				continue
			}
			if strings.ContainsRune(s[i+2:], '\n') {
				continue
			}
			return i
		}
		if allowAtEnd {
			return i
		}
	}
	return -1
}

func findCrossHighlightCloser(s string, escaped []bool, allowAtStart bool) int {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '\n' {
			break
		}
		if s[i] != '=' || s[i+1] != '=' || isEscapedAt(escaped, i) || isEscapedAt(escaped, i+1) {
			continue
		}
		if i+2 < len(s) && s[i+2] == '=' {
			continue
		}
		if i == 0 {
			if allowAtStart {
				return 0
			}
			continue
		}
		if s[i-1] == ' ' || s[i-1] == '\t' || s[i-1] == '=' {
			continue
		}
		return i
	}
	return -1
}

func hasCrossHighlightCloser(in []parser.Inline, inSrc string, start, stop int, stack []htmlStyleFrame, style document.Style) bool {
	simStack := append([]htmlStyleFrame(nil), stack...)
	simStyle := style
	baseDepth := len(simStack)
	for i := start; i < stop; {
		node := in[i]
		end := min(stop, max(i+1, node.Next))
		switch node.Kind {
		case parser.LineBreak, parser.SoftBreak:
			return false
		case parser.HTML:
			if _, _, ok := parseInlineImgHTMLToken(node.Text); ok {
				i = end
				continue
			}
			if _, _, picEnd, ok := matchInlinePictureSequence(in, i, stop); ok {
				i = picEnd
				continue
			}
			applyInlineHTMLToken(node.Text, &simStack, &simStyle, "\n")
			if len(simStack) < baseDepth {
				return false
			}
		case parser.Text:
			if len(simStack) == baseDepth && !simStyle.Code && !simStyle.Kbd {
				if findCrossHighlightCloser(node.Text, textNodeEscapedEquals(node, inSrc), i > start) >= 0 {
					return true
				}
			}
		}
		i = end
	}
	return false
}

const maxCachedSourceBytes = 16 << 20

type cachedSourceParse struct {
	source  string
	parsed  parsedMarkdown
	buckets map[uint64][]int
}

var (
	parsedSourceMu    sync.Mutex
	parsedSourceCache [2]cachedSourceParse
)

func parseMarkdownForExport(source string) (parsedMarkdown, map[uint64][]int) {
	if len(source) <= maxCachedSourceBytes {
		parsedSourceMu.Lock()
		for i := range parsedSourceCache {
			if parsedSourceCache[i].source == source && parsedSourceCache[i].parsed.doc != nil {
				entry := parsedSourceCache[i]
				if i == 1 {
					parsedSourceCache[0], parsedSourceCache[1] = parsedSourceCache[1], parsedSourceCache[0]
				}
				parsedSourceMu.Unlock()
				return entry.parsed, entry.buckets
			}
		}
		parsedSourceMu.Unlock()
	}

	orig := parseMarkdownSource(source)
	buckets := buildChunkBuckets(orig)

	if len(source) <= maxCachedSourceBytes {
		parsedSourceMu.Lock()
		parsedSourceCache[1] = parsedSourceCache[0]
		parsedSourceCache[0] = cachedSourceParse{source: source, parsed: orig, buckets: buckets}
		parsedSourceMu.Unlock()
	}
	return orig, buckets
}

func buildChunkBuckets(orig parsedMarkdown) map[uint64][]int {
	buckets := make(map[uint64][]int, len(orig.chunks))
	for ci, ch := range orig.chunks {
		if ch.to <= ch.from || ch.from < 0 || ch.from >= len(orig.doc.Blocks) {
			continue
		}
		h := blockSemanticHash(orig.doc.Blocks[ch.from])
		buckets[h] = append(buckets[h], ci)
	}
	return buckets
}

// ExportMarkdown serializes a rich Document to standard Markdown, preserving
// custom ArcMD features via GFM extensions, YAML frontmatter and semantic HTML,
// while keeping unedited blocks from ImportSource intact with uniform line
// endings matching ImportSource (or LF for fresh documents).
func ExportMarkdown(doc *document.Document) string {
	return ExportMarkdownWithLineEnding(doc, LineEndingAuto)
}

// ExportMarkdownWithLineEnding serializes a rich Document to standard Markdown
// and normalizes every line break according to pref (LineEndingAuto,
// LineEndingLF, or LineEndingCRLF), guaranteeing uniform line endings across
// frontmatter, untouched source chunks, and newly serialized blocks.
func ExportMarkdownWithLineEnding(doc *document.Document, pref LineEnding) string {
	target := ResolveLineEnding(pref, doc.ImportSource)
	var out string
	if doc.ImportSource != "" {
		orig, buckets := parseMarkdownForExport(doc.ImportSource)
		if sameDocumentSemantics(doc, orig.doc) {
			out = ensureTrailingNewline(doc.ImportSource)
		} else {
			out = exportWithSourceChunks(doc, orig, buckets)
		}
	} else {
		out = exportFreshMarkdown(doc)
	}
	return NormalizeLineEndings(out, target)
}

func ensureTrailingNewline(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

func hasInlineImageRun(runs []document.Run) bool {
	for _, r := range runs {
		if r.IsImage() {
			return true
		}
	}
	return false
}

func isPlainEmptyParagraph(b *document.Block) bool {
	return b != nil &&
		b.Kind == "paragraph" &&
		b.Text() == "" &&
		!hasInlineImageRun(b.Runs) &&
		len(b.Comments) == 0 &&
		normCellAlign(b.Align) == "" &&
		b.Indent == 0 &&
		b.Background == "" &&
		len(b.Children) == 0
}

func isTrimmedEmptyParagraph(b *document.Block, keepRawSpacer bool) bool {
	return isPlainEmptyParagraph(b) && (!keepRawSpacer || !b.RawSpacer)
}

func hasTrailingBlankBody(blocks []*document.Block, keepRawSpacer bool) bool {
	if len(blocks) < 2 {
		return false
	}
	last := blocks[len(blocks)-1]
	prev := blocks[len(blocks)-2]
	return prev.Kind == "heading" && isTrimmedEmptyParagraph(last, keepRawSpacer)
}

func trimTrailingEmptyParagraphs(blocks []*document.Block, keepRawSpacer bool) (trimmed []*document.Block, trailingBlankHeading bool, trailingEmpty, allEmpty int) {
	if len(blocks) == 0 {
		return nil, false, 0, 0
	}
	onlyEmpty := true
	for _, b := range blocks {
		if !isTrimmedEmptyParagraph(b, keepRawSpacer) {
			onlyEmpty = false
			break
		}
	}
	if onlyEmpty {
		return nil, false, 0, len(blocks)
	}
	if hasTrailingBlankBody(blocks, keepRawSpacer) {
		return blocks[:len(blocks)-1], true, 0, 0
	}
	trimmed = blocks
	for len(trimmed) > 0 && isTrimmedEmptyParagraph(trimmed[len(trimmed)-1], keepRawSpacer) {
		trimmed = trimmed[:len(trimmed)-1]
		trailingEmpty++
	}
	return trimmed, false, trailingEmpty, 0
}

func formatExportedMarkdown(fm, body string, trailingBlankHeading bool, trailingEmpty, allEmpty int) string {
	if allEmpty > 0 {
		if allEmpty <= 1 {
			if fm != "" {
				return fm + "\n"
			}
			return "\n"
		}
		if fm != "" {
			return fm + "\n\n" + strings.Repeat("\n", allEmpty+1)
		}
		return strings.Repeat("\n", allEmpty+1)
	}
	bodyStr := strings.TrimRight(body, "\r\n")
	tail := "\n"
	switch {
	case trailingBlankHeading:
		tail = "\n\n"
	case trailingEmpty > 0:
		tail = strings.Repeat("\n", 2+trailingEmpty)
	}
	if fm != "" {
		if bodyStr == "" {
			return fm + "\n"
		}
		return fm + "\n\n" + bodyStr + tail
	}
	return bodyStr + tail
}

func exportFreshMarkdown(doc *document.Document) string {
	fm := exportFrontmatter(doc)
	blocks, trailingBlank, trailingEmpty, allEmpty := trimTrailingEmptyParagraphs(doc.Blocks, false)
	if allEmpty > 0 {
		return formatExportedMarkdown(fm, "", false, 0, allEmpty)
	}
	body := renderMarkdownBlockList(blocks)
	return formatExportedMarkdown(fm, body, trailingBlank, trailingEmpty, 0)
}

func exportWithSourceChunks(doc *document.Document, orig parsedMarkdown, buckets map[uint64][]int) string {
	var fm string
	if doc.Frontmatter == orig.doc.Frontmatter && doc.Icon == orig.doc.Icon &&
		doc.Cover == orig.doc.Cover && doc.CoverY == orig.doc.CoverY && doc.Goal == orig.doc.Goal {
		fm = orig.rawFrontmatter
		headingChanged := doc.HeadingNumbering != orig.doc.HeadingNumbering
		listChanged := doc.ListNumbering != orig.doc.ListNumbering
		if headingChanged || listChanged {
			bodyUnchanged := sameBlockSliceSemantics(doc.Blocks, orig.doc.Blocks)
			if bodyUnchanged {
				fm = doc.ImportSource
			}
			if headingChanged {
				fm = updateNumberingMarkdown(fm, document.HeadingNumberingKey, doc.HeadingNumbering)
			}
			if listChanged {
				fm = updateNumberingMarkdown(fm, document.ListNumberingKey, doc.ListNumbering)
			}
			if bodyUnchanged {
				return ensureTrailingNewline(fm)
			}
			fm = strings.TrimRight(fm, "\r\n")
		}
	} else {
		fm = exportFrontmatter(doc)
	}

	blocks, trailingBlank, trailingEmpty, allEmpty := trimTrailingEmptyParagraphs(doc.Blocks, true)
	if allEmpty > 0 {
		return formatExportedMarkdown(fm, "", false, 0, allEmpty)
	}

	used := make([]bool, len(orig.chunks))
	cursors := make(map[uint64]int, len(buckets))
	type emittedItem struct {
		text        string
		isList      bool
		isEmptyPara bool
		chunkIdx    int
	}
	items := make([]emittedItem, 0, len(blocks))
	numberedSeq := map[int]int{}
	numberedDelim := map[int]byte{}
	listCols := map[int]int{}
	lastMatchedChunk := -1

	for i := 0; i < len(blocks); {
		plainEmpty := isPlainEmptyParagraph(blocks[i])
		matched := -1
		h := blockSemanticHash(blocks[i])
		bucket := buckets[h]
		start := cursors[h]
		for start < len(bucket) && used[bucket[start]] {
			start++
		}
		cursors[h] = start
		searchStart := start
		if plainEmpty && lastMatchedChunk >= 0 && searchStart < len(bucket) && bucket[searchStart] <= lastMatchedChunk {
			pos, found := slices.BinarySearch(bucket[searchStart:], lastMatchedChunk)
			if found {
				searchStart += pos + 1
			} else {
				searchStart += pos
			}
		}
		for k := searchStart; k < len(bucket); k++ {
			ci := bucket[k]
			if used[ci] {
				continue
			}
			ch := orig.chunks[ci]
			spanLen := ch.to - ch.from
			if spanLen <= 0 || i+spanLen > len(blocks) {
				continue
			}
			// A plain empty paragraph only matches an original chunk (such as
			// a standalone <br> or imported blank line) when provenance agrees
			// and, for non-RawSpacer chunks, it is anchored to its immediate
			// predecessor or successor chunk, preventing newly typed blank
			// lines from stealing or reordering a <br> chunk.
			if plainEmpty {
				if ci <= lastMatchedChunk {
					continue
				}
				if ch.isEmptyPara {
					if blocks[i].RawSpacer {
						continue
					}
				} else {
					if orig.doc.Blocks[ch.from].RawSpacer != blocks[i].RawSpacer {
						continue
					}
					if !blocks[i].RawSpacer {
						anchoredPrev := ci == lastMatchedChunk+1
						anchoredNext := false
						if !anchoredPrev && ci+1 < len(orig.chunks) && i+1 < len(blocks) {
							nextCh := orig.chunks[ci+1]
							nextLen := nextCh.to - nextCh.from
							if !nextCh.isEmptyPara && nextLen > 0 && i+1+nextLen <= len(blocks) &&
								sameBlockSliceSemantics(blocks[i+1:i+1+nextLen], orig.doc.Blocks[nextCh.from:nextCh.to]) {
								anchoredNext = true
							}
						}
						if !anchoredPrev && !anchoredNext {
							continue
						}
					}
				}
			}
			// Do not reuse a toggle chunk if new indented blocks were added right after it.
			if blocks[i].Kind == "toggle" && i+spanLen < len(blocks) &&
				blocks[i+spanLen].Indent > blocks[i].Indent {
				continue
			}
			if sameBlockSliceSemantics(blocks[i:i+spanLen], orig.doc.Blocks[ch.from:ch.to]) {
				// Extending a list changes the source chunk. Its original markers
				// may use a different delimiter or content column than fresh ones.
				if isMarkdownListKind(blocks[i].Kind) && !strings.HasPrefix(strings.TrimSpace(ch.raw), "<") {
					grewBefore := joinsListAt(blocks, i) && !joinsListAt(orig.doc.Blocks, ch.from)
					grewAfter := joinsListAt(blocks, i+spanLen) && !joinsListAt(orig.doc.Blocks, ch.to)
					if grewBefore || grewAfter {
						break
					}
				}
				matched = ci
				break
			}
		}
		if matched >= 0 {
			used[matched] = true
			lastMatchedChunk = matched
			ch := orig.chunks[matched]
			spanLen := ch.to - ch.from
			if ch.isEmptyPara {
				clear(listCols)
				clear(numberedSeq)
				clear(numberedDelim)
				items = append(items, emittedItem{isEmptyPara: true, chunkIdx: -1})
				i += spanLen
				continue
			}
			firstKind := blocks[i].Kind
			lastBlk := blocks[i+spanLen-1]
			trimmedRaw := strings.TrimSpace(ch.raw)
			isList := isMarkdownListKind(firstKind) && blocks[i].Align == "" && blocks[i].Background == "" &&
				(isMarkdownListKind(lastBlk.Kind) || lastBlk.ListNesting() > 0) && lastBlk.Align == "" && lastBlk.Background == "" &&
				!strings.HasPrefix(trimmedRaw, "<") && !strings.HasSuffix(trimmedRaw, ">")
			if !isList {
				clear(listCols)
				if !isMarkdownListKind(firstKind) {
					clear(numberedSeq)
					clear(numberedDelim)
				} else {
					for bi := i; bi < i+spanLen; bi++ {
						advanceListState(blocks[bi], numberedSeq, listCols, numberedDelim)
					}
					clear(listCols)
				}
			} else {
				for bi := i; bi < i+spanLen; bi++ {
					advanceListState(blocks[bi], numberedSeq, listCols, numberedDelim)
				}
			}
			items = append(items, emittedItem{text: ch.raw, isList: isList, chunkIdx: matched})
			i += spanLen
			continue
		}
		if plainEmpty {
			clear(listCols)
			clear(numberedSeq)
			clear(numberedDelim)
			items = append(items, emittedItem{isEmptyPara: true, chunkIdx: -1})
			i++
			continue
		}
		text, consumed, isList := renderSingleMarkdownItem(blocks, i, numberedSeq, listCols, numberedDelim)
		items = append(items, emittedItem{text: text, isList: isList, chunkIdx: -1})
		i += consumed
	}

	var body strings.Builder
	seenContent := false
	for idx, it := range items {
		if idx > 0 {
			switch {
			case it.isEmptyPara:
				body.WriteByte('\n')
			case items[idx-1].isEmptyPara:
				if seenContent {
					body.WriteString("\n\n")
				} else {
					body.WriteByte('\n')
				}
			case it.chunkIdx >= 0 && items[idx-1].chunkIdx >= 0 && it.chunkIdx == items[idx-1].chunkIdx+1 && orig.chunks[it.chunkIdx].sepBefore != "":
				body.WriteString(orig.chunks[it.chunkIdx].sepBefore)
			case items[idx-1].isList && it.isList:
				body.WriteByte('\n')
			default:
				body.WriteString("\n\n")
			}
		}
		if !it.isEmptyPara {
			seenContent = true
		}
		body.WriteString(it.text)
	}
	return formatExportedMarkdown(fm, body.String(), trailingBlank, trailingEmpty, 0)
}

// MarkdownPart is the Markdown of one top-level block, a toggle's with the
// blocks folded under it, and the block's ID: ExportMarkdownParts joins them
// with blank lines, so a reader of the Markdown can tell which block a
// line came from.
type MarkdownPart struct {
	Block string
	Text  string
}

// ExportMarkdownParts is ExportMarkdown cut at its top-level blocks.
func ExportMarkdownParts(doc *document.Document) []MarkdownPart {
	var top []MarkdownPart
	numberedSeq := map[int]int{}
	numberedDelim := map[int]byte{}
	listCols := map[int]int{}
	for i := 0; i < len(doc.Blocks); {
		b := doc.Blocks[i]
		if isPlainEmptyParagraph(b) {
			clear(listCols)
			clear(numberedSeq)
			clear(numberedDelim)
			top = append(top, MarkdownPart{Block: b.ID, Text: ""})
			i++
			continue
		}
		text, consumed, _ := renderSingleMarkdownItem(doc.Blocks, i, numberedSeq, listCols, numberedDelim)
		top = append(top, MarkdownPart{Block: b.ID, Text: text})
		i += consumed
	}
	return top
}

func isMarkdownListKind(kind string) bool {
	return kind == "bullet" || kind == "numbered" || kind == "task"
}

// joinsListAt reports whether the next block needs the preceding list's
// marker width or ordered sequence to write its Markdown.
func joinsListAt(blocks []*document.Block, i int) bool {
	if i == 0 || i == len(blocks) {
		return false
	}
	b := blocks[i]
	if b.ListNesting() > 0 {
		prev := blocks[i-1]
		return isMarkdownListKind(prev.Kind) || prev.ListNesting() > 0
	}
	return b.Kind == "numbered" && b.Start == 0 && hasAdjacentNumberedItem(blocks[:i], b.Indent)
}

func renderMarkdownBlockList(blocks []*document.Block) string {
	numberedSeq := map[int]int{}
	numberedDelim := map[int]byte{}
	listCols := map[int]int{}
	type item struct {
		text        string
		isList      bool
		isEmptyPara bool
	}
	var items []item
	for i := 0; i < len(blocks); {
		if isPlainEmptyParagraph(blocks[i]) {
			clear(listCols)
			clear(numberedSeq)
			clear(numberedDelim)
			items = append(items, item{isEmptyPara: true})
			i++
			continue
		}
		text, consumed, isList := renderSingleMarkdownItem(blocks, i, numberedSeq, listCols, numberedDelim)
		items = append(items, item{text: text, isList: isList})
		i += consumed
	}
	var out strings.Builder
	seenContent := false
	for idx, it := range items {
		if idx > 0 {
			switch {
			case it.isEmptyPara:
				out.WriteByte('\n')
			case items[idx-1].isEmptyPara:
				if seenContent {
					out.WriteString("\n\n")
				} else {
					out.WriteByte('\n')
				}
			case items[idx-1].isList && it.isList:
				out.WriteByte('\n')
			default:
				out.WriteString("\n\n")
			}
		}
		if !it.isEmptyPara {
			seenContent = true
		}
		out.WriteString(it.text)
	}
	return out.String() + "\n"
}

func advanceListState(b *document.Block, numberedSeq, listCols map[int]int, numberedDelim map[int]byte) (padCols, num int, delim byte) {
	depth := b.ListNesting()
	for d := range numberedSeq {
		if d > depth || d == depth && b.Kind != "numbered" {
			delete(numberedSeq, d)
			delete(numberedDelim, d)
		}
	}
	for d, col := range listCols {
		if d >= depth {
			delete(listCols, d)
		} else {
			padCols = max(padCols, col)
		}
	}
	if !isMarkdownListKind(b.Kind) {
		return padCols, 0, '.'
	}
	padCols = 2 * b.Indent
	if b.Indent > 0 {
		if parentCol, ok := listCols[b.Indent-1]; ok {
			padCols = max(padCols, parentCol)
		}
	}
	markerW := 2
	delim = '.'
	if b.Kind == "numbered" {
		prevNum, hadPrev := numberedSeq[b.Indent]
		if !hadPrev {
			numberedDelim[b.Indent] = '.'
		}
		if b.Start > 0 {
			if hadPrev && b.Start != prevNum+1 {
				if numberedDelim[b.Indent] == ')' {
					numberedDelim[b.Indent] = '.'
				} else {
					numberedDelim[b.Indent] = ')'
				}
			}
			numberedSeq[b.Indent] = b.Start
		} else {
			numberedSeq[b.Indent]++
		}
		num = numberedSeq[b.Indent]
		if d := numberedDelim[b.Indent]; d != 0 {
			delim = d
		}
		markerW = len(fmt.Sprintf("%d%c ", num, delim))
	}
	listCols[b.Indent] = padCols + markerW
	return padCols, num, delim
}

func renderSingleMarkdownItem(blocks []*document.Block, i int, numberedSeq, listCols map[int]int, numberedDelim map[int]byte) (text string, consumed int, isList bool) {
	b := blocks[i]
	consumed = 1
	align := b.Align
	if align == "left" {
		align = ""
	}
	hasParentList := b.Indent == 0
	if b.Indent > 0 {
		_, hasParentList = listCols[b.Indent-1]
	}
	padCols, num, delim := advanceListState(b, numberedSeq, listCols, numberedDelim)
	pad := strings.Repeat(" ", padCols)

	inline := exportRunsWithComments(b.Runs, b.Comments, b.Kind != "heading")
	switch b.Kind {
	case "paragraph", "bullet", "numbered", "task", "quote", "footnote":
		inline = escapeLeadingBlockSyntax(inline, false, leadingLiteralTildes(b.Runs))
	case "callout":
		inline = escapeLeadingBlockSyntax(inline, true, leadingLiteralTildes(b.Runs))
	}
	switch b.Kind {
	case "toggle":
		var body []*document.Block
		for i+consumed < len(blocks) && blocks[i+consumed].Indent > b.Indent {
			inner := *blocks[i+consumed]
			inner.Indent -= b.Indent + 1
			body = append(body, &inner)
			consumed++
		}
		var openAttrs []string
		if !b.Folded {
			openAttrs = append(openAttrs, "open")
		}
		if b.Background != "" && cellFillHex[b.Background] != "" {
			openAttrs = append(openAttrs, `style="background-color:`+cellFillHex[b.Background]+`"`, `data-bg="`+b.Background+`"`)
		}
		open := "<details>"
		if len(openAttrs) > 0 {
			open = "<details " + strings.Join(openAttrs, " ") + ">"
		}
		summary := exportHTMLRunsWithComments(b.Runs, b.Comments, true)
		text = open + "\n<summary>" + summary + "</summary>\n\n"
		if len(body) > 0 {
			allBodyEmpty := true
			for _, cb := range body {
				if !isPlainEmptyParagraph(cb) {
					allBodyEmpty = false
					break
				}
			}
			if allBodyEmpty {
				text += strings.Repeat("\n", len(body))
			} else {
				text += renderMarkdownBlockList(body) + "\n"
			}
		}
		text += "</details>"
	case "footnote":
		text = "[^" + b.NoteLabel + "]: " + strings.ReplaceAll(inline, "\n", "\n    ")
		if b.Background != "" {
			text = formatBlockWrapperOpen("", 0, b.Background) + "\n\n" + text + "\n\n</div>"
		}
	case "paragraph":
		indent := b.Indent
		if padCols > 0 {
			indent = 0 // The item's content column supplies the indentation.
		}
		if align != "" || indent > 0 || b.Background != "" {
			text = formatAlignedBlockHTML("p", align, indent, b.Background, exportHTMLRunsWithComments(b.Runs, b.Comments, true))
		} else if inline == "" && padCols > 0 {
			text = "<br>"
		} else {
			text = inline
		}
	case "heading":
		lvl := max(1, min(6, b.Level))
		if align != "" || b.Indent > 0 || b.Background != "" {
			text = formatAlignedBlockHTML(fmt.Sprintf("h%d", lvl), align, b.Indent, b.Background, exportHTMLRunsWithComments(b.Runs, b.Comments, true))
		} else {
			text = strings.Repeat("#", lvl) + " " + inline
		}
	case "bullet":
		if align != "" || b.Background != "" || (b.Indent > 0 && !hasParentList) {
			item := "- " + strings.ReplaceAll(inline, "\n", "\n  ")
			text = formatBlockWrapperOpen(align, b.Indent, b.Background) + "\n\n" + item + "\n\n</div>"
			clear(listCols)
		} else {
			cont := strings.Repeat(" ", listCols[b.Indent])
			text = pad + "- " + strings.ReplaceAll(inline, "\n", "\n"+cont)
			isList = true
		}
	case "numbered":
		if align != "" || b.Background != "" || (b.Indent > 0 && !hasParentList) {
			marker := fmt.Sprintf("%d%c ", num, delim)
			item := marker + strings.ReplaceAll(inline, "\n", "\n"+strings.Repeat(" ", len(marker)))
			text = formatBlockWrapperOpen(align, b.Indent, b.Background) + "\n\n" + item + "\n\n</div>"
			clear(listCols)
		} else {
			cont := strings.Repeat(" ", listCols[b.Indent])
			text = fmt.Sprintf("%s%d%c %s", pad, num, delim, strings.ReplaceAll(inline, "\n", "\n"+cont))
			isList = true
		}
	case "task":
		check := " "
		if b.Checked {
			check = "x"
		}
		if align != "" || b.Background != "" || (b.Indent > 0 && !hasParentList) {
			item := "- [" + check + "] " + strings.ReplaceAll(inline, "\n", "\n  ")
			text = formatBlockWrapperOpen(align, b.Indent, b.Background) + "\n\n" + item + "\n\n</div>"
			clear(listCols)
		} else {
			cont := strings.Repeat(" ", listCols[b.Indent])
			text = pad + "- [" + check + "] " + strings.ReplaceAll(inline, "\n", "\n"+cont)
			isList = true
		}
	case "quote":
		text = "> " + strings.ReplaceAll(inline, "\n", "\n> ")
		if align != "" || b.Background != "" {
			text = formatBlockWrapperOpen(align, b.Indent, b.Background) + "\n\n" + text + "\n\n</div>"
		}
	case "blockquote":
		body := strings.TrimSuffix(renderMarkdownBlockList(b.Children), "\n")
		text = "> " + strings.ReplaceAll(body, "\n", "\n> ")
		isList = padCols > 0
	case "callout":
		prefix := ""
		if b.Emoji != "" || align != "" {
			var attrs []string
			if b.Emoji != "" {
				attrs = append(attrs, `data-emoji="`+html.EscapeString(b.Emoji)+`"`)
			}
			if align != "" {
				attrs = append(attrs, `data-align="`+align+`"`)
			}
			prefix = "<span " + strings.Join(attrs, " ") + "></span>"
		}
		name := alertNames[b.Color]
		if name == "" {
			name = "NOTE"
		}
		text = "> [!" + name + "]\n> " + prefix + strings.ReplaceAll(inline, "\n", "\n> ")
	case "code":
		fence := "```"
		for strings.Contains(b.Text(), fence) {
			fence += "`"
		}
		text = fence + b.Language + "\n" + b.Text() + "\n" + fence
	case "image":
		text = exportImageMarkdown(b, b.Align)
	case "rule":
		text = "---"
	case "raw":
		text = b.Text()
	case "math":
		text = "$$\n" + b.Text() + "\n$$"
		isList = padCols > 0
	case "table":
		if isSimpleMarkdownTable(b) {
			text = exportPipeTable(b)
		} else {
			text = exportRichHTMLTable(b)
		}
	case "columns":
		ratios := columnRatioStrings(b)
		var cols []string
		for idx, column := range b.Children {
			flexStyle := "flex:1;min-width:0"
			if len(ratios) == len(b.Children) {
				flexStyle = "flex:" + ratios[idx] + ";min-width:0"
			}
			colBody := strings.TrimRight(renderMarkdownBlockList(column.Children), "\n")
			if colBody == "" {
				cols = append(cols, `<div class="arcmd-column" style="`+flexStyle+`">`+"\n\n</div>")
			} else {
				cols = append(cols, `<div class="arcmd-column" style="`+flexStyle+`">`+"\n\n"+colBody+"\n\n</div>")
			}
		}
		openTag := `<div class="arcmd-columns" style="display:flex;gap:24px">`
		if len(ratios) == len(b.Children) {
			openTag = `<div class="arcmd-columns" data-widths="` + strings.Join(ratios, ",") + `" style="display:flex;gap:24px">`
		}
		text = openTag + "\n\n" + strings.Join(cols, "\n\n") + "\n\n</div>"
	default:
		text = inline
	}
	if padCols > 0 && !isMarkdownListKind(b.Kind) {
		text = pad + strings.ReplaceAll(text, "\n", "\n"+pad)
	}
	return text, consumed, isList
}

func formatBlockWrapperOpen(align string, indent int, bg string) string {
	var attrs []string
	if align != "" {
		attrs = append(attrs, `align="`+align+`"`)
	}
	if bg != "" && cellFillHex[bg] != "" {
		attrs = append(attrs, `style="background-color:`+cellFillHex[bg]+`"`, `data-bg="`+bg+`"`)
	}
	if indent > 0 {
		attrs = append(attrs, fmt.Sprintf(`data-indent="%d"`, indent))
	}
	if len(attrs) == 0 {
		return "<div>"
	}
	return "<div " + strings.Join(attrs, " ") + ">"
}

func formatAlignedBlockHTML(tag, align string, indent int, bg, inner string) string {
	var attrs []string
	var styles []string
	if align != "" {
		attrs = append(attrs, `align="`+align+`"`)
	}
	if indent > 0 {
		styles = append(styles, fmt.Sprintf("margin-left:%dpx", indent*24))
	}
	hasValidBg := bg != "" && cellFillHex[bg] != ""
	if hasValidBg {
		styles = append(styles, "background-color:"+cellFillHex[bg])
	}
	if len(styles) > 0 {
		attrs = append(attrs, `style="`+strings.Join(styles, ";")+`"`)
	}
	if indent > 0 {
		attrs = append(attrs, fmt.Sprintf(`data-indent="%d"`, indent))
	}
	if hasValidBg {
		attrs = append(attrs, `data-bg="`+bg+`"`)
	}
	if len(attrs) == 0 {
		return "<" + tag + ">" + inner + "</" + tag + ">"
	}
	return "<" + tag + " " + strings.Join(attrs, " ") + ">" + inner + "</" + tag + ">"
}

func formatMarkdownDest(dest string) string {
	if strings.ContainsAny(dest, " ()\t") && !strings.ContainsAny(dest, "<>\r\n") {
		return "<" + dest + ">"
	}
	return dest
}

func exportImageMarkdown(b *document.Block, align string) string {
	if _, _, ok := wiki.ParseSectionRef(b.URL); ok {
		ref := b.URL
		if b.Text() != "" {
			ref += "|" + b.Text()
		}
		return "![[" + ref + "]]"
	}
	if !validImportedImageSrc(b.URL) {
		return exportRuns(b.Runs)
	}
	if b.ImageWidth == 0 && b.ImageHeight == 0 && align == "" && b.Indent == 0 {
		return "![" + exportRuns(b.Runs) + "](" + formatMarkdownDest(b.URL) + ")"
	}
	var img strings.Builder
	img.WriteString(`<img src="` + html.EscapeString(b.URL) + `" alt="` + html.EscapeString(b.Text()) + `"`)
	if b.ImageWidth > 0 {
		fmt.Fprintf(&img, ` width="%.0f"`, b.ImageWidth)
	}
	if b.ImageHeight > 0 {
		fmt.Fprintf(&img, ` height="%.0f"`, b.ImageHeight)
	}
	if (align == "left" || align == "right") && b.Indent == 0 {
		img.WriteString(` align="` + align + `"`)
		img.WriteString(">")
		return img.String()
	}
	img.WriteString(">")
	if align != "" || b.Indent > 0 {
		return formatAlignedBlockHTML("p", align, b.Indent, "", img.String())
	}
	return img.String()
}

func normCellAlign(a string) string {
	if a == "center" || a == "right" {
		return a
	}
	return ""
}

func normCellVAlign(v string) string {
	switch v {
	case "middle", "bottom":
		return v
	default:
		return ""
	}
}

func isSimpleMarkdownTable(b *document.Block) bool {
	if len(b.Widths) != 0 || len(b.Children) == 0 {
		return false
	}
	head := b.Children[0].Children
	for r, row := range b.Children {
		for c, cell := range row.Children {
			if cell.ColSpan > 1 || cell.RowSpan > 1 || cell.Background != "" || normCellVAlign(cell.VAlign) != "" {
				return false
			}
			for _, cm := range cell.Comments {
				if strings.ContainsAny(cm.Text, "|\r\n") {
					return false
				}
			}
			if r > 0 && c < len(head) && normCellAlign(cell.Align) != normCellAlign(head[c].Align) {
				return false
			}
		}
	}
	return true
}

func exportPipeTable(b *document.Block) string {
	var rows []string
	for i, row := range b.Children {
		var cells []string
		for _, cell := range row.Children {
			cells = append(cells, strings.ReplaceAll(strings.ReplaceAll(exportRunsWithComments(cell.Runs, cell.Comments, false), "|", "\\|"), "\n", "<br>"))
		}
		rows = append(rows, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 {
			var bars []string
			for _, cell := range row.Children {
				bar := "---"
				switch cell.Align {
				case "center":
					bar = ":---:"
				case "right":
					bar = "---:"
				}
				bars = append(bars, bar)
			}
			rows = append(rows, "| "+strings.Join(bars, " | ")+" |")
		}
	}
	return strings.Join(rows, "\n")
}

func exportRichHTMLTable(b *document.Block) string {
	var out strings.Builder
	out.WriteString("<table>\n")
	if len(b.Widths) > 0 {
		out.WriteString("<colgroup>")
		for _, w := range b.Widths {
			fmt.Fprintf(&out, `<col width="%.0f">`, w)
		}
		out.WriteString("</colgroup>\n")
	}
	covered := document.CoveredCells(b)
	headerSpansBody := false
	if len(b.Children) > 1 {
		for _, cell := range b.Children[0].Children {
			if _, rows := document.Span(cell); rows > 1 {
				headerSpansBody = true
				break
			}
		}
	}
	if headerSpansBody {
		out.WriteString("<tbody>\n")
	}
	for i, row := range b.Children {
		if !headerSpansBody {
			if i == 0 {
				out.WriteString("<thead>\n")
			} else if i == 1 {
				out.WriteString("<tbody>\n")
			}
		}
		out.WriteString("<tr>")
		for _, cell := range row.Children {
			if covered[cell] {
				continue
			}
			tag := "td"
			if i == 0 {
				tag = "th"
			}
			var attrs []string
			var styles []string
			cols, rows := document.Span(cell)
			if cols > 1 {
				attrs = append(attrs, fmt.Sprintf(`colspan="%d"`, cols))
			}
			if rows > 1 {
				attrs = append(attrs, fmt.Sprintf(`rowspan="%d"`, rows))
			}
			if a := normCellAlign(cell.Align); a != "" {
				attrs = append(attrs, `align="`+a+`"`)
			}
			if va := normCellVAlign(cell.VAlign); va != "" {
				attrs = append(attrs, `valign="`+va+`"`)
				styles = append(styles, "vertical-align:"+va)
			}
			if cell.Background != "" && cellFillHex[cell.Background] != "" {
				styles = append(styles, "background-color:"+cellFillHex[cell.Background])
				attrs = append(attrs, `data-bg="`+cell.Background+`"`)
			}
			if len(styles) > 0 {
				attrs = append(attrs, `style="`+strings.Join(styles, ";")+`"`)
			}
			if len(attrs) > 0 {
				out.WriteString("<" + tag + " " + strings.Join(attrs, " ") + ">")
			} else {
				out.WriteString("<" + tag + ">")
			}
			out.WriteString(exportHTMLRunsWithComments(cell.Runs, cell.Comments, true))
			out.WriteString("</" + tag + ">")
		}
		out.WriteString("</tr>\n")
		if !headerSpansBody && i == 0 {
			out.WriteString("</thead>\n")
		}
	}
	if headerSpansBody || len(b.Children) > 1 {
		out.WriteString("</tbody>\n")
	}
	out.WriteString("</table>")
	return out.String()
}

func exportRuns(runs []document.Run) string {
	runs = document.Compact(runs)
	return renderMarkdownRunSlice(runs, 0, 0)
}

func sortedInlineComments(comments []document.InlineComment, totalLen int) []document.InlineComment {
	sorted := make([]document.InlineComment, len(comments))
	for i, c := range comments {
		c.Offset = max(0, min(totalLen, c.Offset))
		sorted[i] = c
	}
	slices.SortStableFunc(sorted, func(a, b document.InlineComment) int {
		return a.Offset - b.Offset
	})
	return sorted
}

// atMarkdownLineStart reports whether writing "<!--" at the end of s would
// trigger a CommonMark type-2 HTML block (0-3 spaces at the start of a line).
func atMarkdownLineStart(s string, guardFirstLine bool) bool {
	if nl := strings.LastIndexByte(s, '\n'); nl >= 0 {
		s = s[nl+1:]
	} else if !guardFirstLine {
		return false
	}
	if len(s) > 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' {
			return false
		}
	}
	return true
}

func exportRunsWithComments(runs []document.Run, comments []document.InlineComment, guardFirstLine bool) string {
	runs = document.Compact(runs)
	if len(comments) == 0 {
		return renderMarkdownRunSlice(runs, 0, 0)
	}
	totalLen := runsU16Len(runs)
	sorted := sortedInlineComments(comments, totalLen)
	var out strings.Builder
	prevOff := 0
	var prevRune rune
	for _, c := range sorted {
		if c.Offset > prevOff {
			seg := document.Compact(document.SliceRuns(runs, prevOff, c.Offset))
			out.WriteString(renderMarkdownRunSlice(seg, prevRune, '<'))
			prevOff = c.Offset
		}
		if atMarkdownLineStart(out.String(), guardFirstLine) {
			out.WriteString("<span></span>")
		}
		out.WriteString(c.Text)
		prevRune = '>'
	}
	if prevOff < totalLen {
		seg := document.Compact(document.SliceRuns(runs, prevOff, totalLen))
		out.WriteString(renderMarkdownRunSlice(seg, prevRune, 0))
	}
	return out.String()
}

func exportHTMLRunsWithComments(runs []document.Run, comments []document.InlineComment, preserveNoMath bool) string {
	runs = document.Compact(runs)
	if len(comments) == 0 {
		return renderHTMLRunSlice(runs, preserveNoMath)
	}
	totalLen := runsU16Len(runs)
	sorted := sortedInlineComments(comments, totalLen)
	var out strings.Builder
	prevOff := 0
	for _, c := range sorted {
		if c.Offset > prevOff {
			seg := document.Compact(document.SliceRuns(runs, prevOff, c.Offset))
			out.WriteString(renderHTMLRunSlice(seg, preserveNoMath))
			prevOff = c.Offset
		}
		out.WriteString(c.Text)
	}
	if prevOff < totalLen {
		seg := document.Compact(document.SliceRuns(runs, prevOff, totalLen))
		out.WriteString(renderHTMLRunSlice(seg, preserveNoMath))
	}
	return out.String()
}

func firstRuneOfRuns(runs []document.Run) rune {
	for _, r := range runs {
		for _, ch := range r.Text {
			return ch
		}
	}
	return 0
}

func lastRuneOfString(s string) rune {
	var last rune
	for _, ch := range s {
		last = ch
	}
	return last
}

var markdownMarkOrder = []string{"link", "kbd", "underline", "script", "span", "strike", "italic", "bold"}

func chooseOuterMarkdownMark(runs []document.Run, i int) (kind, val string, end int) {
	for _, k := range markdownMarkOrder {
		ok, v := hasHTMLMark(runs[i].Style, k)
		if !ok {
			continue
		}
		j := i + 1
		for j < len(runs) {
			ok2, v2 := hasHTMLMark(runs[j].Style, k)
			if !ok2 || v2 != v {
				break
			}
			j++
		}
		if j > end {
			kind, val, end = k, v, j
		}
	}
	return kind, val, end
}

func renderMarkdownRunSlice(runs []document.Run, before, after rune) string {
	return renderMarkdownRuns(runs, before, after, false)
}

func renderMarkdownRuns(runs []document.Run, before, after rune, inKbd bool) string {
	var out strings.Builder
	prev := before
	escapeCrossHL := runsHaveCrossHighlightLiteral(runs)
	for i := 0; i < len(runs); {
		r := runs[i]
		kind, val, j := chooseOuterMarkdownMark(runs, i)
		if kind == "" {
			leaf := formatMarkdownLeafRun(r, inKbd, escapeCrossHL)
			out.WriteString(leaf)
			if lr := lastRuneOfString(leaf); lr != 0 {
				prev = lr
			}
			i++
			continue
		}
		sub := make([]document.Run, j-i)
		for k := i; k < j; k++ {
			sub[k-i] = clearHTMLMark(runs[k], kind)
			if kind == "kbd" {
				sub[k-i].Style.NoMath = true
			}
		}
		next := after
		if j < len(runs) {
			next = firstRuneOfRuns(runs[j:])
		}
		// Inside explicit wrapper punctuation (links or HTML tags), inner
		// emphasis delimiters see '['/']' or '>'/'<'.
		innerPrev, innerNext := prev, next
		switch kind {
		case "link":
			innerPrev, innerNext = '[', ']'
		case "kbd", "underline", "script", "span":
			innerPrev, innerNext = '>', '<'
		case "bold", "italic":
			innerPrev, innerNext = '*', '*'
		case "strike":
			innerPrev, innerNext = '~', '~'
		}
		inner := renderMarkdownRuns(sub, innerPrev, innerNext, inKbd || kind == "kbd")
		var chunk string
		switch kind {
		case "link":
			hasSizedImg := false
			for _, sr := range sub {
				if sr.IsImage() && (sr.Image.Width > 0 || sr.Image.Height > 0) {
					hasSizedImg = true
					break
				}
			}
			if !safeLinkURL(val) {
				chunk = inner
			} else if hasSizedImg {
				chunk = `<a href="` + html.EscapeString(val) + `">` + inner + "</a>"
			} else {
				chunk = fmt.Sprintf("[%s](%s)", inner, formatMarkdownDest(val))
			}
		case "kbd":
			chunk = "<kbd>" + inner + "</kbd>"
		case "bold":
			if canUseMarkdownDelim(inner, prev, next, "**") {
				chunk = "**" + inner + "**"
			} else {
				chunk = "<strong>" + inner + "</strong>"
			}
		case "italic":
			if canUseMarkdownDelim(inner, prev, next, "*") {
				chunk = "*" + inner + "*"
			} else {
				chunk = "<em>" + inner + "</em>"
			}
		case "strike":
			if canUseMarkdownDelim(inner, prev, next, "~~") {
				chunk = "~~" + inner + "~~"
			} else {
				chunk = "<del>" + inner + "</del>"
			}
		case "underline":
			chunk = "<u>" + inner + "</u>"
		case "script":
			chunk = "<" + val + ">" + inner + "</" + val + ">"
		case "span":
			tag, attrs := spanTagAndAttrs(r.Style)
			if attrs != "" {
				chunk = "<" + tag + " " + attrs + ">" + inner + "</" + tag + ">"
			} else {
				chunk = "<" + tag + ">" + inner + "</" + tag + ">"
			}
		}
		out.WriteString(chunk)
		if lr := lastRuneOfString(chunk); lr != 0 {
			prev = lr
		}
		i = j
	}
	return out.String()
}

func runsHaveCrossHighlightLiteral(runs []document.Run) bool {
	if len(runs) < 2 {
		return false
	}
	sawOpener := false
	for i, r := range runs {
		if r.IsImage() || r.Style.Code {
			continue
		}
		if kind, _, _ := chooseOuterMarkdownMark(runs, i); kind != "" {
			continue
		}
		if !strings.Contains(r.Text, "==") {
			if strings.ContainsAny(r.Text, "\n\u2028") {
				sawOpener = false
			}
			continue
		}
		if sawOpener && findCrossHighlightCloser(r.Text, nil, i > 0) >= 0 {
			return true
		}
		if strings.ContainsAny(r.Text, "\n\u2028") {
			sawOpener = false
		}
		if findCrossHighlightOpener(r.Text, nil, i+1 < len(runs)) >= 0 {
			sawOpener = true
		}
	}
	return false
}

func formatMarkdownLeafRun(run document.Run, skipWiki, forceEscapeHL bool) string {
	if run.IsImage() {
		if !validImportedImageSrc(run.Image.URL) {
			return escapePlainSegment(run.Image.Alt, skipWiki, forceEscapeHL)
		}
		if run.Image.Width > 0 || run.Image.Height > 0 {
			return formatMarkdownHTMLImgTag(run.Image)
		}
		alt := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(run.Image.Alt)
		return "![" + alt + "](" + formatMarkdownDest(run.Image.URL) + ")"
	}
	if run.Style.Code {
		fence := "`"
		for strings.Contains(run.Text, fence) {
			fence += "`"
		}
		if strings.HasPrefix(run.Text, "`") || strings.HasSuffix(run.Text, "`") || strings.HasPrefix(run.Text, " ") && strings.HasSuffix(run.Text, " ") {
			return fence + " " + run.Text + " " + fence
		}
		return fence + run.Text + fence
	}
	source := strings.ReplaceAll(run.Text, "\u2028", "  \n")
	if !forceEscapeHL && hasHighlightSyntax(source) {
		forceEscapeHL = true
	}
	var escaped strings.Builder
	pos := 0
	for _, token := range inlineTokens(source) {
		if run.Style.NoMath && token.note == "" {
			continue
		}
		escaped.WriteString(escapePlainSegment(source[pos:token.start], skipWiki, forceEscapeHL))
		escaped.WriteString(source[token.start:token.end])
		pos = token.end
	}
	escaped.WriteString(escapePlainSegment(source[pos:], skipWiki, forceEscapeHL))
	text := escaped.String()
	if run.Style.NoMath {
		text = strings.ReplaceAll(text, "$", `\$`)
	}
	return text
}

func escapePlainSegment(s string, skipWiki, forceEscapeHL bool) string {
	if skipWiki {
		return escapeMarkdownPlainOpt(s, forceEscapeHL)
	}
	links := wiki.Links(s)
	if len(links) == 0 {
		return escapeMarkdownPlainOpt(s, forceEscapeHL)
	}
	var b strings.Builder
	pos := 0
	for _, l := range links {
		b.WriteString(escapeMarkdownPlainOpt(s[pos:l.Start], forceEscapeHL))
		b.WriteString("[[")
		b.WriteString(escapeWikiInner(s[l.Start+2:l.End-2], forceEscapeHL))
		b.WriteString("]]")
		pos = l.End
		// Prevent "[[Target]](note)" from turning "[Target](note)" into an inline link.
		if pos < len(s) && s[pos] == '(' {
			b.WriteString("&#40;")
			pos++
		}
	}
	b.WriteString(escapeMarkdownPlainOpt(s[pos:], forceEscapeHL))
	return b.String()
}

func escapeMarkdownPlain(s string) string {
	return escapeMarkdownPlainOpt(s, false)
}

func escapeMarkdownPlainOpt(s string, forceEscapeHL bool) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '*':
			b.WriteString(`\*`)
		case '[':
			b.WriteString(`\[`)
		case '`':
			b.WriteString("\\`")
		case '<':
			b.WriteString("&lt;")
		case '_':
			prevAlnum := false
			if i > 0 {
				pr, _ := utf8.DecodeLastRuneInString(s[:i])
				prevAlnum = unicode.IsLetter(pr) || unicode.IsDigit(pr)
			}
			nextAlnum := false
			if i+n < len(s) {
				nr, _ := utf8.DecodeRuneInString(s[i+n:])
				nextAlnum = unicode.IsLetter(nr) || unicode.IsDigit(nr)
			}
			if prevAlnum && nextAlnum {
				b.WriteByte('_')
			} else {
				b.WriteString(`\_`)
			}
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	out := b.String()
	// Only escape "==" when it would be misread as ==highlight== syntax.
	if forceEscapeHL || hasHighlightSyntax(s) {
		out = escapeHighlightMarkers(out)
	}
	return out
}

func escapeHighlightMarkers(s string) string {
	if !strings.Contains(s, "==") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i := 0; i < len(s); {
		if s[i] == '=' {
			j := i
			for j < len(s) && s[j] == '=' {
				j++
			}
			if j-i == 2 {
				b.WriteString(`\==`)
			} else {
				b.WriteString(s[i:j])
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func hasHighlightSyntax(s string) bool {
	if !strings.Contains(s, "==") {
		return false
	}
	for _, r := range splitHighlightSyntax(s, document.Style{}) {
		if r.Style.Highlight != "" {
			return true
		}
	}
	return false
}

func escapeWikiInner(inner string, forceEscapeHL bool) string {
	var b strings.Builder
	for i := 0; i < len(inner); {
		r, n := utf8.DecodeRuneInString(inner[i:])
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '*':
			b.WriteString(`\*`)
		case '`':
			b.WriteString("\\`")
		case '<':
			b.WriteString("&lt;")
		case '_':
			prevAlnum := false
			if i > 0 {
				pr, _ := utf8.DecodeLastRuneInString(inner[:i])
				prevAlnum = unicode.IsLetter(pr) || unicode.IsDigit(pr)
			}
			nextAlnum := false
			if i+n < len(inner) {
				nr, _ := utf8.DecodeRuneInString(inner[i+n:])
				nextAlnum = unicode.IsLetter(nr) || unicode.IsDigit(nr)
			}
			if prevAlnum && nextAlnum {
				b.WriteByte('_')
			} else {
				b.WriteString(`\_`)
			}
		default:
			b.WriteString(inner[i : i+n])
		}
		i += n
	}
	out := b.String()
	if forceEscapeHL || hasHighlightSyntax(inner) {
		out = escapeHighlightMarkers(out)
	}
	return out
}

// alertNames are the GitHub alerts that carry callout colors in Markdown.
var alertNames = map[string]string{"": "NOTE", "green": "TIP", "purple": "IMPORTANT", "yellow": "WARNING", "red": "CAUTION"}

// A quoted list needs a shared parent so its markers, nested items and
// continuation paragraphs stay editable and serialize inside the same quote.
func quotedBlocks(children []*document.Block, id string, indent int) []*document.Block {
	if slices.ContainsFunc(children, func(b *document.Block) bool { return isList(b.Kind) || b.Kind == "blockquote" }) {
		for _, child := range children {
			child.Indent = max(0, child.Indent-indent)
		}
		return []*document.Block{{ID: id, Kind: "blockquote", Indent: indent, Children: children}}
	}
	for _, child := range children {
		if child.Kind == "paragraph" {
			child.Kind = "quote"
		}
	}
	return children
}

// alertMetadata reads a GitHub alert's marker ("[!...]") plus an optional empty
// <span data-emoji="..." data-align="..."></span> from the start of a quote.
func alertMetadata(children []*document.Block) (color, emoji, align string, ok bool) {
	if len(children) == 0 {
		return "", "", "", false
	}
	first := children[0]
	if first.Kind != "paragraph" || len(first.Children) > 0 {
		return "", "", "", false
	}
	text := first.Text()
	end := strings.Index(text, "]")
	if !strings.HasPrefix(text, "[!") || end < 0 || strings.ContainsAny(text[:end], " \n") {
		return "", "", "", false
	}
	name := strings.ToUpper(text[2:end])
	for c, n := range alertNames {
		if n == name {
			color = c
		}
	}
	rest := text[end+1:]
	trimmed := strings.TrimLeft(rest, " \t\n\u2028")
	if strings.HasPrefix(trimmed, "<span ") {
		if closeIdx := strings.IndexByte(trimmed, '>'); closeIdx > 0 {
			tagRaw := trimmed[:closeIdx+1]
			z := xhtml.NewTokenizer(strings.NewReader(tagRaw))
			if z.Next() == xhtml.StartTagToken {
				tok := z.Token()
				n := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: tok.DataAtom, Data: "span", Attr: tok.Attr}
				if em := attr(n, "data-emoji"); em != "" && len(em) <= 32 && !strings.ContainsAny(em, "\n\r") {
					emoji = em
				}
				if al := attr(n, "data-align"); al == "center" || al == "right" {
					align = al
				}
				if emoji != "" || align != "" {
					trimmed = trimmed[closeIdx+1:]
				}
			}
		}
	}
	start := document.Len(text) - document.Len(trimmed)
	endLen := document.Len(text)
	first.Runs = document.SliceRuns(first.Runs, start, endLen)
	first.Comments = document.SliceComments(first.Comments, start, endLen)
	return color, emoji, align, true
}

var (
	detailsOpen      = regexp.MustCompile(`(?is)^\s*(<details(?:\s+[^>]*)?>)\s*<summary>(.*?)</summary>\s*$`)
	detailsClose     = regexp.MustCompile(`(?i)^\s*</details>\s*$`)
	columnsOpenRe    = regexp.MustCompile(`(?is)^\s*<div\b[^>]*\bclass\s*=\s*["'][^"']*\barcmd-columns\b[^"']*["'][^>]*>\s*(<div\b[^>]*>\s*)?$`)
	columnsWidthsRe  = regexp.MustCompile(`(?i)\bdata-widths\s*=\s*["']([^"']+)["']`)
	columnOpenRe     = regexp.MustCompile(`(?is)^\s*<div\b[^>]*\bclass\s*=\s*["'][^"']*\barcmd-column\b[^"']*["'][^>]*>\s*$`)
	divOpenGenericRe = regexp.MustCompile(`(?is)^\s*<div\s*>\s*$`)
	divNextColumnRe  = regexp.MustCompile(`(?is)^\s*</div>\s*<div\b[^>]*>\s*$`)
	divDoubleCloseRe = regexp.MustCompile(`(?is)^\s*</div>\s*</div>\s*$`)
	divCloseRe       = regexp.MustCompile(`(?i)^\s*</div>\s*$`)
	centerCloseRe    = regexp.MustCompile(`(?i)^\s*</center\s*>\s*$`)
)

func isHTMLCommentBlock(s string) bool {
	if isDatabaseEmbedText(s) {
		return false
	}
	rest := strings.TrimSpace(s)
	if rest == "" {
		return false
	}
	found := false
	for rest != "" {
		if !strings.HasPrefix(rest, "<!--") {
			return false
		}
		end := strings.Index(rest[4:], "-->")
		if end < 0 {
			return false
		}
		found = true
		rest = strings.TrimSpace(rest[4+end+3:])
	}
	return found
}

func hasBlockElementChild(n *xhtml.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		switch c.DataAtom {
		case atom.Div, atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
			atom.Ul, atom.Ol, atom.Blockquote, atom.Pre, atom.Table, atom.Hr, atom.Details, atom.Center:
			return true
		}
		if hasBlockElementChild(c) {
			return true
		}
	}
	return false
}

func hasUnsupportedInlineMedia(n *xhtml.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == xhtml.ElementNode {
		switch n.DataAtom {
		case atom.Img:
			return !validImportedImageSrc(attr(n, "src"))
		case atom.Picture:
			_, _, ok := parsePictureInlineImage(n)
			return !ok
		case atom.Svg, atom.Video, atom.Audio, atom.Iframe,
			atom.Canvas, atom.Input, atom.Button,
			atom.Object, atom.Embed, atom.Form, atom.Select,
			atom.Textarea, atom.Script, atom.Style:
			return true
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		if hasUnsupportedInlineMedia(c) {
			return true
		}
	}
	return false
}

func divTagDelta(s string) int {
	z := xhtml.NewTokenizer(strings.NewReader(s))
	delta := 0
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return delta
		case xhtml.StartTagToken:
			if z.Token().DataAtom == atom.Div {
				delta++
			}
		case xhtml.EndTagToken:
			if z.Token().DataAtom == atom.Div {
				delta--
			}
		}
	}
}

func isHTMLOpenTag(raw string, want atom.Atom) (*xhtml.Node, bool) {
	trimmed := strings.TrimSpace(raw)
	if !hasHTMLTagPrefix(trimmed, "<"+want.String()) {
		return nil, false
	}
	z := xhtml.NewTokenizer(strings.NewReader(trimmed))
	if z.Next() != xhtml.StartTagToken {
		return nil, false
	}
	tok := z.Token()
	if tok.DataAtom != want {
		return nil, false
	}
	for {
		next := z.Next()
		if next == xhtml.ErrorToken {
			break
		}
		if next == xhtml.TextToken && strings.TrimSpace(z.Token().Data) == "" {
			continue
		}
		return nil, false
	}
	return &xhtml.Node{Type: xhtml.ElementNode, DataAtom: tok.DataAtom, Data: tok.Data, Attr: tok.Attr}, true
}

func parseAlignedWrapperOpen(raw string) (align, bg string, indent int, closeTag string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || detailsOpen.MatchString(trimmed) || columnsOpenRe.MatchString(trimmed) || columnOpenRe.MatchString(trimmed) {
		return "", "", 0, "", false
	}
	if node, isCenter := isHTMLOpenTag(trimmed, atom.Center); isCenter {
		return "center", parseBlockBackground(node), 0, "center", true
	}
	if node, isDiv := isHTMLOpenTag(trimmed, atom.Div); isDiv && attr(node, "class") == "" {
		a := parseBlockAlign(node)
		b := parseBlockBackground(node)
		ind, _ := parseBlockIndent(node)
		if a != "" || b != "" || ind > 0 {
			return a, b, ind, "div", true
		}
	}
	return "", "", 0, "", false
}

func importAlignedWrappers(blocks []*document.Block, spanStart, spanEnd map[*document.Block]int, explicitLeft, wrapped map[*document.Block]bool) []*document.Block {
	var out []*document.Block
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		if b.Kind == "raw" {
			if align, bg, wrapIndent, closeTag, ok := parseAlignedWrapperOpen(b.Text()); ok {
				closeIdx := -1
				depth := 1
				for j := i + 1; j < len(blocks); j++ {
					if blocks[j].Kind == "raw" {
						txt := blocks[j].Text()
						if closeTag == "center" {
							if centerCloseRe.MatchString(txt) {
								depth--
							} else if _, isOpen := isHTMLOpenTag(txt, atom.Center); isOpen {
								depth++
							}
						} else {
							if divCloseRe.MatchString(txt) {
								depth--
							} else if _, isOpen := isHTMLOpenTag(txt, atom.Div); isOpen {
								depth++
							}
						}
						if depth == 0 {
							closeIdx = j
							break
						}
					}
				}
				if closeIdx > i+1 {
					inner := blocks[i+1 : closeIdx]
					valid := true
					for _, child := range inner {
						if child.Kind == "raw" && !isHTMLCommentBlock(child.Text()) {
							valid = false
							break
						}
					}
					if valid {
						for _, child := range inner {
							if wrapped != nil {
								wrapped[child] = true
							}
							if align != "" && child.Align == "" && !explicitLeft[child] && child.Kind != "table" && child.Kind != "columns" && child.Kind != "raw" && child.Kind != "code" && child.Kind != "math" && child.Kind != "rule" {
								child.Align = align
							}
							if bg != "" && child.Background == "" && document.AllowsBlockBackground(child.Kind) {
								child.Background = bg
							}
							if wrapIndent > 0 && child.Kind != "table" && child.Kind != "columns" && child.Kind != "raw" {
								child.Indent = min(12, child.Indent+wrapIndent)
							}
						}
						if spanStart != nil {
							openStart, hasOpen := spanStart[b]
							closeEnd, hasClose := spanEnd[blocks[closeIdx]]
							if hasOpen && hasClose && openStart >= 0 && closeEnd >= openStart {
								if len(inner) == 1 {
									spanStart[inner[0]] = openStart
									spanEnd[inner[0]] = closeEnd
								} else {
									spanStart[inner[0]] = openStart
									spanEnd[inner[0]] = -1
									for k := 1; k < len(inner)-1; k++ {
										spanStart[inner[k]] = -1
										spanEnd[inner[k]] = -1
									}
									spanStart[inner[len(inner)-1]] = -1
									spanEnd[inner[len(inner)-1]] = closeEnd
								}
							}
						}
						out = append(out, inner...)
						i = closeIdx
						continue
					}
				}
			}
		}
		out = append(out, b)
	}
	return out
}

// hasAdjacentNumberedItem finds an active ordered list without computing prior
// numbers. Nested list items and their contents may separate the two markers.
func hasAdjacentNumberedItem(blocks []*document.Block, indent int) bool {
	for i := len(blocks) - 1; i >= 0; i-- {
		b := blocks[i]
		if b.ListNesting() <= indent {
			return b.Kind == "numbered" && b.Indent == indent
		}
	}
	return false
}

// normalizeWrappedNumberedStarts clears redundant explicit Start numbers on
// ordered list items that were split into separate CommonMark lists solely
// because an aligned/background <div> wrapper interrupted the list run.
func normalizeWrappedNumberedStarts(blocks []*document.Block, wrapped map[*document.Block]bool) {
	if len(wrapped) == 0 {
		return
	}
	for i, b := range blocks {
		if b == nil || b.Kind != "numbered" || b.Start <= 1 {
			continue
		}
		prevNum, adj := document.PreviousListNumber(blocks, i)
		if !adj || prevNum <= 0 || b.Start != prevNum+1 {
			continue
		}
		splitByWrapper := wrapped[b]
		if !splitByWrapper {
			for k := i - 1; k >= 0; k-- {
				bk := blocks[k]
				if bk == nil {
					continue
				}
				if wrapped[bk] {
					splitByWrapper = true
					break
				}
				if bk.Kind == "numbered" && bk.Indent == b.Indent {
					break
				}
			}
		}
		if splitByWrapper {
			b.Start = 0
		}
	}
}

func importColumns(blocks []*document.Block, spanStart, spanEnd map[*document.Block]int, explicitLeft map[*document.Block]bool, text string, blockSpans map[*document.Block][2]int) []*document.Block {
	var out []*document.Block
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		if b.Kind != "raw" {
			out = append(out, b)
			continue
		}
		m := columnsOpenRe.FindStringSubmatch(b.Text())
		if m == nil {
			out = append(out, b)
			continue
		}
		cols, nextIdx, ok := parseColumnsGroup(blocks, i, m[1] != "", spanStart, spanEnd, explicitLeft, text, blockSpans)
		if !ok {
			out = append(out, b)
			continue
		}
		out = append(out, cols)
		i = nextIdx - 1
	}
	return out
}

func columnRatioStrings(b *document.Block) []string {
	n := len(b.Children)
	if n < 2 || len(b.Widths) != n {
		return nil
	}
	sum := float32(0)
	for _, w := range b.Widths {
		if w <= 0 {
			return nil
		}
		sum += w
	}
	equal := float32(1) / float32(n)
	custom := false
	for _, w := range b.Widths {
		if abs32(w/sum-equal) > 0.005 {
			custom = true
			break
		}
	}
	if !custom {
		return nil
	}
	out := make([]string, n)
	for i, w := range b.Widths {
		pct := w * 100 / sum
		s := fmt.Sprintf("%.1f", pct)
		out[i] = strings.TrimSuffix(s, ".0")
	}
	return out
}

func parseDataWidthsAttr(raw string, expected int) []float32 {
	if expected < 2 || raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) != expected {
		return nil
	}
	widths := make([]float32, expected)
	for i, part := range parts {
		val, err := strconv.ParseFloat(strings.TrimSpace(part), 32)
		if err != nil || val <= 0 || val > 10000 {
			return nil
		}
		widths[i] = float32(val)
	}
	return widths
}

func parseColumnsOpenWidths(tag string, expected int) []float32 {
	m := columnsWidthsRe.FindStringSubmatch(tag)
	if m == nil {
		return nil
	}
	return parseDataWidthsAttr(m[1], expected)
}

func parseColumnsGroup(blocks []*document.Block, start int, firstColOpened bool, spanStart, spanEnd map[*document.Block]int, explicitLeft map[*document.Block]bool, text string, blockSpans map[*document.Block][2]int) (*document.Block, int, bool) {
	var columns []*document.Block
	var cur []*document.Block
	inCol := firstColOpened
	nestedDivs := 0

	finishCol := func() {
		inner := importDetails(cur, spanStart, spanEnd, text, blockSpans)
		colWrapped := make(map[*document.Block]bool)
		inner = importAlignedWrappers(inner, spanStart, spanEnd, explicitLeft, colWrapped)
		normalizeWrappedNumberedStarts(inner, colWrapped)
		inner = insertBlankParagraphsBetween(inner, spanStart, spanEnd, text, 0, blockSpans)
		if len(inner) == 0 {
			inner = []*document.Block{document.NewBlock("paragraph", "")}
		}
		columns = append(columns, &document.Block{
			ID:       document.NewID(),
			Kind:     "column",
			Children: inner,
		})
		cur = nil
		inCol = false
		nestedDivs = 0
	}

	for j := start + 1; j < len(blocks); j++ {
		b := blocks[j]
		if b.Kind == "raw" {
			txt := b.Text()
			if inCol && nestedDivs > 0 {
				if divCloseRe.MatchString(txt) {
					nestedDivs--
					cur = append(cur, b)
					continue
				}
				if divDoubleCloseRe.MatchString(txt) {
					if nestedDivs == 1 {
						nestedDivs = 0
						cur = append(cur, document.NewBlock("raw", "</div>"))
						finishCol()
						continue
					}
					nestedDivs -= 2
					cur = append(cur, b)
					continue
				}
				nestedDivs = max(0, nestedDivs+divTagDelta(txt))
				cur = append(cur, b)
				continue
			}
			if inCol && divDoubleCloseRe.MatchString(txt) {
				finishCol()
				if len(columns) >= 2 && len(columns) <= 5 {
					res := &document.Block{
						ID:       document.NewID(),
						Kind:     "columns",
						Widths:   parseColumnsOpenWidths(blocks[start].Text(), len(columns)),
						Children: columns,
					}
					if spanStart != nil {
						spanStart[res] = spanStart[blocks[start]]
						spanEnd[res] = spanEnd[b]
					}
					if blockSpans != nil {
						if s0, ok0 := blockSpans[blocks[start]]; ok0 {
							e1 := s0[1]
							if s1, ok1 := blockSpans[b]; ok1 && s1[1] >= s0[0] {
								e1 = s1[1]
							}
							blockSpans[res] = [2]int{s0[0], e1}
						}
					}
					return res, j + 1, true
				}
				return nil, 0, false
			}
			if inCol && divNextColumnRe.MatchString(txt) {
				finishCol()
				inCol = true
				continue
			}
			if !inCol && (columnOpenRe.MatchString(txt) || divOpenGenericRe.MatchString(txt)) {
				inCol = true
				continue
			}
			if divCloseRe.MatchString(txt) {
				if inCol {
					finishCol()
					continue
				}
				if len(columns) >= 2 && len(columns) <= 5 {
					res := &document.Block{
						ID:       document.NewID(),
						Kind:     "columns",
						Widths:   parseColumnsOpenWidths(blocks[start].Text(), len(columns)),
						Children: columns,
					}
					if spanStart != nil {
						spanStart[res] = spanStart[blocks[start]]
						spanEnd[res] = spanEnd[b]
					}
					if blockSpans != nil {
						if s0, ok0 := blockSpans[blocks[start]]; ok0 {
							e1 := s0[1]
							if s1, ok1 := blockSpans[b]; ok1 && s1[1] >= s0[0] {
								e1 = s1[1]
							}
							blockSpans[res] = [2]int{s0[0], e1}
						}
					}
					return res, j + 1, true
				}
				return nil, 0, false
			}
			if inCol {
				if d := divTagDelta(txt); d > 0 {
					nestedDivs += d
				}
			}
		}
		if !inCol {
			return nil, 0, false
		}
		cur = append(cur, b)
	}
	return nil, 0, false
}

// importDatabaseViews collapses balanced amphibious database embed fences
// ("<!-- arcmd-db:view ... -->" ... "<!-- /arcmd-db:view -->") into a single
// raw block while preserving its original source span.
func importDatabaseViews(blocks []*document.Block, spanStart, spanEnd map[*document.Block]int, blockSpans map[*document.Block][2]int) []*document.Block {
	var out []*document.Block
	for i := 0; i < len(blocks); {
		b := blocks[i]
		if b != nil && b.Kind == "raw" {
			if spec, ok := parseDatabaseOpenComment(b.Text()); ok {
				closeIdx := -1
				for k := i + 1; k < len(blocks); k++ {
					bk := blocks[k]
					if bk != nil && bk.Kind == "raw" {
						if isDatabaseOpenComment(bk.Text()) {
							break
						}
						if isDatabaseCloseComment(bk.Text()) {
							closeIdx = k
							break
						}
					}
				}
				if closeIdx >= 0 {
					snapMD := ""
					if closeIdx > i+1 {
						snapMD = strings.TrimSpace(renderMarkdownBlockList(blocks[i+1 : closeIdx]))
					}
					merged := document.NewBlock("raw", FormatDatabaseEmbed(spec, snapMD))
					merged.Indent = b.Indent
					if spanStart != nil {
						spanStart[merged] = spanStart[b]
						spanEnd[merged] = spanEnd[blocks[closeIdx]]
					}
					if blockSpans != nil {
						if s0, ok0 := blockSpans[b]; ok0 {
							e1 := s0[1]
							if s1, ok1 := blockSpans[blocks[closeIdx]]; ok1 && s1[1] >= s0[0] {
								e1 = s1[1]
							}
							blockSpans[merged] = [2]int{s0[0], e1}
						}
					}
					out = append(out, merged)
					i = closeIdx + 1
					continue
				}
			}
		}
		out = append(out, b)
		i++
	}
	return out
}

// importDetails turns HTML disclosures, kept as raw blocks, into toggles:
// what is between <details><summary>…</summary> and </details> becomes
// the toggle's content, indented under it. Unbalanced ones stay raw.
func importDetails(blocks []*document.Block, spanStart, spanEnd map[*document.Block]int, text string, blockSpans map[*document.Block][2]int) []*document.Block {
	type openToggle struct {
		block        *document.Block
		openB        *document.Block
		lastChildEnd int
		inWrapper    int
	}
	var out []*document.Block
	var open []openToggle
	maybeInsertToggleBlanks := func(top *openToggle, nextStart int, depth int) {
		if spanStart == nil || top.inWrapper > 0 || top.lastChildEnd < 0 || nextStart < top.lastChildEnd || nextStart > len(text) {
			return
		}
		gap := text[top.lastChildEnd:nextStart]
		if nl, ok := countWhitespaceNewlines(gap); ok && nl >= 3 {
			count := clampBlankCount(nl - 2)
			var blankOffs []int
			if blockSpans != nil {
				blankOffs = blankLineByteOffsets(text, top.lastChildEnd, nextStart, 2, count)
			}
			for bi := range count {
				p := document.NewBlock("paragraph", "")
				p.Indent = min(12, depth)
				out = append(out, p)
				if bi < len(blankOffs) {
					blockSpans[p] = [2]int{blankOffs[bi], blankOffs[bi]}
				}
			}
		}
	}
	for _, b := range blocks {
		if b.Kind == "raw" {
			if m := detailsOpen.FindStringSubmatch(b.Text()); m != nil {
				if node, ok := isHTMLOpenTag(m[1], atom.Details); ok {
					if len(open) > 0 && spanStart != nil {
						if s, ok := spanStart[b]; ok && s >= 0 {
							maybeInsertToggleBlanks(&open[len(open)-1], s, len(open))
						}
					}
					t := document.NewBlock("toggle", "")
					t.Runs, t.Comments = parseInlineHTMLFragment(strings.TrimSpace(m[2]))
					t.Indent = len(open)
					isOpen := false
					for _, a := range node.Attr {
						if strings.EqualFold(a.Key, "open") {
							isOpen = true
							break
						}
					}
					t.Folded = !isOpen
					t.Background = parseBlockBackground(node)
					openEnd := -1
					if spanStart != nil {
						openEnd = trimmedSpanEnd(text, spanStart[b], spanEnd[b])
						spanStart[t] = spanStart[b]
						spanEnd[t] = -1
					}
					if blockSpans != nil {
						if sp, ok := blockSpans[b]; ok {
							blockSpans[t] = sp
						}
					}
					out = append(out, t)
					open = append(open, openToggle{block: t, openB: b, lastChildEnd: openEnd})
					continue
				}
			}
			if detailsClose.MatchString(b.Text()) && len(open) > 0 {
				if spanStart != nil {
					if s, ok := spanStart[b]; ok && s >= 0 {
						maybeInsertToggleBlanks(&open[len(open)-1], s, len(open))
					}
				}
				top := open[len(open)-1]
				open = open[:len(open)-1]
				if spanEnd != nil {
					spanEnd[top.block] = spanEnd[b]
					if len(open) > 0 {
						open[len(open)-1].lastChildEnd = trimmedSpanEnd(text, spanStart[b], spanEnd[b])
					}
				}
				continue
			}
		}
		if len(open) > 0 {
			top := &open[len(open)-1]
			if spanStart != nil {
				s, hasStart := spanStart[b]
				if hasStart && s >= 0 {
					maybeInsertToggleBlanks(top, s, len(open))
				}
				if b.Kind == "raw" {
					txt := b.Text()
					if _, _, _, _, isOpenWrap := parseAlignedWrapperOpen(txt); isOpenWrap {
						top.inWrapper++
					} else if top.inWrapper > 0 && (divCloseRe.MatchString(txt) || centerCloseRe.MatchString(txt)) {
						top.inWrapper--
					}
				}
				if e, hasEnd := spanEnd[b]; hasEnd && e >= 0 {
					top.lastChildEnd = trimmedSpanEnd(text, s, e)
				} else {
					top.lastChildEnd = -1
				}
			}
			b.Indent = min(12, b.Indent+len(open))
		}
		out = append(out, b)
	}
	return out
}

// stripTags drops HTML tags from a summary's text.
func stripTags(s string) string {
	return regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s, "")
}

func sameDocumentSemantics(a, b *document.Document) bool {
	if a.Icon != b.Icon || a.Cover != b.Cover || a.CoverY != b.CoverY ||
		a.Goal != b.Goal || a.HeadingNumbering != b.HeadingNumbering || a.ListNumbering != b.ListNumbering ||
		a.Frontmatter != b.Frontmatter {
		return false
	}
	return sameBlockSliceSemantics(a.Blocks, b.Blocks)
}

func sameBlockSliceSemantics(a, b []*document.Block) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameBlockSemantics(a[i], b[i]) {
			return false
		}
	}
	return true
}

func normBlockAlignForCompare(kind, align string) string {
	if kind == "image" {
		if align == "left" || align == "center" || align == "right" {
			return align
		}
		return ""
	}
	return normCellAlign(align)
}

func sameBlockSemantics(a, b *document.Block) bool {
	if a.Kind != b.Kind || a.Level != b.Level || a.Indent != b.Indent || a.Start != b.Start ||
		a.Checked != b.Checked || a.Language != b.Language || a.URL != b.URL ||
		normBlockAlignForCompare(a.Kind, a.Align) != normBlockAlignForCompare(b.Kind, b.Align) ||
		normCellVAlign(a.VAlign) != normCellVAlign(b.VAlign) ||
		a.Color != b.Color || a.Emoji != b.Emoji ||
		a.Background != b.Background || a.ColSpan != b.ColSpan || a.RowSpan != b.RowSpan ||
		a.ImageWidth != b.ImageWidth || a.ImageHeight != b.ImageHeight || a.NoteLabel != b.NoteLabel {
		return false
	}
	if a.Kind == "toggle" && a.Folded != b.Folded {
		return false
	}
	if !slices.Equal(a.Widths, b.Widths) {
		return false
	}
	if !sameRunsSemantics(a.Runs, b.Runs) {
		return false
	}
	if !slices.Equal(a.Comments, b.Comments) {
		return false
	}
	return sameBlockSliceSemantics(a.Children, b.Children)
}

func sameRunsSemantics(a, b []document.Run) bool {
	if slices.Equal(a, b) {
		return true
	}
	ca, cb := normalizeRunsForCompare(a), normalizeRunsForCompare(b)
	return slices.Equal(ca, cb)
}

func fnvMixByte(h uint64, b byte) uint64 {
	return (h ^ uint64(b)) * 1099511628211
}

func fnvMixUint32(h uint64, v uint32) uint64 {
	h = fnvMixByte(h, byte(v))
	h = fnvMixByte(h, byte(v>>8))
	h = fnvMixByte(h, byte(v>>16))
	return fnvMixByte(h, byte(v>>24))
}

func fnvMixUint64(h uint64, v uint64) uint64 {
	h = fnvMixUint32(h, uint32(v))
	return fnvMixUint32(h, uint32(v>>32))
}

func fnvMixString(h uint64, s string) uint64 {
	h = fnvMixUint64(h, uint64(len(s)))
	for i := 0; i < len(s); i++ {
		h = fnvMixByte(h, s[i])
	}
	return h
}

func fnvMixStyle(h uint64, st document.Style) uint64 {
	var flags byte
	if st.NoMath {
		flags |= 1
	}
	if st.Bold {
		flags |= 2
	}
	if st.Italic {
		flags |= 4
	}
	if st.Underline {
		flags |= 8
	}
	if st.Strike {
		flags |= 16
	}
	if st.Code {
		flags |= 32
	}
	if st.Kbd {
		flags |= 64
	}
	h = fnvMixByte(h, flags)
	h = fnvMixString(h, st.Script)
	h = fnvMixString(h, st.Link)
	h = fnvMixString(h, st.Color)
	h = fnvMixString(h, st.Highlight)
	h = fnvMixString(h, st.Annotation)
	return fnvMixString(h, st.AnnotationColor)
}

// blockSemanticHash computes a canonical 64-bit hash guaranteed to be equal
// whenever sameBlockSemantics(a, b) returns true.
func blockSemanticHash(b *document.Block) uint64 {
	h := uint64(14695981039346656037)
	h = fnvMixString(h, b.Kind)
	h = fnvMixUint64(h, uint64(b.Level))
	h = fnvMixUint64(h, uint64(b.Indent))
	h = fnvMixUint64(h, uint64(b.Start))
	if b.Checked {
		h = fnvMixByte(h, 1)
	} else {
		h = fnvMixByte(h, 0)
	}
	h = fnvMixString(h, b.Language)
	h = fnvMixString(h, b.URL)
	h = fnvMixString(h, normBlockAlignForCompare(b.Kind, b.Align))
	h = fnvMixString(h, normCellVAlign(b.VAlign))
	h = fnvMixString(h, b.Color)
	h = fnvMixString(h, b.Emoji)
	h = fnvMixString(h, b.Background)
	h = fnvMixUint64(h, uint64(b.ColSpan))
	h = fnvMixUint64(h, uint64(b.RowSpan))
	imgW := b.ImageWidth
	if imgW == 0 {
		imgW = 0
	}
	h = fnvMixUint32(h, math.Float32bits(imgW))
	imgH := b.ImageHeight
	if imgH == 0 {
		imgH = 0
	}
	h = fnvMixUint32(h, math.Float32bits(imgH))
	h = fnvMixString(h, b.NoteLabel)
	if b.Kind == "toggle" && b.Folded {
		h = fnvMixByte(h, 1)
	} else {
		h = fnvMixByte(h, 0)
	}
	h = fnvMixUint64(h, uint64(len(b.Widths)))
	for _, w := range b.Widths {
		if w == 0 {
			w = 0
		}
		h = fnvMixUint32(h, math.Float32bits(w))
	}
	h = hashNormalizedRuns(h, b.Runs)
	h = fnvMixUint64(h, uint64(len(b.Comments)))
	for _, c := range b.Comments {
		h = fnvMixUint64(h, uint64(c.Offset))
		h = fnvMixString(h, c.Text)
	}
	h = fnvMixUint64(h, uint64(len(b.Children)))
	for _, child := range b.Children {
		h = fnvMixUint64(h, blockSemanticHash(child))
	}
	return h
}

func fnvMixInlineImage(h uint64, img document.InlineImage) uint64 {
	h = fnvMixString(h, img.URL)
	h = fnvMixString(h, img.Alt)
	w := img.Width
	if w == 0 {
		w = 0
	}
	h = fnvMixUint32(h, math.Float32bits(w))
	ht := img.Height
	if ht == 0 {
		ht = 0
	}
	return fnvMixUint32(h, math.Float32bits(ht))
}

func hashNormalizedRuns(h uint64, rs []document.Run) uint64 {
	hasCur := false
	var curStyle document.Style
	emit := func(txt string, st document.Style) {
		if txt == "" {
			return
		}
		if !hasCur || curStyle != st {
			h = fnvMixByte(h, 0xff)
			h = fnvMixStyle(h, st)
			hasCur = true
			curStyle = st
		}
		for i := 0; i < len(txt); i++ {
			h = fnvMixByte(h, txt[i])
		}
	}
	for i := range rs {
		r := &rs[i]
		if !r.Image.IsZero() {
			hasCur = false
			h = fnvMixByte(h, 0xfd)
			h = fnvMixStyle(h, r.Style)
			h = fnvMixInlineImage(h, r.Image)
			h = fnvMixString(h, r.Text)
			continue
		}
		if !r.Style.NoMath {
			emit(r.Text, r.Style)
			continue
		}
		plain := r.Style
		plain.NoMath = false
		pos := 0
		for j := 0; j < len(r.Text); j++ {
			if r.Text[j] == '$' {
				emit(r.Text[pos:j], plain)
				emit("$", r.Style)
				pos = j + 1
			}
		}
		emit(r.Text[pos:], plain)
	}
	return fnvMixByte(h, 0xfe)
}

func extendSetextUnderline(text string, end int) int {
	if end >= len(text) {
		return end
	}
	rest := text[end:]
	if strings.HasPrefix(rest, "\r\n") {
		rest = rest[2:]
		end += 2
	} else if strings.HasPrefix(rest, "\n") {
		rest = rest[1:]
		end++
	}
	nl := strings.IndexByte(rest, '\n')
	line := rest
	lineLen := len(rest)
	if nl >= 0 {
		line = rest[:nl]
		lineLen = nl + 1
	}
	trimmed := strings.TrimSpace(line)
	if trimmed != "" && (strings.Trim(trimmed, "=") == "" || strings.Trim(trimmed, "-") == "") {
		return end + lineLen
	}
	return end
}

func resolveContainerSpanEnd(parsed *parser.Document, index int, endOff int) (int, bool) {
	node := parsed.Block(index)
	for dIdx := index + 1; dIdx < node.Next; dIdx++ {
		desc := parsed.Block(dIdx)
		if desc.Open && (desc.Kind == parser.MathBlock || (desc.Kind == parser.CodeBlock && desc.Fenced)) {
			return 0, false
		}
		endOff = max(endOff, desc.End)
	}
	return endOff, true
}

func normalizeRunsForCompare(rs []document.Run) []document.Run {
	var out []document.Run
	emit := func(txt string, st document.Style) {
		if txt == "" {
			return
		}
		if len(out) > 0 && out[len(out)-1].Image.IsZero() && out[len(out)-1].Style == st {
			out[len(out)-1].Text += txt
		} else {
			out = append(out, document.Run{Text: txt, Style: st})
		}
	}
	for _, r := range rs {
		if !r.Image.IsZero() {
			out = append(out, r)
			continue
		}
		if !r.Style.NoMath {
			emit(r.Text, r.Style)
			continue
		}
		// NoMath only changes how literal '$' characters are interpreted.
		plain := r.Style
		plain.NoMath = false
		pos := 0
		for i := 0; i < len(r.Text); i++ {
			if r.Text[i] == '$' {
				emit(r.Text[pos:i], plain)
				emit("$", r.Style)
				pos = i + 1
			}
		}
		emit(r.Text[pos:], plain)
	}
	return out
}

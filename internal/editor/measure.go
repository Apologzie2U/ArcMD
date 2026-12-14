package editor

import (
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type uiTextCacheKey struct {
	text     string
	family   string
	features string
	size     float32
	weight   int
	italic   bool
}

type cachedCodeLines struct {
	stamp  runsStamp
	starts []int
}

func (e *Editor) codeFamily() string {
	if e.codeFontFamily != "" {
		return e.codeFontFamily
	}
	return "monospace"
}

func (e *Editor) cachedTextLayout(text string, font textlayout.Font) *textlayout.TextLayout {
	key := uiTextCacheKey{
		text:     text,
		family:   font.Family,
		features: font.Features,
		size:     font.Size,
		weight:   font.Weight,
		italic:   font.Italic,
	}
	if e.uiTextCache == nil {
		e.uiTextCache = make(map[uiTextCacheKey]*textlayout.TextLayout, 64)
	} else if tl, ok := e.uiTextCache[key]; ok {
		return tl
	} else if len(e.uiTextCache) >= 512 {
		clear(e.uiTextCache)
	}
	tl := textlayout.ShapeText(text, font.Style(), 0)
	e.uiTextCache[key] = tl
	return tl
}

func (e *Editor) codeBlockLineStarts(b *document.Block) []int {
	if b == nil {
		return nil
	}
	stamp := makeRunsStamp(b.Runs)
	if e.codeLineStarts == nil {
		e.codeLineStarts = make(map[string]cachedCodeLines, 32)
	} else if cached, ok := e.codeLineStarts[b.ID]; ok && cached.stamp == stamp {
		return cached.starts
	} else if len(e.codeLineStarts) >= 256 {
		clear(e.codeLineStarts)
	}
	text := b.Text()
	starts := make([]int, 1, 16)
	starts[0] = 0
	pos := 0
	at := 0
	for {
		nl := strings.IndexByte(text[pos:], '\n')
		if nl < 0 {
			break
		}
		line := text[pos : pos+nl]
		at += document.Len(line) + 1
		starts = append(starts, at)
		pos += nl + 1
	}
	e.codeLineStarts[b.ID] = cachedCodeLines{stamp: stamp, starts: starts}
	return starts
}

// measureSpan uses the same theme defaults as Painter.RichText.
func measureSpan(p *ui.Painter, span ui.Span) (float32, float32) {
	t := p.Theme()
	l := ui.ShapeRichText([]ui.Span{span}, style.Of(style.Font(t.Font), style.FontSize(t.FontSize)), 0)
	return l.Width, l.Height
}

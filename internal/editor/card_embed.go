package editor

import (
	"fmt"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cardKindLabel(kind string) string {
	switch kind {
	case "quote":
		return i18n.T("摘录")
	case "image":
		return i18n.T("图片")
	case "mixed":
		return i18n.T("图文")
	case "link":
		return i18n.T("链接")
	default:
		return i18n.T("文字")
	}
}

func cardKindTint(kind string, theme *ui.Theme) s.Color {
	switch kind {
	case "quote":
		return theme.Accent
	case "image":
		return s.RGB(217, 119, 6)
	case "mixed":
		return s.RGB(13, 148, 136)
	case "link":
		return s.RGB(37, 99, 235)
	default:
		return s.RGB(99, 102, 241)
	}
}

// CardSelectionMarkdown returns the selected Markdown (or the block at the caret)
// and the block that the card's source link should reveal.
func (e *Editor) CardSelectionMarkdown() (string, string) {
	e.sync()
	leaf := e.Engine.LeafAt(min(e.Anchor, e.Caret))
	if leaf.Block == nil {
		return "", ""
	}
	blocks := []*document.Block{leaf.Block}
	sourceID := leaf.Block.ID
	switch {
	case len(e.blocks.ids) > 0:
		blocks = e.Engine.BlocksFragment(e.BlockSelection()).Blocks
		sourceID = e.blocks.ids[0]
	case e.Anchor != e.Caret:
		blocks = e.Engine.Fragment().Blocks
		if id, _, ok := e.cellRange(); ok {
			sourceID = id
		}
	}
	// Export the fragment's blocks only. Selecting the whole page must not
	// copy its frontmatter, cover or other page metadata into the card.
	return renderMarkdownBlockList(blocks), sourceID
}

func (e *Editor) paintCardEmbed(painter *ui.Painter, box ui.Rect, r row, card *CardEmbedMeta, deltaY float32, theme *ui.Theme) bool {
	const (
		radius  = float32(12)
		headerH = float32(40)
		footerH = float32(32)
	)
	tint := cardKindTint(card.Kind, theme)
	cardBg := theme.Background
	if e.page.CodeCard.HeaderFill.A > 0 {
		cardBg = theme.Background.Mix(e.page.CodeCard.HeaderFill, 0.25)
	}
	painter.Fill(box, cardBg, radius)
	painter.Clip(box, radius, func() {
		// Subtle tinted header wash.
		painter.Fill(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: headerH}, tint.Alpha(0.06), 0)
		painter.Line(box.X, box.Y+headerH-0.5, box.X+box.W, box.Y+headerH-0.5, 1, e.page.CodeBorder)

		// Quote cards get a crisp left accent stripe.
		if card.Kind == "quote" {
			painter.Fill(ui.Rect{X: box.X, Y: box.Y, W: 3.5, H: box.H}, tint.Alpha(0.75), 0)
		}

		// Kind badge pill in header.
		badgeText := cardKindLabel(card.Kind)
		badgeLayout := textlayout.ShapeText(badgeText, s.Of(s.Font("system-ui"), s.FontSize(11), s.FontWeight(s.Semibold)), 80)
		bw, bh := badgeLayout.Size()
		badgeRect := ui.Rect{X: box.X + 14, Y: box.Y + (headerH-20)/2, W: bw + 14, H: 20}
		painter.Fill(badgeRect, tint.Alpha(0.14), 6)
		badgeLayout.Draw(painter, badgeRect.X+7, badgeRect.Y+(20-bh)/2, tint)

		// Card title.
		titleX := badgeRect.X + badgeRect.W + 10
		actionReserve := float32(180)
		if e.ReadOnly {
			actionReserve = 76
		}
		titleMaxW := max(40, box.W-(titleX-box.X)-actionReserve)
		titleStr := strings.TrimSpace(card.Title)
		if titleStr == "" {
			titleStr = r.leaf.Block.URL
		}
		titleLayout := textlayout.ShapeText(titleStr, s.Of(s.Font("system-ui"), s.FontSize(13.5), s.FontWeight(s.Semibold)), titleMaxW)
		_, th := titleLayout.Size()
		titleLayout.Draw(painter, titleX, box.Y+(headerH-th)/2, theme.Text)

		// Body content via live child editor.
		if r.noteSection.err != "" {
			msg := textlayout.ShapeText(r.noteSection.err, s.Of(s.Font("system-ui"), s.FontSize(13)), max(20, box.W-28))
			msg.Draw(painter, box.X+14, box.Y+headerH+10, theme.TextMuted)
		} else if child := r.noteSection.editor; child != nil {
			contentTop := r.rect.Y + deltaY + headerH
			child.Scroll.SetY(min(child.contentEnd, max(0, e.Scroll.Y()-contentTop)))
			child.viewport = max(0, min(child.contentEnd, e.Scroll.Y()+e.viewport-contentTop)-child.Scroll.Y())
			child.paint(painter, ui.Rect{X: box.X + 2, Y: box.Y + headerH + 2, W: max(40, box.W-4), H: child.contentEnd}, theme, false)
		}

		// Optional source attribution footer.
		if card.HasSource {
			fy := box.Y + box.H - footerH
			painter.Fill(ui.Rect{X: box.X, Y: fy, W: box.W, H: footerH}, theme.Text.Alpha(0.025), 0)
			painter.Line(box.X, fy+0.5, box.X+box.W, fy+0.5, 1, e.page.CodeBorder)
			srcStr := i18n.T("来源：") + card.SourceLabel
			srcLayout := textlayout.ShapeText(srcStr, s.Of(s.Font("system-ui"), s.FontSize(11.5)), max(40, box.W-28))
			_, sh := srcLayout.Size()
			srcLayout.Draw(painter, box.X+14, fy+(footerH-sh)/2, theme.Accent)
		}
	})
	painter.Border(box, e.page.CodeBorder, 1, radius)
	return true
}

func (e *Editor) cardEmbedControls(id, ref string, box ui.Rect, card *CardEmbedMeta) {
	const (
		headerH = float32(40)
		footerH = float32(32)
	)
	cardBoxH := box.H - 8
	rightX := box.X + box.W - 8

	addBtn := func(key, label, tip string, w float32, onClick func()) {
		if onClick == nil || rightX-w < box.X+120 {
			return
		}
		rightX -= w
		btn := ui.ButtonBase().Key(key).
			Style(s.Position(s.Absolute), s.Left(rightX), s.Top(box.Y+7), s.Width(w), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
			Label(label).Tooltip(tip)
		btn.Style(s.Hover(s.Background(e.page.Hover)))
		btn.Children(func() {
			ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		btn.OnClick(onClick)
		rightX -= 4
	}

	if e.revealCardEmbed != nil {
		addBtn("card-lib:"+id, i18n.T("卡片库"), i18n.T("在卡片库中查看"), 52, func() {
			e.revealCardEmbed(ref)
		})
	}
	if !e.ReadOnly && e.convertCardEmbed != nil {
		addBtn("card-plain:"+id, i18n.T("转正文"), i18n.T("转为普通内容，与卡片解除联动"), 52, func() {
			e.convertCardEmbed(id, ref)
		})
	}
	if e.editCardEmbed != nil {
		addBtn("card-edit:"+id, i18n.T("编辑"), i18n.T("编辑知识卡片"), 44, func() {
			e.editCardEmbed(ref)
		})
	}

	if card.HasSource && e.openCardSource != nil {
		srcBtn := ui.ButtonBase().Key("card-src:"+id).
			Style(s.Position(s.Absolute), s.Left(box.X), s.Top(box.Y+cardBoxH-footerH), s.Width(box.W), s.Height(footerH), s.Cursor(s.CursorPointer)).
			Label(i18n.T("打开卡片出处") + " " + card.SourceLabel).Tooltip(i18n.T("打开出处并定位"))
		srcBtn.OnClick(func() {
			e.openCardSource(ref)
		})
	}
}

// InsertCardEmbed inserts a live knowledge card embed block at the caret as
// one undoable editing step.
func (e *Editor) InsertCardEmbed(ref string) {
	if e.ReadOnly || strings.TrimSpace(ref) == "" {
		return
	}
	ref = strings.TrimSpace(ref)
	e.Engine.Edit(func() {
		leaf := e.Engine.LeafAt(e.Caret)
		if leaf.Block != nil && leaf.Block.Kind == "paragraph" && strings.TrimSpace(leaf.Block.Text()) == "" {
			leaf.Block.Kind = "image"
			leaf.Block.URL = ref
			leaf.Block.Runs = nil
			p := document.NewBlock("paragraph", "")
			e.Engine.Insert(p)
		} else {
			img := document.NewBlock("image", "")
			img.URL = ref
			e.Engine.Insert(img)
			p := document.NewBlock("paragraph", "")
			e.Engine.Insert(p)
		}
	})
	e.sync()
	e.ready = false
	e.reveal = true
	e.RequestFocus = true
}

// InsertMarkdownBlocks parses md and inserts its top-level blocks at the caret
// as a single undoable editing step.
func (e *Editor) InsertMarkdownBlocks(md string) {
	if e.ReadOnly {
		return
	}
	parsed := ImportMarkdown(md)
	if parsed == nil || len(parsed.Blocks) == 0 {
		return
	}
	e.Engine.Edit(func() {
		idx := -1
		cur := e.Engine.LeafAt(e.Caret)
		for i, b := range e.Doc.Blocks {
			if b != nil && b.ID == cur.Owner {
				idx = i
				break
			}
		}
		if idx < 0 {
			idx = len(e.Doc.Blocks) - 1
		}
		replaceEmpty := idx >= 0 && idx < len(e.Doc.Blocks) &&
			e.Doc.Blocks[idx].Kind == "paragraph" && strings.TrimSpace(e.Doc.Blocks[idx].Text()) == ""
		inserted := make([]*document.Block, 0, len(parsed.Blocks))
		for _, b := range parsed.Blocks {
			inserted = append(inserted, b.Clone())
		}
		next := make([]*document.Block, 0, len(e.Doc.Blocks)+len(inserted))
		if replaceEmpty {
			next = append(next, e.Doc.Blocks[:idx]...)
			next = append(next, inserted...)
			next = append(next, e.Doc.Blocks[idx+1:]...)
		} else {
			next = append(next, e.Doc.Blocks[:idx+1]...)
			next = append(next, inserted...)
			next = append(next, e.Doc.Blocks[idx+1:]...)
		}
		e.Doc.Blocks = next
		if len(inserted) > 0 {
			e.FocusBlock(inserted[len(inserted)-1].ID)
		}
	})
	e.sync()
	e.ready = false
	e.reveal = true
	e.RequestFocus = true
}

// ReplaceBlockWithMarkdown replaces the top-level block with blockID by the
// parsed Markdown blocks in md as a single undoable step (used when converting
// a live card embed into plain editable content).
func (e *Editor) ReplaceBlockWithMarkdown(blockID, md string) bool {
	if e.ReadOnly || blockID == "" {
		return false
	}
	parsed := ImportMarkdown(md)
	if parsed == nil || len(parsed.Blocks) == 0 {
		return false
	}
	idx := -1
	for i, b := range e.Doc.Blocks {
		if b != nil && b.ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	e.Engine.Edit(func() {
		inserted := make([]*document.Block, 0, len(parsed.Blocks))
		for _, b := range parsed.Blocks {
			inserted = append(inserted, b.Clone())
		}
		next := make([]*document.Block, 0, len(e.Doc.Blocks)-1+len(inserted))
		next = append(next, e.Doc.Blocks[:idx]...)
		next = append(next, inserted...)
		next = append(next, e.Doc.Blocks[idx+1:]...)
		e.Doc.Blocks = next
		if len(inserted) > 0 {
			e.FocusBlock(inserted[0].ID)
		}
	})
	e.sync()
	e.ready = false
	e.reveal = true
	e.RequestFocus = true
	return true
}

func (e *Editor) hasRelatedCards() bool {
	return e.relatedCards != nil && len(e.relatedCards()) > 0
}

// relatedCardsSection renders the "卡片 · N" section at the bottom of a
// document's TOC outline when knowledge cards reference this document as their
// source.
func (e *Editor) relatedCardsSection() {
	if e.relatedCards == nil {
		return
	}
	items := e.relatedCards()
	if len(items) == 0 {
		return
	}
	ui.Column().Key("outline-related-cards").Style(s.MarginTop(12), s.Gap(4)).Children(func() {
		ui.Box().Style(s.Height(1), s.Background(s.Palette.Border.Alpha(0.6)), s.MarginBottom(6))
		ui.Row().Style(s.Align(s.Center), s.Gap(5), s.Padding(0, 8, 2, 8)).Children(func() {
			ui.Icon(iconLayers).Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
			ui.Text(fmt.Sprintf("%s · %d", i18n.T("卡片"), len(items))).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
		})
		for _, item := range items {
			item := item
			row := ui.Column().Key("outline-card:"+item.key()).
				Style(s.Padding(6, 8), s.Radius(6), s.Gap(2), s.Cursor(s.CursorPointer)).
				Style(s.Hover(s.Background(s.Palette.Text.Alpha(0.05)))).
				Label(item.Title).Tooltip(item.Title).KeepFocus()
			row.Children(func() {
				ui.Text(item.Title).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text.Alpha(0.84)), s.SingleLine(true))
				if item.Excerpt != "" {
					ui.Text(item.Excerpt).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
				}
			})
			row.OnClick(func() {
				if e.openRelatedCard != nil {
					e.openRelatedCard(item)
				}
			})
		}
	})
}

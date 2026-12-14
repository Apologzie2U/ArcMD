package editor

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type frontmatterLayoutKey struct {
	visible, collapsed, editing, hide bool
	draft                             string
}

func (e *Editor) frontmatterLayoutState(o Options) frontmatterLayoutKey {
	k := frontmatterLayoutKey{
		visible:   e.frontmatterVisible(o),
		collapsed: e.header.fmCollapsed,
		editing:   e.header.fmEditing,
		hide:      o.HideFrontmatter,
	}
	if e.header.fmEditing {
		k.draft = e.header.fmDraft
	}
	return k
}

func (e *Editor) frontmatterVisible(o Options) bool {
	return !e.printing && !o.HideFrontmatter && (strings.TrimSpace(e.Doc.Frontmatter) != "" || e.header.fmEditing)
}

func (e *Editor) layoutFrontmatter(o Options, y float32) float32 {
	h := &e.header
	h.fmRect = ui.Rect{}
	h.fmLayout = nil
	h.fmBarH = 0
	h.fmBodyY = 0
	if !e.frontmatterVisible(o) {
		return y
	}
	z := e.zoomFactor()
	x := e.padding
	w := e.bodyWidth()
	barH := 30 * z
	padX := 14 * z
	padTop := 10 * z
	padBot := 12 * z
	font := textlayout.Font{Family: e.codeFamily(), Size: 13 * z, LineHeight: 1.55}
	wrapW := max(60, w-2*padX)

	var totalH float32
	switch {
	case h.fmEditing:
		draft := strings.ReplaceAll(h.fmDraft, "\t", "    ")
		if draft == "" {
			draft = " "
		}

		tl := textlayout.ShapeRichText([]ui.Span{{Text: draft}}, font.Style(), wrapW)
		_, th := tl.Size()
		bodyH := min(360*z, max(88*z, float32(math.Ceil(float64(th)))+padTop+padBot))
		totalH = barH + bodyH
	case h.fmCollapsed:
		totalH = barH
	default:
		src := strings.ReplaceAll(strings.TrimRight(e.Doc.Frontmatter, "\r\n"), "\t", "    ")
		spans := codeSpansFor("", "yaml", src, e.page, nil)
		tl := textlayout.ShapeRichText(spans, font.Style(), wrapW)
		_, th := tl.Size()
		h.fmLayout = tl
		totalH = barH + padTop + float32(math.Ceil(float64(th))) + padBot
	}

	h.fmBarH = barH
	h.fmBodyY = barH + padTop
	h.fmRect = ui.Rect{X: x, Y: y, W: w, H: totalH}
	return y + totalH + 20*z
}

func (e *Editor) paintFrontmatter(p *ui.Painter, bounds ui.Rect) {
	h := &e.header
	if h.fmRect.H <= 0 || e.printing {
		return
	}
	if e.viewport > 0 && (h.fmRect.Y+h.fmRect.H < e.Scroll.Y() || h.fmRect.Y > e.Scroll.Y()+e.viewport) {
		return
	}
	z := e.zoomFactor()
	r := h.fmRect
	r.X += bounds.X
	r.Y += bounds.Y
	rad := 8 * z

	p.Fill(r, e.page.CodeFill, rad)
	border := e.page.CodeBorder
	borderW := float32(1)
	switch {
	case h.fmEditing:
		border = e.page.CodeHover
		borderW = 1.5
	case !e.ReadOnly && e.hovered(h.fmRect, 0):
		border = e.page.CodeHover.Alpha(0.55)
	}
	p.Border(r, border, borderW, rad)

	if h.fmEditing || !h.fmCollapsed {
		p.Line(r.X, r.Y+h.fmBarH, r.X+r.W, r.Y+h.fmBarH, 1, e.page.CodeBorder)
	}
	if !h.fmEditing && !h.fmCollapsed && h.fmLayout != nil {
		h.fmLayout.Draw(p, r.X+14*z, r.Y+h.fmBodyY, e.page.CodeText)
	}
}

func (e *Editor) frontmatterControls() {
	c := ui.Current()
	h := &e.header
	if h.fmRect.H <= 0 || e.printing || e.hideFrontmatter {
		return
	}
	z := e.zoomFactor()
	r := h.fmRect

	bar := ui.Row().Key("frontmatter-bar").Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(h.fmBarH), style.Padding(0, 8*z, 0, 10*z), style.Gap(6*z), style.Align(style.Center))

	if !h.fmEditing {
		bar.Children(func() {
			toggle := ui.ButtonBase().Key("frontmatter-toggle").Style(style.Height(22*z), style.Padding(0, 6*z, 0, 6*z), style.Gap(5*z), style.Radius(5*z), style.Align(style.Center), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Expanded(!h.fmCollapsed).
				Label(i18n.T("元数据")).KeepFocus()
			toggle.Style(style.Hover(style.Background(e.page.Hover)))
			toggle.Children(func() {
				chev := iconChevron
				if h.fmCollapsed {
					chev = iconChevronRight
				}
				ui.Icon(chev).Style(style.FontSize(12*z), style.TextColor(e.page.Caption))
				ui.Text(i18n.T("元数据")).Style(style.FontSize(12*z), style.FontWeight(600), style.TextColor(e.page.Caption))
				if sum := frontmatterSummary(e.Doc.Frontmatter); sum != "" {
					ui.Text(sum).Style(style.FontSize(11*z), style.TextColor(e.page.Placeholder))
				}
			})
			toggle.OnClick(func() {
				h.fmCollapsed = !h.fmCollapsed
				e.updateAfter(0)
			})

			ui.Spacer()

			copied := !h.fmCopiedAt.IsZero() && c.Now().Sub(h.fmCopiedAt) < 1500*time.Millisecond
			if copied {
				e.updateAfter(1500*time.Millisecond - c.Now().Sub(h.fmCopiedAt))
			}
			copyIcon := iconCopy
			if copied {
				copyIcon = iconCheck
			}
			copyBtn := ui.ButtonBase().Key("frontmatter-copy").Style(style.Width(22*z), style.Height(22*z)).Style(style.Radius(5*z), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).KeepFocus().
				Label(i18n.T("复制元数据")).Tooltip(i18n.T("复制元数据"))
			copyBtn.Style(style.Hover(style.Background(e.page.Hover)))
			copyBtn.Children(func() {
				ink := e.page.Caption
				if copied {
					ink = style.Palette.Accent
				}
				ui.Icon(copyIcon).Style(style.FontSize(12*z), style.TextColor(ink))
			})
			copyBtn.OnClick(func() {
				e.services.WriteClipboard("---\n" + strings.TrimRight(e.Doc.Frontmatter, "\r\n") + "\n---")
				h.fmCopiedAt = c.Now()
				e.invalidate()
			})

			if !e.ReadOnly {
				editBtn := ui.ButtonBase().Key("frontmatter-edit").Style(style.Width(22*z), style.Height(22*z)).Style(style.Radius(5*z), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).KeepFocus().
					Label(i18n.T("编辑元数据")).Tooltip(i18n.T("编辑元数据"))
				editBtn.Style(style.Hover(style.Background(e.page.Hover)))
				editBtn.Children(func() {
					ui.Icon(iconPencil).Style(style.FontSize(12*z), style.TextColor(e.page.Caption))
				})
				editBtn.OnClick(func() {
					e.startFrontmatterEdit()
				})
			}
		})

		if !h.fmCollapsed && !e.ReadOnly {
			bodyBtn := ui.ButtonBase().Key("frontmatter-body").Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y+h.fmBarH), style.Width(r.W), style.Height(max(1, r.H-h.fmBarH)), style.Cursor(style.CursorText)).KeepFocus().Label(i18n.T("编辑元数据内容"))
			bodyBtn.OnClick(func() {
				e.startFrontmatterEdit()
			})
		}
		return
	}

	bar.Children(func() {
		ui.Text(i18n.T("元数据")).Style(style.FontSize(12*z), style.FontWeight(600), style.TextColor(e.page.Caption))
		ui.Text("YAML").Style(style.FontSize(11*z), style.TextColor(e.page.Placeholder))
		ui.Spacer()
		if strings.TrimSpace(e.Doc.Frontmatter) != "" {
			e.fmBarActionButton("frontmatter-remove", i18n.T("移除"), z, false, true).OnClick(func() {
				e.Engine.SetFrontmatter("")
				h.fmEditing = false
				h.fmFocusPending = false
				e.Focus()
			})
		}
		e.fmBarActionButton("frontmatter-cancel", i18n.T("取消"), z, false, false).OnClick(func() {
			e.cancelFrontmatterEdit()
			e.Focus()
		})
		e.fmBarActionButton("frontmatter-done", i18n.T("完成"), z, true, false).OnClick(func() {
			e.commitFrontmatterEdit()
			e.Focus()
		})
	})

	ta := glassTextArea(&h.fmDraft).Placeholder(i18n.T("name: 示例\ntags:\n  - 笔记"))
	ta.Key("frontmatter-input")
	ta.Style(style.Position(style.Absolute)).Style(style.Left(r.X)).Style(style.Top(r.Y+h.fmBarH)).Style(style.Width(r.W)).Style(style.Height(max(1, r.H-h.fmBarH))).
		Style(style.Font(e.codeFamily()), style.FontSize(13*z), style.LineHeight(1.55)).
		Style(style.TextColor(e.page.CodeText)).Style(style.Background(style.Transparent)).
		Style(style.Padding(10*z, 14*z, 12*z, 14*z)).FocusRing(false).
		Label(i18n.T("元数据编辑器"))
	if h.fmFocusPending {
		ta.AutoFocus()
		h.fmFocusPending = false
	}
	ta.OnTextKey(func(ev ui.TextKey) bool {
		if ev.Key == ui.KeyEnter && (ev.Mods == ui.Cmd || ev.Mods == ui.Ctrl) {
			e.commitFrontmatterEdit()
		} else if ev.Key == ui.KeyEscape && ev.Mods == 0 {
			e.cancelFrontmatterEdit()
		} else {
			return false
		}
		e.Focus()
		e.invalidate()
		return true
	})
}

func (e *Editor) fmBarActionButton(key, label string, z float32, accent, danger bool) ui.Element {
	b := ui.ButtonBase().Key(key).Style(style.Height(22*z), style.Padding(0, 8*z, 0, 8*z), style.Radius(5*z), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).KeepFocus().Label(label)
	ink := e.page.Caption
	switch {
	case accent:
		ink = style.Palette.Accent
		b.Style(style.Background(e.page.TurnActive), style.Hover(style.Background(style.Palette.Accent.Alpha(0.22))))
	case danger:
		ink = e.page.Danger
		b.Style(style.Hover(style.Background(e.page.DangerCell)))
	default:
		b.Style(style.Hover(style.Background(e.page.Hover)))
	}
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(12*z), style.TextColor(ink))
	})
	return b
}

func (e *Editor) startFrontmatterEdit() {
	if e.ReadOnly || e.hideFrontmatter {
		return
	}
	h := &e.header
	h.iconOpen, h.coverOpen, h.moving = false, false, false
	h.fmCollapsed = false
	h.fmDraft = strings.TrimRight(e.Doc.Frontmatter, "\r\n")
	h.fmEditing = true
	h.fmFocusPending = true
	e.updateAfter(0)
}

func (e *Editor) commitFrontmatterEdit() {
	h := &e.header
	if !h.fmEditing {
		return
	}
	normalized := normalizeFrontmatterInput(h.fmDraft)
	h.fmEditing = false
	h.fmFocusPending = false
	if !e.ReadOnly {
		e.Engine.SetFrontmatter(normalized)
	}
	e.updateAfter(0)
}

func (e *Editor) cancelFrontmatterEdit() {
	h := &e.header
	if !h.fmEditing {
		return
	}
	h.fmEditing = false
	h.fmFocusPending = false
	e.updateAfter(0)
}

func normalizeFrontmatterInput(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	if strings.TrimSpace(s) == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines) - 1
	for end >= start && strings.TrimSpace(lines[end]) == "" {
		end--
	}
	if end > start && strings.TrimSpace(lines[start]) == "---" {
		tail := strings.TrimSpace(lines[end])
		if tail == "---" || tail == "..." {
			inner := strings.Join(lines[start+1:end], "\n")
			if strings.TrimSpace(inner) == "" {
				return ""
			}
			return strings.TrimRight(inner, "\r\n")
		}
	}
	return strings.TrimRight(s, "\r\n")
}

func frontmatterSummary(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", "\n")
	if s == "" {
		return ""
	}
	keys := 0
	lines := 0
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lines++
		if line[0] != ' ' && line[0] != '\t' && !strings.HasPrefix(line, "-") {
			if k, _, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) != "" {
				keys++
			}
		}
	}
	if keys > 0 {
		return fmt.Sprintf(i18n.T("%d 项"), keys)
	}
	if lines > 0 {
		return fmt.Sprintf(i18n.T("%d 行"), lines)
	}
	return ""
}

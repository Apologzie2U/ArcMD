package editor

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (e *Editor) insertItem(item insertion) { e.insertItemAfter(nil, item) }

// insertItemAfter runs prepare, then inserts item at the caret, as one step
// of the history.
func (e *Editor) insertItemAfter(prepare func(), item insertion) {
	e.UnmarkText()
	e.Engine.Edit(func() {
		if prepare != nil {
			prepare()
		}
		leaf := e.Engine.LeafAt(e.Caret)
		if e.slashOpen {
			e.Engine.Replace(leaf.Start, leaf.End, "")
		}
		switch item.kind {
		case "table":
			e.Engine.Insert(document.Table(3, 3))
		case "columns":
			e.Engine.Insert(document.Columns())
		case "rule":
			e.Engine.Insert(document.NewBlock("rule", ""))
		case "image", "pdf", "epub", "html", "db-link", "db-new", "card":
			// The host or inline picker completes the insertion after slash cleanup.
		case "wiki":
			e.Engine.Replace(e.Caret, e.Caret, "[[")
		case "mermaid-flow":
			e.InsertMermaidFlowchart()
		case "mermaid-seq":
			e.InsertMermaidSequence()
		case "mermaid-state":
			e.InsertMermaidState()
		case "mermaid-timeline":
			e.InsertMermaidTimeline()
		case "whiteboard":
			e.InsertWhiteboard()
		case "toggle":
			e.Engine.SetKind("toggle", 0)
			e.Engine.OpenToggle(e.Engine.LeafAt(e.Caret).Block.ID)
		default:
			e.Engine.SetKind(item.kind, item.level)
		}
	})
	e.slashOpen = false
	e.resetSlashSub()
	if leaf := e.Engine.LeafAt(e.Caret); strings.HasPrefix(leaf.Block.Text(), "/") {
		e.dismissSlash(leaf.Block.ID)
	} else {
		e.clearSlashDismissed(leaf.Block.ID)
	}
	e.RequestFocus, e.reveal = true, true
	e.sync()
	if item.kind == "image" && e.attach != nil {
		e.attach()
	}
	if item.kind == "pdf" && e.attachPDF != nil {
		e.attachPDF()
	}
	if item.kind == "epub" && e.attachEPUB != nil {
		e.attachEPUB()
	}
	if item.kind == "html" && e.attachHTML != nil {
		e.attachHTML()
	}
	if item.kind == "db-link" && e.listDatabases != nil {
		e.dbPickerOpen = true
		e.dbPickerQuery = ""
	}
	if item.kind == "db-new" && e.createDatabase != nil {
		if targetRel, viewID, snapMD, err := e.createDatabase(i18n.T("未命名数据库")); err == nil && targetRel != "" {
			e.InsertDatabaseEmbed(targetRel, viewID, snapMD, dbDefaultInlineH)
		}
	}
	if item.kind == "card" && e.pickCard != nil {
		e.pickCard()
	}
}

// Corner holds the word count and the format menu, which the host draws
// in its toolbar beside the address. The page has no format bar: text is
// formatted from the bar over a selection, blocks from "/", the "+" and the
// handle beside each block, and everything from the command bar.
func (e *Editor) Corner() {
	ui.Row().Key("page-corner").Style(mygostyle.Gap(2), mygostyle.Align(mygostyle.Center)).Children(func() {
		// The lock and the format menu keep their places in both modes, so
		// the toolbar never shifts under the pointer: read-only dims the
		// format menu rather than taking it away.
		if !e.ReadOnly {
			e.moreMenu()
		} else {
			toolButton("more", iconFormat, i18n.T("只读时不能修改格式"), false).Disabled(true).Style(mygostyle.Opacity(.4))
		}
		icon, tip := iconUnlocked, i18n.T("编辑中，点击设为只读")
		if e.ReadOnly {
			icon, tip = iconLocked, i18n.T("只读，点击恢复编辑")
		}
		toolButton("reading-lock", icon, tip, e.ReadOnly).OnClick(func() {
			e.SetReadOnly(!e.ReadOnly)
		})
	})
}

// moreMenu holds the formats and actions of the caret's block, grouped:
// text, marks, paragraph and insertions always, then what the caret's
// block offers. What the selection bar or a shortcut already does (bold
// and the other marks, undo and redo) is not repeated here.
func (e *Editor) moreMenu() {
	c := ui.Current()
	parts := ui.MenuBase(ui.NewSignal(false))
	styleToolButton(parts.Trigger, "more", iconFormat, i18n.T("更多格式"), false)
	opts := GlassPopoverMenuButtonOptions(ui.Untrack(func() *ui.Theme { return c.Theme() }), e.page, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: mygostyle.End, Offset: 4}})
	GlassPopup(parts, opts, func() mygostyle.Color { return e.page.MenuAccent }, func(m *PopupMenu) {
		leaf := e.Engine.LeafAt(e.Caret)
		style := e.Engine.CurrentStyle()
		GlassSubmenuItem(m, iconType, i18n.T("文字"), func(sub *PopupMenu) {
			GlassChoiceItem(sub, i18n.T("高亮"), style.Highlight != "").OnClick(func() {
				e.Wrap("==")
			})
			GlassChoiceItem(sub, i18n.T("上标"), style.Script == "sup").OnClick(func() {
				e.SetScript("sup")
			})
			GlassChoiceItem(sub, i18n.T("下标"), style.Script == "sub").OnClick(func() {
				e.SetScript("sub")
			})
			GlassChoiceItem(sub, i18n.T("键盘按键"), style.Kbd).OnClick(func() {
				e.Wrap("<kbd>")
			})
		})
		GlassSubmenuItem(m, iconPencil, i18n.T("手绘标注"), func(sub *PopupMenu) {
			for _, name := range document.Annotations {
				GlassChoiceItem(sub, i18n.T(AnnotationNames[name]), style.Annotation == name).OnClick(func() {
					e.Annotate(name, style.AnnotationColor)
				})
			}
			sub.Separator()
			GlassChoiceItem(sub, i18n.T("移除标注"), false).Disabled(style.Annotation == "").OnClick(func() {
				e.Annotate("", "")
			})
		})
		GlassSubmenuItem(m, iconParagraph, i18n.T("段落"), func(sub *PopupMenu) {
			for _, a := range []struct {
				icon        *ui.SVG
				name, value string
			}{{iconAlignLeft, i18n.T("左对齐"), "left"}, {iconAlignCenter, i18n.T("居中"), "center"}, {iconAlignRight, i18n.T("右对齐"), "right"}} {
				on := leaf.Block.Align == a.value || a.value == "left" && leaf.Block.Align == ""
				GlassCheckMenuItem(sub, a.icon, a.name, on).OnClick(func() {
					e.Engine.Align(a.value)
					e.Focus()
				})
			}
			sub.Separator()
			GlassMenuItem(sub, iconIndent, i18n.T("增加缩进")).OnClick(func() {
				e.Engine.Indent(1)
			})
			GlassMenuItem(sub, iconOutdent, i18n.T("减少缩进")).OnClick(func() {
				e.Engine.Indent(-1)
			})
			if document.AllowsBlockBackground(leaf.Block.Kind) {
				sub.Separator()
				GlassSubmenuItem(sub, iconPalette, i18n.T("背景颜色"), func(bg *PopupMenu) {
					for _, name := range append([]string{""}, document.TextHighlights...) {
						label := i18n.T("无")
						if name != "" {
							label = ColorName(name, true)
						}
						GlassColorMenuItem(bg, e.highlightDotColor(name), name == "", label, leaf.Block.Background == name).OnClick(func() {
							e.Engine.SetBlockBackground(leaf.Block.ID, name)
							e.Focus()
						})
					}
				})
			}
		})
		GlassSubmenuItem(m, iconPlus, i18n.T("插入"), func(sub *PopupMenu) {
			GlassMenuItem(sub, iconSigma, i18n.T("行内公式")).OnClick(func() {
				e.InsertInlineMath()
			})
			GlassMenuItem(sub, iconWorkflow, i18n.T("流程图")).OnClick(func() {
				e.InsertMermaidFlowchart()
			})
			GlassMenuItem(sub, iconSequence, i18n.T("时序图")).OnClick(func() {
				e.InsertMermaidSequence()
			})
			GlassMenuItem(sub, iconState, i18n.T("状态图")).OnClick(func() {
				e.InsertMermaidState()
			})
			GlassMenuItem(sub, iconTimeline, i18n.T("时间线图")).OnClick(func() {
				e.InsertMermaidTimeline()
			})
			GlassMenuItem(sub, iconBookmark, i18n.T("脚注")).OnClick(func() {
				e.InsertFootnote()
				e.RequestFocus, e.reveal = true, true
			})
			sub.Separator()
			GlassMenuItem(sub, iconArrowDown, i18n.T("跳转脚注 / 返回正文")).OnClick(func() {
				e.FollowFootnote()
			})
		})
		switch leaf.Block.Kind {
		case "callout":
			m.Separator()
			GlassSubmenuItem(m, iconPalette, i18n.T("高亮块颜色"), func(sub *PopupMenu) {
				for _, tone := range document.CalloutColors {
					GlassColorMenuItem(sub, e.calloutDotColor(tone), false, CalloutName(tone), leaf.Block.Color == tone).OnClick(func() {
						e.Engine.SetColor(leaf.Block.ID, tone)
						e.Focus()
					})
				}
			})
		case "code":
			if !isWhiteboardBlock(leaf.Block) {
				m.Separator()
				if !isMermaidBlock(leaf.Block) {
					GlassMenuItem(m, iconSparkles, i18n.T("格式化代码")).
						Disabled(!CanFormatCodeLanguage(leaf.Block.Language) || strings.TrimSpace(leaf.Block.Text()) == "").
						OnClick(func() {
							e.FormatCodeBlock(leaf.Block.ID)
							e.Focus()
						})
					GlassCheckMenuItem(m, iconWrapText, i18n.T("自动换行"), !e.isCodeNoWrap(leaf.Block)).OnClick(func() {
						e.ToggleCodeWrap(leaf.Block.ID)
						e.Focus()
					})
				}
				GlassMenuItem(m, iconCopy, i18n.T("复制代码")).OnClick(func() {
					e.copyBlock(leaf.Block.ID)
				})
			}
		case "cell":
			m.Separator()
			if cols, rows := document.Span(leaf.Block); cols > 1 || rows > 1 {
				GlassMenuItem(m, iconSplit, i18n.T("取消合并单元格")).OnClick(func() {
					e.Engine.SplitCell(leaf.Block.ID)
					e.sync()
					e.Focus()
				})
			}
			GlassSubmenuItem(m, iconTable, i18n.T("表格"), func(sub *PopupMenu) {
				if table, row, col, ok := e.Engine.CellAt(leaf.Block.ID); ok {
					cellRange := document.CellRange{Row0: row, Col0: col, Row1: row, Col1: col}
					GlassSubmenuItem(sub, iconPaintBucket, i18n.T("单元格背景颜色"), func(fill *PopupMenu) {
						for _, name := range append([]string{""}, document.TextHighlights...) {
							label := i18n.T("无")
							if name != "" {
								label = ColorName(name, true)
							}
							GlassColorMenuItem(fill, e.highlightDotColor(name), name == "", label, leaf.Block.Background == name).OnClick(func() {
								e.Engine.SetCellBackground(table.ID, cellRange, name)
							})
						}
					})
					GlassSubmenuItem(sub, iconAlignMiddle, i18n.T("垂直对齐"), func(va *PopupMenu) {
						for _, item := range []struct {
							icon       *ui.SVG
							label, val string
						}{
							{iconAlignTop, i18n.T("顶部对齐"), ""},
							{iconAlignMiddle, i18n.T("垂直居中"), "middle"},
							{iconAlignBottom, i18n.T("底部对齐"), "bottom"},
						} {
							GlassCheckMenuItem(va, item.icon, item.label, normCellVAlign(leaf.Block.VAlign) == item.val).OnClick(func() {
								e.Engine.SetCellVAlign(table.ID, cellRange, item.val)
								e.sync()
								e.Focus()
							})
						}
					})
					if cols, rows := document.Span(leaf.Block); cols > 1 || rows > 1 {
						GlassMenuItem(sub, iconSplit, i18n.T("拆分单元格")).OnClick(func() {
							e.Engine.SplitCell(leaf.Block.ID)
							e.sync()
							e.Focus()
						})
					}
					if len(table.Widths) > 0 {
						GlassMenuItem(sub, iconRotateCcw, i18n.T("恢复自动列宽")).OnClick(func() {
							e.Engine.SetWidths(table.ID, nil)
							e.sync()
							e.Focus()
						})
					}
					sub.Separator()
				}
				GlassMenuItem(sub, iconInsertBelow, i18n.T("增加一行")).OnClick(func() {
					e.Engine.ResizeTable(true, 1)
				})
				GlassMenuItem(sub, iconInsertRight, i18n.T("增加一列")).OnClick(func() {
					e.Engine.ResizeTable(false, 1)
				})
				GlassDangerMenuItem(sub, iconTrash, i18n.T("删除末行")).OnClick(func() {
					e.Engine.ResizeTable(true, -1)
				})
				GlassDangerMenuItem(sub, iconTrash, i18n.T("删除末列")).OnClick(func() {
					e.Engine.ResizeTable(false, -1)
				})
			})
		}
		if e.onCustomizeToolbar != nil {
			m.Separator()
			GlassMenuItem(m, iconFormat, i18n.T("自定义工具栏…")).OnClick(func() {
				e.onCustomizeToolbar()
			})
		}
	})
}

func (e *Editor) highlightDotColor(name string) mygostyle.Color {
	if col, ok := e.page.Highlights[name]; ok && col.A != 0 {
		return col
	}
	if col, ok := e.page.CellFills[name]; ok && col.A != 0 {
		return col
	}
	return e.page.TextColors[name]
}

func (e *Editor) calloutDotColor(tone string) mygostyle.Color {
	if co, ok := e.page.Callouts[tone]; ok {
		if co.Icon.A != 0 {
			return co.Icon
		}
		if co.Border.A != 0 {
			return co.Border
		}
	}
	return e.page.Marker
}

// calloutEmoji are the icons a callout can take.
var calloutEmoji = []string{"💡", "👍", "🌟", "🎉", "📌", "📚", "✏️", "✍️", "❤️", "📍", "🥖", "⚽", "🎹", "🎼", "⛱️", "🎨", "🥇", "🏆", "🎁", "🌅",
	"🏕️", "🏖️", "🏝️", "🚅", "🥛", "🌰", "🍰", "🍞", "🦄", "🐵"}

// emojiGrid lets a callout take an emoji as its icon, or go back to its
// color's icon; done runs after a pick.
func (e *Editor) emojiGrid(id string, done func()) {
	c := ui.Current()
	b := e.blockByID(id)
	if b == nil {
		return
	}
	pick := func(emoji string) {
		e.Engine.SetEmoji(id, emoji)
		e.Focus()
		done()
	}
	items := append([]string{""}, calloutEmoji...)
	ui.Column().Style(mygostyle.Gap(2)).Children(func() {
		for row := 0; row < len(items); row += 8 {
			ui.Row().Key(row).Style(mygostyle.Justify(mygostyle.SpaceBetween)).Children(func() {
				for _, emoji := range items[row:min(row+8, len(items))] {
					label := i18n.T("使用颜色图标")
					if emoji != "" {
						label = i18n.T("图标：") + emoji
					}
					cell := ui.ButtonBase().Key("emoji:"+emoji).Style(mygostyle.Width(26), mygostyle.Height(26)).Style(mygostyle.Radius(4), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(label).Tooltip(label).KeepFocus()
					if b.Emoji == emoji {
						cell.Style(mygostyle.Background(e.page.TurnActive))
					} else {
						cell.Style(mygostyle.Hover(mygostyle.Background(e.page.Hover)))
					}
					cell.Children(func() {
						if emoji == "" {
							ui.Icon(calloutIcon(b.Color)).Style(mygostyle.FontSize(16), mygostyle.TextColor(e.calloutHue(b.Color, c.Theme())))
						} else {
							ui.Text(emoji).Style(mygostyle.FontSize(17))
						}
					})
					cell.OnClick(func() {
						pick(emoji)
					})
				}
				for i := len(items); i < row+8; i++ {
					ui.Box().Key(i).Style(mygostyle.Width(26), mygostyle.Height(26))
				}
			})
		}
	})
}

// colorSwatches lets a callout's color be picked: a round swatch per tone,
// named for assistive technology and tooltips; done runs after a pick.
func (e *Editor) colorSwatches(id string, done func()) {
	c := ui.Current()
	t := c.Theme()
	b := e.blockByID(id)
	if b == nil {
		return
	}
	ui.Row().Style(mygostyle.Gap(6)).Children(func() {
		for _, tone := range document.CalloutColors {
			hue := e.calloutHue(tone, t)
			name := CalloutName(tone)
			s := ui.ButtonBase().Key("swatch:"+tone).Style(mygostyle.Width(28), mygostyle.Height(28)).Style(mygostyle.Radius(14), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Background(hue.Alpha(.14)), mygostyle.BorderWidth(1), mygostyle.BorderColor(hue.Alpha(.4))).Label(i18n.T("高亮块颜色：") + name).Tooltip(name).
				KeepFocus()
			if b.Color == tone {
				s.Style(mygostyle.BorderWidth(2), mygostyle.BorderColor(hue))
			} else {
				s.Style(mygostyle.Hover(mygostyle.Background(hue.Alpha(.24))))
			}
			s.Children(func() {
				ui.Icon(calloutIcon(tone)).Style(mygostyle.FontSize(14), mygostyle.TextColor(hue))
			})
			s.OnClick(func() {
				e.Engine.SetColor(id, tone)
				e.Focus()
				done()
			})
		}
	})
}

// blockBgSwatches draws a 2x8 swatch grid (None + 15 soft block fills) for the
// block handle menu and multi-block menu side panels.
func (e *Editor) blockBgSwatches(current string, pick func(string)) {
	pg := e.page
	names := append([]string{""}, document.TextHighlights...)
	ui.Column().Style(mygostyle.Gap(4)).Children(func() {
		for row := 0; row < len(names); row += 8 {
			ui.Row().Key(row).Style(mygostyle.Justify(mygostyle.SpaceBetween)).Children(func() {
				for _, name := range names[row:min(row+8, len(names))] {
					label := i18n.T("无背景颜色")
					if name != "" {
						label = i18n.T("块背景：") + ColorName(name, true)
					}
					s := ui.ButtonBase().Key("bbg:"+name).Style(mygostyle.Width(26), mygostyle.Height(26)).Style(mygostyle.Radius(4), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(label).Tooltip(label).KeepFocus()
					if current == name {
						s.Style(mygostyle.BorderWidth(2), mygostyle.BorderColor(pg.CodeHover))
					} else {
						s.Style(mygostyle.Hover(mygostyle.Background(pg.Hover)))
					}
					s.Children(func() {
						box := ui.Box().Style(mygostyle.Width(22), mygostyle.Height(22)).Style(mygostyle.Radius(2), mygostyle.BorderWidth(1), mygostyle.BorderColor(pg.Hover))
						if name == "" {
							box.Style(mygostyle.Background(mygostyle.Palette.Background)).Style(mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
								ui.Icon(iconSlash).Style(mygostyle.FontSize(20), mygostyle.TextColor(pg.Placeholder))
							})
						} else {
							box.Style(mygostyle.Background(pg.CellFills[name]))
						}
					})
					s.OnClick(func() {
						pick(name)
					})
				}
			})
		}
	})
}

// SetBlockBackground fills the currently selected blocks (when a block
// selection is active) or the caret's block with a color from
// document.TextHighlights, or clears it when background is "".
func (e *Editor) SetBlockBackground(background string) {
	if e.ReadOnly {
		e.refused = true
		return
	}
	if len(e.blocks.ids) > 0 {
		e.Engine.SetBlocksBackground(e.BlockSelection(), background)
	} else {
		e.Engine.SetBlockBackground("", background)
	}
	e.Focus()
	e.sync()
}

// OpenColorPicker opens the color picker of callout id, as a click on its
// icon does.
// OpenBlockMenu opens the menu of top-level block id, as a click on its
// handle does, with the side panel sub ("indent", "color" or "") open.
func (e *Editor) OpenBlockMenu(id, sub string) {
	e.menuOpen, e.menuID, e.menuSub = true, id, sub

	e.menuScroll = scrollPosition{}
	e.updateAfter(0)
}

func (e *Editor) OpenColorPicker(id string) {
	for _, d := range e.decorations {
		if d.kind == "callout" && d.id == id {
			e.colorOpen, e.colorID, e.colorAt = true, id, calloutIconRect(d)
		}
	}
	e.updateAfter(0)
}

// blockByID finds a block anywhere in the document.
func (e *Editor) blockByID(id string) *document.Block {
	return e.Engine.BlockByID(id)
}

// wordCount counts the document as Chinese writers do: each Han
// character, kana or hangul is a word, as is each run of other letters and
// digits. It streams over leaf blocks without flattening the full document text.
func (e *Editor) wordCount() int {
	if e.wordsReady && e.wordsRevision == e.Revision() {
		return e.words
	}
	if change, ok := e.TextChangeSince(e.wordsRevision); ok && e.wordsReady && !isHTMLCommentBlock(change.Before) && !isHTMLCommentBlock(change.After) {
		if leaf, exists := e.Engine.LeafByID(change.ID); !exists || leaf.Block.Kind != "raw" {
			e.words += countWords(change.After) - countWords(change.Before)
			e.wordsRevision, e.wordsReady = e.Revision(), true
			return e.words
		}
	}
	e.sync()
	han, words := e.countEngineWordStats()
	e.words = han + words
	e.wordsRevision, e.wordsReady = e.Revision(), true
	return e.words
}

type cachedWordCount struct {
	stamp runsStamp
	han   int
	words int
}

func (e *Editor) countEngineWordStats() (han, words int) {
	n := e.Engine.LeafCount()
	if e.wordCache == nil {
		e.wordCache = make(map[string]cachedWordCount, n)
	}
	for i := 0; i < n; i++ {
		leaf := e.Engine.LeafAtIndex(i)
		b := leaf.Block
		if b.Kind == "raw" && isHTMLCommentBlock(b.Text()) {
			continue
		}
		stamp := makeRunsStamp(b.Runs)
		if c, ok := e.wordCache[b.ID]; ok && c.stamp == stamp {
			han += c.han
			words += c.words
			continue
		}
		inWord := false
		bh, bw := 0, 0
		for j := range b.Runs {
			scanWordStats(b.Runs[j].Text, &bh, &bw, &inWord)
		}
		e.wordCache[b.ID] = cachedWordCount{stamp: stamp, han: bh, words: bw}
		han += bh
		words += bw
	}
	if len(e.wordCache) > n+cacheTrimHysteresis {
		for id := range e.wordCache {
			if !e.Engine.HasLeaf(id) {
				delete(e.wordCache, id)
			}
		}
	}
	return han, words
}

func scanWordStats(text string, han, words *int, inWord *bool) {
	for _, r := range text {
		switch {
		case r < 0x80:
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				if !*inWord {
					*words++
				}
				*inWord = true
			} else {
				*inWord = false
			}
		case (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x3040 && r <= 0x30FF) || (r >= 0xAC00 && r <= 0xD7A3):
			*han++
			*inWord = false
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			*han++
			*inWord = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if !*inWord {
				*words++
			}
			*inWord = true
		default:
			*inWord = false
		}
	}
}

func countWords(text string) int {
	han, words, inWord := 0, 0, false
	scanWordStats(text, &han, &words, &inWord)
	return han + words
}

// toolButton is a square icon button; on marks a format
// the selection already has.
func toolButton(key string, icon *ui.SVG, tip string, on bool) ui.Element {
	return styleToolButton(ui.ButtonBase(), key, icon, tip, on)
}

func styleToolButton(button ui.Element, key string, icon *ui.SVG, tip string, on bool) ui.Element {
	b := button.Key(key).Style(mygostyle.Width(30), mygostyle.Height(30)).Style(mygostyle.Radius(7), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(tip).Tooltip(tip).KeepFocus()
	hover := hoverSignal(b)
	color := func() mygostyle.Color {
		if on {
			return mygostyle.Palette.Accent
		}
		if hover.Get() {
			return mygostyle.Palette.Text.Alpha(.9)
		}
		return mygostyle.Palette.Text.Alpha(.68)
	}
	if on {
		b.Style(mygostyle.Background(mygostyle.Palette.Accent.Alpha(.12)))
	} else {
		b.Style(mygostyle.Hover(mygostyle.Background(mygostyle.Palette.Text.Alpha(.06))))
	}
	b.Children(func() {
		ui.Icon(icon).Style(mygostyle.FontSize(16), mygostyle.TextColor(color))
	})
	return b
}

// toolSeparator parts groups of a bar of tools.
func toolSeparator() {
	ui.Box().Style(mygostyle.Width(1), mygostyle.Height(16), mygostyle.Margin(0, 6), mygostyle.Background(mygostyle.Palette.Border))
}

func (e *Editor) resetSlashSub() {
	e.slashSub = ""
	e.slashSubIndex = -1
	e.slashSubKey = false
}

func (e *Editor) isSlashDismissed(id string) bool {
	return id != "" && (id == e.slashDismissed[0] || id == e.slashDismissed[1])
}

func (e *Editor) dismissSlash(ids ...string) {
	e.slashOpen = false
	e.resetSlashSub()
	var kept [2]string
	n := 0
	for _, id := range ids {
		if id == "" || (n == 1 && kept[0] == id) {
			continue
		}
		kept[n] = id
		n++
		if n == len(kept) {
			break
		}
	}
	e.slashDismissed = kept
}

func (e *Editor) clearSlashDismissed(id string) {
	if id == "" {
		return
	}
	for i := range e.slashDismissed {
		if e.slashDismissed[i] == id {
			e.slashDismissed[i] = ""
		}
	}
}

func (e *Editor) dismissInlineMenusOnPaste(startID string) {
	afterID := e.Engine.LeafAt(e.Caret).Block.ID
	e.dismissSlash(startID, afterID)
	if e.wiki.open {
		e.wiki.open, e.wiki.dismissed = false, e.wiki.start
		e.wiki.dismissSticky = true
	}
	if e.complete.open {
		e.complete.open, e.complete.dismissed = false, e.complete.start
	}
}

func (e *Editor) watchSlash() {
	wasOpen := e.slashOpen
	leaf := e.Engine.LeafAt(e.Caret)
	text := leaf.Block.Text()
	if e.isSlashDismissed(leaf.Block.ID) && !strings.HasPrefix(text, "/") {
		e.clearSlashDismissed(leaf.Block.ID)
	}
	show := !e.ReadOnly && !e.isSlashDismissed(leaf.Block.ID) && e.Anchor == e.Caret && e.Caret > leaf.Start && (leaf.Block.Kind == "paragraph" || leaf.Block.Kind == "heading") && strings.HasPrefix(text, "/") && !strings.Contains(text, "\n")
	if !show {
		e.slashOpen = false
		e.resetSlashSub()
		return
	}
	query := strings.TrimPrefix(text, "/")
	if !wasOpen || query != e.slashQuery {
		e.slashIndex = 0
		e.resetSlashSub()
		e.slashReveal = true

		e.slashScroll = scrollPosition{}
	}
	e.slashQuery, e.slashOpen = query, true
}
func (e *Editor) popups(surface ui.Element) {
	c := ui.Current()
	e.slashMenu(surface)
	e.selectionBar(surface)
	e.markBar(surface)
	if e.colorOpen && e.colorID != "" {
		bounds := e.surfaceBounds(surface)

		windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
		anchor := ui.Rect{
			X: bounds.X + e.colorAt.X - 6,
			Y: bounds.Y + e.colorAt.Y + e.ownerVisualDY(e.colorID),
			W: e.colorAt.W,
			H: e.colorAt.H,
		}
		x, y, maxH := placeMenu(anchor, 230, 220, 6, windowW, windowH)
		themedOverlay(func() {
			panel := ui.Column().Key("callout-colors").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(x), mygostyle.Top(y), mygostyle.Width(230))
			e.popover(panel).Children(func() {
				ui.ScrollView().Key("callout-colors-scroll").Style(mygostyle.MaxHeight(max(72, maxH-2))).Children(func() {
					ui.Column().Style(mygostyle.Padding(10), mygostyle.Gap(6)).Children(func() {
						ui.Text(i18n.T("高亮块颜色")).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.Text))
						e.colorSwatches(e.colorID, func() { e.colorOpen = false })
						ui.Text(i18n.T("图标")).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.Margin(6, 0, 0, 0))
						e.emojiGrid(e.colorID, func() { e.colorOpen = false })
					})
				})
			})
		})
	}
}

func (e *Editor) cellTab(back bool) bool {
	leaf := e.Engine.LeafAt(e.Caret)
	if leaf.Block.Kind != "cell" {
		return false
	}
	cells := e.Doc.Leaves()
	for i, cell := range cells {
		if cell.Block.ID != leaf.Block.ID {
			continue
		}
		next := i + 1
		if back {
			next = i - 1
		}
		if next >= 0 && next < len(cells) && cells[next].Owner == leaf.Owner {
			e.SetSelection(cells[next].Start, cells[next].Start)
			e.reveal = true
			return true
		}
		if !back {
			e.Engine.ResizeTable(true, 1)
			cells = e.Doc.Leaves()
			if i+1 < len(cells) {
				e.SetSelection(cells[i+1].Start, cells[i+1].Start)
			}
		}
		return true
	}
	return true
}

func menuAction(m *ui.Menu, label string, run func()) {
	m.Item(label).OnClick(func() {
		run()
	})
}

// goalPresets are the word goals the count's menu offers.
var goalPresets = []int{500, 1000, 2000, 3000, 5000}

// readingMinutes is how long the page takes to read: 400 Chinese
// characters or 200 other words a minute, at least one.
func readingMinutes(text string) int {
	han, words, inWord := 0, 0, false
	scanWordStats(text, &han, &words, &inWord)
	return minutesFromStats(han, words)
}

func minutesFromStats(han, words int) int {
	return max(1, int(math.Ceil(float64(han)/400+float64(words)/200)))
}

func (e *Editor) readingMinutes() int {
	han, words := e.countEngineWordStats()
	return minutesFromStats(han, words)
}

// wordCornerBadge renders a quiet word-count pill at the bottom-right corner
// of the document surface, keeping the goal progress bar and menu accessible
// without cluttering the top toolbar.
func (e *Editor) wordCornerBadge(rightOffset float32) {
	c := ui.Current()
	words, goal := e.wordCount(), e.Doc.Goal
	count := fmt.Sprintf(i18n.T("%d 字"), words)
	if goal > 0 {
		count = fmt.Sprintf(i18n.T("%d / %d 字"), words, goal)
	}
	if sel := e.Selection().Range; sel.Start != sel.End {
		text, _ := e.TextForRange(sel)
		count = fmt.Sprintf(i18n.T("已选 %d / %d 字"), countWords(text), words)
	}
	reached := goal > 0 && words >= goal
	parts := ui.MenuBase(ui.NewSignal(false))
	b := parts.Trigger
	b.Key("word-count").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(14+rightOffset), mygostyle.Bottom(10), mygostyle.Height(24), mygostyle.Padding(0, 8, 0, 8), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(count).
		Tooltip(i18n.T("字数（中文按字、英文按词）· 点击设置字数目标")).KeepFocus()
	b.Style(mygostyle.Hover(mygostyle.Background(mygostyle.Palette.Text.Alpha(.06))))
	b.Children(func() {
		ui.Column().Style(mygostyle.Gap(2), mygostyle.Align(mygostyle.Center)).Children(func() {
			hover := hoverSignal(b)
			color := func() mygostyle.Color {
				if reached {
					return mygostyle.Palette.Accent
				}
				if hover.Get() {
					return mygostyle.Palette.TextMuted
				}
				return mygostyle.Palette.TextMuted.Alpha(.78)
			}
			ui.Text(count).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(color), mygostyle.NoWrap(true))
			if goal > 0 {
				// A thin bar under the count fills toward the goal.
				const w = 44
				done := float32(min(words, goal)) / float32(goal)
				ui.Box().Style(mygostyle.Width(w), mygostyle.Height(2)).Style(mygostyle.Radius(1), mygostyle.Background(mygostyle.Palette.Text.Alpha(.1))).Children(func() {
					ui.Box().Style(mygostyle.Width(w*done), mygostyle.Height(2)).Style(mygostyle.Radius(1), mygostyle.Background(mygostyle.Palette.Accent))
				})
			}
		})
	})
	opts := GlassPopoverMenuButtonOptions(ui.Untrack(func() *ui.Theme { return c.Theme() }), e.page, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideTop, Align: mygostyle.End}})
	GlassPopupPage(parts, opts, func() Page { return e.page }, nil, nil, func(m *PopupMenu) {
		e.sync()
		GlassMenuItem(m, iconClock, fmt.Sprintf(i18n.T("约 %d 分钟读完"), e.readingMinutes())).Disabled(true)
		if goal > 0 {
			left := goal - words
			if left > 0 {
				GlassMenuItem(m, iconTarget, fmt.Sprintf(i18n.T("距离目标还差 %d 字"), left)).Disabled(true)
			} else {
				GlassMenuItem(m, iconCheck, i18n.T("已达成字数目标 🎉")).Disabled(true)
			}
		}
		if e.ReadOnly {
			return
		}
		m.Separator()
		GlassSubmenuItem(m, iconTarget, i18n.T("字数目标"), func(sub *PopupMenu) {
			for _, n := range goalPresets {
				GlassCheckMenuItem(sub, nil, fmt.Sprintf(i18n.T("%d 字"), n), goal == n).OnClick(func() {
					e.Engine.SetGoal(n)
				})
			}
			sub.Separator()
			GlassMenuItem(sub, iconPencil, i18n.T("自定义…")).OnClick(func() {
				e.goalEditing, e.goalText = true, ""
				e.invalidate()
				if goal > 0 {
					e.goalText = fmt.Sprint(goal)
				}
			})
			GlassMenuItem(sub, iconClose, i18n.T("移除目标")).Disabled(goal == 0).OnClick(func() {
				e.Engine.SetGoal(0)
			})
		})
	})
	ui.Show(func() bool { e.mount.revision.Get(); return e.goalEditing }, func() { e.goalPopover(b) })
}

// SetGoal sets the page's word goal, 0 for none.
func (e *Editor) SetGoal(words int) { e.Engine.SetGoal(words) }

// goalPopover takes a goal of the writer's own near the count: Enter
// sets it, Escape or a press outside puts it away.
func (e *Editor) goalPopover(anchor ui.Element) {
	c := ui.Current()
	r := anchor.Bounds()

	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	themedOverlay(func() {
		top := r.Y + r.H + 6
		if windowH > 0 && top+116 > windowH-8 {
			top = max(8, r.Y-116)
		}
		panel := ui.Column().Key("goal-popover").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(max(8, min(r.X+r.W-220, windowW-228))), mygostyle.Top(top), mygostyle.Width(220), mygostyle.Padding(12), mygostyle.Gap(8))
		e.popover(panel).Children(func() {
			ui.Text(i18n.T("字数目标")).Style(mygostyle.FontSize(12), mygostyle.TextColor(e.page.Caption))
			in := e.textInput(&e.goalText).Placeholder(i18n.T("例如 1500"))
			in.AutoFocus().Label(i18n.T("字数目标"))
			set := func() {
				n, err := strconv.Atoi(strings.TrimSpace(e.goalText))
				if err == nil && n >= 0 && n <= 1000000 {
					e.Engine.SetGoal(n)
					e.goalEditing = false
					e.Focus()
				}
			}
			in.OnSubmit(func() {
				set()
			})
			in.OnShortcut(0, ui.KeyEscape, func() {
				e.goalEditing = false
				e.Focus()
			})
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Justify(mygostyle.End)).Children(func() {
				ui.Button(i18n.T("取消")).Key("goal-cancel").OnClick(func() {
					e.goalEditing = false
				})
				ui.PrimaryButton(i18n.T("设定")).Key("goal-set").OnClick(func() {
					set()
				})
			})
		})
		panel.OnPressOutside(func() {
			e.goalEditing = false
		})
	})
}

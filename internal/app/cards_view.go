package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cardKindName(kind string) string {
	switch kind {
	case cards.KindText:
		return i18n.T("文字")
	case cards.KindQuote:
		return i18n.T("摘录")
	case cards.KindImage:
		return i18n.T("图片")
	case cards.KindMixed:
		return i18n.T("图文")
	case cards.KindLink:
		return i18n.T("链接")
	default:
		return i18n.T("全部")
	}
}

func cardKindIcon(kind string) *ui.SVG {
	switch kind {
	case cards.KindQuote:
		return iconTextQuote
	case cards.KindImage:
		return iconImage
	case cards.KindMixed:
		return iconLayoutTemplate
	case cards.KindLink:
		return iconLink
	default:
		return iconFile
	}
}

func cardSourceIcon(kind string) *ui.SVG {
	switch kind {
	case cards.SourceEPUB, cards.SourceHTML:
		return iconBookOpen
	case cards.SourcePDF:
		return iconFilePDF
	case cards.SourceURL:
		return iconExternalLink
	default:
		return iconFile
	}
}

func cardKindAccent(kind string, t *ui.Theme) style.Color {
	switch kind {
	case cards.KindQuote:
		return t.Accent
	case cards.KindImage:
		return style.RGB(217, 119, 6)
	case cards.KindMixed:
		return style.RGB(13, 148, 136)
	case cards.KindLink:
		return style.RGB(37, 99, 235)
	default:
		return style.RGB(99, 102, 241)
	}
}

func cardSurfaceFill(t *ui.Theme, selected bool) style.Color {
	if selected {
		return pick(t, white.Alpha(0.94), white.Alpha(0.14))
	}
	return pick(t, white.Alpha(0.76), white.Alpha(0.08))
}

func cardSurfaceHover(t *ui.Theme) style.Color {
	return pick(t, white.Alpha(0.92), white.Alpha(0.12))
}

func cardSurfaceBorder(t *ui.Theme, selected bool) style.Color {
	if selected {
		return t.Accent.Alpha(0.85)
	}
	return libraryInk(t).Alpha(0.1)
}

// libraryCards renders the Knowledge Cards page inside ArcMD's Library mode:
// a responsive masonry grid (or tag-grouped photo album when viewing image
// cards), faceted search & filters, and a slide-out detail panel.
func (a *App) libraryCards() {
	type filters struct {
		space, kind, tags, source string
		all                       bool
		generation                uint64
	}
	modelView(a, func() filters {
		st := &a.cardUI
		return filters{a.state.Active, st.kind, strings.Join(st.tags, "\x00"), st.sourceKey, st.allSpaces, a.cardGen}
	}, a.libraryCardFilters)
}

func (a *App) libraryCardFilters() {
	c := ui.Current()
	t := spaceTheme(a.baseTheme(c), a.look)
	ink := libraryInk(t)
	idx := a.ensureCardIndex()

	activeSpaceID := ""
	if !a.cardUI.allSpaces {
		if sp := a.state.ActiveSpace(); sp != nil {
			activeSpaceID = sp.ID
		}
	}

	root := ui.Column().Key("library-cards").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(20, 20, 16, 20), style.Gap(12))
	root.Children(func() {
		// Top header bar: title, count, space scope switch, "+ 新建卡片".
		ui.Row().Style(style.Align(style.Center), style.Gap(10), style.NoShrink(true)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Icon(iconLayers).Style(style.FontSize(18), style.TextColor(t.Accent))
				ui.Text(i18n.T("知识卡片")).Style(style.FontSize(17), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.9)))
				total := len(idx.Query(cards.Filter{SpaceID: activeSpaceID}))
				ui.Box().Style(style.Padding(2, 8), style.Radius(10), style.Background(ink.Alpha(0.07))).Children(func() {
					ui.Text(fmt.Sprintf("%d", total)).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(ink.Alpha(0.65)))
				})
			})

			// Current space / All spaces segmented toggle.
			a.cardScopeToggle(t, &a.cardUI.allSpaces, "lib-card-scope")

			newBtn := a.button("lib-card-new", "+ "+i18n.T("新建卡片"), sbtnPrimary, false)
			newBtn.OnClick(func() {
				a.openNewCardModal()
			})
		})

		// Search + Kind + Source filter row.
		ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
			// Search input.
			searchWrap := ui.Row().Style(style.Grow(1), style.MinWidth(180), style.Height(36), style.Radius(10), style.Padding(0, 10), style.Gap(7), style.Align(style.Center), style.Background(librarySearch(t)))
			searchWrap.Children(func() {
				ui.Icon(iconSearch).Style(style.FontSize(14), style.TextColor(ink.Alpha(0.5)))
				inp := a.textInput(&a.cardUI.query).
					Placeholder(i18n.T("搜索卡片标题、内容、标签或来源…")).
					Key("lib-card-search").
					Style(style.Grow(1), style.MinWidth(0), style.FontSize(13), style.Background(style.Transparent), style.BorderWidth(0), style.Padding(0, 0))
				a.glassInput(inp)
				inp.AutoFocus()
				modelView(a, func() bool { return a.cardUI.query != "" }, func() {
					if a.cardUI.query != "" {
						clr := ui.ButtonBase().Key("lib-card-search-clear").Style(style.Width(20), style.Height(20), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
							Style(style.Hover(style.Background(ink.Alpha(0.1)))).Label(i18n.T("清空搜索"))
						clr.Children(func() {
							ui.Icon(iconX).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.6)))
						})
						clr.OnClick(func() {
							a.cardUI.query = ""
							a.modelChanged()
						})
					}
				})
			})

			// Source filter dropdown.
			sources := idx.Sources(activeSpaceID)
			srcLabel := i18n.T("全部来源")
			if a.cardUI.sourceKey != "" {
				for _, s := range sources {
					if strings.EqualFold(s.Key, a.cardUI.sourceKey) {
						srcLabel = s.Label
						break
					}
				}
			}
			srcBtn := a.menuButton(func(m *editor.PopupMenu) {
				menuChoiceItem(m, i18n.T("全部来源"), a.cardUI.sourceKey == "").OnClick(func() {
					a.cardUI.sourceKey = ""
					a.modelChanged()
				})
				if len(sources) > 0 {
					m.Separator()
					for _, src := range sources {
						src := src
						lbl := fmt.Sprintf("%s (%d)", src.Label, src.Count)
						menuCheckItem(m, cardSourceIcon(src.Kind), lbl, strings.EqualFold(a.cardUI.sourceKey, src.Key)).OnClick(func() {
							a.cardUI.sourceKey = src.Key
							a.modelChanged()
						})
					}
				}
			})
			srcBtn.Key("lib-card-source-filter").Style(style.Height(36), style.Padding(0, 11), style.Radius(10), style.Align(style.Center), style.Gap(6), style.Background(librarySearch(t)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
				Style(style.Hover(style.Background(hoverFill(t)))).Label(i18n.T("按来源筛选"))
			srcBtn.Children(func() {
				ui.Icon(iconBookOpen).Style(style.FontSize(13.5), style.TextColor(ink.Alpha(0.65)))
				ui.Text(srcLabel).Style(style.FontSize(12.5), style.TextColor(ink.Alpha(0.85)), style.MaxWidth(130), style.SingleLine(true))
				ui.Icon(iconChevronDown).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.5)))
			})
		})

		// Kind pills + Tag pills bar.
		ui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
			kinds := append([]string{""}, cards.AllKinds...)
			for _, k := range kinds {
				k := k
				active := a.cardUI.kind == k
				pill := ui.ButtonBase().Key("lib-card-kind:"+k).
					Style(style.Height(28), style.Padding(0, 10), style.Radius(8), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer), style.NoShrink(true)).
					Label(cardKindName(k))
				if active {
					pill.Style(style.Background(accentFill(a.look)))
				} else {
					pill.Style(style.Background(ink.Alpha(0.05)), style.Hover(style.Background(ink.Alpha(0.1))))
				}
				pill.Children(func() {
					fg := ink.Alpha(0.76)
					if active {
						fg = white
					}
					if k != "" {
						ui.Icon(cardKindIcon(k)).Style(style.FontSize(12.5), style.TextColor(fg))
					}
					ui.Text(cardKindName(k)).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(fg))
				})
				pill.OnClick(func() {
					a.cardUI.kind = k
					a.modelChanged()
				})
			}

			// Clear all filters button if any filter is active.
			modelView(a, func() bool { return a.cardUI.query != "" }, func() {
				if a.cardUI.kind != "" || len(a.cardUI.tags) > 0 || a.cardUI.sourceKey != "" || a.cardUI.query != "" {
					ui.Spacer()
					clr := ui.ButtonBase().Key("lib-card-clear-filters").
						Style(style.Height(26), style.Padding(0, 8), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
						Style(style.Hover(style.Background(ink.Alpha(0.08)))).Label(i18n.T("清除筛选"))
					clr.Children(func() {
						ui.Text(i18n.T("清除筛选")).Style(style.FontSize(11.5), style.TextColor(t.Accent))
					})
					clr.OnClick(func() {
						a.cardUI.kind = ""
						a.cardUI.tags = nil
						a.cardUI.sourceKey = ""
						a.cardUI.query = ""
						a.modelChanged()
					})
				}
			})

		})

		// Horizontally scrollable tag filter chips.
		allTags := idx.Tags(activeSpaceID)
		if len(allTags) > 0 {
			tagScroll := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Height(28), style.NoShrink(true)).Key("lib-card-tags").Scrollbars(false)
			tagScroll.Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					for _, tag := range allTags {
						tag := tag
						on := slices.ContainsFunc(a.cardUI.tags, func(x string) bool { return strings.EqualFold(x, tag) })
						chip := ui.ButtonBase().Key("lib-tag:"+tag).
							Style(style.Height(24), style.Padding(0, 9), style.Radius(12), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
							Label("#" + tag)
						if on {
							chip.Style(style.Background(t.Accent.Alpha(0.18)), style.BorderWidth(1), style.BorderColor(t.Accent.Alpha(0.5)))
						} else {
							chip.Style(style.Background(ink.Alpha(0.05)), style.Hover(style.Background(ink.Alpha(0.1))))
						}
						chip.Children(func() {
							fg := ink.Alpha(0.72)
							if on {
								fg = t.Accent
							}
							ui.Text("#"+tag).Style(style.FontSize(11.5), style.TextColor(fg), style.SingleLine(true))
						})
						chip.OnClick(func() {
							if on {
								a.cardUI.tags = slices.DeleteFunc(a.cardUI.tags, func(x string) bool { return strings.EqualFold(x, tag) })
							} else {
								a.cardUI.tags = append(a.cardUI.tags, tag)
							}
							a.modelChanged()
						})
					}
				})
			})
		}

		type selection struct {
			query, space, id string
			open             bool
			width            float32
		}
		modelView(a, func() selection {
			st := &a.cardUI
			return selection{st.query, st.selectedSp, st.selectedID, st.detailOpen, c.Size().Get().Width}
		}, func() { a.libraryCardResults(t, activeSpaceID) })
	})
}

func (a *App) libraryCardResults(t *ui.Theme, activeSpaceID string) {
	c := ui.Current()
	idx := a.ensureCardIndex()
	// Main body: card grid / photo album + optional right slide-out detail panel.
	filtered := idx.Query(cards.Filter{
		SpaceID:   activeSpaceID,
		Kind:      a.cardUI.kind,
		Tags:      a.cardUI.tags,
		SourceKey: a.cardUI.sourceKey,
		Query:     a.cardUI.query,
	})

	var selectedCard *cards.Card
	if a.cardUI.detailOpen && a.cardUI.selectedID != "" {
		for i := range filtered {
			if filtered[i].ID == a.cardUI.selectedID && filtered[i].SpaceID == a.cardUI.selectedSp {
				selectedCard = &filtered[i]
				break
			}
		}

	}

	body := ui.Row().Key("lib-card-body").Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Gap(16), style.Align(style.Stretch))
	body.Children(func() {
		if len(filtered) == 0 {
			a.libraryCardsEmpty(t, len(idx.Query(cards.Filter{SpaceID: activeSpaceID})) == 0)
			return
		}

		// Compute available width for responsive masonry columns.
		totalW := a.libraryWidth(c.Size().Peek().Width) - libraryRail - 40
		if selectedCard != nil && totalW < 680 {
			a.libraryCardDetail(t, *selectedCard, totalW)
			return
		}
		if selectedCard != nil {
			totalW -= 340 + 16
		}
		cols := max(1, min(4, int((totalW+12)/224)))

		scroll := ui.ScrollView().Key("lib-card-scroll").Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).TrackScroll(a.cardUI.scroll.Track())
		scroll.Children(func() {
			if a.cardUI.kind == cards.KindImage {
				a.libraryCardsAlbum(t, filtered, max(2, cols))
			} else {
				a.libraryCardsMasonry(t, filtered, cols)
			}
		})

		if selectedCard != nil {
			a.libraryCardDetail(t, *selectedCard, 340)
		}
	})
}

func (a *App) cardScopeToggle(t *ui.Theme, allSpaces *bool, keyPrefix string) {
	ink := libraryInk(t)
	ui.Row().Style(style.Height(30), style.Padding(3, 3), style.Radius(9), style.Background(ink.Alpha(0.06)), style.Gap(2), style.NoShrink(true)).Children(func() {
		opt := func(key, label string, all bool) {
			active := *allSpaces == all
			b := ui.ButtonBase().Key(key).Style(style.Height(24), style.Padding(0, 9), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(label)
			if active {
				b.Style(style.Background(pick(t, white.Alpha(0.9), white.Alpha(0.16))))
			} else {
				b.Style(style.Hover(style.Background(ink.Alpha(0.06))))
			}
			b.Children(func() {
				alpha := float32(0.6)
				if active {
					alpha = 0.92
				}
				ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(ink.Alpha(alpha)))
			})
			b.OnClick(func() {
				*allSpaces = all
				a.modelChanged()
			})
		}
		opt(keyPrefix+":cur", i18n.T("当前空间"), false)
		opt(keyPrefix+":all", i18n.T("全部空间"), true)
	})
}

func (a *App) libraryCardsEmpty(t *ui.Theme, trulyEmpty bool) {
	ink := libraryInk(t)
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(32, 24)).Children(func() {
		ui.Box().Style(style.Width(48), style.Height(48), style.Radius(14), style.Background(ink.Alpha(0.06)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(iconLayers).Style(style.FontSize(22), style.TextColor(ink.Alpha(0.45)))
		})
		title := i18n.T("没有匹配的卡片")
		sub := i18n.T("尝试调整搜索关键词或清除筛选条件")
		if trulyEmpty {
			title = i18n.T("还没有知识卡片")
			sub = i18n.T("选中文章或电子书内容右键即可整理为卡片，便于随时引入写作")
		}
		ui.Text(title).Style(style.FontSize(15), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.82)))
		ui.Text(sub).Style(style.FontSize(12.5), style.TextColor(ink.Alpha(0.55)), style.TextAlign(style.Center), style.MaxWidth(320))
		if trulyEmpty {
			ui.Box().Style(style.Height(4))
			btn := a.button("lib-card-empty-new", "+ "+i18n.T("新建卡片"), sbtnPrimary, false)
			btn.OnClick(func() { a.openNewCardModal() })
		}
	})
}

// libraryCardsMasonry lays out cards into N balanced vertical columns using
// estimated card heights so tall image/mixed cards and short quote cards pack
// organically without awkward blank rows.
func (a *App) libraryCardsMasonry(t *ui.Theme, items []cards.Card, cols int) {
	buckets := make([][]cards.Card, cols)
	heights := make([]int, cols)
	for _, c := range items {
		best := 0
		for i := 1; i < cols; i++ {
			if heights[i] < heights[best] {
				best = i
			}
		}
		buckets[best] = append(buckets[best], c)
		h := 110
		if c.CoverImage != "" {
			h += 124
		}
		if len(c.Excerpt) > 80 {
			h += 42
		}
		if len(c.Tags) > 0 {
			h += 24
		}
		if !c.Source.Empty() {
			h += 24
		}
		heights[best] += h
	}

	ui.Row().Style(style.Gap(12), style.Align(style.Start), style.Padding(2, 2, 16, 2)).Children(func() {
		for ci := 0; ci < cols; ci++ {
			colItems := buckets[ci]
			ui.Column().Key(fmt.Sprintf("card-col:%d", ci)).Style(style.Grow(1), style.MinWidth(0), style.Gap(12)).Children(func() {
				ui.For(func() []cards.Card { return colItems }, func(c cards.Card) string { return c.SpaceID + ":" + c.ID }, func(c cards.Card) {
					a.libraryCardTile(t, c)
				})
			})
		}
	})
}

func (a *App) libraryCardTile(t *ui.Theme, c cards.Card) {
	ink := libraryInk(t)
	tint := cardKindAccent(c.Kind, t)
	selected := a.cardUI.detailOpen && a.cardUI.selectedID == c.ID && a.cardUI.selectedSp == c.SpaceID

	card := ui.Column().Key("card-tile:"+c.ID).
		Style(style.Radius(12), style.Background(cardSurfaceFill(t, selected)), style.BorderWidth(1), style.BorderColor(cardSurfaceBorder(t, selected)), style.Overflow(style.Clip), style.Cursor(style.CursorPointer)).
		Style(style.Hover(style.Background(cardSurfaceHover(t)), style.Y(-1.5)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true, Pose: true})).
		Focusable().Role(ui.RoleButton).Label(c.Title)

	card.Children(func() {
		// Cover image thumbnail for image/mixed cards.
		if c.CoverImage != "" {
			res := a.cardCoverImage(c)
			imgH := float32(128)
			if c.Kind == cards.KindImage {
				imgH = 164
			}
			imgBox := ui.Box().Style(style.Height(imgH), style.AlignSelf(style.Stretch), style.Background(ink.Alpha(0.05)))
			imgBox.Draw(func(p *ui.Painter, r ui.Rect) {
				if res.Bitmap != nil {
					p.Image(res.Bitmap, r, ui.Cover)
				}
				if c.Kind == cards.KindImage {
					p.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H - 46, W: r.W, H: 46}, ui.LinearGradient{
						Angle: 180,
						Stops: []ui.GradientStop{{Color: black.Alpha(0), At: 0}, {Color: black.Alpha(0.62), At: 1}},
					}, 0)
				}
			})
			if c.Kind == cards.KindImage {
				imgBox.Style(style.Justify(style.End), style.Padding(8, 10)).Children(func() {
					ui.Text(c.Title).Style(style.FontSize(13), style.FontWeight(style.Semibold), style.TextColor(white), style.SingleLine(true))
				})
			}
		}

		// Text content area (omitted if pure image card with no tags/source).
		if c.Kind != cards.KindImage || len(c.Tags) > 0 || !c.Source.Empty() || c.ParseError != "" {
			inner := ui.Column().Style(style.Padding(12, 12), style.Gap(7))
			if c.Kind == cards.KindQuote {
				inner.Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + 8, W: 3, H: max(0, r.H-16)}, tint.Alpha(0.75), 1.5)
				})
				inner.Style(style.Padding(12, 12, 12, 15))
			}
			inner.Children(func() {
				if c.Kind != cards.KindImage {
					// Kind badge + title.
					ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						ui.Box().Style(style.Padding(2, 6), style.Radius(5), style.Background(tint.Alpha(0.14)), style.NoShrink(true)).Children(func() {
							ui.Text(cardKindName(c.Kind)).Style(style.FontSize(10.5), style.FontWeight(style.Semibold), style.TextColor(tint))
						})
						ui.Text(c.Title).Style(style.FontSize(13.5), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.92)), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					})
					a.cardBodyPreview(t, c, 12.5, 1.48, ink.Alpha(0.68), cardPreviewOptions{lines: 4, separateCover: true})
				}
				if c.ParseError != "" {
					ui.Text(i18n.T("元数据无法读取")).Style(style.FontSize(11), style.TextColor(style.RGB(220, 38, 38)))
				}
				if len(c.Tags) > 0 {
					ui.Row().Style(style.Gap(5), style.Wrap(true)).Children(func() {
						for _, tag := range c.Tags {
							ui.Box().Style(style.Padding(1, 6), style.Radius(6), style.Background(ink.Alpha(0.06))).Children(func() {
								ui.Text("#"+tag).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.62)))
							})
						}
					})
				}
				if !c.Source.Empty() || a.cardUI.allSpaces {
					ui.Row().Style(style.Align(style.Center), style.Gap(5), style.MarginTop(2)).Children(func() {
						if !c.Source.Empty() {
							ui.Icon(cardSourceIcon(c.Source.Kind)).Style(style.FontSize(11.5), style.TextColor(t.Accent.Alpha(0.85)))
							ui.Text(c.Source.DisplayLabel()).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.55)), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						} else {
							ui.Spacer()
						}
						if a.cardUI.allSpaces && c.SpaceName != "" {
							ui.Text(c.SpaceName).Style(style.FontSize(10.5), style.TextColor(ink.Alpha(0.45)), style.NoShrink(true))
						}
					})
				}
			})
		}
	})

	card.OnClick(func() {
		a.cardUI.selectedID = c.ID
		a.cardUI.selectedSp = c.SpaceID
		a.cardUI.detailOpen = true
		a.modelChanged()
	})
	a.contextMenu(card, func(m *editor.PopupMenu) {
		menuItem(m, iconPlus, i18n.T("引用嵌入到当前文章")).OnClick(func() {
			a.closeLibrary()
			a.insertCardIntoActiveDoc(c, false)
		})
		menuItem(m, iconFile, i18n.T("作为普通内容插入")).OnClick(func() {
			a.closeLibrary()
			a.insertCardIntoActiveDoc(c, true)
		})
		m.Separator()
		menuItem(m, iconPencil, i18n.T("编辑卡片…")).OnClick(func() {
			a.openCardModal(c, false)
		})
		if !c.Source.Empty() {
			menuItem(m, iconExternalLink, i18n.T("打开出处")).OnClick(func() {
				a.openCardSource(c)
			})
		}
		m.Separator()
		menuDangerItem(m, iconTrash, i18n.T("移到废纸篓")).OnClick(func() {
			a.deleteCard(c)
		})
	})
}

// libraryCardsAlbum renders image cards as a tight photo album grouped by tag.
func (a *App) libraryCardsAlbum(t *ui.Theme, items []cards.Card, cols int) {
	ink := libraryInk(t)
	type albumGroup struct {
		name  string
		cards []cards.Card
	}
	byName := map[string]int{}
	var groups []albumGroup
	for _, c := range items {
		album := i18n.T("未分类相册")
		if len(c.Tags) > 0 {
			album = c.Tags[0]
		}
		idx, ok := byName[album]
		if !ok {
			idx = len(groups)
			byName[album] = idx
			groups = append(groups, albumGroup{name: album})
		}
		groups[idx].cards = append(groups[idx].cards, c)
	}

	ui.Column().Style(style.Gap(18), style.Padding(2, 2, 16, 2)).Children(func() {
		for _, g := range groups {
			g := g
			ui.Column().Key("album:" + g.name).Style(style.Gap(10)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					ui.Icon(iconImage).Style(style.FontSize(14), style.TextColor(ink.Alpha(0.6)))
					ui.Text(g.name).Style(style.FontSize(13.5), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.85)))
					ui.Text(fmt.Sprintf("· %d", len(g.cards))).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.5)))
				})
				// Chunk into rows of `cols`.
				for i := 0; i < len(g.cards); i += cols {
					end := min(len(g.cards), i+cols)
					rowCards := g.cards[i:end]
					ui.Row().Style(style.Gap(10)).Children(func() {
						for _, c := range rowCards {
							c := c
							selected := a.cardUI.detailOpen && a.cardUI.selectedID == c.ID && a.cardUI.selectedSp == c.SpaceID
							res := a.cardCoverImage(c)
							tile := ui.Box().Key("album-tile:"+c.ID).
								Style(style.Grow(1), style.MinWidth(0), style.Height(156), style.Radius(10), style.Overflow(style.Clip), style.Background(ink.Alpha(0.06)), style.BorderWidth(1.5), style.BorderColor(cardSurfaceBorder(t, selected)), style.Cursor(style.CursorPointer), style.Justify(style.End), style.Padding(8, 10)).
								Style(style.Hover(style.Y(-1.5)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Pose: true})).
								Focusable().Role(ui.RoleButton).Label(c.Title)
							tile.Draw(func(p *ui.Painter, r ui.Rect) {
								if res.Bitmap != nil {
									p.Image(res.Bitmap, r, ui.Cover)
								}
								p.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H - 42, W: r.W, H: 42}, ui.LinearGradient{
									Angle: 180,
									Stops: []ui.GradientStop{{Color: black.Alpha(0), At: 0}, {Color: black.Alpha(0.62), At: 1}},
								}, 0)
							})
							tile.Children(func() {
								ui.Text(c.Title).Style(style.FontSize(12.5), style.FontWeight(style.Medium), style.TextColor(white), style.SingleLine(true))
							})
							tile.OnClick(func() {
								a.cardUI.selectedID = c.ID
								a.cardUI.selectedSp = c.SpaceID
								a.cardUI.detailOpen = true
								a.modelChanged()
							})
						}
						for pad := len(rowCards); pad < cols; pad++ {
							ui.Box().Style(style.Grow(1), style.MinWidth(0))
						}
					})
				}
			})
		}
	})
}

type cardPreviewOptions struct {
	lines         int
	separateCover bool
	draftAssets   cardDraftAssets
}

func (a *App) cardBodyPreview(t *ui.Theme, c cards.Card, size, line float32, ink style.Color, preview cardPreviewOptions) {
	maxLines := preview.lines
	body := strings.TrimSpace(c.Body)
	if body == "" {
		return
	}
	label := body
	if maxLines > 0 {
		label = c.Excerpt
	}
	doc := editor.ImportMarkdown(body)
	if len(doc.Blocks) == 1 && doc.Blocks[0].Kind == "paragraph" && doc.Blocks[0].Text() == body && !strings.ContainsAny(body, "$\\") {
		ui.Text(label).Style(style.FontSize(size), style.LineHeight(line), style.TextColor(ink), style.MaxLines(maxLines))
		return
	}
	// The cover is presented separately from the body text.
	for i, block := range doc.Blocks {
		if preview.separateCover && block.Kind == "image" && block.URL == c.CoverImage {
			doc.Blocks = slices.Delete(doc.Blocks, i, i+1)
			break
		}
	}
	if len(doc.Blocks) == 0 {
		return
	}
	options := editor.Options{Theme: t, FontSize: size, LineHeight: line, FontFamily: a.prefs.BodyFamily(), CodeFontFamily: a.prefs.CodeFamily(), FontRevision: a.fonts.revision,
		LoadImage: func(url string) editor.ImageResource {
			if data, staged := preview.draftAssets[url]; staged {
				return decodeImageBytes(data, true)
			}
			return a.cardImageResource(c, url, maxLines == 0)
		}}
	editor.MarkdownPreview(doc, options, float32(maxLines)*size*line).Role(ui.RoleText).Label(label)
}

func (a *App) libraryCardDetail(t *ui.Theme, c cards.Card, width float32) {
	ink := libraryInk(t)
	tint := cardKindAccent(c.Kind, t)

	panel := ui.Column().Key("card-detail:"+c.ID).
		Style(style.Width(width), style.NoShrink(true), style.Radius(14), style.Background(cardSurfaceFill(t, false)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)), style.Padding(16, 16), style.Gap(12), style.Overflow(style.Clip)).
		Style(style.Enter(style.X(16), style.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut}, Pose: true, Opacity: true}))

	panel.Children(func() {
		// Header: badge + close button.
		ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
			ui.Row().Style(style.Padding(3, 8), style.Radius(6), style.Background(tint.Alpha(0.14)), style.Align(style.Center), style.Gap(4)).Children(func() {
				ui.Icon(cardKindIcon(c.Kind)).Style(style.FontSize(12), style.TextColor(tint))
				ui.Text(cardKindName(c.Kind)).Style(style.FontSize(11.5), style.FontWeight(style.Semibold), style.TextColor(tint))
			})
			ui.Spacer()
			closeBtn := ui.ButtonBase().Key("card-detail-close").Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Style(style.Hover(style.Background(ink.Alpha(0.08)))).Label(i18n.T("关闭详情"))
			closeBtn.Children(func() {
				ui.Icon(iconX).Style(style.FontSize(14), style.TextColor(ink.Alpha(0.6)))
			})
			closeBtn.OnClick(func() {
				a.cardUI.detailOpen = false
				a.modelChanged()
			})
		})

		// Scrollable detail body.
		ui.ScrollView().Key("card-detail-scroll").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Gap(12)).Children(func() {
				ui.Text(c.Title).Style(style.FontSize(16), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.95)), style.LineHeight(1.38))

				coverShown := false
				if c.CoverImage != "" {
					res := a.cardImageResource(c, c.CoverImage, true)
					if res.Bitmap != nil {
						coverShown = true
						imgBox := ui.Box().Style(style.Height(180), style.AlignSelf(style.Stretch), style.Radius(10), style.Overflow(style.Clip), style.Background(ink.Alpha(0.05)))
						imgBox.Draw(func(p *ui.Painter, r ui.Rect) {
							p.Image(res.Bitmap, r, ui.Contain)
						})
					}
				}

				a.cardBodyPreview(t, c, 13.5, 1.55, ink.Alpha(0.84), cardPreviewOptions{separateCover: coverShown})

				if len(c.Tags) > 0 {
					ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						for _, tag := range c.Tags {
							ui.Box().Style(style.Padding(2, 8), style.Radius(10), style.Background(ink.Alpha(0.07))).Children(func() {
								ui.Text("#"+tag).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.7)))
							})
						}
					})
				}

				if !c.Source.Empty() {
					srcCard := ui.ButtonBase().Key("card-detail-src").
						Style(style.Padding(10, 12), style.Radius(10), style.Background(ink.Alpha(0.05)), style.Hover(style.Background(ink.Alpha(0.09))), style.Cursor(style.CursorPointer), style.AlignSelf(style.Stretch)).
						Label(i18n.T("打开出处"))
					srcCard.Children(func() {
						ui.Column().Style(style.Gap(3)).Children(func() {
							ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								ui.Icon(cardSourceIcon(c.Source.Kind)).Style(style.FontSize(13), style.TextColor(t.Accent))
								ui.Text(i18n.T("来源")).Style(style.FontSize(11), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.55)))
							})
							ui.Text(c.Source.DisplayLabel()).Style(style.FontSize(12.5), style.TextColor(t.Accent), style.MaxLines(2))
							if c.Source.Locator != "" {
								ui.Text(c.Source.Locator).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.48)), style.SingleLine(true))
							}
						})
					})
					srcCard.OnClick(func() {
						a.openCardSource(c)
					})
				}

				if !c.Created.IsZero() {
					ui.Text(i18n.T("创建于 ")+c.Created.Format("2006-01-02 15:04")).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.45)))
				}
			})
		})

		// Action footer buttons.
		ui.Column().Style(style.Gap(8), style.NoShrink(true)).Children(func() {
			insertBtn := a.button("card-detail-insert", i18n.T("插入到当前文章"), sbtnPrimary, cardTargetEditor(a.doc) == nil)
			insertBtn.Style(style.AlignSelf(style.Stretch))
			insertBtn.OnClick(func() {
				a.closeLibrary()
				a.insertCardIntoActiveDoc(c, false)
			})
			ui.Row().Style(style.Gap(6)).Children(func() {
				editBtn := a.button("card-detail-edit", i18n.T("编辑"), sbtnSecondary, false)
				editBtn.Style(style.Grow(1))
				editBtn.OnClick(func() { a.openCardModal(c, false) })

				copyBtn := a.button("card-detail-copy", i18n.T("复制"), sbtnSecondary, false)
				copyBtn.Style(style.Grow(1))
				copyBtn.OnClick(func() {
					ui.Current().WriteClipboard(c.Body)
					a.notify("已复制卡片内容")
				})

				delBtn := a.button("card-detail-del", i18n.T("删除"), sbtnDanger, false)
				delBtn.OnClick(func() { a.deleteCard(c) })
			})
		})
	})
}

// cardModalView renders the Create / Edit Knowledge Card modal dialog with
// live card preview, tag chips with autocomplete, source attribution, and body
// Markdown editing.
func (a *App) cardModalView() {
	m := &a.cardModal
	dismiss := func() { *m = cardModalState{} }
	a.spaceModalWithDismiss("card-modal", &m.open, dismiss, func(mt *ui.Theme) {
		ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
			a.saveCardModal()
		})
		ink := libraryInk(mt)
		heading := i18n.T("新建知识卡片")
		if !m.isNew {
			heading = i18n.T("编辑知识卡片")
		}

		size := ui.Current().Size()
		ui.ScrollView().Key("card-modal-scroll").Style(
			style.Width(func() float32 { return min(520, size.Get().Width-84) }),
			style.MaxHeight(func() float32 { return max(80, size.Get().Height-84) }),
			style.MinHeight(0),
		).Children(func() {
			ui.Column().Style(style.Gap(12)).Children(func() {
				// Title row.
				ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					ui.Icon(iconLayers).Style(style.FontSize(17), style.TextColor(mt.Accent))
					ui.Text(heading).Style(style.FontSize(15.5), style.FontWeight(style.Semibold), style.Grow(1))
					modelView(a, func() string { return m.spaceID }, func() {
						if m.isNew && len(a.cardSpaceRefs()) > 1 {
							spName := ""
							if sp := a.state.Get(m.spaceID); sp != nil {
								spName = sp.Name
							}
							spBtn := a.menuButton(func(pm *editor.PopupMenu) {
								for _, sp := range a.cardSpaceRefs() {
									sp := sp
									menuChoiceItem(pm, sp.Name, sp.ID == m.spaceID).OnClick(func() {
										m.spaceID = sp.ID
										a.modelChanged()
									})
								}
							})
							spBtn.Key("card-modal-space").Style(style.Height(26), style.Padding(0, 8), style.Radius(7), style.Background(ink.Alpha(0.07)), style.Align(style.Center), style.Gap(4), style.Cursor(style.CursorPointer)).Label(i18n.T("选择空间"))
							spBtn.Children(func() {
								ui.Text(spName).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.8)))
								ui.Icon(iconChevronDown).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.5)))
							})
						}
					})

				})

				// Live miniature card preview.
				type previewState struct {
					title, body, kind, spaceID string
					generation                 uint64
					source                     cards.Source
				}
				modelView(a, func() previewState {
					return previewState{m.title, m.body, m.kind, m.spaceID, a.cardGen, a.cardModalSource()}
				}, func() {
					prev := a.cardModalPreview()
					tint := cardKindAccent(prev.Kind, mt)
					prevBox := ui.Column().Style(style.Radius(11), style.Background(cardSurfaceFill(mt, false)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)), style.Padding(10, 12), style.Gap(5))
					if prev.Kind == cards.KindQuote {
						prevBox.Draw(func(p *ui.Painter, r ui.Rect) {
							p.Fill(ui.Rect{X: r.X, Y: r.Y + 6, W: 3, H: max(0, r.H-12)}, tint.Alpha(0.8), 1.5)
						})
						prevBox.Style(style.Padding(10, 12, 10, 15))
					}
					prevBox.Children(func() {
						ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							ui.Box().Style(style.Padding(1, 6), style.Radius(5), style.Background(tint.Alpha(0.14))).Children(func() {
								ui.Text(cardKindName(prev.Kind)).Style(style.FontSize(10.5), style.FontWeight(style.Semibold), style.TextColor(tint))
							})
							ui.Text(prev.Title).Style(style.FontSize(13), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.92)), style.Grow(1), style.SingleLine(true))
						})
						var draft cardDraftAssets
						if m.assets != nil {
							draft = *m.assets
						}
						a.cardBodyPreview(mt, prev, 12, 1.45, ink.Alpha(0.65), cardPreviewOptions{lines: 2, draftAssets: draft})
						if !prev.Source.Empty() {
							ui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
								ui.Icon(cardSourceIcon(prev.Source.Kind)).Style(style.FontSize(11), style.TextColor(mt.Accent))
								ui.Text(prev.Source.DisplayLabel()).Style(style.FontSize(11), style.TextColor(mt.Accent), style.SingleLine(true))
							})
						}
					})
				})

				modelView(a, a.cardModalKind, func() {
					// Kind segmented selector.
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Text(i18n.T("类型")).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.6)), style.Width(36))
						for _, k := range cards.AllKinds {
							k := k
							active := a.cardModalKind() == k
							b := ui.ButtonBase().Key("card-modal-kind:"+k).
								Style(style.Height(28), style.Padding(0, 10), style.Radius(8), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer)).Label(cardKindName(k))
							if active {
								b.Style(style.Background(accentFill(a.look)))
							} else {
								b.Style(style.Background(ink.Alpha(0.06)), style.Hover(style.Background(ink.Alpha(0.11))))
							}
							b.Children(func() {
								fg := ink.Alpha(0.78)
								if active {
									fg = white
								}
								ui.Icon(cardKindIcon(k)).Style(style.FontSize(12), style.TextColor(fg))
								ui.Text(cardKindName(k)).Style(style.FontSize(12), style.TextColor(fg))
							})
							b.OnClick(func() {
								m.kind = k
								m.kindManual = true
								a.modelChanged()
							})
						}
					})

				})
				// Title input.
				titleInp := a.textInput(&m.title).
					Placeholder(i18n.T("卡片标题（留空自动取正文首句）")).
					Key("card-modal-title").
					Style(style.Height(34), style.Radius(9), style.Padding(0, 10), style.FontSize(13.5), style.Background(field(mt)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)))
				a.glassInput(titleInp)
				titleInp.AutoFocus()

				// Tags chips + autocomplete input.
				ui.Column().Style(style.Gap(6)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
						ui.Text(i18n.T("标签")).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.6)), style.Width(36))
						modelView(a, func() string { return strings.Join(m.tags, "\x00") }, func() {
							for i, tag := range m.tags {
								idx := i
								tag := tag
								chip := ui.Row().Key("card-mtag:"+tag).Style(style.Height(24), style.Padding(0, 8), style.Radius(12), style.Background(mt.Accent.Alpha(0.15)), style.Align(style.Center), style.Gap(4))
								chip.Children(func() {
									ui.Text("#"+tag).Style(style.FontSize(11.5), style.TextColor(mt.Accent))
									rm := ui.ButtonBase().Key("card-mtag-rm:"+tag).Style(style.Width(14), style.Height(14), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(i18n.T("移除标签"))
									rm.Children(func() {
										ui.Icon(iconX).Style(style.FontSize(10), style.TextColor(mt.Accent))
									})
									rm.OnClick(func() {
										m.tags = slices.Delete(m.tags, idx, idx+1)
										a.modelChanged()
									})
								})
							}
						})
						tagInp := a.textInput(&m.tagInput).
							Placeholder(i18n.T("添加标签，回车确认…")).
							Key("card-modal-tag-input").
							Style(style.Grow(1), style.MinWidth(120), style.Height(28), style.Radius(8), style.Padding(0, 8), style.FontSize(12), style.Background(field(mt)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)))
						a.glassInput(tagInp)
						tagInp.ObserveInput(func(ev ui.InputEvent) {
							if ev.Kind == ui.InputKeyDown {
								if ev.Key == ui.KeyEnter && strings.TrimSpace(m.tagInput) != "" {
									a.addCardModalTag(m.tagInput)
									m.tagInput = ""
									a.modelChanged()
								} else if ev.Key == ui.KeyBackspace && m.tagInput == "" && len(m.tags) > 0 {
									m.tags = m.tags[:len(m.tags)-1]
									a.modelChanged()
								}
							}
						})
					})

					// Existing tag suggestions.
					type suggestionState struct{ space, tags, input string }
					modelView(a, func() suggestionState { return suggestionState{m.spaceID, strings.Join(m.tags, "\x00"), m.tagInput} }, func() {
						if suggestions := a.cardModalTagSuggestions(); len(suggestions) > 0 {
							ui.Row().Style(style.Padding(0, 0, 0, 42), style.Gap(5), style.Wrap(true)).Children(func() {
								for _, sug := range suggestions {
									sug := sug
									b := ui.ButtonBase().Key("card-tag-sug:"+sug).
										Style(style.Height(22), style.Padding(0, 7), style.Radius(10), style.Background(ink.Alpha(0.06)), style.Hover(style.Background(ink.Alpha(0.12))), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label("#" + sug)
									b.Children(func() {
										ui.Text("#"+sug).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.7)))
									})
									b.OnClick(func() {
										a.addCardModalTag(sug)
										m.tagInput = ""
										a.modelChanged()
									})
								}
							})
						}
					})

				})

				// Body textarea + add image button.
				ui.Column().Style(style.Gap(6)).Children(func() {
					ui.Row().Style(style.Align(style.Center)).Children(func() {
						ui.Text(i18n.T("卡片内容（支持 Markdown）")).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.6)), style.Grow(1))
						if a.win != nil {
							imgBtn := a.button("card-modal-add-img", i18n.T("添加图片…"), sbtnGhost, false)
							imgBtn.OnClick(func() { a.pickImageForCardModal() })
						}
					})
					bodyArea := a.textArea(&m.body).
						Placeholder(i18n.T("输入知识点、摘录、笔记或图片 Markdown…")).
						Key("card-modal-body").
						Style(style.Height(130), style.Radius(9), style.Padding(8, 10), style.FontSize(13), style.LineHeight(1.5), style.Background(field(mt)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)))
					a.glassInput(bodyArea)

				})

				// Source attribution bar + expandable manual source editor.
				ui.Column().Style(style.Gap(6)).Children(func() {
					type sourceLabel struct {
						source  cards.Source
						editing bool
					}
					modelView(a, func() sourceLabel { return sourceLabel{a.cardModalSource(), m.editSource} }, func() {
						src := a.cardModalSource()
						ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
							ui.Text(i18n.T("来源")).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.6)), style.Width(36))
							if !src.Empty() {
								ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(0, 9), style.Radius(7), style.Background(ink.Alpha(0.06)), style.Align(style.Center), style.Gap(6)).Children(func() {
									ui.Icon(cardSourceIcon(src.Kind)).Style(style.FontSize(12.5), style.TextColor(mt.Accent))
									ui.Text(src.DisplayLabel()).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.84)), style.Grow(1), style.SingleLine(true))
								})
							} else {
								ui.Text(i18n.T("未设置来源")).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.45)), style.Grow(1))
							}
							editSrcLbl := i18n.T("编辑来源")
							if m.editSource {
								editSrcLbl = i18n.T("收起")
							}
							toggleSrc := a.button("card-modal-src-toggle", editSrcLbl, sbtnGhost, false)
							toggleSrc.OnClick(func() {
								m.editSource = !m.editSource
								a.modelChanged()
							})
						})
					})
					type sourceFields struct {
						kind    string
						editing bool
					}
					modelView(a, func() sourceFields { return sourceFields{m.sourceKind, m.editSource} }, func() {
						if m.editSource {
							ui.Column().Style(style.Padding(10, 12), style.Radius(9), style.Background(ink.Alpha(0.04)), style.Gap(8)).Children(func() {
								ui.Row().Style(style.Gap(6)).Children(func() {
									for _, sk := range []struct{ id, name string }{
										{cards.SourceDoc, i18n.T("文档")},
										{cards.SourceEPUB, "EPUB"},
										{cards.SourceHTML, "HTML"},
										{cards.SourcePDF, "PDF"},
										{cards.SourceURL, i18n.T("网址")},
									} {
										sk := sk
										on := m.sourceKind == sk.id
										b := ui.ButtonBase().Key("card-src-kind:"+sk.id).Style(style.Height(24), style.Padding(0, 8), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label(sk.name)
										if on {
											b.Style(style.Background(accentFill(a.look)))
										} else {
											b.Style(style.Background(ink.Alpha(0.06)))
										}
										b.Children(func() {
											fg := ink.Alpha(0.75)
											if on {
												fg = white
											}
											ui.Text(sk.name).Style(style.FontSize(11.5), style.TextColor(fg))
										})
										b.OnClick(func() {
											m.sourceKind = sk.id
											a.modelChanged()
										})
									}
									ui.Spacer()
									clr := a.button("card-src-clear", i18n.T("清除"), sbtnGhost, false)
									clr.OnClick(func() {
										m.sourceSpace, m.sourceKind, m.sourcePath, m.sourceURL, m.sourceLoc, m.sourceLabel = "", "", "", "", "", ""
										a.modelChanged()
									})
								})
								if m.sourceKind == cards.SourceURL {
									uInp := a.textInput(&m.sourceURL).Placeholder("https://…").Key("card-src-url").Style(style.Height(30), style.Radius(7), style.Padding(0, 8), style.FontSize(12), style.Background(field(mt)))
									a.glassInput(uInp)
								} else {
									pInp := a.textInput(&m.sourcePath).Placeholder(i18n.T("空间内路径（如 书库/认知觉醒.epub）")).Key("card-src-path").Style(style.Height(30), style.Radius(7), style.Padding(0, 8), style.FontSize(12), style.Background(field(mt)))
									a.glassInput(pInp)
								}
								ui.Row().Style(style.Gap(8)).Children(func() {
									lblInp := a.textInput(&m.sourceLabel).Placeholder(i18n.T("出处显示名（如 《认知觉醒》第 5 章）")).Key("card-src-label").Style(style.Grow(1), style.Height(30), style.Radius(7), style.Padding(0, 8), style.FontSize(12), style.Background(field(mt)))
									a.glassInput(lblInp)
									locInp := a.textInput(&m.sourceLoc).Placeholder(i18n.T("定位（chapter=4 / page=12）")).Key("card-src-loc").Style(style.Width(170), style.Height(30), style.Radius(7), style.Padding(0, 8), style.FontSize(12), style.Background(field(mt)))
									a.glassInput(locInp)
								})
							})
						}
					})

				})

				// Footer actions.
				ui.Row().Style(style.Align(style.Center), style.Gap(8), style.MarginTop(4)).Children(func() {
					ui.Text(i18n.T("⌘↩ 保存 · Esc 取消")).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.48)), style.Grow(1))
					cancelBtn := a.button("card-modal-cancel", i18n.T("取消"), sbtnSecondary, false)
					cancelBtn.OnClick(func() {
						dismiss()
						a.modelChanged()
					})
					modelView(a, a.cardModalCanSave, func() {
						saveBtn := a.button("card-modal-save", i18n.T("保存卡片"), sbtnPrimary, !a.cardModalCanSave())
						saveBtn.OnClick(func() {
							a.saveCardModal()
						})
					})

				})
			})
		})
	})
}

func (a *App) cardModalTagSuggestions() []string {
	idx := a.ensureCardIndex()
	existing := idx.Tags(a.cardModal.spaceID)
	q := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(a.cardModal.tagInput, "#")))
	var out []string
	for _, tag := range existing {
		if slices.ContainsFunc(a.cardModal.tags, func(x string) bool { return strings.EqualFold(x, tag) }) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(tag), q) {
			continue
		}
		out = append(out, tag)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// cardPickerView renders the keyboard-navigable modal for inserting a
// knowledge card into the active document (Enter = live embed, ⌘Enter = plain
// blocks).
func (a *App) cardPickerView() {
	pk := &a.cardPicker
	a.spaceModal("card-picker", &pk.open, func(mt *ui.Theme) {
		ink := libraryInk(mt)

		ui.Column().Style(style.Width(580), style.MaxHeight(520), style.Gap(10)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Icon(iconLayers).Style(style.FontSize(16), style.TextColor(mt.Accent))
				ui.Text(i18n.T("插入知识卡片")).Style(style.FontSize(15), style.FontWeight(style.Semibold), style.Grow(1))
				modelView(a, func() bool { return pk.allSpaces }, func() { a.cardScopeToggle(mt, &pk.allSpaces, "picker-scope") })
			})

			filtered := func() []cards.Card {
				spID := ""
				if !pk.allSpaces && pk.target != nil && !pk.target.space.IsExternal() {
					spID = pk.target.space.ID
				}
				return a.ensureCardIndex().Query(cards.Filter{SpaceID: spID, Kind: pk.kind, Query: pk.query})
			}
			step := func(delta int) {
				if n := len(filtered()); n > 0 {
					pk.selected = (min(pk.selected, n-1) + delta + n) % n
					a.modelChanged()
				}
			}
			insert := func(plain bool) {
				if items := filtered(); pk.open && len(items) > 0 {
					pk.open = false
					a.insertCardIntoDoc(pk.target, items[min(pk.selected, len(items)-1)], plain)
					a.modelChanged()
				}
			}
			// Search field.
			searchRow := ui.Row().Style(style.Height(36), style.Radius(10), style.Padding(0, 10), style.Gap(7), style.Align(style.Center), style.Background(field(mt)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)))
			searchRow.Children(func() {
				ui.Icon(iconSearch).Style(style.FontSize(14), style.TextColor(ink.Alpha(0.5)))
				inp := a.textInput(&pk.query).Placeholder(i18n.T("搜索知识卡片（支持拼音、标签、来源）…"))
				inp.Key("card-picker-search").
					Style(style.Grow(1), style.FontSize(13), style.Background(style.Transparent), style.BorderWidth(0), style.Padding(0, 0))
				a.glassInput(inp.Element)
				inp.AutoFocus()
				inp.OnTextKey(func(k ui.TextKey) bool {
					switch {
					case k.Key == ui.KeyDown && k.Mods == 0:
						step(1)
					case k.Key == ui.KeyUp && k.Mods == 0:
						step(-1)
					case k.Key == ui.KeyEnter && k.Mods == ui.Cmd:
						insert(true)
					default:
						return false
					}
					return true
				})
				inp.OnSubmit(func() { insert(false) })
			})

			type results struct {
				query, kind string
				all         bool
				selected    int
				generation  uint64
			}
			modelView(a, func() results { return results{pk.query, pk.kind, pk.allSpaces, pk.selected, a.cardGen} }, func() {
				items := filtered()
				pk.selected = min(pk.selected, max(0, len(items)-1))
				ui.Shortcut(0, ui.KeyDown, func() { step(1) })
				ui.Shortcut(0, ui.KeyUp, func() { step(-1) })
				ui.Shortcut(0, ui.KeyEnter, func() { insert(false) })
				ui.Shortcut(ui.Cmd, ui.KeyEnter, func() { insert(true) })
				// Kind pills.
				ui.Row().Style(style.Gap(5)).Children(func() {
					for _, k := range append([]string{""}, cards.AllKinds...) {
						k := k
						active := pk.kind == k
						b := ui.ButtonBase().Key("picker-kind:"+k).
							Style(style.Height(25), style.Padding(0, 9), style.Radius(7), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label(cardKindName(k))
						if active {
							b.Style(style.Background(accentFill(a.look)))
						} else {
							b.Style(style.Background(ink.Alpha(0.06)), style.Hover(style.Background(ink.Alpha(0.1))))
						}
						b.Children(func() {
							fg := ink.Alpha(0.75)
							if active {
								fg = white
							}
							ui.Text(cardKindName(k)).Style(style.FontSize(11.5), style.TextColor(fg))
						})
						b.OnClick(func() {
							pk.kind = k
							pk.selected = 0
							a.modelChanged()
						})
					}
				})

				// Card grid (2 columns).
				if len(items) == 0 {
					ui.Column().Style(style.Height(200), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
						ui.Text(i18n.T("没有可插入的知识卡片")).Style(style.FontSize(13.5), style.TextColor(ink.Alpha(0.55)))
						newBtn := a.button("picker-empty-new", "+ "+i18n.T("新建并插入卡片"), sbtnPrimary, false)
						newBtn.OnClick(func() {
							pk.open = false
							a.openCardModal(cards.Card{}, true)
							a.cardModal.insertInto = pk.target
						})
					})
				} else {
					ui.ScrollView().Key("card-picker-scroll").Style(style.Height(290), style.MinHeight(120)).TrackScroll(pk.scroll.Track()).Children(func() {
						ui.Column().Style(style.Gap(8)).Children(func() {
							for i := 0; i < len(items); i += 2 {
								ui.Row().Style(style.Gap(8)).Children(func() {
									for j := i; j < min(len(items), i+2); j++ {
										idxItem := j
										c := items[j]
										sel := pk.selected == idxItem
										tint := cardKindAccent(c.Kind, mt)
										tile := ui.Column().Key("picker-tile:"+c.SpaceID+":"+c.ID).
											Style(style.Grow(1), style.MinWidth(0), style.Radius(10), style.Padding(10, 11), style.Gap(5), style.Background(cardSurfaceFill(mt, sel)), style.BorderWidth(1.5), style.BorderColor(cardSurfaceBorder(mt, sel)), style.Cursor(style.CursorPointer)).
											Style(style.Hover(style.Background(cardSurfaceHover(mt)))).Label(c.Title)
										tile.Children(func() {
											ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
												ui.Box().Style(style.Padding(1, 5), style.Radius(4), style.Background(tint.Alpha(0.14))).Children(func() {
													ui.Text(cardKindName(c.Kind)).Style(style.FontSize(10), style.FontWeight(style.Semibold), style.TextColor(tint))
												})
												ui.Text(c.Title).Style(style.FontSize(13), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.92)), style.Grow(1), style.SingleLine(true))
											})
											a.cardBodyPreview(mt, c, 11.5, 1.42, ink.Alpha(0.62), cardPreviewOptions{lines: 2})
											if !c.Source.Empty() {
												ui.Text(c.Source.DisplayLabel()).Style(style.FontSize(10.5), style.TextColor(mt.Accent), style.SingleLine(true))
											}
										})
										tile.OnClick(func() {
											if pk.selected == idxItem {
												pk.open = false
												a.insertCardIntoDoc(pk.target, c, false)
											} else {
												pk.selected = idxItem
												a.modelChanged()
											}
										})
									}
									if i+1 >= len(items) {
										ui.Box().Style(style.Grow(1), style.MinWidth(0))
									}
								})
							}
						})
					})
				}

				// Footer.
				ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					newBtn := a.button("picker-new-card", "+ "+i18n.T("新建卡片"), sbtnGhost, false)
					newBtn.OnClick(func() {
						pk.open = false
						a.openCardModal(cards.Card{}, true)
						a.cardModal.insertInto = pk.target
					})
					ui.Spacer()
					disabled := len(items) == 0 || pk.selected < 0 || pk.selected >= len(items)
					plainBtn := a.button("picker-insert-plain", i18n.T("普通内容 (⌘↩)"), sbtnSecondary, disabled)
					plainBtn.OnClick(func() {
						if !disabled {
							chosen := items[pk.selected]
							pk.open = false
							a.insertCardIntoDoc(pk.target, chosen, true)
						}
					})
					embedBtn := a.button("picker-insert-embed", i18n.T("引用嵌入 (↩)"), sbtnPrimary, disabled)
					embedBtn.OnClick(func() {
						if !disabled {
							chosen := items[pk.selected]
							pk.open = false
							a.insertCardIntoDoc(pk.target, chosen, false)
						}
					})
				})
			})
		})
	})
}

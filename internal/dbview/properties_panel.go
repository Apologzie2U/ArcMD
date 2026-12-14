package dbview

import (
	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PagePropertiesView renders a collapsible Notion-style 2-column property sheet
// for one database record inside Side/Center Peek or at the top of a full-page
// Markdown document belonging to a database.
func PagePropertiesView(
	store *database.Store,
	recordID string,
	st *State,
	collapsed *bool,
	opts Options,
) {
	c := ui.Current()
	if store == nil || st == nil {
		return
	}
	if store.SchemaSnapshot() == nil || store.Record(recordID) == nil {
		return
	}
	pal := paletteOf(ui.Untrack(func() *ui.Theme { return c.Theme() }))

	var revision *ui.Signal[uint64]
	initial, cancel := store.ObserveRevision(func(next uint64) {
		c.Post(func() {
			if revision != nil {
				revision.Set(next)
			}
		})
	})
	revision = ui.NewSignal(initial)
	ui.OnCleanup(cancel)

	folded := ui.NewSignal(collapsed != nil && *collapsed)
	expanded := func() bool { return !folded.Get() }

	var lastRev uint64 = initial
	revKey := func() uint64 {
		cur := revision.Get()
		busy := (st.Editing.Get() && st.EditRecordID.Get() == recordID) ||
			(st.EditPopoverOpen.Get() && st.ActivePopoverRecordID.Get() == recordID) ||
			st.AddPropOpen.Get()
		if busy {
			return lastRev
		}
		lastRev = cur
		return cur
	}

	ui.Column().Key("page-props:"+recordID).Style(s.Padding(8, 16, 4, 16), s.Gap(4)).Children(func() {
		ui.DynamicOn(revKey, func(uint64) {
			db := store.SchemaSnapshot()
			rec := store.Record(recordID)
			if db == nil || rec == nil {
				return
			}
			var editableProps []database.Property
			for _, p := range db.Properties {
				if p.Type == database.PropTitle {
					continue
				}
				editableProps = append(editableProps, p)
			}

			head := ui.Row().Key("props-toggle").Style(s.Height(28), s.Padding(0, 6), s.Radius(6), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer)).Role(ui.RoleButton).Expanded(expanded).
				Label(i18n.T("页面属性"))
			head.Style(s.Hover(s.Background(pal.RowHover)))
			head.Children(func() {
				chev := func() *ui.SVG {
					if folded.Get() {
						return iconChevronRight
					}
					return iconChevronDown
				}
				ui.Icon(chev).Style(s.FontSize(13), s.TextColor(pal.TextMuted))
				ui.Text(i18n.T("属性")).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(pal.TextMuted))
				ui.Textf("%d", len(editableProps)).Style(s.FontSize(11.5), s.TextColor(pal.TextMuted))
			})
			head.OnClick(func() {
				if collapsed != nil {
					*collapsed = !*collapsed
					folded.Set(*collapsed)
					if opts.OnPropsToggle != nil {
						opts.OnPropsToggle(*collapsed)
					}
				}
			})

			ui.Show(expanded, func() {
				ui.Column().Key("props-rows").Style(s.Gap(2), s.Padding(2, 0, 6, 0)).Children(func() {
					for _, prop := range editableProps {
						ui.Row().Key("prop-row:"+prop.ID).Style(s.MinHeight(32), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Row().Style(s.Width(128), s.NoShrink(true), s.Gap(6), s.Padding(4, 6), s.Align(s.Center)).Children(func() {
								ui.Icon(PropertyIcon(prop.Type)).Style(s.FontSize(13), s.TextColor(pal.TextMuted))
								ui.Text(prop.Name).Style(s.FontSize(12.5), s.TextColor(pal.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							})
							cellView(st, rec, prop, false, true, true, opts, pal)
						})
					}

					if !opts.ReadOnly {
						addBtn := ui.Row().Key("props-add").Style(s.Height(28), s.Padding(0, 6), s.Radius(6), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer))
						addBtn.Style(s.Hover(s.Background(pal.RowHover)))
						addBtn.Children(func() {
							ui.Icon(iconPlus).Style(s.FontSize(13), s.TextColor(pal.TextMuted))
							ui.Text(i18n.T("添加属性")).Style(s.FontSize(12.5), s.TextColor(pal.TextMuted))
						})
						addBtn.OnClick(func() {
							st.AddPropOpen.Set(!st.AddPropOpen.Peek())
							st.NewPropName = ""
						})
						ui.Show(st.AddPropOpen, func() {
							addPropertyPopover(addBtn, st, db, opts, pal)
						})
					}
				})
			})
			ui.Box().Style(s.Height(1), s.Background(pal.Border))
		})
	})
}

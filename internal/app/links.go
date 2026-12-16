package app

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fuzzy"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Links between documents are [[Name]] in their text (package wiki): ⌘-click
// opens the document named, or makes it when there is none; typing [[
// offers the documents; below each document are the ones linking to it;
// renaming a document renames the links to it.

func (a *App) spacesActiveFirst() []*space.Space {
	active := a.state.ActiveSpace()
	order := slices.Clone(a.state.Spaces)
	slices.SortStableFunc(order, func(x, y *space.Space) int {
		return b2i(y == active) - b2i(x == active)
	})
	return order
}

// eachDoc calls fn with every document of every space, the active space's
// first, until fn returns false.
func (a *App) eachDoc(fn func(sp *space.Space, n *vault.Node) bool) {
	active := a.state.ActiveSpace()
	for _, sp := range a.spacesActiveFirst() {
		var nodes []*vault.Node
		if sp == active {
			nodes = a.tree
		} else {
			nodes, _ = a.treeOf(sp)
		}
		if !visitDocNodes(nodes, func(n *vault.Node) bool { return fn(sp, n) }) {
			return
		}
	}
}

func visitDocNodes(nodes []*vault.Node, visit func(*vault.Node) bool) bool {
	for _, n := range nodes {
		if n.Dir {
			if !visitDocNodes(n.Children, visit) {
				return false
			}
		} else if !visit(n) {
			return false
		}
	}
	return true
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// findNamed resolves relative to the document's own space, even when a
// favorite is displayed in another space. Other spaces keep their saved order.
func (a *App) findNamed(name string) (*space.Space, string, bool) {
	id := a.state.ActiveSpace().ID
	if a.doc != nil {
		id = a.doc.space.ID
	}
	return a.findNamedFrom(id, name)
}

func (a *App) findNamedFrom(id, name string) (*space.Space, string, bool) {
	var candidates []place
	a.eachDoc(func(sp *space.Space, n *vault.Node) bool {
		if wiki.Same(n.Title(), name) {
			candidates = append(candidates, place{sp.ID, n.Path})
		}
		return true
	})
	priority := func(spaceID string) int {
		if spaceID == id {
			return -1
		}
		return slices.IndexFunc(a.state.Spaces, func(sp *space.Space) bool { return sp.ID == spaceID })
	}
	slices.SortFunc(candidates, func(x, y place) int {
		if d := priority(x.space) - priority(y.space); d != 0 {
			return d
		}
		return strings.Compare(x.rel, y.rel)
	})
	if len(candidates) == 0 {
		return nil, "", false
	}
	return a.state.Get(candidates[0].space), candidates[0].rel, true
}

// renameSources captures resolution before the file name changes. Identical
// labels in another space must keep referring to that space's own document.
func (a *App) renameSources(sp *space.Space, rel string) map[string]bool {
	allowed := map[string]bool{}
	for _, source := range a.state.Spaces {
		target, file, ok := a.findNamedFrom(source.ID, vault.Title(rel))
		allowed[source.ID] = ok && target == sp && file == rel
	}
	return allowed
}

// openWiki opens the document a [[link]] names, or makes it beside the
// open document when there is none.
func (a *App) openWiki(name string) {
	if sp, rel, ok := a.findNamed(name); ok {
		a.openAnywhere(sp.ID, rel)
		return
	}
	a.newDocNamed(a.currentDir(), name)
}

// newDocNamed makes a document titled name in the folder dir of the active
// space and opens it, its title written.
func (a *App) newDocNamed(dir, name string) {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || !a.confirmNavigation(func() { a.newDocNamed(dir, name) }) {
		return
	}
	doc := model.New()
	title := model.NewBlock("heading", strings.TrimSpace(name))
	title.Level = 1
	doc.Blocks = []*model.Block{title, model.NewBlock("paragraph", "")}
	err := doc.Validate()
	if err == nil {
		text := a.exportNewMarkdown(doc)
		var rel string
		if rel, err = vault.CreateFile(sp.Root, dir, name, ".md", text); err == nil {
			a.refreshTree()
			a.open(rel)
			if a.doc != nil && a.doc.rel == rel {
				a.doc.ensureBodyParagraph()
				end := a.doc.ed.Len()
				a.doc.ed.SetSelection(end, end)
				a.doc.ed.Focus()
			}
			return
		}
	}
	a.notify("新建「%s」失败。%v", name, err)
}

// wikiSuggest lists the documents whose names match what is typed of a
// [[link]], the best first.
func (a *App) wikiSuggest(typed string) []editor.WikiItem {
	return a.wikiSuggestFor(a.doc, typed)
}

func (a *App) wikiSuggestFor(d *document, typed string) []editor.WikiItem {
	type scored struct {
		item  editor.WikiItem
		score int
	}
	var out []scored
	seen := map[string]bool{}
	self := ""
	if d != nil {
		self = d.title()
	}
	a.eachDoc(func(sp *space.Space, n *vault.Node) bool {
		title := n.Title()
		key := strings.ToLower(title)
		if seen[key] || wiki.Same(title, self) && typed == "" {
			return true
		}
		s := 0
		if typed != "" {
			var ok bool
			if s, ok = fuzzy.Score(typed, title); !ok {
				return true
			}
		}
		seen[key] = true
		hint := sp.Name
		if dir := path.Dir(n.Path); dir != "." {
			hint += " / " + dir
		}
		out = append(out, scored{editor.WikiItem{Name: title, Hint: hint}, s})
		return true
	})
	slices.SortStableFunc(out, func(x, y scored) int { return y.score - x.score })
	items := make([]editor.WikiItem, 0, 8)
	for _, s := range out[:min(len(out), 8)] {
		items = append(items, s.item)
	}
	return items
}

// openTag shows the documents of a #tag in the command bar.
func (a *App) openTag(tag string) {
	a.openPalette()
	if a.split != nil {
		a.palette.pane = a.split.panes[a.split.active]
	}
	a.palette.query = "#" + tag
}

// live is the open document as search sees it.
func (a *App) live() *search.Live {
	if d := a.doc; d != nil && d.loadErr == nil {
		text, spans := d.plainTextAndCodeSpans()
		return &search.Live{Space: d.space.ID, Path: d.rel, Text: text, CodeSpans: spans}
	}
	return nil
}

// tagResults are the command bar's results for a query starting with #:
// the documents of the tag typed, then the tags matching it.
func (a *App) tagResults(q string) []action {
	name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "#"))
	var out []action
	if name != "" && a.tagCount(name) > 0 {
		tag := name
		out = append(out, action{kind: i18n.T("命令"), title: i18n.T("重命名或合并标签 #") + tag + "…", run: func() { a.openTagRename(tag) }})
	}
	if name != "" {
		for _, h := range a.liveIndex().Tagged(name, nil) {
			id, rel := h.Space, h.Path
			hint := a.docHint(id, rel)
			out = append(out, action{kind: i18n.T("标签"), title: vault.Title(rel), hint: hint, doc: place{id, rel},
				snippet: h.Snippet, match: h.Match, run: func() { a.openAnywhere(id, rel) }})
		}
	}
	for _, tc := range a.liveIndex().Tags(nil) {
		if name != "" {
			if _, ok := fuzzy.Score(name, tc.Name); !ok || strings.EqualFold(tc.Name, name) {
				continue
			}
		}
		tag := tc.Name
		out = append(out, action{kind: i18n.T("标签"), title: "#" + tag, hint: fmt.Sprintf(i18n.T("%d 篇文档"), tc.Count), run: func() {
			a.palette.open = true
			a.palette.query = "#" + tag
		}})
	}
	return out[:min(len(out), paletteLimit+searchLimit)]
}

// Footer content follows document/index revisions, not redraws or pane widths.
type pageFooterCache struct {
	ready            bool
	liveRevision     uint64
	location         place
	withoutBacklinks bool
	tags             []string
	hits             []search.Hit
}

// footerSettle is how long footers wait for typing on a long page to
// pause before they reread it: the page's tags and the live search index
// both need its whole text, which on a long page costs more than a frame.
const footerSettle = 400 * time.Millisecond

// footerLong is how many bytes of text make a page long enough for the
// footers to wait for it; a shorter page is reread at each keystroke.
const footerLong = 8 << 10

// settledFooter is footerData, except that while a long page is being
// typed in, footers keep what they last read until the typing pauses.
func (a *App) settledFooter(d *document) *pageFooterCache {
	cache := &d.footer
	if cache.ready && cache.location == (place{d.space.ID, d.rel}) {
		if wait := a.liveTyping(); wait > 0 {
			a.wakeModelAfter(wait)
			return cache
		}
	}
	return a.footerData(d)
}

// liveTyping is how long until a long page whose edits the live index
// has not read yet has gone unchanged for footerSettle; 0 when none has.
func (a *App) liveTyping() time.Duration {
	c := ui.Current()
	var wait time.Duration
	for _, d := range a.residentDocuments() {
		if d.loadErr != nil || d.isWhiteboard() || d.isDatabase() || d.ed.ByteLen() < footerLong {
			continue
		}
		rev := d.ed.Revision()
		if rev != d.typedRev {
			typedAt := c.Now()
			if d.editInputRev == rev && !d.editInputAt.IsZero() && !d.editInputAt.After(typedAt) {
				typedAt = d.editInputAt
			}
			d.typedRev, d.typedAt = rev, typedAt
		}
		if stamp, ok := a.search.liveDocs[d]; ok && stamp.revision == rev || !ok && !d.dirty() && d.savedSeq <= a.search.indexedSeq {
			continue
		}
		wait = max(wait, footerSettle-c.Now().Sub(d.typedAt))
	}
	return wait
}

func (a *App) footerData(d *document) *pageFooterCache {
	ix := a.liveIndex()
	location := place{d.space.ID, d.rel}
	cache := &d.footer
	stale := d.savedSeq > a.search.indexedSeq
	hideBacklinks := a.prefs != nil && a.prefs.HideBacklinks
	if !cache.ready || cache.liveRevision != a.search.liveRevision || cache.location != location || cache.withoutBacklinks != hideBacklinks {
		var tags []string
		hasTags := false
		if !d.dirty() && !stale {
			tags, hasTags = ix.TagsOf(location.space, location.rel)
		}
		if !hasTags {
			text, spans := d.plainTextAndCodeSpans()
			tags = wiki.TagNamesExcluding(text, spans)
		}
		var hits []search.Hit
		if !hideBacklinks {
			hits = ix.Backlinks(d.title(), search.Live{Space: location.space, Path: location.rel}, nil)
		}
		*cache = pageFooterCache{ready: true, liveRevision: a.search.liveRevision, location: location,
			withoutBacklinks: hideBacklinks,
			tags:             tags,
			hits:             hits}
	}
	return cache
}

// pageFooter is drawn below the open document: its tags and the documents
// linking to it.
func (a *App) pageFooter() {
	a.pageFooterFor(a.doc)
}

func (a *App) pageFooterFor(d *document) {
	if d == nil || d.isWhiteboard() || d.isDatabase() {
		return
	}

	type footer struct {
		rev                      uint64
		location                 place
		blank, dark, noBacklinks bool
	}
	ui.DynamicOn(func() footer {
		a.watchModel()
		data := a.settledFooter(d)
		return footer{data.liveRevision, data.location, d.ed.Blank(), a.paperDark, a.prefs != nil && a.prefs.HideBacklinks}
	}, func(footer) { a.drawPageFooter(d) })
}

func (a *App) drawPageFooter(d *document) {
	pg := pageStyle(a.paperDark)
	data := &d.footer
	tags, hits := data.tags, data.hits
	hideBacklinks := a.prefs != nil && a.prefs.HideBacklinks
	if hideBacklinks && len(tags) == 0 {
		return
	}
	if !hideBacklinks && len(hits) == 0 && len(tags) == 0 && d.ed.Blank() {
		return // a blank page shows its starter alone
	}
	ui.Column().Style(style.Gap(10)).Children(func() {
		ui.Box().Style(style.Height(1), style.Background(style.Palette.Border.Alpha(0.6)))
		if len(tags) > 0 {
			ui.Row().Key("page-tags").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				ui.Icon(iconHash).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
				for _, tag := range tags {
					bs := a.tagBadgeFor(d, tag, a.paperDark)
					bg := bs.Fill
					chip := ui.ButtonBase().Key("tag:"+tag).Style(style.Height(24), style.PaddingStart(9), style.PaddingEnd(10), style.Gap(5), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label(i18n.T("标签 ") + tag)
					chip.Style(style.Hover(style.Background(bs.HoverFill)))
					chip.Style(style.Background(bg))
					chip.Children(func() {
						ui.Box().Style(style.Width(6), style.Height(6)).Style(style.Radius(3), style.NoShrink(true), style.Background(bs.Dot))
						ui.Text(tag).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(bs.Text), style.SingleLine(true))
					})
					chip.OnClick(func() {
						a.activateDocument(d)
						a.openTag(tag)
					})
					a.contextMenu(chip, func(m *editor.PopupMenu) {
						menuItem(m, iconHash, i18n.T("查看使用此标签的文档")).OnClick(func() {
							a.activateDocument(d)
							a.openTag(tag)
						})
						menuItem(m, iconPencil, i18n.T("重命名或合并标签…")).OnClick(func() {
							a.openTagRename(tag)
						})
					})
				}
			})
		}
		if hideBacklinks {
			return
		}
		hideBacklinksAction := func() {
			a.toggleBacklinks()
			a.notify("已隐藏底部反向链接，可在「外观设置」或命令栏中重新开启。")
		}
		headerRow := ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(iconLink).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
			label := i18n.T("反向链接")
			if len(hits) > 0 {
				label = fmt.Sprintf(i18n.T("反向链接 · %d"), len(hits))
			}
			ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.Grow(1))
			hideBtn := ui.ButtonBase().Key("hide-backlinks").Style(style.Width(24), style.Height(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(pg.Hover))).Label(i18n.T("隐藏底部反向链接")).Tooltip(i18n.T("隐藏底部反向链接"))
			hideBtn.Children(func() {
				ui.Icon(iconEyeOff).Style(style.FontSize(13.5), style.TextColor(style.Palette.TextMuted.Alpha(0.65)))
			})
			hideBtn.OnClick(hideBacklinksAction)
		})
		a.contextMenu(headerRow, func(m *editor.PopupMenu) {
			menuItem(m, iconEyeOff, i18n.T("隐藏底部反向链接")).OnClick(hideBacklinksAction)
		})
		if len(hits) == 0 {
			ui.Text(i18n.T("还没有文档链接到这里。在其他文档中输入 [[ 即可链接到「")+d.title()+"」。").Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted.Alpha(0.8)))
			return
		}
		for _, h := range hits {
			id, rel := h.Space, h.Path
			row := ui.ButtonBase().Key("backlink:"+id+"/"+rel).Style(style.Padding(8, 10), style.Radius(8), style.Gap(4), style.Cursor(style.CursorPointer), style.Align(style.Stretch)).Label(i18n.T("打开 ") + vault.Title(rel))

			row.Style(style.Hover(style.Background(pg.Hover)))
			row.Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						fileIcon(rel, a.iconTitle(id, rel), 16)
						ui.Text(docName(vault.Title(rel))).Style(style.FontSize(14), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						if hint := a.docHint(id, rel); hint != "" {
							ui.Text(hint).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						}
					})
					s, m := h.Snippet, h.Match
					ui.RichText(func() {
						ui.Text(s[:m[0]])
						ui.Text(s[m[0]:m[1]]).Style(style.TextColor(style.Palette.Accent))
						ui.Text(s[m[1]:])
					}).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0))
				})
			})
			row.OnClick(func() {
				a.navigateInPane(d, func() { a.openAnywhere(id, rel) })
			})
		}
	})
}

// iconTitle is a document's title with its page icon before it, which
// docIcon shows in place of the letter.
func (a *App) iconTitle(spaceID, rel string) string {
	title := vault.Title(rel)
	icon := ""
	if d := a.residentDocument(spaceID, rel); d != nil && d.loadErr == nil && !d.isWhiteboard() && !d.isDatabase() {
		icon = d.ed.Doc.Icon
	} else {
		icon = a.search.index.Icon(spaceID, rel)
	}
	if icon == "" || leadingEmoji(title) != "" {
		return title
	}
	return icon + " " + title
}

// relink renames the links to the document titled from in every document
// linking to it to to, the open one through its editor, and says how many
// changed.
func (a *App) relink(from, to string, allowed map[string]bool) {
	if wiki.Same(from, to) || from == "" || to == "" {
		return
	}
	pairsBySpace := map[string][][2]string{}
	for spaceID, ok := range allowed {
		if ok {
			pairsBySpace[spaceID] = [][2]string{{from, to}}
		}
	}
	if len(pairsBySpace) == 0 {
		return
	}
	a.relinkSpacePairs(pairsBySpace, to)
}

// relinkDoc updates wikilinks and note embeds referencing the document moved or
// renamed from fromRel to toRel within sp. Path-based links (such as
// [[Notes/Ref]] and [[Notes/Ref.md]]) are rewritten in sp and in any allowed
// space that does not contain its own file at fromRel; bare title links
// ([[Ref]]) follow titleAllowed to preserve same-title disambiguation.
func (a *App) relinkDoc(sp *space.Space, fromRel, toRel string, titleAllowed map[string]bool) {
	if sp == nil || fromRel == "" || toRel == "" || fromRel == toRel {
		return
	}
	fromTitle := vault.Title(fromRel)
	toTitle := vault.Title(toRel)
	fromNoExt := strings.TrimSuffix(fromRel, vault.FileExt(fromRel))
	toNoExt := strings.TrimSuffix(toRel, vault.FileExt(toRel))

	var pathPairs [][2]string
	addPathPair := func(from, to string) {
		if from == "" || to == "" || wiki.Same(from, to) {
			return
		}
		for _, p := range pathPairs {
			if wiki.Same(p[0], from) {
				return
			}
		}
		pathPairs = append(pathPairs, [2]string{from, to})
	}
	if strings.Contains(fromNoExt, "/") {
		addPathPair(fromNoExt, toNoExt)
	}
	if vault.FileExt(fromRel) != "" {
		addPathPair(fromRel, toRel)
	}

	hasTitleChange := fromTitle != "" && toTitle != "" && !wiki.Same(fromTitle, toTitle)

	pairsBySpace := map[string][][2]string{}
	addSpacePair := func(spaceID, from, to string) {
		if from == "" || to == "" || wiki.Same(from, to) {
			return
		}
		for _, p := range pairsBySpace[spaceID] {
			if wiki.Same(p[0], from) {
				return
			}
		}
		pairsBySpace[spaceID] = append(pairsBySpace[spaceID], [2]string{from, to})
	}

	for _, p := range pathPairs {
		addSpacePair(sp.ID, p[0], p[1])
	}
	for spaceID, ok := range titleAllowed {
		if !ok {
			continue
		}
		if spaceID != sp.ID {
			if other := a.state.Get(spaceID); other != nil && !a.exists(other, fromRel) {
				for _, p := range pathPairs {
					addSpacePair(spaceID, p[0], p[1])
				}
			}
		}
		if hasTitleChange {
			addSpacePair(spaceID, fromTitle, toTitle)
		}
	}
	if len(pairsBySpace) == 0 {
		return
	}
	a.relinkSpacePairs(pairsBySpace, toTitle)
}

func (a *App) relinkSpacePairs(pairsBySpace map[string][][2]string, displayTo string) {
	if len(pairsBySpace) == 0 {
		return
	}
	namesBySpace := make(map[string][]string, len(pairsBySpace))
	for spaceID, pairs := range pairsBySpace {
		names := make([]string, 0, len(pairs))
		for _, p := range pairs {
			names = append(names, p[0])
		}
		namesBySpace[spaceID] = names
	}
	changed := 0
	resident := map[place]bool{}
	for _, d := range a.residentDocuments() {
		resident[place{d.space.ID, d.rel}] = true
		pairs := pairsBySpace[d.space.ID]
		if len(pairs) > 0 && d.loadErr == nil && !d.isDatabase() && wiki.ReferencesAny(d.plainText(), namesBySpace[d.space.ID]...) {
			if d.isWhiteboard() {
				if !d.boardReadOnly && d.board.RewriteWikiLinkPairs(pairs) {
					changed++
				}
			} else {
				if d.sourceHasPendingEdits() {
					d.syncSourceToModel()
				}
				rename := func(s string) string {
					out, _ := wiki.RenameMany(s, pairs)
					return out
				}
				if d.ed.Engine.MapText(rename) {
					if d.source {
						d.refreshSourceFromModel()
					}
					changed++
				}
			}
		}
	}
	var files []place
	seenFile := map[place]bool{}
	a.eachDoc(func(sp *space.Space, n *vault.Node) bool {
		if len(pairsBySpace[sp.ID]) > 0 {
			p := place{sp.ID, n.Path}
			seenFile[p] = true
			files = append(files, p)
		}
		return true
	})
	for _, sp := range a.state.Spaces {
		if len(pairsBySpace[sp.ID]) == 0 || sp.IsExternal() {
			continue
		}
		if docs, err := vault.List(sp.Root); err == nil {
			for _, d := range docs {
				p := place{sp.ID, d.Path}
				if !seenFile[p] {
					seenFile[p] = true
					files = append(files, p)
				}
			}
		}
	}
	for _, file := range files {
		if resident[file] || !vault.IsDocument(file.rel) || vault.IsPDF(file.rel) || vault.IsBook(file.rel) || vault.IsMDZ(file.rel) || vault.IsDatabase(file.rel) {
			continue
		}
		sp := a.state.Get(file.space)
		pairs := pairsBySpace[file.space]
		names := namesBySpace[file.space]
		text, err := readFile(sp, file.rel)
		if err != nil || (!vault.IsWhiteboard(file.rel) && !wiki.ReferencesAny(text, names...)) {
			continue
		}
		d := a.openDoc(sp, file.rel, text, false)
		if d.loadErr != nil {
			continue
		}
		if vault.IsWhiteboard(file.rel) && !wiki.ReferencesAny(d.plainText(), names...) {
			continue
		}
		var ok bool
		if d.isWhiteboard() {
			ok = d.board.RewriteWikiLinkPairs(pairs)
		} else {
			rename := func(s string) string {
				out, _ := wiki.RenameMany(s, pairs)
				return out
			}
			ok = d.ed.Engine.MapText(rename)
		}
		if !ok {
			continue
		}
		if err := d.save(); err != nil {
			a.notify("更新 %s 的双链失败。%v", file.rel, err)
			continue
		}
		changed++
	}

	if changed > 0 {
		a.refreshSearch()
		a.notify("已更新 %d 篇文档中指向「%s」的链接。", changed, displayTo)
	}
}

// relinkWhiteboardEmbed updates ![[old.excalidraw]] / ![](...) references in
// Markdown documents when a whiteboard file is renamed or moved inside sp.
func (a *App) relinkWhiteboardEmbed(sp *space.Space, oldRel, newRel string) {
	if sp == nil || oldRel == "" || newRel == "" || oldRel == newRel {
		return
	}
	if !vault.IsWhiteboard(oldRel) && !vault.IsPDF(oldRel) && !vault.IsBook(oldRel) {
		return
	}
	oldBase := path.Base(oldRel)
	newBase := path.Base(newRel)
	matchURL := func(docRel, raw string) (string, bool) {
		rawBase, frag, hasFrag := strings.Cut(raw, "#")
		if !vault.IsWhiteboard(rawBase) && !vault.IsPDF(rawBase) && !vault.IsBook(rawBase) {
			return "", false
		}
		clean := unescapeImagePath(strings.TrimSpace(rawBase))
		cleanNoSlash := strings.TrimPrefix(path.Clean(clean), "/")
		docDir := path.Dir(docRel)
		joined := cleanNoSlash
		if docDir != "." && !strings.HasPrefix(clean, "/") {
			joined = path.Clean(path.Join(docDir, clean))
		}
		if clean != oldBase && cleanNoSlash != oldRel && joined != oldRel {
			return "", false
		}
		var out string
		switch {
		case clean == oldBase && path.Dir(oldRel) == path.Dir(newRel):
			out = newBase
		case strings.HasPrefix(clean, "/"):
			out = "/" + newRel
		default:
			out = newRel
		}
		if hasFrag {
			out += "#" + frag
		}
		return out, true
	}
	resident := map[string]bool{}
	for _, d := range a.residentDocuments() {
		if d.space != sp {
			continue
		}
		resident[d.rel] = true
		if d.loadErr != nil || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() || d.ed.ReadOnly {
			continue
		}
		urls := map[string]string{}
		for _, u := range d.ed.ImageURLs() {
			if nu, ok := matchURL(d.rel, u); ok {
				urls[u] = nu
			}
		}
		if len(urls) > 0 {
			d.ed.RelocateImages(urls)
		}
	}
	if sp.IsExternal() {
		return
	}
	docs, err := vault.List(sp.Root)
	if err != nil {
		return
	}
	for _, info := range docs {
		if resident[info.Path] || vault.IsWhiteboard(info.Path) || vault.IsPDF(info.Path) || vault.IsBook(info.Path) || vault.IsMDZ(info.Path) || vault.IsDatabase(info.Path) {
			continue
		}
		text, rErr := readFile(sp, info.Path)
		if rErr != nil || !strings.Contains(text, oldBase) {
			continue
		}
		d := a.openDoc(sp, info.Path, text, false)
		if d.loadErr != nil {
			continue
		}
		urls := map[string]string{}
		for _, u := range d.ed.ImageURLs() {
			if nu, ok := matchURL(info.Path, u); ok {
				urls[u] = nu
			}
		}
		if len(urls) > 0 {
			d.ed.RelocateImages(urls)
			_ = d.save()
		}
	}
}

type noteSectionMove struct {
	src, dst *space.Space
	from, to string
}

func noteSectionURL(raw string, targetSpace *space.Space, targetRel string, hostSpace *space.Space) string {
	target, _, ok := wiki.ParseSectionRef(raw)
	if !ok {
		return raw
	}
	if wiki.IsCardEmbedRef(raw) && targetSpace == hostSpace {
		return cards.EmbedRef(targetRel)
	}
	if !vault.IsMarkdown(target) && strings.EqualFold(path.Ext(targetRel), ".md") {
		stripped := strings.TrimSuffix(targetRel, path.Ext(targetRel))
		if _, _, valid := wiki.ParseSectionRef(stripped + "#h"); valid {
			targetRel = stripped
		}
	}
	if targetSpace == hostSpace {
		targetRel = "/" + targetRel
	} else {
		targetRel = path.Base(targetRel)
	}
	_, suffix, hasSuffix := strings.Cut(raw, "#")
	if !hasSuffix {
		return targetRel
	}
	return targetRel + "#" + suffix
}

func (a *App) rebaseNoteSection(raw string, src *space.Space, hostRel string, dst *space.Space, move noteSectionMove) string {
	sp, rel, _, err := a.resolveNoteSection(&document{space: src, rel: hostRel}, raw)
	if err != nil {
		return raw
	}
	if sp == move.src && within(rel, move.from) {
		sp, rel = move.dst, move.to+rel[len(move.from):]
	}
	return noteSectionURL(raw, sp, rel, dst)
}

func (a *App) noteSectionBeforeMove(source *document, raw string, move noteSectionMove, spaceDocs func(*space.Space) []vault.Doc) (*space.Space, string, bool) {
	target, heading, ok := wiki.ParseSectionRef(raw)
	if !ok {
		return nil, "", false
	}
	if heading == "" {
		target = "/" + strings.TrimPrefix(target, "/")
	}
	exists := func(sp *space.Space, rel string) bool {
		if !isNoteSectionDocument(rel) {
			return false
		}
		physicalSpace, physicalRel := sp, rel
		if sp == move.src && within(rel, move.from) {
			physicalSpace, physicalRel = move.dst, move.to+rel[len(move.from):]
		} else if sp == move.dst && within(rel, move.to) {
			return false
		}
		full, err := resolveFile(physicalSpace, physicalRel)
		if err != nil {
			return false
		}
		info, err := os.Stat(full)
		return err == nil && !info.IsDir()
	}
	if !source.space.IsExternal() {
		docDir := path.Dir(source.rel)
		if docDir == "." {
			docDir = ""
		}
		var candidates []string
		rootRel := strings.TrimPrefix(target, "/")
		if !strings.HasPrefix(target, "/") && docDir != "" {
			candidates = append(candidates, path.Join(docDir, target))
		}
		if len(candidates) == 0 || candidates[0] != rootRel {
			candidates = append(candidates, rootRel)
		}
		for _, candidate := range candidates {
			for _, rel := range noteTargetCandidates(candidate) {
				if exists(source.space, rel) {
					return source.space, rel, true
				}
			}
		}
	}
	if strings.Contains(target, "/") {
		return nil, "", false
	}
	lookup := noteLookupName(target)
	var candidates []place
	for _, sp := range a.state.Spaces {
		for _, doc := range spaceDocs(sp) {
			id, rel := sp.ID, doc.Path
			if sp == move.dst && within(rel, move.to) {
				id, rel = move.src.ID, move.from+rel[len(move.to):]
			}
			if wiki.Same(vault.Title(rel), lookup) {
				candidates = append(candidates, place{id, rel})
			}
		}
	}
	priority := func(id string) int {
		if id == source.space.ID {
			return -1
		}
		return slices.IndexFunc(a.state.Spaces, func(sp *space.Space) bool { return sp.ID == id })
	}
	slices.SortFunc(candidates, func(first, second place) int {
		if diff := priority(first.space) - priority(second.space); diff != 0 {
			return diff
		}
		return strings.Compare(first.rel, second.rel)
	})
	if len(candidates) == 0 {
		return nil, "", false
	}
	first := candidates[0]
	if !isNoteSectionDocument(first.rel) {
		return nil, "", false
	}
	return a.state.Get(first.space), first.rel, true
}

func (a *App) relinkNoteSectionFiles(move noteSectionMove, skipMoving bool) {
	if move.src == nil || move.dst == nil || move.src.IsExternal() || move.dst.IsExternal() || vault.IsDocument(move.from) && !vault.IsMarkdown(move.from) {
		return
	}
	cachedDocs := map[string][]vault.Doc{}
	spaceDocs := func(sp *space.Space) []vault.Doc {
		if docs, ok := cachedDocs[sp.ID]; ok {
			return docs
		}
		var docs []vault.Doc
		if sp.IsExternal() {
			for rel := range sp.ExternalFiles {
				docs = append(docs, vault.Doc{Path: rel})
			}
		} else if list, err := vault.List(sp.Root); err == nil {
			docs = list
		}
		cachedDocs[sp.ID] = docs
		return docs
	}
	resident := map[place]bool{}
	rewrite := func(d *document) bool {
		if d.loadErr != nil || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() || d.ed.ReadOnly {
			return false
		}
		before := &document{space: d.space, rel: d.rel}
		if d.space == move.dst && within(d.rel, move.to) {
			before.space, before.rel = move.src, move.from+d.rel[len(move.to):]
		}
		urls := map[string]string{}
		references := d.ed.ImageURLs()
		if d.sourceHasPendingEdits() {
			doc := editor.ImportMarkdown(d.preview)
			doc.MapImages(func(raw string) string {
				if !slices.Contains(references, raw) {
					references = append(references, raw)
				}
				return raw
			})
		}
		for _, raw := range references {
			sp, rel, ok := a.noteSectionBeforeMove(before, raw, move, spaceDocs)
			if !ok || sp != move.src || !within(rel, move.from) {
				continue
			}
			next := noteSectionURL(raw, move.dst, move.to+rel[len(move.from):], d.space)
			if next != raw {
				urls[raw] = next
			}
		}
		if len(urls) == 0 {
			return false
		}
		if d.sourceHasPendingEdits() {
			d.syncSourceToModel()
		}
		d.ed.RelocateImages(urls)
		if d.source {
			d.refreshSourceFromModel()
		}
		return true
	}
	for _, d := range a.residentDocuments() {
		resident[place{d.space.ID, d.rel}] = true
		if skipMoving && (d.space == move.src && within(d.rel, move.from) || d.space == move.dst && within(d.rel, move.to)) {
			continue
		}
		rewrite(d)
	}
	for _, sp := range a.state.Spaces {
		if sp.IsExternal() {
			continue
		}
		for _, info := range spaceDocs(sp) {
			isArcmd := strings.EqualFold(path.Ext(info.Path), ".arcmd")
			if resident[place{sp.ID, info.Path}] || skipMoving && sp == move.dst && within(info.Path, move.to) || (!vault.IsMarkdown(info.Path) && !isArcmd) {
				continue
			}
			text, err := readFile(sp, info.Path)
			if err != nil {
				continue
			}
			if isArcmd {
				if !strings.Contains(text, `"image"`) {
					continue
				}
			} else if !strings.Contains(text, "![[") {
				continue
			}
			d := a.openDoc(sp, info.Path, text, false)
			if rewrite(d) {
				if err := d.save(); err != nil {
					a.notify("更新 %s 的双链失败。%v", info.Path, err)
				}
			}
		}
	}
}

// previewWikiFor resolves in the source note's space and prefers live editors,
// so previews include unsaved changes without changing navigation or selection.
func (a *App) previewWikiFor(source *document, name string) editor.WikiPreview {
	p := editor.WikiPreview{Title: name, Missing: true}
	if source == nil {
		return p
	}
	sp, rel, ok := a.findNamedFrom(source.space.ID, name)
	if !ok {
		return p
	}
	p.Location = sp.Name + " / " + rel
	var plain string
	if d := a.residentDocument(sp.ID, rel); d != nil {
		if d.loadErr != nil {
			p.Text = i18n.T("无法读取这篇笔记")
			p.Missing = false
			return p
		}
		if d.isWhiteboard() {
			plain = d.board.Scene.PlainText()
		} else if d.isDatabase() {
			plain = d.plainText()
		} else {
			plain = d.ed.Committed().PlainText()
		}
	} else if indexed, ok := a.liveIndex().TextOf(sp.ID, rel); ok {
		plain = indexed
	} else {
		raw, err := readFile(sp, rel)
		if err != nil {
			p.Text = i18n.T("无法读取这篇笔记")
			p.Missing = false
			return p
		}
		extracted, err := extractText(rel, raw)
		if err != nil {
			p.Text = i18n.T("无法读取这篇笔记")
			p.Missing = false
			return p
		}
		plain = extracted.Text
	}
	text := []rune(plain)
	if len(text) > 500 {
		text = append(text[:500], '…')
	}
	p.Text, p.Missing = string(text), false
	return p
}

package app

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/trashbin"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo"
)

// cardLibraryState holds the UI filter and selection state of the Library's
// "卡片" page.
type cardLibraryState struct {
	allSpaces  bool
	query      string
	kind       string // "" for all, or cards.Kind*
	tags       []string
	sourceKey  string
	selectedID string
	selectedSp string
	scroll     uistate.ScrollPosition
	detailOpen bool
	sourceMenu bool
}

// cardModalState holds the state of the Create / Edit Knowledge Card dialog.
type cardModalState struct {
	open        bool
	isNew       bool
	spaceID     string
	origRel     string
	origID      string
	original    cards.Card
	assets      *cardDraftAssets
	created     time.Time
	extraYAML   string
	title       string
	kind        string
	kindManual  bool
	tags        []string
	tagInput    string
	body        string
	sourceSpace string
	sourceKind  string
	sourcePath  string
	sourceURL   string
	sourceLoc   string
	sourceLabel string
	editSource  bool
	insertInto  *document
}

// cardPickerState holds the state of the Insert Knowledge Card picker dialog.
type cardPickerState struct {
	open      bool
	target    *document
	query     string
	kind      string
	allSpaces bool
	selected  int
	scroll    uistate.ScrollPosition
}

func (a *App) cardSpaceRefs() []cards.SpaceRef {
	if a.state == nil {
		return nil
	}
	refs := make([]cards.SpaceRef, 0, len(a.state.Spaces))
	for _, sp := range a.state.Spaces {
		if sp == nil || sp.IsExternal() || strings.TrimSpace(sp.Root) == "" {
			continue
		}
		refs = append(refs, cards.SpaceRef{ID: sp.ID, Name: sp.Name, Root: sp.Root})
	}
	return refs
}

func (a *App) ensureCardIndex() *cards.Index {
	if a.cardIndex == nil {
		a.cardIndex = cards.NewIndex()
		a.cardIndex.Refresh(a.cardSpaceRefs())
	}
	return a.cardIndex
}

// refreshCards rescans all spaces' card directories incrementally and wakes
// any embedded card views or related-card sidebars.
func (a *App) refreshCards() {
	if a.cardIndex == nil {
		a.cardIndex = cards.NewIndex()
	}
	a.cardIndex.Refresh(a.cardSpaceRefs())
	a.cardGen++
	a.noteRevision++
	a.invalidateCardNoteCache()
	a.modelChanged()
}

func (a *App) invalidateCardNoteCache() {
	for key, entry := range a.noteCache {
		if entry.resource != nil && cards.IsCardPath(entry.resource.rel) {
			a.releaseNoteResource(entry.resource)
			delete(a.noteCache, key)
		}
	}
	a.invalidateNoteTargets()
}

func (a *App) openCardsLibrary() {
	a.openLibrary(libCards)
}

func (a *App) openCardInLibrary(cardID, spaceID string) {
	a.cardUI.query, a.cardUI.sourceKey, a.cardUI.kind, a.cardUI.tags = "", "", "", nil
	a.cardUI.selectedID = cardID
	a.cardUI.selectedSp = spaceID
	a.cardUI.detailOpen = cardID != ""
	if sp := a.state.ActiveSpace(); sp != nil && spaceID != "" && spaceID != sp.ID {
		a.cardUI.allSpaces = true
	}
	a.openLibrary(libCards)
}

func (a *App) openCardModal(draft cards.Card, isNew bool) {
	a.ensureCardIndex()
	spID := draft.SpaceID
	if spID == "" {
		if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() {
			spID = sp.ID
		} else {
			for _, s := range a.state.Spaces {
				if s != nil && !s.IsExternal() {
					spID = s.ID
					break
				}
			}
		}
	}
	kind := draft.Kind
	if !cards.ValidKind(kind) {
		kind = cards.InferKind(draft.Body, draft.Source)
	}
	title := strings.TrimSpace(draft.Title)
	if title == "" && isNew {
		title = cards.DefaultTitle(draft.Body, draft.Source)
		if title == "未命名卡片" {
			title = ""
		}
	}
	a.cardModal = cardModalState{
		open:        true,
		isNew:       isNew,
		spaceID:     spID,
		origRel:     draft.RelPath,
		original:    draft,
		assets:      &cardDraftAssets{},
		sourceSpace: draft.SourceSpaceID(),
		origID:      draft.ID,
		created:     draft.Created,
		extraYAML:   draft.ExtraYAML,
		title:       title,
		kind:        kind,
		kindManual:  !isNew,
		tags:        slices.Clone(draft.Tags),
		body:        draft.Body,
		sourceKind:  draft.Source.Kind,
		sourcePath:  draft.Source.Path,
		sourceURL:   draft.Source.URL,
		sourceLoc:   draft.Source.Locator,
		sourceLabel: draft.Source.Label,
		editSource:  false,
	}
	a.modelChanged()
}

func (a *App) openNewCardModal() {
	a.openCardModal(cards.Card{}, true)
}

func (a *App) openCreateCardFromSelection(d *document, text, imgURL, blockID string) {
	var body strings.Builder
	var src cards.Source
	spaceID := ""
	if d != nil && d.space != nil {
		if !d.space.IsExternal() {
			spaceID = d.space.ID
		}
		src.SpaceID = d.space.ID
		src.Kind = cards.SourceDoc
		src.Path = d.rel
		src.Label = d.title()
		if ed := d.activeRichEditor(); blockID != "" && ed != nil {
			if leaf, ok := ed.LeafByID(blockID); ok {
				blockID = leaf.Owner
			}
			for _, blk := range ed.Doc.Blocks {
				if blk != nil && blk.ID == blockID {
					src.Locator = "block=" + editor.BlockExcerpt(blk)
					break
				}
			}
		}
		// Check if document itself is a web clip with a source URL in frontmatter.
		if d.ed != nil && strings.Contains(d.ed.Doc.Frontmatter, "source:") {
			for _, line := range strings.Split(d.ed.Doc.Frontmatter, "\n") {
				k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
				if ok && strings.EqualFold(strings.TrimSpace(k), "source") {
					u := strings.Trim(strings.TrimSpace(v), `"'`)
					if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
						src.Kind = cards.SourceURL
						src.URL = u
						src.Path = ""
						break
					}
				}
			}
		}
	}

	var assets cardDraftAssets
	if imgURL != "" {
		resolvedImg := imgURL
		if d != nil && !isRemoteImageURL(imgURL) && !strings.HasPrefix(imgURL, "data:") {
			asset, err := locateCardAsset(d.space, d.rel, imgURL)
			if err != nil {
				a.notify("插入 %s 失败。%v", imgURL, err)
				return
			}
			data, err := asset.readImage(maxLocalImageBytes)
			if err != nil {
				a.notify("插入 %s 失败。%v", imgURL, err)
				return
			}
			resolvedImg = assets.add(filepath.Base(asset.name), data, "")
		}
		body.WriteString("![")
		body.WriteString(strings.NewReplacer("\\", "\\\\", "]", "\\]").Replace(strings.TrimSpace(text)))
		body.WriteString("](")
		body.WriteString(resolvedImg)
		body.WriteString(")")
		if strings.TrimSpace(text) != "" {
			body.WriteString("\n\n")
			body.WriteString(strings.TrimSpace(text))
		}
	} else if strings.TrimSpace(text) != "" {
		markdown, err := assets.stageSelectionImages(d, strings.TrimSpace(text))
		if err != nil {
			a.notify("部分图片未复制，已保留原引用。%v", err)
		}
		body.WriteString(markdown)
	}

	draft := cards.Card{
		SpaceID: spaceID,
		Source:  src,
		Body:    body.String(),
	}
	draft.Kind = cards.InferKind(draft.Body, draft.Source)
	a.openCardModal(draft, true)
	a.cardModal.assets = &assets
}

func (a *App) openCreateCardFromBook(d *document, text, locator, label string) {
	if d == nil || d.space == nil {
		return
	}
	srcKind := cards.SourceEPUB
	if vault.IsHTML(d.rel) {
		srcKind = cards.SourceHTML
	}
	spaceID := ""
	if !d.space.IsExternal() {
		spaceID = d.space.ID
	}
	draft := cards.Card{
		SpaceID: spaceID,
		Kind:    cards.KindQuote,
		Source: cards.Source{
			Kind:    srcKind,
			SpaceID: d.space.ID,
			Path:    d.rel,
			Locator: locator,
			Label:   label,
		},
		Body: strings.TrimSpace(text),
	}
	a.openCardModal(draft, true)
}

func (a *App) openCreateCardFromPDFCrop(d *document, imgData []byte, extractedText string, pageIndex int) {
	if d == nil || d.space == nil || len(imgData) == 0 {
		return
	}
	spaceID := ""
	if !d.space.IsExternal() {
		spaceID = d.space.ID
	}
	var assets cardDraftAssets
	name := fmt.Sprintf("pdf-p%d-%s.png", pageIndex+1, cards.NewID())
	url := assets.add(name, imgData, "")
	var body strings.Builder
	body.WriteString("![](" + url + ")")
	if txt := strings.TrimSpace(extractedText); txt != "" {
		body.WriteString("\n\n")
		body.WriteString(txt)
	}
	label := fmt.Sprintf("%s · %s", d.title(), fmt.Sprintf(i18n.T("第 %d 页"), pageIndex+1))
	draft := cards.Card{
		SpaceID: spaceID,
		Source: cards.Source{
			Kind:    cards.SourcePDF,
			SpaceID: d.space.ID,
			Path:    d.rel,
			Locator: fmt.Sprintf("page=%d", pageIndex+1),
			Label:   label,
		},
		Body: body.String(),
	}
	draft.Kind = cards.InferKind(draft.Body, draft.Source)
	a.openCardModal(draft, true)
	a.cardModal.assets = &assets
}

func (a *App) pickImageForCardModal() {
	assets := a.cardModal.assets
	if assets == nil || a.win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   a.win,
			Title:    i18n.T("选择卡片图片"),
			Multiple: false,
			Filters:  []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "svg"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		src := paths[0]
		data, err := os.ReadFile(src)
		a.win.Update(func() {
			if !a.cardModal.open || a.cardModal.assets != assets {
				return
			}
			if err != nil {
				a.notify("插入 %s 失败。%v", filepath.Base(src), err)
				return
			}
			url := assets.add(filepath.Base(src), data, a.cardModal.body)
			imgMD := "![](" + url + ")"
			if strings.TrimSpace(a.cardModal.body) == "" {
				a.cardModal.body = imgMD
			} else {
				a.cardModal.body = imgMD + "\n\n" + a.cardModal.body
			}
			if !a.cardModal.kindManual {
				a.cardModal.kind = cards.InferKind(a.cardModal.body, a.cardModalSource())
			}
			a.modelChanged()
		})
	}()
}

func (a *App) cardModalSource() cards.Source {
	m := &a.cardModal
	return cards.Source{
		SpaceID: m.sourceSpace,
		Kind:    strings.TrimSpace(m.sourceKind),
		Path:    strings.TrimSpace(m.sourcePath),
		URL:     strings.TrimSpace(m.sourceURL),
		Locator: strings.TrimSpace(m.sourceLoc),
		Label:   strings.TrimSpace(m.sourceLabel),
	}
}

func (a *App) cardModalCanSave() bool {
	m := &a.cardModal
	return strings.TrimSpace(m.title) != "" || strings.TrimSpace(m.body) != "" || !a.cardModalSource().Empty()
}

func (a *App) cardModalKind() string {
	m := &a.cardModal
	if m.kindManual && cards.ValidKind(m.kind) {
		return m.kind
	}
	return cards.InferKind(m.body, a.cardModalSource())
}

func (a *App) cardModalPreview() cards.Card {
	m := &a.cardModal
	src := a.cardModalSource()
	title := strings.TrimSpace(m.title)
	if title == "" {
		title = cards.DefaultTitle(m.body, src)
	}
	kind := a.cardModalKind()
	return cards.Card{
		ID:         m.origID,
		SpaceID:    m.spaceID,
		RelPath:    m.origRel,
		Title:      title,
		Kind:       kind,
		Tags:       slices.Clone(m.tags),
		Source:     src,
		Body:       m.body,
		Excerpt:    cards.PlainExcerpt(m.body, 180),
		CoverImage: cards.FirstImage(m.body),
	}
}

func (a *App) checkCardFile(sp *space.Space, card cards.Card) error {
	if d := a.residentDocument(sp.ID, card.RelPath); d != nil {
		d.waitAsyncSave()
		if d.hasLiveEdits() {
			return errors.New(i18n.T("卡片文档有尚未保存的修改，请先保存正文。"))
		}
	}
	raw, err := vault.Read(sp.Root, card.RelPath)
	if err == nil && !card.MatchesContent(raw) {
		return errConflict
	}
	return err
}

func (a *App) saveCardModal() bool {
	if !a.cardModal.open || !a.cardModalCanSave() {
		return false
	}
	m := &a.cardModal
	sp := a.state.Get(m.spaceID)
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		a.notify("请选择一个有效的本地空间")
		return false
	}
	// Commit any pending tag text before saving.
	if pending := strings.TrimSpace(strings.TrimPrefix(m.tagInput, "#")); pending != "" {
		a.addCardModalTag(pending)
		m.tagInput = ""
	}
	src := a.cardModalSource()
	if src.Kind == "" && src.URL != "" {
		src.Kind = cards.SourceURL
	}
	if src.Kind == "" && src.Path != "" {
		switch {
		case vault.IsEPUB(src.Path):
			src.Kind = cards.SourceEPUB
		case vault.IsPDF(src.Path):
			src.Kind = cards.SourcePDF
		case vault.IsHTML(src.Path):
			src.Kind = cards.SourceHTML
		default:
			src.Kind = cards.SourceDoc
		}
	}
	c := cards.Card{
		ID:        m.origID,
		SpaceID:   sp.ID,
		SpaceName: sp.Name,
		RelPath:   m.origRel,
		Kind:      a.cardModalKind(),
		Title:     strings.TrimSpace(m.title),
		Tags:      slices.Clone(m.tags),
		Source:    src,
		Created:   m.created,
		Body:      m.body,
		ExtraYAML: m.extraYAML,
	}
	if !m.isNew {
		if err := a.checkCardFile(sp, m.original); err != nil {
			a.notify("保存知识卡片失败：%v", err)
			return false
		}
	}
	var copies cardAssetCopies
	if m.assets != nil && len(*m.assets) > 0 {
		body, err := m.assets.publish(sp, c.Body, &copies)
		if err != nil {
			copies.rollback()
			a.notify("保存知识卡片失败：%v", err)
			return false
		}
		c.Body = body
	}
	saved, oldRel, err := cards.Save(sp.Root, c)
	if err != nil {
		copies.rollback()
		a.notify("保存知识卡片失败：%v", err)
		return false
	}

	if oldRel != "" && oldRel != saved.RelPath {
		a.moved(sp, oldRel, saved.RelPath)
	}
	if live := a.residentDocument(sp.ID, saved.RelPath); live != nil {
		a.withDocument(live, a.checkDisk)
	}

	isNew := m.isNew
	if isNew {
		a.telemetryInc(telemetry.FeatCardsCreate)
	}
	insertInto := m.insertInto
	*m = cardModalState{}
	a.cardUI.selectedID = saved.ID
	a.cardUI.selectedSp = saved.SpaceID
	a.cardUI.detailOpen = true
	a.refreshCards()

	if insertInto != nil {
		if ed := a.insertCardIntoDoc(insertInto, saved, false); ed != nil {
			version := ed.Version()
			a.offerUndo(i18n.T("已插入知识卡片"), saved.Title, func() {
				if !a.isResidentDocument(insertInto) || cardTargetEditor(insertInto) != ed || ed.Version() != version || ed.Composing() || insertInto.sourceModeComposing() {
					a.notify("请在目标文档中撤销卡片插入。")
					return
				}
				ed.Undo()
				a.onEditorDocumentChange(insertInto)
			})
		}
	} else if isNew {
		a.offerUndo(i18n.T("已保存到卡片库"), saved.Title, func() {
			a.trashCard(saved)
		})
	} else {
		a.notify("已更新卡片「%s」", saved.Title)
	}
	return true
}

func (a *App) addCardModalTag(raw string) {
	tag := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	if tag == "" {
		return
	}
	for _, existing := range a.cardModal.tags {
		if strings.EqualFold(existing, tag) {
			return
		}
	}
	a.cardModal.tags = append(a.cardModal.tags, tag)
}

func (a *App) deleteCard(c cards.Card) {
	item, ok := a.trashCard(c)
	if !ok {
		return
	}
	a.offerUndo(i18n.T("已移到最近删除"), c.Title, func() {
		sp := a.state.Get(item.Space)
		if sp == nil {
			a.notify("空间已不存在")
			return
		}
		if _, err := a.bin.Restore(item, sp.Root); err != nil {
			a.notify("恢复「%s」失败。%v", item.Name(), err)
			return
		}
		a.refreshCards()
	})
}

func (a *App) trashCard(c cards.Card) (trashbin.Item, bool) {
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() {
		return trashbin.Item{}, false
	}
	if err := a.checkCardFile(sp, c); err != nil {
		a.notify("删除卡片失败：%v", err)
		return trashbin.Item{}, false
	}
	full, err := vault.Resolve(sp.Root, c.RelPath)
	if err != nil {
		a.notify("删除卡片失败：%v", err)
		return trashbin.Item{}, false
	}
	// Attachments stay in place and may also be used by another card.
	item, err := a.bin.AddFile(sp.ID, sp.Name, sp.Root, c.RelPath, time.Now())
	if err != nil {
		a.notify("删除卡片失败：%v", err)
		return trashbin.Item{}, false
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		_ = a.bin.Forget(item)
		a.notify("删除卡片失败：%v", err)
		return trashbin.Item{}, false
	}
	a.forgetRemovedFile(sp, c.RelPath)
	a.saveState()
	if a.cardUI.selectedID == c.ID && a.cardUI.selectedSp == c.SpaceID {
		a.cardUI.selectedID, a.cardUI.selectedSp = "", ""
		a.cardUI.detailOpen = false
	}
	a.refreshCards()
	return item, true
}

// Draft images stay in memory until Save chooses their final space. Only
// URLs still present in the edited Markdown are published.
type cardDraftAssets map[string][]byte

// Card attachments may be copied only from the source space, or from the
// source document's directory for a registered external file. Displaying a
// picture in the editor allows more paths than copying it into another space.
type cardAssetFile struct{ root, name string }

func locateCardAsset(sp *space.Space, docRel, url string) (cardAssetFile, error) {
	root, _, err := fileLocation(sp, docRel)
	if err != nil {
		return cardAssetFile{}, err
	}
	full, err := resolveSpaceImage(sp, docRel, url)
	if err != nil {
		return cardAssetFile{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return cardAssetFile{}, err
	}
	full, err = filepath.EvalSymlinks(full)
	if err != nil {
		return cardAssetFile{}, err
	}
	rel, err := filepath.Rel(root, full)
	if err != nil || !filepath.IsLocal(rel) {
		return cardAssetFile{}, vault.ErrOutside
	}
	return cardAssetFile{root, rel}, nil
}

func (file cardAssetFile) read(limit int64) ([]byte, error) {
	root, err := os.OpenRoot(file.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if limit > 0 {
		if data, _, ok := readRegularImageAt(root, file.name, limit); ok {
			return data, nil
		}
	}
	return nil, fmt.Errorf(i18n.T("附件无法读取或超过 %d MiB 的大小限制：%s"), maxLocalImageBytes>>20, filepath.Base(file.name))
}

func (file cardAssetFile) readImage(limit int64) ([]byte, error) {
	data, err := file.read(limit)
	if err == nil && !(isDisplayImageExt(file.name) && (strings.HasPrefix(http.DetectContentType(data), "image/") || looksLikeSVG(data))) {
		return nil, errors.New(i18n.T("图片路径无效，请重新选择图片。"))
	}
	return data, err
}

// Selection Markdown is relative to the source document. Stage actual image
// nodes, including HTML images emitted for resized or aligned illustrations.
func (assets *cardDraftAssets) stageSelectionImages(d *document, body string) (string, error) {
	if d == nil || d.space == nil {
		return body, nil
	}
	staged := map[string]string{}
	remaining := int64(maxLocalImageBytes)
	var firstErr error
	result, _ := mapCardImages(body, func(raw string) (string, error) {
		if dest, ok := staged[raw]; ok {
			return dest, nil
		}
		rel := unescapeImagePath(raw)
		if !isSafeRelativeImageRef(rel) || !isDisplayImageExt(rel) {
			return raw, nil
		}
		file, err := locateCardAsset(d.space, d.rel, raw)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return raw, nil
		}
		data, err := file.readImage(remaining)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return raw, nil
		}
		remaining -= int64(len(data))
		staged[raw] = assets.add(filepath.Base(file.name), data, body)
		return staged[raw], nil
	})
	return result, firstErr
}

func (assets *cardDraftAssets) add(filename string, data []byte, body string) string {
	if *assets == nil {
		*assets = make(cardDraftAssets)
	}
	name := assetName(filename)
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		url := "assets/" + escapeImagePath(name)
		if _, taken := (*assets)[url]; !taken && !strings.Contains(body, url) {
			(*assets)[url] = data
			return url
		}
		name = fmt.Sprintf("%s-%d%s", stem, i+1, ext)
	}
}

// Track only newly created files. Reused attachments can already be in use
// by another card and must survive a failed save or insertion.
type cardAssetCopies []string

func (copies *cardAssetCopies) write(root, dir, name string, data []byte) (string, error) {
	rel, made, _, err := publishCopy(root, dir, name, data, true)
	if made != "" {
		*copies = append(*copies, made)
	}
	return rel, err
}

func (copies cardAssetCopies) rollback() {
	for _, file := range copies {
		_ = os.Remove(file)
	}
}

func (assets cardDraftAssets) publish(sp *space.Space, body string, copies *cardAssetCopies) (string, error) {
	return mapCardImages(body, func(raw string) (string, error) {
		data, ok := assets[raw]
		if !ok {
			return raw, nil
		}
		rel, err := copies.write(sp.Root, path.Join(cards.DirName, assetsDir), path.Base(raw), data)
		return docRelativeURL(cards.DirName, rel), err
	})
}

// Re-export only when a real image URL changes. Literal examples, unrelated
// Markdown and unmodified blocks keep their original spelling.
func mapCardImages(body string, change func(string) (string, error)) (string, error) {
	doc := editor.ImportMarkdown(body)
	var err error
	changed := false
	doc.MapImages(func(raw string) string {
		if err != nil {
			return raw
		}
		var next string
		next, err = change(raw)
		changed = changed || next != raw
		return next
	})
	if err != nil || !changed {
		return body, err
	}
	return editor.ExportMarkdown(doc), nil
}

func (a *App) cardBodyForDocument(c cards.Card, target *document, copies *cardAssetCopies) (string, error) {
	src := a.state.Get(c.SpaceID)
	if src == nil {
		return "", fmt.Errorf("%s", i18n.T("来源文档所在空间不可用"))
	}
	root, targetRel, err := fileLocation(target.space, target.rel)
	if err != nil {
		return "", err
	}
	dir := parentDir(targetRel)
	return mapCardImages(c.Body, func(raw string) (string, error) {
		if _, _, section := wiki.ParseSectionRef(raw); section {
			if wiki.IsCardEmbedRef(raw) {
				return raw, nil
			}
			return a.rebaseNoteSection(raw, src, c.RelPath, target.space, noteSectionMove{}), nil
		}
		base, suffix, hasSuffix := strings.Cut(raw, "#")
		if !isSafeRelativeImageRef(unescapeImagePath(base)) {
			return raw, nil
		}
		decoded := unescapeImagePath(base)
		if !isDisplayImageExt(decoded) && !vault.IsDocument(decoded) {
			return raw, nil
		}
		file, err := locateCardAsset(src, c.RelPath, base)
		if err != nil {
			return "", err
		}
		rel := file.name
		if src != target.space {
			data, err := file.read(maxLocalImageBytes)
			if err != nil {
				return "", err
			}
			writeDir := path.Join(dir, assetsDir)
			if !target.space.IsExternal() && !cards.IsCardPath(targetRel) {
				writeDir = resolveDocAssetDest(target.space, dir, targetRel).writeDir
			}
			rel, err = copies.write(root, writeDir, escapeImagePath(filepath.Base(file.name)), data)
			if err != nil {
				return "", err
			}
		}
		url := docRelativeURL(dir, filepath.ToSlash(rel))
		if hasSuffix {
			url += "#" + suffix
		}
		return url, nil
	})
}

func cardTargetEditor(d *document) *editor.Editor {
	if d == nil || d.space == nil || d.isPDF() || d.isBook() || d.isDatabase() || d.isWhiteboard() || d.isMDZ() {
		return nil
	}
	ed := d.activeRichEditor()
	if ed == nil || ed.ReadOnly {
		return nil
	}
	return ed
}

func (a *App) openCardPicker() {
	if cardTargetEditor(a.doc) == nil {
		a.notify("请先打开一篇可编辑文档")
		return
	}
	a.refreshCards()
	a.cardPicker = cardPickerState{open: true, target: a.doc}
	a.modelChanged()
}

func (a *App) insertCardIntoActiveDoc(c cards.Card, asPlain bool) {
	a.insertCardIntoDoc(a.doc, c, asPlain)
}

func (a *App) insertCardIntoDoc(d *document, c cards.Card, asPlain bool) *editor.Editor {
	ed := cardTargetEditor(d)
	if ed == nil || !a.isResidentDocument(d) {
		a.notify("当前没有可编辑文档")
		return nil
	}
	var copies cardAssetCopies
	if asPlain || d.space.IsExternal() {
		body, err := a.cardBodyForDocument(c, d, &copies)
		if err != nil {
			copies.rollback()
			a.notify("插入 %s 失败。%v", c.Title, err)
			return nil
		}
		before := ed.Version()
		ed.InsertMarkdownBlocks(body)
		if ed.Version() == before {
			return nil
		}
		a.onEditorDocumentChange(d)
		a.notify("已插入卡片内容「%s」", c.Title)
		return ed
	}
	if c.SpaceID != d.space.ID {
		target := &document{space: d.space, rel: cards.DirName + "/_preview.md"}
		body, err := a.cardBodyForDocument(c, target, &copies)
		if err != nil {
			copies.rollback()
			a.notify("插入 %s 失败。%v", c.Title, err)
			return nil
		}
		c.Source.SpaceID = c.SourceSpaceID()
		c.ID, c.RelPath, c.SpaceID, c.SpaceName, c.Body = "", "", d.space.ID, d.space.Name, body
		saved, _, err := cards.Save(d.space.Root, c)
		if err != nil {
			copies.rollback()
			a.notify("保存知识卡片失败：%v", err)
			return nil
		}
		c = saved
		a.refreshCards()
	}
	ed.InsertCardEmbed(cards.EmbedRef(c.RelPath))
	a.onEditorDocumentChange(d)
	return ed
}

func (a *App) resolveCardByRef(source *document, ref string) (cards.Card, bool) {
	a.ensureCardIndex()
	target, ok := wiki.ParseCardRef(ref)
	if !ok {
		return cards.Card{}, false
	}
	spID := ""
	if source != nil && source.space != nil {
		spID = source.space.ID
	}
	clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(target, `\`, "/")), "/")
	for _, cand := range noteTargetCandidates(clean) {
		if c, found := a.cardIndex.FindByRel(spID, cand); found {
			return c, true
		}
	}
	return cards.Card{}, false
}

func (a *App) editCardByRef(source *document, ref string) {
	if c, ok := a.resolveCardByRef(source, ref); ok {
		a.openCardModal(c, false)
		return
	}
	a.notify("找不到对应的知识卡片")
}

func (a *App) convertCardEmbedToPlain(d *document, blockID, ref string) {
	ed := cardTargetEditor(d)
	if ed == nil {
		return
	}
	c, ok := a.resolveCardByRef(d, ref)
	if !ok {
		a.notify("找不到对应的知识卡片")
		return
	}
	var copies cardAssetCopies
	body, err := a.cardBodyForDocument(c, d, &copies)
	if err != nil {
		copies.rollback()
		a.notify("插入 %s 失败。%v", c.Title, err)
		return
	}
	if ed.ReplaceBlockWithMarkdown(blockID, body) {
		a.onEditorDocumentChange(d)
		a.notify("已转为普通内容")
	} else {
		copies.rollback()
	}
}

func (a *App) openCardSourceByRef(source *document, ref string) {
	if c, ok := a.resolveCardByRef(source, ref); ok {
		a.openCardSource(c)
		return
	}
	a.notify("找不到卡片出处")
}

func (a *App) revealCardByRef(source *document, ref string) {
	if c, ok := a.resolveCardByRef(source, ref); ok {
		a.openCardInLibrary(c.ID, c.SpaceID)
		return
	}
	a.openCardsLibrary()
}

// openCardSource navigates to the card's original book chapter, PDF page,
// document excerpt, or web URL.
func (a *App) openCardSource(c cards.Card) {
	src := c.Source
	if src.Empty() {
		a.notify("这张卡片没有记录来源")
		return
	}
	if src.Kind == cards.SourceURL && src.URL != "" {
		a.followLink(src.URL)
		return
	}
	sp := a.state.Get(c.SourceSpaceID())
	if sp == nil || src.Path == "" {
		a.notify("来源文档所在空间不可用")
		return
	}
	if a.library.open {
		a.closeLibrary()
	}
	instant := a.residentDocument(sp.ID, src.Path) == nil
	a.openAnywhere(sp.ID, src.Path, func(d *document) {
		if d == nil || d.loadErr != nil {
			return
		}
		url := "source" + path.Ext(src.Path) + "#" + strings.TrimPrefix(src.Locator, "#")
		switch {
		case d.isPDF():
			if _, page := editor.ParsePDFURLPage(url); page > 0 {
				d.pdf.GoToPage(page-1, instant)
			}
		case d.isBook():
			_, chapter, anchor := editor.ParseBookURLRef(url)
			if anchor != "" {
				d.book.GoToChapterAnchor(max(0, chapter-1), anchor, instant)
			} else if chapter > 0 {
				d.book.GoToChapter(chapter-1, instant)
			}
		case d.ed != nil:
			loc := strings.TrimPrefix(src.Locator, "block=")
			if loc != "" {
				for _, blk := range d.ed.Doc.Blocks {
					if blk != nil && (editor.BlockExcerpt(blk) == loc || strings.Contains(blk.Text(), loc)) {
						d.ed.Engine.Reveal(blk.ID)
						d.ed.ScrollToBlock(blk.ID)
						break
					}
				}
			}
		}
	})
}

// relatedCardsForDoc returns related cards whose source points to d.
func (a *App) relatedCardsForDoc(d *document) []cards.Card {
	if d == nil || d.space == nil || d.rel == "" {
		return nil
	}
	idx := a.ensureCardIndex()
	kind := cards.SourceDoc
	switch {
	case d.isPDF():
		kind = cards.SourcePDF
	case d.isBook():
		if vault.IsHTML(d.rel) {
			kind = cards.SourceHTML
		} else {
			kind = cards.SourceEPUB
		}
	}
	return idx.ForSource(d.space.ID, kind, d.rel)
}

func (a *App) relatedCardItemsForDoc(d *document) []editor.RelatedCardItem {
	list := a.relatedCardsForDoc(d)
	if len(list) == 0 {
		return nil
	}
	out := make([]editor.RelatedCardItem, len(list))
	for i, c := range list {
		out[i] = editor.RelatedCardItem{
			ID:      c.ID,
			SpaceID: c.SpaceID,
			RelPath: c.RelPath,
			Title:   c.Title,
			Kind:    c.Kind,
			Excerpt: c.Excerpt,
			Locator: c.Source.Locator,
			Tags:    c.Tags,
		}
	}
	return out
}

func (a *App) openRelatedCard(item editor.RelatedCardItem) {
	idx := a.ensureCardIndex()
	if c, ok := idx.FindByRel(item.SpaceID, item.RelPath); ok {
		a.openCardModal(c, false)
	}
}

// followCardSourceMove updates cards whose source.path points to a moved or
// renamed file/folder inside sp.
func (a *App) followCardSourceMove(sp *space.Space, from, to string) {
	if sp == nil || sp.IsExternal() || sp.Root == "" || from == to {
		return
	}
	changed := 0
	for _, store := range a.cardSpaceRefs() {
		n, err := store.UpdateSourcePath(sp.ID, from, to)
		changed += n
		if err != nil {
			a.notify("保存知识卡片失败：%v", err)
			break
		}
	}
	if changed > 0 {
		a.refreshCards()
	}
}

// cardCoverImage loads a card's cover image using the existing image resource
// pipeline so thumbnails render cleanly in the Card Library and Album view.
func (a *App) cardCoverImage(c cards.Card) editor.ImageResource {
	return a.cardImageResource(c, c.CoverImage, false)
}

func (a *App) cardImageResource(c cards.Card, url string, allowRemote bool) editor.ImageResource {
	if url == "" {
		return editor.ImageResource{}
	}
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() {
		return editor.ImageResource{}
	}
	rel := c.RelPath
	if rel == "" {
		rel = cards.DirName + "/_preview.md"
	}
	// Share decoded files, but resolve each reference against its own card.
	// A per-document attachment directory can give the same URL different images.
	if a.cardImgDocs == nil {
		a.cardImgDocs = map[string]*document{}
	}
	holder, ok := a.cardImgDocs[sp.ID]
	if !ok || holder.space != sp {
		holder = &document{space: sp, rel: rel, onImageChange: func() { a.cardGen++ }}
		a.cardImgDocs[sp.ID] = holder
	}
	if isRemoteImageURL(url) {
		if allowRemote {
			return a.remoteImageResource(holder, url)
		}
		// Scrolling the library, searching or editing a draft should not send
		// a request to a third-party image host. An open detail can fetch it.
		full := a.remoteImageCachePath(url)
		if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
			res := holder.imageResourceFrom(full, url, a.asyncPost())
			res.Local = false
			return res
		}
		return editor.ImageResource{Problem: editor.ImageRemote}
	}
	full, err := resolveDisplayImage(sp, rel, url)
	if err != nil {
		return editor.ImageResource{Problem: editor.ImageInvalid}
	}
	return holder.imageResourceFrom(full, full, a.asyncPost())
}

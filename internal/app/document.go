package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/dbview"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/Ciao1019/ArcMD/internal/imagecodec"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

const autosaveDelay = 700 * time.Millisecond

// document owns a rich model, its persisted baseline and export preview.
type document struct {
	space *space.Space
	rel   string
	// named is the name this session gave the file from its title; the file
	// keeps following the title while it has that name or 未命名's.
	named            string
	namedFor         string // the title it was named for
	diskText         string
	prefs            *prefs.Prefs
	lineEnding       editor.LineEnding
	source           bool
	ed               *editor.Editor
	mindMap          *editor.MindMap
	mapInitialized   bool
	mapFraction      float32
	mapVFraction     float32
	board            *editor.Board
	boardReadOnly    bool
	boardMentions    boardMentionCache
	boardBaseline    [32]byte
	dbView           *dbview.State
	dbBaseline       [32]byte
	dbSavedRev       uint64
	dbDirtySnapshot  bool
	pdf              *editor.PDFViewer
	pdfModNano       int64
	pdfSize          int64
	book             *editor.BookViewer
	bookModNano      int64
	bookSize         int64
	mdz              *mdzState
	mdzModNano       int64
	mdzSize          int64
	version          uint64
	edited           time.Time
	editInputAt      time.Time
	editInputVer     uint64
	editInputRev     uint64
	saveErr          error
	failedVersion    uint64
	baseline         [32]byte
	baselineSkeleton [32]byte
	baselinePending  bool
	// dirtyRev, dirtyKnown and dirtyNow remember dirty for a revision.
	dirtyRev                   uint64
	dirtyVersion               uint64
	dirtyKnown                 bool
	dirtyNow                   bool
	textDirtyKnown             bool
	skeletonDirty              bool
	textDirty                  map[string]bool
	baselineRuns               map[string][16]byte
	baselineOrigRuns           map[string][]model.Run
	loadErr                    error
	hasDocZoom                 bool
	docZoom                    float32
	baseZoom                   float32
	preview                    string
	previewScroll              sourceScrollPosition
	previewCaret               int
	previewCaretPending        bool
	previewScrollCenterPending bool
	previewEnteredY            float32
	sourceInit                 bool
	sourceSynced               string
	sourceObserved             string
	sourceSavedText            string
	comments                   *comments.Session
	commentsUnsub              func()
	commentsOpen               bool
	commentsFilter             string
	commentsShowResolved       bool
	commentsActiveID           string
	commentsHoverID            string
	commentsPopoverOpen        bool
	commentsPopoverThreadID    string
	commentsPopoverBlockID     string
	commentsPopoverAnchor      ui.Rect
	commentsComposing          bool
	commentsDraftFocus         bool
	commentsDraftSel           *editor.CommentSelection
	commentsDraftText          string
	commentsDraftTracker       *comments.Session
	commentsEditingThreadID    string
	commentsEditingReplyID     string
	commentsEditingText        string
	commentsEditingOriginal    comments.Reply
	commentsEditingFocus       bool
	commentsReplyBuf           map[string]*string
	commentsExpandedResolved   map[string]bool
	commentsErr                error
	sourceSavedKnown           bool
	sourceBaselineStale        bool
	sourceVersion              uint64
	sourceComposing            bool
	sourceFocusPending         bool
	sourceCaret                int
	sourceSelStart             int
	sourceSelEnd               int
	sourceCaretMoved           bool
	sourceCaretLineVer         uint64
	sourceCaretLinePos         int
	sourceCaretLine            int
	sourceCaretLineOK          bool
	sourceLines                ui.TextLines
	sourcePlain                string
	sourcePlainCodeSpans       [][2]int
	sourcePlainVer             uint64
	sourcePlainKnown           bool
	sourceTabOp                int
	sourceFind                 sourceFindState
	sourceHighlight            *editor.SourceHighlightCache
	sourceSplit                bool
	sourceSplitFrac            float32
	sourceSplitVFrac           float32
	sourcePreviewEd            *editor.Editor
	sourcePreviewText          string
	sourcePreviewRawBase       string
	sourcePreviewSyncedVer     uint64
	sourcePreviewMap           *editor.MarkdownSourceMap
	sourcePreviewAt            time.Time
	sourcePreviewDirty         bool
	sourcePreviewRichAt        time.Time
	sourcePreviewRichDirty     bool
	sourcePreviewLine          int
	sourcePreviewCaret         int
	sourcePreviewBlock         string
	sourcePreviewClickSeq      uint64
	sourceActiveSide           sourceActiveSide
	sourceClickPending         bool
	previewClickPending        bool
	sourceInRichStreak         bool
	sourceRichReplacePending   bool
	sourceRichReplaceText      string
	sourceViewHeight           float32
	sourceViewportH            float32
	sourceScrollLeader         sourceScrollSide
	sourceScrollSuppress       sourceScrollSide
	sourceScrollSuppressY      float32
	sourceSyncCacheKey         sourceSyncCacheKey
	sourceSyncCacheValid       bool
	sourceSyncAnchors          []sourceScrollAnchor
	sourceFlash                sourceFlashState
	modeSwitchPending          bool
	modeAt                     time.Time
	// conflict is set when the file changed elsewhere while the document
	// has unsaved edits, diskNow holding what the file says; missing when
	// the file went. Saving waits for the user either way (conflictBar).
	conflict bool
	diskNow  string
	missing  bool
	// historyStarted is set once the version the file had before this
	// session is kept; historyOff turns versions off (versions.go).
	// historyRoot overrides space.Root when ExternalHistory is enabled.
	historyStarted bool
	historyOff     bool
	historyRoot    string
	// Background autosave state: only touched on the main thread except the
	// buffered saveDone channel written once by the background worker.
	saving    bool
	saveDone  chan asyncSaveResult
	justSaved bool
	// Async image decode cache keyed by document-relative URL.
	imgCache             map[string]cachedImage
	imgDims              map[string]cachedImageDim
	imgClock             uint64
	suspendWhenUnmounted bool
	// Read-only card previews have no resident editor. Rebuild their retained
	// views when an asynchronous image load finishes.
	onImageChange func()
	// closed is set once the document is no longer resident, cancelling any
	// queued background image decodes and releasing cached bitmaps.
	closed atomic.Bool
	// plain is the text search sees, for plainRev (search.go).
	plain          string
	plainCodeSpans [][2]int
	plainRev       uint64
	plainKnown     bool
	// savedWrites counts successful disk writes of this document; notedWrites
	// and savedSeq keep search/footer views fresh while refreshSearch catches up.
	savedWrites uint64
	notedWrites uint64
	savedSeq    uint64
	// typedRev and typedAt are the last revision footers saw and when they
	// first saw it (liveTyping).
	typedRev uint64
	typedAt  time.Time
	footer   pageFooterCache
	// marks are the document's bookmarks resolved to its blocks
	// (bookmarks.go).
	marks docMarks
}

func openDocument(sp *space.Space, rel, text string, preferSource bool) *document {
	if vault.IsPDF(rel) {
		return openPDFDocument(sp, rel, text)
	}
	if vault.IsBook(rel) {
		return openBookDocument(sp, rel, text)
	}
	if vault.IsMDZ(rel) {
		return openMDZDocument(sp, rel, text)
	}
	if vault.IsDatabase(rel) {
		return openDatabaseDocument(sp, rel, text)
	}
	d := &document{space: sp, rel: rel, diskText: text, source: preferSource}
	if vault.IsWhiteboard(rel) {
		scene, err := whiteboard.Decode(text)
		if err != nil {
			d.loadErr = err
			scene = whiteboard.NewScene()
		}
		d.board = editor.NewBoard(scene)
		d.boardBaseline = scene.Digest()
		d.ed = editor.FromOwnedDocument(model.New())
		d.initLazyBaseline()
		d.source = false
		return d
	}
	var doc *model.Document
	if strings.EqualFold(path.Ext(rel), ".arcmd") {
		var err error
		doc, err = model.Decode(text)
		if err != nil {
			d.loadErr = err
			doc = model.New()
		}
	} else {
		doc = editor.ImportMarkdown(text)
		d.lineEnding = editor.DetectLineEnding(text)
	}
	d.ed = editor.FromOwnedDocument(doc)
	d.initLazyBaseline()
	if preferSource {
		d.initSourceBuffer(text, false)
	}
	return d
}

func (d *document) historyBase() string {
	if d == nil {
		return ""
	}
	if d.historyRoot != "" {
		return d.historyRoot
	}
	if d.space != nil {
		return d.space.Root
	}
	return ""
}

func (a *App) openDoc(sp *space.Space, rel, text string, preferSource bool) *document {
	d := openDocument(sp, rel, text, preferSource)
	if d != nil && a != nil {
		d.prefs = a.prefs
		d.historyRoot = a.historyRoot(sp)
		d.baseZoom = a.defaultPageZoom()
		if d.source && a.prefs != nil && a.prefs.SourceSplit {
			d.sourceSplit = true
		}
		a.initDocComments(d)
	}
	return d
}

func (a *App) lineEndingPref() editor.LineEnding {
	if a == nil || a.prefs == nil {
		return editor.LineEndingAuto
	}
	return editor.LineEnding(a.prefs.LineEnding)
}

func (a *App) exportNewMarkdown(doc *model.Document) string {
	return editor.ExportMarkdownWithLineEnding(doc, a.lineEndingPref())
}

func (a *App) formatNewMarkdown(text string) string {
	return editor.NormalizeLineEndings(text, editor.ResolveLineEnding(a.lineEndingPref(), ""))
}

func (d *document) targetLineEnding() editor.LineEnding {
	if d != nil && d.prefs != nil {
		switch editor.LineEnding(d.prefs.LineEnding) {
		case editor.LineEndingLF:
			return editor.LineEndingLF
		case editor.LineEndingCRLF:
			return editor.LineEndingCRLF
		}
	}
	if d != nil && d.lineEnding == editor.LineEndingCRLF {
		return editor.LineEndingCRLF
	}
	if d != nil {
		return editor.ResolveLineEnding(editor.LineEndingAuto, d.diskText)
	}
	return editor.LineEndingLF
}

func (d *document) cachedSourceCaretLine() int {
	if d == nil {
		return 1
	}
	if d.sourceCaretLineOK && d.sourceCaretLineVer == d.sourceVersion && d.sourceCaretLinePos == d.sourceCaret {
		return d.sourceCaretLine
	}
	line, _ := lineColAtRune(d.preview, d.sourceCaret)
	d.sourceCaretLine = line
	d.sourceCaretLinePos = d.sourceCaret
	d.sourceCaretLineVer = d.sourceVersion
	d.sourceCaretLineOK = true
	return line
}

func (d *document) isArcmd() bool { return strings.EqualFold(path.Ext(d.rel), ".arcmd") }
func (d *document) title() string { return vault.Title(d.rel) }
func (d *document) text() string {
	if d.isPDF() || d.isBook() || d.isMDZ() {
		return ""
	}
	if d.isWhiteboard() {
		s, _ := encodeWhiteboardFile(d.rel, d.board.SceneSnapshot())
		return s
	}
	if d.isDatabase() {
		s, _ := d.dbView.Store.EncodeMarkdown(time.Now())
		return s
	}
	if d.source && d.sourceInit {
		d.flushSourcePreviewEdits(false)
		d.noteSourceText()
		return editor.NormalizeLineEndings(d.sourceEffectiveText(), d.targetLineEnding())
	}
	return editor.ExportMarkdownWithLineEnding(d.ed.Committed(), d.targetLineEnding())
}

func (d *document) activeRichEditor() *editor.Editor {
	if d == nil {
		return nil
	}
	if d.source {
		if d.sourceSplit {
			return d.sourcePreviewEd
		}
		return nil
	}
	return d.ed
}

func (a *App) handleEditorAskAssistant(action, selection string) {
	if a.state.ActiveSpace() == nil {
		return
	}
	switch action {
	case "polish", "rewrite", "translate", "summarize":
		a.qaApplySelectionQuickAction(action)
	default:
		a.openAssistantWithPrompt("", false)
	}
}

func (d *document) toolbarRichEditor() *editor.Editor {
	if d == nil {
		return nil
	}
	if !d.source {
		return d.ed
	}
	if d.sourceSplit && d.sourcePreviewEd != nil && d.sourceActiveSide == sourceSidePreview {
		return d.sourcePreviewEd
	}
	return nil
}

// hasLiveEdits covers committed edits, an IME composition, a save in flight,
// and unresolved changes on disk. Keep this editor attached across navigation.
func (d *document) hasLiveEdits() bool {
	return d.conflict || d.missing || d.saving || d.sourceModeComposing() || d.ed != nil && d.ed.Composing() || d.hasUnsavedChanges()
}

func (d *document) sourceModeComposing() bool {
	if d == nil || !d.source {
		return false
	}
	if d.sourceComposing {
		return true
	}
	return d.sourceSplit && d.sourcePreviewEd != nil && d.sourcePreviewEd.Composing()
}

func (d *document) sourceEffectiveText() string {
	if d != nil && d.sourceRichReplacePending {
		return d.sourceRichReplaceText
	}
	return d.preview
}

func (d *document) exportSourcePreview() string {
	committed := d.sourcePreviewEd.Committed()
	exported := editor.ExportMarkdownWithLineEnding(committed, editor.LineEndingLF)
	if !d.sourcePreviewEd.CanUndo() && d.sourcePreviewRawBase != "" && committed.ImportSource == d.sourcePreviewRawBase {
		if exported == d.sourcePreviewRawBase || exported == d.sourcePreviewRawBase+"\n" {
			return d.sourcePreviewRawBase
		}
	}
	return exported
}

func (d *document) flushSourcePreviewEdits(applyImmediate bool) bool {
	if d == nil || !d.source || !d.sourceSplit || d.sourcePreviewEd == nil || d.sourcePreviewEd.Composing() {
		if applyImmediate && d != nil && d.sourceRichReplacePending {
			d.preview = d.sourceRichReplaceText
			d.sourceRichReplacePending = false
			d.sourceRichReplaceText = ""
			d.noteSourceText()
		}
		return false
	}
	if d.sourcePreviewEd.Version() == d.sourcePreviewSyncedVer {
		d.sourcePreviewRichDirty = false
		if applyImmediate && d.sourceRichReplacePending {
			d.preview = d.sourceRichReplaceText
			d.sourceRichReplacePending = false
			d.sourceRichReplaceText = ""
			d.noteSourceText()
		}
		return false
	}
	exported := d.exportSourcePreview()
	d.sourcePreviewSyncedVer = d.sourcePreviewEd.Version()
	d.sourcePreviewText = exported
	d.sourcePreviewDirty = false
	d.sourcePreviewAt = time.Time{}
	d.sourcePreviewRichDirty = false
	d.sourcePreviewRichAt = time.Time{}
	d.sourcePreviewMap = editor.BuildMarkdownSourceMap(exported)
	cur := d.sourceEffectiveText()
	changed := exported != cur
	if changed {
		if applyImmediate || d.sourceInRichStreak {
			d.preview = exported
			d.sourceRichReplacePending = false
			d.sourceRichReplaceText = ""
			d.sourceInRichStreak = true
		} else {
			d.sourceRichReplaceText = exported
			d.sourceRichReplacePending = true
			d.sourceInRichStreak = true
		}
		d.noteSourceText()
	} else if applyImmediate && d.sourceRichReplacePending {
		d.preview = d.sourceRichReplaceText
		d.sourceRichReplacePending = false
		d.sourceRichReplaceText = ""
		d.noteSourceText()
	}
	return changed
}

func (d *document) initSourceBuffer(rawDisk string, richDirty bool) {
	normDisk := editor.NormalizeLineEndings(rawDisk, editor.LineEndingLF)
	if !richDirty && !d.isArcmd() {
		d.preview = normDisk
	} else {
		d.preview = editor.ExportMarkdownWithLineEnding(d.ed.Committed(), editor.LineEndingLF)
	}
	d.sourceInit = true
	d.sourceSynced = d.preview
	d.sourceObserved = d.preview
	if !d.isArcmd() {
		d.sourceSavedText = normDisk
		d.sourceSavedKnown = true
	} else {
		d.sourceSavedText = d.preview
		d.sourceSavedKnown = !richDirty
	}
	d.sourceBaselineStale = false
	d.sourceCaretMoved = false
	d.sourcePlainKnown = false
	d.sourceInRichStreak = false
	d.sourceRichReplacePending = false
	d.sourceRichReplaceText = ""
	d.sourceScrollLeader = sourceScrollNone
	d.sourceScrollSuppress = sourceScrollNone
	d.sourceScrollSuppressY = 0
	d.sourceSyncCacheValid = false
	d.sourceSyncAnchors = nil
}

func (d *document) ensureSourceInit() {
	if !d.source || d.sourceInit || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() || d.ed == nil {
		return
	}
	d.initSourceBuffer(d.diskText, d.modelDirty())
}

func (d *document) noteSourceText() {
	if !d.source || !d.sourceInit {
		return
	}
	cur := d.sourceEffectiveText()
	if cur == d.sourceObserved {
		return
	}
	d.sourceObserved = cur
	d.sourceVersion++
	d.sourcePlainKnown = false
}

func (d *document) sourceHasPendingEdits() bool {
	if !d.source || !d.sourceInit {
		return false
	}
	d.flushSourcePreviewEdits(false)
	d.noteSourceText()
	return d.sourceEffectiveText() != d.sourceSynced
}

func (d *document) committedForRead() *model.Document {
	if d == nil || d.ed == nil {
		return nil
	}
	if d.sourceHasPendingEdits() {
		if d.sourceSplit && d.sourcePreviewEd != nil && d.sourcePreviewText == d.sourceEffectiveText() {
			return d.sourcePreviewEd.Committed()
		}
		return editor.ImportMarkdown(d.sourceEffectiveText())
	}
	return d.ed.Committed()
}

func (d *document) sourceUsesDirectSave() bool {
	if !d.source || !d.sourceInit {
		return false
	}
	d.flushSourcePreviewEdits(false)
	d.noteSourceText()
	return d.sourceEffectiveText() != d.sourceSynced || d.sourceBaselineStale
}

func (d *document) sourceDirty() bool {
	d.flushSourcePreviewEdits(false)
	d.noteSourceText()
	cur := d.sourceEffectiveText()
	return !d.sourceSavedKnown || cur != d.sourceSavedText
}

// syncSourceToModel commits edits made in Markdown source mode into d.ed as
// one undoable Engine.ReplaceDocument step and reconciles the saved baseline.
// It returns whether the rich model changed.
func (d *document) syncSourceToModel() bool {
	if !d.source || !d.sourceInit || d.ed == nil {
		return false
	}
	d.waitAsyncSave()
	d.flushSourcePreviewEdits(true)
	d.noteSourceText()
	changed := d.preview != d.sourceSynced
	matchesSaved := d.sourceSavedKnown && d.preview == d.sourceSavedText
	if changed {
		wasRO := d.ed.ReadOnly
		d.ed.ReadOnly = false
		importSrc := d.preview
		if !d.isArcmd() {
			importSrc = editor.NormalizeLineEndings(d.preview, d.targetLineEnding())
		}
		nextDoc := editor.ImportMarkdown(importSrc)
		d.ed.Engine.ReplaceDocument(nextDoc)
		d.ed.ReadOnly = wasRO
		d.sourceSynced = d.preview
	}
	if changed || d.sourceBaselineStale {
		if matchesSaved {
			committed := d.ed.Committed()
			d.baseline, _ = committed.Digest()
			d.rememberBaseline(committed)
		} else {
			if d.sourceBaselineStale {
				d.baselinePending = false
				d.ed.Engine.OnBeforeChange = nil
				d.ed.Engine.OnBeforeLeafChange = nil
				d.baseline = [32]byte{}
			}
			d.dirtyKnown = false
			d.textDirtyKnown = false
			d.skeletonDirty = false
		}
		d.sourceBaselineStale = false
	}
	return changed
}

// refreshSourceFromModel updates the source editor buffer after an operation
// mutates d.ed directly (e.g., version restore, three-way merge, global replace).
func (d *document) refreshSourceFromModel() {
	if !d.source || d.ed == nil {
		return
	}
	if d.sourceSplit {
		d.releaseSourcePreview()
	}
	d.preview = editor.ExportMarkdownWithLineEnding(d.ed.Committed(), editor.LineEndingLF)
	d.sourceInit = true
	d.sourceSynced = d.preview
	d.sourceObserved = d.preview
	d.sourceInRichStreak = false
	d.sourceRichReplacePending = false
	d.sourceRichReplaceText = ""
	d.sourceScrollLeader = sourceScrollNone
	d.sourceScrollSuppress = sourceScrollNone
	d.sourceScrollSuppressY = 0
	d.sourceSyncCacheValid = false
	d.sourceSyncAnchors = nil
	d.sourceVersion++
	d.sourcePlainKnown = false
	if !d.modelDirty() {
		d.sourceSavedText = d.preview
		d.sourceSavedKnown = true
		d.sourceBaselineStale = false
	}
}

// ensureBodyParagraph gives a newly created heading-only Markdown page an
// empty body paragraph below its title without marking the document dirty.
func (d *document) ensureBodyParagraph() {
	if len(d.ed.Doc.Blocks) == 1 && d.ed.Doc.Blocks[0].Kind == "heading" {
		d.ed.Doc.Blocks = append(d.ed.Doc.Blocks, model.NewBlock("paragraph", ""))
		d.initLazyBaseline()
	}
}

// Pending comments can outlive a successful body write. Keep the body
// baseline clean while blocking destructive reloads and navigation.
func (d *document) hasUnsavedChanges() bool {
	return d.dirty() || d.comments != nil && d.comments.HasPending()
}

// dirty reports whether the document differs from what was saved. Text-only
// revisions compare only the affected leaf (or stay O(1) when the skeleton is
// already dirty); other changes re-evaluate against the baseline once and
// re-arm leaf-level tracking when the skeleton matches.
func (d *document) dirty() bool {
	if d.loadErr != nil || d.isPDF() || d.isBook() || d.isMDZ() {
		return false
	}
	if d.isWhiteboard() {
		if rev := d.board.Revision(); !d.dirtyKnown || rev != d.dirtyRev {
			d.dirtyNow = d.board.Scene.Digest() != d.boardBaseline
			d.dirtyRev, d.dirtyKnown = rev, true
			d.dirtyVersion = d.board.Version()
		}
		return d.dirtyNow
	}
	if d.isDatabase() {
		if rev := d.dbView.Store.Revision(); !d.dirtyKnown || rev != d.dirtyRev || d.dbDirtySnapshot {
			d.dirtyNow = d.databaseDirty()
			d.dirtyRev, d.dirtyKnown = rev, true
			d.dirtyVersion = d.dbView.Version()
		}
		return d.dirtyNow
	}
	if d.source && d.sourceInit {
		if d.sourceUsesDirectSave() {
			return d.sourceDirty()
		}
	}
	return d.modelDirty()
}

func (d *document) modelDirty() bool {
	if rev := d.ed.Revision(); !d.dirtyKnown || rev != d.dirtyRev {
		// Preedit revisions update display indexes but leave committed content
		// unchanged. In particular, saving during composition establishes a
		// clean baseline that subsequent candidate updates must preserve.
		composing := d.ed.Composing()
		if composing && d.dirtyKnown && d.dirtyVersion == d.ed.Version() {
			d.dirtyRev = rev
			return d.dirtyNow
		}
		if change, ok := d.ed.TextChangeSince(d.dirtyRev); ok && !composing && d.dirtyKnown {
			if d.skeletonDirty {
				// Text-only edits cannot restore a modified document skeleton,
				// so dirtyNow remains true without re-hashing the document.
				d.dirtyNow = true
			} else if d.textDirtyKnown {
				current := d.ed.Engine.LeafAt(change.Start).Block
				if saved, exists := d.baselineRuns[change.ID]; exists && saved == model.LeafDigest(current) {
					delete(d.textDirty, change.ID)
				} else {
					if d.textDirty == nil {
						d.textDirty = make(map[string]bool)
					}
					d.textDirty[change.ID] = true
				}
				d.dirtyNow = len(d.textDirty) != 0
			} else {
				d.recomputeDirtySlow()
			}
		} else {
			d.recomputeDirtySlow()
		}
		d.dirtyRev, d.dirtyKnown = rev, true
		d.dirtyVersion = d.ed.Version()
	}
	return d.dirtyNow
}

func (d *document) recomputeDirtySlow() {
	if d.baselinePending && !d.ed.Composing() {
		clear(d.textDirty)
		for id := range d.baselineOrigRuns {
			leaf, ok := d.ed.Engine.LeafByID(id)
			if !ok || model.LeafDigest(leaf.Block) != d.baselineRuns[id] {
				if d.textDirty == nil {
					d.textDirty = make(map[string]bool, max(1, len(d.baselineOrigRuns)))
				}
				d.textDirty[id] = true
			}
		}
		d.dirtyNow = len(d.textDirty) != 0
		d.skeletonDirty = false
		d.textDirtyKnown = true
		return
	}
	baseline := d.ensureBaseline()
	committed := d.ed.Committed()
	digest, err := committed.Digest()
	d.dirtyNow = err != nil || digest != baseline
	clear(d.textDirty)
	if !d.dirtyNow {
		d.skeletonDirty = false
		d.textDirtyKnown = true
		return
	}
	if err == nil && committed.SkeletonDigest() == d.baselineSkeleton {
		d.rebuildTextDirty(committed)
		d.skeletonDirty = false
		d.textDirtyKnown = true
		return
	}
	d.skeletonDirty = true
	d.textDirtyKnown = false
}

func (d *document) rebuildTextDirty(doc *model.Document) {
	if d.textDirty == nil {
		d.textDirty = make(map[string]bool)
	} else {
		clear(d.textDirty)
	}
	var walk func([]*model.Block, map[*model.Block]bool)
	walk = func(blocks []*model.Block, covered map[*model.Block]bool) {
		for _, block := range blocks {
			if covered[block] {
				continue
			}
			if len(block.Children) > 0 {
				inner := covered
				if block.Kind == "table" {
					inner = model.CoveredCells(block)
				}
				walk(block.Children, inner)
				continue
			}
			if saved, ok := d.baselineRuns[block.ID]; !ok || saved != model.LeafDigest(block) {
				d.textDirty[block.ID] = true
			}
		}
	}
	walk(doc.Blocks, nil)
}

func computeBaselineRuns(doc *model.Document, overrides map[string][]model.Run, dst map[string][16]byte) map[string][16]byte {
	if dst == nil {
		dst = make(map[string][16]byte, max(16, len(doc.Blocks)))
	} else {
		clear(dst)
	}
	var walk func([]*model.Block, map[*model.Block]bool)
	walk = func(blocks []*model.Block, covered map[*model.Block]bool) {
		for _, block := range blocks {
			if covered[block] {
				continue
			}
			if len(block.Children) > 0 {
				inner := covered
				if block.Kind == "table" {
					inner = model.CoveredCells(block)
				}
				walk(block.Children, inner)
				continue
			}
			if len(overrides) > 0 {
				if orig, ok := overrides[block.ID]; ok {
					dst[block.ID] = model.RunsDigest(orig)
					continue
				}
			}
			dst[block.ID] = model.LeafDigest(block)
		}
	}
	walk(doc.Blocks, nil)
	return dst
}

// A run comparison is exact for a sequence of text-only edits. Structural
// edits still take the full comparison; saving always verifies the whole model.
func (d *document) initLazyBaseline() {
	d.baselinePending = true
	d.baseline = [32]byte{}
	d.baselineSkeleton = [32]byte{}
	clear(d.baselineRuns)
	clear(d.baselineOrigRuns)
	d.skeletonDirty = false
	clear(d.textDirty)
	d.textDirtyKnown = true
	d.dirtyRev, d.dirtyKnown, d.dirtyNow = d.ed.Revision(), true, false
	d.dirtyVersion = d.ed.Version()
	d.ed.Engine.OnBeforeChange = func() { d.ensureBaseline() }
	d.ed.Engine.OnBeforeLeafChange = d.recordLeafBaseline
}

func (d *document) recordLeafBaseline(id string, runs []model.Run) {
	if !d.baselinePending {
		return
	}
	if leaf, ok := d.ed.Engine.LeafByID(id); ok && len(leaf.Block.Comments) > 0 {
		d.ensureBaseline()
		return
	}
	if _, exists := d.baselineOrigRuns[id]; exists {
		return
	}
	if d.baselineOrigRuns == nil {
		d.baselineOrigRuns = make(map[string][]model.Run, 4)
	}
	if d.baselineRuns == nil {
		d.baselineRuns = make(map[string][16]byte, 4)
	}
	cloned := slices.Clone(runs)
	d.baselineOrigRuns[id] = cloned
	d.baselineRuns[id] = model.RunsDigest(cloned)
}

func (d *document) ensureBaseline() [32]byte {
	if d.baselinePending {
		d.baselinePending = false
		d.ed.Engine.OnBeforeChange = nil
		d.ed.Engine.OnBeforeLeafChange = nil
		d.baseline, _ = d.ed.Doc.DigestWithLeafRuns(d.baselineOrigRuns)
		d.baselineRuns = computeBaselineRuns(d.ed.Doc, d.baselineOrigRuns, d.baselineRuns)
		d.baselineSkeleton = d.ed.Doc.SkeletonDigest()
		clear(d.baselineOrigRuns)
	}
	return d.baseline
}

func (d *document) rememberBaseline(doc *model.Document) {
	d.applyBaselineState(computeBaselineRuns(doc, nil, d.baselineRuns), doc.SkeletonDigest())
}

func (d *document) applyBaselineState(runs map[string][16]byte, skeleton [32]byte) {
	d.baselinePending = false
	d.ed.Engine.OnBeforeChange = nil
	d.ed.Engine.OnBeforeLeafChange = nil
	clear(d.baselineOrigRuns)
	d.baselineRuns = runs
	d.baselineSkeleton = skeleton
	d.skeletonDirty = false
	clear(d.textDirty)
	d.textDirtyKnown = true
	d.dirtyRev, d.dirtyKnown, d.dirtyNow = d.ed.Revision(), true, false
	d.dirtyVersion = d.ed.Version()
}

type asyncSaveResult struct {
	text             string
	baseline         [32]byte
	baselineSkeleton [32]byte
	baselinePending  bool
	baselineRuns     map[string][16]byte
	committed        *model.Document
	unchanged        bool
	arcmd            bool
	board            bool
	db               bool
	source           bool
	sourceText       string
	lineEnding       editor.LineEnding
	historyRecorded  bool
	missing          bool
	conflict         bool
	diskNow          string
	err              error
	version          uint64
	revision         uint64
	commentSnap      *comments.SaveSnapshot
}

type cachedImage struct {
	modNano        int64
	size           int64
	loading        bool
	pixelsReleased bool
	lastUsed       uint64
	resource       editor.ImageResource
}

type cachedImageDim struct {
	modNano       int64
	size          int64
	width, height int
}

// changed hashes the document and compares it with the saved baseline.
func (d *document) changed() bool {
	if d.isPDF() || d.isBook() || d.isMDZ() {
		return false
	}
	if d.isWhiteboard() {
		return d.board.Scene.Digest() != d.boardBaseline
	}
	if d.isDatabase() {
		return d.databaseDirty()
	}
	if d.sourceUsesDirectSave() {
		return d.sourceDirty()
	}
	if d.baselinePending && len(d.baselineOrigRuns) == 0 {
		return false
	}
	prev := d.ensureBaseline()
	digest, err := d.ed.Committed().Digest()
	return err != nil || digest != prev
}

func (d *document) toggleMode() {
	if d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() {
		return
	}
	d.ed.UnmarkText()
	d.ed.FlushNoteSection()
	d.modeSwitchPending = true
	d.modeAt = time.Time{}
	if !d.source {
		anchor := d.ed.SourceAnchor()
		richDirty := d.dirty()
		doc := d.ed.Committed()
		d.initSourceBuffer(d.diskText, richDirty)
		d.previewCaret = editor.MarkdownSourceOffset(doc, d.preview, anchor)
		d.sourceCaret = d.previewCaret
		d.sourceSelStart, d.sourceSelEnd = d.previewCaret, d.previewCaret
		d.previewScroll.SetY(0)
		d.previewCaretPending = true
		d.previewScrollCenterPending = d.previewCaret > 0
		d.sourceFocusPending = true
		d.previewEnteredY = -1
		d.source = true
		d.sourceSplit = d.prefs != nil && d.prefs.SourceSplit
		if d.sourceSplit {
			d.sourcePreviewLine = 0
			d.sourcePreviewCaret = -1
			d.sourcePreviewBlock = ""
			d.sourceActiveSide = sourceSideCode
			d.sourceClickPending = false
			d.previewClickPending = false
		}
		// The source preview has its own editor, but shares this document's
		// image cache. Don't let the hidden rich view pin entries it evicts.
		if len(d.imgCache) > 0 {
			d.ed.EvictBitmaps()
		}
		return
	}
	d.ensureSourceInit()
	if d.sourcePreviewEd != nil {
		d.sourcePreviewEd.UnmarkText()
		d.sourcePreviewEd.FlushNoteSection()
	}
	d.flushSourcePreviewEdits(true)
	caret := d.sourceCaret
	caretMoved := d.sourceCaretMoved
	changed := d.syncSourceToModel()
	d.sourceFind.open = false
	d.sourceComposing = false
	d.previewScrollCenterPending = false
	d.releaseSourcePreview()
	doc := d.ed.Committed()
	if caretMoved || changed {
		if id := markdownBlockAtRuneOffset(doc, d.preview, caret); id != "" {
			d.ed.ScrollToBlock(id)
			if changed {
				if leaf, ok := d.ed.Engine.LeafByID(id); ok {
					d.ed.SetSelection(leaf.Start, leaf.Start)
				} else {
					for i := 0; i < d.ed.Engine.LeafCount(); i++ {
						if leaf := d.ed.Engine.LeafAtIndex(i); leaf.Owner == id {
							d.ed.SetSelection(leaf.Start, leaf.Start)
							break
						}
					}
				}
			}
		}
	} else if d.previewScroll.MaxY() > 0 && (d.previewEnteredY < 0 || abs32Doc(d.previewScroll.Y()-d.previewEnteredY) > 4) {
		frac := min(max(d.previewScroll.Y()/d.previewScroll.MaxY(), 0), 1)
		if id := markdownBlockAtFraction(doc, d.preview, frac); id != "" {
			d.ed.ScrollToBlock(id)
		}
	}
	d.source = false
	d.sourceSplit = false
	d.ed.Focus()
}

func abs32Doc(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func markdownBlockRuneOffset(doc *model.Document, md, blockID string) int {
	return editor.MarkdownSourceOffset(doc, md, editor.SourceAnchor{BlockID: blockID})
}

func markdownBlockAtFraction(doc *model.Document, md string, frac float32) string {
	totalRunes := utf8.RuneCountInString(md)
	return markdownBlockAtRuneOffset(doc, md, int(float32(totalRunes)*frac))
}

func markdownBlockAtRuneOffset(doc *model.Document, md string, targetRune int) string {
	id, _ := markdownBlockAtRuneOffsetWithFirst(doc, md, targetRune)
	return id
}

func markdownBlockAtRuneOffsetWithFirst(doc *model.Document, md string, targetRune int) (blockID string, atOrBeforeFirst bool) {
	return editor.MarkdownBlockAtRuneOffset(doc, md, targetRune)
}

func (d *document) pollAsyncSave() {
	if !d.saving || d.saveDone == nil {
		return
	}
	select {
	case res := <-d.saveDone:
		d.applyAsyncSave(res)
	default:
	}
}

func (d *document) waitAsyncSave() {
	if !d.saving || d.saveDone == nil {
		return
	}
	res := <-d.saveDone
	d.applyAsyncSave(res)
}

func (d *document) applyAsyncSave(res asyncSaveResult) {
	d.saving = false
	d.saveDone = nil
	switch {
	case res.unchanged:
		d.saveErr = nil
		if res.source {
			d.flushPendingCommentsIfClean()
			return
		}
		if res.db {
			if d.isDatabase() && d.dbView.Version() == res.version && d.dbView.Store.Revision() == res.revision {
				d.dirtyRev, d.dirtyKnown, d.dirtyNow = d.dbView.Store.Revision(), true, false
				d.dirtyVersion = d.dbView.Version()
			} else {
				d.dirtyKnown = false
			}
			return
		}
		if res.board {
			if d.isWhiteboard() && d.board.Version() == res.version && d.board.Revision() == res.revision {
				d.dirtyRev, d.dirtyKnown, d.dirtyNow = d.board.Revision(), true, false
				d.dirtyVersion = d.board.Version()
			} else {
				d.dirtyKnown = false
			}
			return
		}
		if res.baselineRuns != nil {
			d.baselineRuns = res.baselineRuns
			d.baselineSkeleton = res.baselineSkeleton
		}
		if d.ed.Committed() == res.committed && d.ed.Version() == res.version && d.ed.Revision() == res.revision {
			d.applyBaselineState(d.baselineRuns, d.baselineSkeleton)
		} else {
			d.dirtyKnown = false
			d.textDirtyKnown = false
			d.skeletonDirty = false
		}
		d.flushPendingCommentsIfClean()
	case res.missing:
		d.missing = true
		d.failedVersion = res.version
	case res.conflict:
		d.conflict, d.diskNow = true, res.diskNow
		d.failedVersion = res.version
	case res.err != nil:
		d.saveErr = res.err
		d.failedVersion = res.version
	default:
		if res.source {
			d.diskText, d.saveErr = res.text, nil
			d.savedWrites++
			if res.historyRecorded {
				d.historyStarted = true
			}
			d.conflict, d.missing, d.diskNow = false, false, ""
			d.sourceBaselineStale = true
			d.sourceSavedText = res.sourceText
			d.sourceSavedKnown = true
			if !res.arcmd {
				d.lineEnding = res.lineEnding
				if d.sourcePreviewEd != nil && d.sourcePreviewText == res.sourceText {
					d.sourcePreviewRawBase = res.sourceText
					d.sourcePreviewEd.Doc.ImportSource = res.sourceText
					if cur := d.sourcePreviewEd.Committed(); cur != d.sourcePreviewEd.Doc {
						cur.ImportSource = res.sourceText
					}
				}
			}
			if err := d.syncCommentsOnSaveSnapshot(res.commentSnap); err != nil {
				d.failedVersion = res.version
				return
			}
			d.justSaved = true
			return
		}
		if res.db {
			d.diskText, d.dbBaseline, d.saveErr = res.text, res.baseline, nil
			if res.historyRecorded {
				d.historyStarted = true
			}
			d.conflict, d.missing, d.diskNow = false, false, ""
			if d.isDatabase() && d.dbView.Version() == res.version && d.dbView.Store.Revision() == res.revision {
				d.dbSavedRev = res.revision
				d.dbDirtySnapshot = false
				d.dirtyRev, d.dirtyKnown, d.dirtyNow = res.revision, true, false
				d.dirtyVersion = res.version
			} else {
				d.dirtyKnown = false
			}
			d.justSaved = true
			return
		}
		if res.board {
			d.diskText, d.boardBaseline, d.saveErr = res.text, res.baseline, nil
			if res.historyRecorded {
				d.historyStarted = true
			}
			d.conflict, d.missing, d.diskNow = false, false, ""
			if d.isWhiteboard() && d.board.Version() == res.version && d.board.Revision() == res.revision {
				d.dirtyRev, d.dirtyKnown, d.dirtyNow = d.board.Revision(), true, false
				d.dirtyVersion = d.board.Version()
			} else {
				d.dirtyKnown = false
			}
			d.justSaved = true
			return
		}
		if !res.arcmd {
			d.lineEnding = res.lineEnding
			res.committed.ImportSource = res.text
			if d.ed.Doc != res.committed {
				d.ed.Doc.ImportSource = res.text
			}
			if cur := d.ed.Committed(); cur != res.committed && cur != d.ed.Doc && d.ed.Version() == res.version && d.ed.Revision() == res.revision {
				cur.ImportSource = res.text
			}
		}
		d.diskText, d.baseline, d.saveErr = res.text, res.baseline, nil
		d.savedWrites++
		if res.baselineRuns != nil {
			d.baselineRuns = res.baselineRuns
			d.baselineSkeleton = res.baselineSkeleton
		}
		if res.historyRecorded {
			d.historyStarted = true
		}
		d.conflict, d.missing, d.diskNow = false, false, ""
		if d.ed.Committed() == res.committed && d.ed.Version() == res.version && d.ed.Revision() == res.revision {
			d.applyBaselineState(d.baselineRuns, d.baselineSkeleton)
		} else {
			d.dirtyKnown = false
			d.textDirtyKnown = false
			d.skeletonDirty = false
		}
		if d.source && d.sourceInit && !d.sourceHasPendingEdits() {
			if !res.arcmd {
				d.preview = editor.NormalizeLineEndings(res.text, editor.LineEndingLF)
			} else {
				d.preview = editor.ExportMarkdownWithLineEnding(d.ed.Committed(), editor.LineEndingLF)
			}
			d.sourceSynced = d.preview
			d.sourceObserved = d.preview
			d.sourceSavedText = d.preview
			d.sourceSavedKnown = true
		}
		if err := d.syncCommentsOnSaveSnapshot(res.commentSnap); err != nil {
			d.failedVersion = res.version
			return
		}
		d.justSaved = true
	}
}

func (d *document) save() error { return d.write(false) }

// write saves the document. Unless force is set, it refuses to overwrite a
// file that changed since ArcMD last read or wrote it, or to bring back one
// that went: the file watch may be late or absent, so the file itself is
// compared, a cheap read of one document.
func (d *document) pendingDirtyState() (dirty, known bool) {
	if !d.baselinePending || d.ed.Composing() {
		return false, false
	}
	for id, orig := range d.baselineOrigRuns {
		leaf, ok := d.ed.Engine.LeafByID(id)
		if !ok || !slices.Equal(leaf.Block.Runs, orig) {
			return true, true
		}
	}
	return false, true
}

func (d *document) write(force bool) error {
	d.waitAsyncSave()
	if d.loadErr != nil {
		return d.loadErr
	}
	d.ed.FlushNoteSection()
	if d.sourcePreviewEd != nil {
		d.sourcePreviewEd.FlushNoteSection()
	}
	d.flushSourcePreviewEdits(false)
	if !force {
		if d.conflict {
			return errConflict
		}
		if d.missing {
			return errMissing
		}
	}
	if d.isPDF() || d.isBook() || d.isMDZ() {
		return nil
	}
	if d.isWhiteboard() {
		return d.writeWhiteboard(force)
	}
	if d.isDatabase() {
		return d.writeDatabase(force)
	}
	if d.sourceUsesDirectSave() {
		return d.writeSource(force)
	}
	var baseline [32]byte
	if dirty, known := d.pendingDirtyState(); known {
		if !dirty && !force {
			d.saveErr = nil
			return d.flushPendingCommentsIfClean()
		}
	} else {
		prevBaseline := d.ensureBaseline()
		// Fingerprint the committed model without full JSON serialization on clean
		// checks; only .arcmd saves serialize JSON.
		committed := d.ed.Committed()
		var digErr error
		baseline, digErr = committed.Digest()
		changed := digErr != nil || baseline != prevBaseline
		if !changed && !force {
			d.saveErr = nil
			return d.flushPendingCommentsIfClean()
		}
	}
	if !force {
		disk, err := readFile(d.space, d.rel)
		switch {
		case isMissingDocFile(d.space, d.rel, err):
			d.missing = true
			return errMissing
		case err != nil:
			d.saveErr = err
			return err
		case disk != d.diskText:
			d.conflict, d.diskNow = true, disk
			return errConflict
		}
	}
	committed := d.ed.Committed()
	commentSnap := d.captureCommentsSaveSnapshot(committed, "")
	var text string
	var err error
	arcmd := strings.EqualFold(path.Ext(d.rel), ".arcmd")
	targetLE := d.targetLineEnding()
	if arcmd {
		text, err = committed.Encode()
		if err == nil && d.baselinePending {
			baseline, _ = committed.Digest()
		}
	} else {
		err = committed.Validate()
		if err == nil {
			text = editor.ExportMarkdownWithLineEnding(committed, targetLE)
		}
	}
	if err == nil {
		err = writeFile(d.space, d.rel, text)
	}
	if err != nil {
		d.saveErr = err
		return err
	}
	before := d.diskText
	if !arcmd {
		d.lineEnding = targetLE
		committed.ImportSource = text
		if d.ed.Doc != committed {
			d.ed.Doc.ImportSource = text
		}
		baseline, _ = committed.Digest()
	}
	d.diskText, d.baseline, d.saveErr = text, baseline, nil
	d.savedWrites++
	if d.source && d.sourceInit && !d.sourceHasPendingEdits() {
		if !arcmd {
			d.preview = editor.NormalizeLineEndings(text, editor.LineEndingLF)
		} else {
			d.preview = editor.ExportMarkdownWithLineEnding(committed, editor.LineEndingLF)
		}
		d.sourceSynced = d.preview
		d.sourceObserved = d.preview
		d.sourceSavedText = d.preview
		d.sourceSavedKnown = true
	}
	d.recordVersion(before)
	d.conflict, d.missing, d.diskNow = false, false, ""
	d.rememberBaseline(committed)
	if commentSnap != nil {
		commentSnap.Digest = comments.DocumentDigest([]byte(text))
		if err := d.syncCommentsOnSaveSnapshot(commentSnap); err != nil {
			return err
		}
	}
	d.justSaved = true
	return nil
}

func (d *document) writeSource(force bool) error {
	if !force && !d.sourceDirty() {
		d.saveErr = nil
		return d.flushPendingCommentsIfClean()
	}
	if !force {
		disk, err := readFile(d.space, d.rel)
		switch {
		case isMissingDocFile(d.space, d.rel, err):
			d.missing = true
			return errMissing
		case err != nil:
			d.saveErr = err
			return err
		case disk != d.diskText:
			d.conflict, d.diskNow = true, disk
			return errConflict
		}
	}
	rawSource := d.sourceEffectiveText()
	arcmd := d.isArcmd()
	targetLE := d.targetLineEnding()
	parsed := editor.ImportMarkdown(rawSource)
	commentSnap := d.captureCommentsSaveSnapshot(parsed, "")
	var text string
	var err error
	if arcmd {
		text, err = parsed.Encode()
	} else {
		text = editor.NormalizeLineEndings(rawSource, targetLE)
	}
	if err == nil {
		err = writeFile(d.space, d.rel, text)
	}
	if err != nil {
		d.saveErr = err
		return err
	}
	before := d.diskText
	d.diskText, d.saveErr = text, nil
	d.savedWrites++
	d.sourceBaselineStale = true
	d.sourceSavedText = rawSource
	d.sourceSavedKnown = true
	if !arcmd {
		d.lineEnding = targetLE
		if d.sourcePreviewEd != nil && d.sourcePreviewText == rawSource {
			d.sourcePreviewRawBase = rawSource
			d.sourcePreviewEd.Doc.ImportSource = rawSource
			if cur := d.sourcePreviewEd.Committed(); cur != d.sourcePreviewEd.Doc {
				cur.ImportSource = rawSource
			}
		}
	}
	d.recordVersion(before)
	d.conflict, d.missing, d.diskNow = false, false, ""
	if commentSnap != nil {
		commentSnap.Digest = comments.DocumentDigest([]byte(text))
		if err := d.syncCommentsOnSaveSnapshot(commentSnap); err != nil {
			return err
		}
	}
	d.justSaved = true
	return nil
}

func (d *document) writeWhiteboard(force bool) error {
	baseline := d.board.Scene.Digest()
	if baseline == d.boardBaseline && !force {
		d.saveErr = nil
		return nil
	}
	if !force {
		disk, err := readFile(d.space, d.rel)
		switch {
		case isMissingDocFile(d.space, d.rel, err):
			d.missing = true
			return errMissing
		case err != nil:
			d.saveErr = err
			return err
		case disk != d.diskText:
			d.conflict, d.diskNow = true, disk
			return errConflict
		}
	}
	text, err := encodeWhiteboardFile(d.rel, d.board.Scene)
	if err == nil {
		err = writeFile(d.space, d.rel, text)
	}
	if err != nil {
		d.saveErr = err
		return err
	}
	before := d.diskText
	d.diskText, d.boardBaseline, d.saveErr = text, baseline, nil
	d.recordVersion(before)
	d.conflict, d.missing, d.diskNow = false, false, ""
	d.dirtyRev, d.dirtyKnown, d.dirtyNow = d.board.Revision(), true, false
	d.dirtyVersion = d.board.Version()
	d.justSaved = true
	return nil
}

// viewKey identifies the document's editor view by the editor itself, not
// by its path: a path changes when the file follows the title, and a new
// key would make the view a new element, taking the focus and ending an
// input method's composition mid-word.
func (d *document) viewKey() string {
	if d.isPDF() {
		return fmt.Sprintf("pdf:%p", d.pdf)
	}
	if d.isBook() {
		return fmt.Sprintf("book:%p", d.book)
	}
	if d.isMDZ() {
		return fmt.Sprintf("mdz:%p", d.mdz)
	}
	if d.isWhiteboard() {
		return fmt.Sprintf("board:%p", d.board)
	}
	if d.isDatabase() {
		return fmt.Sprintf("db:%p:%p", d.dbView, d.dbView.Store)
	}
	return fmt.Sprintf("editor:%p", d.ed)
}

func (d *document) autosaveWith(post func(func()), wake func(time.Duration)) {
	c := ui.Current()
	if d.isPDF() || d.isBook() || d.isMDZ() {
		return
	}
	d.pollAsyncSave()
	d.flushSourcePreviewEdits(false)
	d.noteSourceText()
	ver := d.ed.Version() + d.sourceVersion
	if d.isWhiteboard() {
		ver = d.board.Version()
	}
	if d.isDatabase() {
		ver = d.dbView.Version()
	}
	if ver != d.version {
		edited := c.Now()
		if d.editInputVer == ver && !d.editInputAt.IsZero() && !d.editInputAt.After(edited) {
			edited = d.editInputAt
		}
		d.version, d.edited = ver, edited
	}
	if d.saving || d.conflict || d.missing || d.sourceModeComposing() || d.saveErr != nil && d.version == d.failedVersion {
		return
	}
	if !d.dirty() {
		if d.comments != nil && d.comments.HasPending() {
			d.flushPendingCommentsIfClean()
		}
		return
	}
	if wait := autosaveDelay - c.Now().Sub(d.edited); wait > 0 {
		wake(wait)
		return
	}
	if post == nil {
		if d.save() != nil {
			d.failedVersion = d.version
		}
		return
	}
	d.startAsyncAutosave(post)
}

func (d *document) startAsyncAutosave(post func(func())) {
	if d.loadErr != nil {
		return
	}
	d.ed.FlushNoteSection()
	if d.sourcePreviewEd != nil {
		d.sourcePreviewEd.FlushNoteSection()
	}
	d.flushSourcePreviewEdits(false)
	if d.isWhiteboard() {
		d.startAsyncWhiteboardAutosave(post)
		return
	}
	if d.isDatabase() {
		d.startAsyncDatabaseAutosave(post)
		return
	}
	if d.sourceUsesDirectSave() {
		d.startAsyncSourceAutosave(post)
		return
	}
	committed := d.ed.Committed()
	snapshot := committed.Clone()
	commentSnap := d.captureCommentsSaveSnapshot(snapshot, "")
	arcmd := strings.EqualFold(path.Ext(d.rel), ".arcmd")
	targetLE := d.targetLineEnding()
	prevBaseline := d.ensureBaseline()

	spClone := *d.space
	if d.space.ExternalFiles != nil {
		spClone.ExternalFiles = make(map[string]string, len(d.space.ExternalFiles))
		for k, v := range d.space.ExternalFiles {
			spClone.ExternalFiles[k] = v
		}
	}
	rel := d.rel
	expectedDisk := d.diskText
	historyOff := d.historyOff
	histRoot := d.historyBase()
	needInitialHistory := !d.historyOff && !d.historyStarted && expectedDisk != ""
	fullPath := d.fullPath()
	ver := d.version
	rev := d.ed.Revision()
	ch := make(chan asyncSaveResult, 1)
	d.saving = true
	d.saveDone = ch

	go func() {
		// Run Digest, Validate, ExportMarkdown, disk I/O and baseline hashing off the UI thread.
		preBaseline, digErr := snapshot.Digest()
		if digErr == nil && preBaseline == prevBaseline {
			ch <- asyncSaveResult{
				unchanged:        true,
				baseline:         preBaseline,
				baselineRuns:     computeBaselineRuns(snapshot, nil, nil),
				baselineSkeleton: snapshot.SkeletonDigest(),
				committed:        committed,
				version:          ver,
				revision:         rev,
			}
			post(func() { d.pollAsyncSave() })
			return
		}
		var outText string
		var baseline [32]byte
		var prepErr error
		if arcmd {
			outText, prepErr = snapshot.Encode()
			baseline = preBaseline
		} else {
			prepErr = snapshot.Validate()
			if prepErr == nil {
				outText = editor.ExportMarkdownWithLineEnding(snapshot, targetLE)
				snapshot.ImportSource = outText
				baseline, _ = snapshot.Digest()
			}
		}
		if commentSnap != nil {
			commentSnap.Digest = comments.DocumentDigest([]byte(outText))
		}
		res := asyncSaveResult{
			text:        outText,
			baseline:    baseline,
			committed:   committed,
			arcmd:       arcmd,
			lineEnding:  targetLE,
			version:     ver,
			revision:    rev,
			commentSnap: commentSnap,
		}
		if prepErr != nil {
			res.err = prepErr
			ch <- res
			post(func() { d.pollAsyncSave() })
			return
		}
		disk, err := readFile(&spClone, rel)
		switch {
		case isMissingDocFile(&spClone, rel, err):
			res.missing = true
		case err != nil:
			res.err = err
		case disk != expectedDisk:
			res.conflict, res.diskNow = true, disk
		default:
			var initialAt time.Time
			if needInitialHistory {
				initialAt = time.Now().Add(-time.Second)
				if info, stErr := os.Stat(fullPath); stErr == nil && info.ModTime().Before(initialAt) {
					initialAt = info.ModTime()
				}
			}
			if wErr := writeFile(&spClone, rel, outText); wErr != nil {
				res.err = wErr
			} else {
				res.baselineRuns = computeBaselineRuns(snapshot, nil, nil)
				res.baselineSkeleton = snapshot.SkeletonDigest()
				if !historyOff {
					if needInitialHistory {
						_ = history.Record(histRoot, rel, expectedDisk, initialAt, true)
					}
					_ = history.Record(histRoot, rel, outText, time.Now(), false)
					res.historyRecorded = true
				}
			}
		}
		ch <- res
		post(func() { d.pollAsyncSave() })
	}()
}

func (d *document) startAsyncSourceAutosave(post func(func())) {
	rawSource := d.sourceEffectiveText()
	arcmd := d.isArcmd()
	targetLE := d.targetLineEnding()
	savedText := d.sourceSavedText
	savedKnown := d.sourceSavedKnown

	spClone := *d.space
	if d.space.ExternalFiles != nil {
		spClone.ExternalFiles = make(map[string]string, len(d.space.ExternalFiles))
		for k, v := range d.space.ExternalFiles {
			spClone.ExternalFiles[k] = v
		}
	}
	rel := d.rel
	expectedDisk := d.diskText
	historyOff := d.historyOff
	histRoot := d.historyBase()
	needInitialHistory := !d.historyOff && !d.historyStarted && expectedDisk != ""
	fullPath := d.fullPath()
	ver := d.version
	var commentSnap *comments.SaveSnapshot
	if d.comments != nil && d.supportsComments() {
		parsedForComments := editor.ImportMarkdown(rawSource)
		commentSnap = d.captureCommentsSaveSnapshot(parsedForComments, "")
	}
	ch := make(chan asyncSaveResult, 1)
	d.saving = true
	d.saveDone = ch

	go func() {
		var outText string
		var prepErr error
		if arcmd {
			if savedKnown && rawSource == savedText {
				ch <- asyncSaveResult{unchanged: true, source: true, arcmd: arcmd, version: ver}
				post(func() { d.pollAsyncSave() })
				return
			}
			parsed := editor.ImportMarkdown(rawSource)
			outText, prepErr = parsed.Encode()
		} else {
			outText = editor.NormalizeLineEndings(rawSource, targetLE)
			if outText == expectedDisk {
				ch <- asyncSaveResult{unchanged: true, source: true, arcmd: arcmd, version: ver}
				post(func() { d.pollAsyncSave() })
				return
			}
		}
		if commentSnap != nil {
			commentSnap.Digest = comments.DocumentDigest([]byte(outText))
		}
		res := asyncSaveResult{
			text:        outText,
			source:      true,
			sourceText:  rawSource,
			arcmd:       arcmd,
			lineEnding:  targetLE,
			version:     ver,
			commentSnap: commentSnap,
		}
		if prepErr != nil {
			res.err = prepErr
			ch <- res
			post(func() { d.pollAsyncSave() })
			return
		}
		disk, err := readFile(&spClone, rel)
		switch {
		case isMissingDocFile(&spClone, rel, err):
			res.missing = true
		case err != nil:
			res.err = err
		case disk != expectedDisk:
			res.conflict, res.diskNow = true, disk
		default:
			var initialAt time.Time
			if needInitialHistory {
				initialAt = time.Now().Add(-time.Second)
				if info, stErr := os.Stat(fullPath); stErr == nil && info.ModTime().Before(initialAt) {
					initialAt = info.ModTime()
				}
			}
			if wErr := writeFile(&spClone, rel, outText); wErr != nil {
				res.err = wErr
			} else if !historyOff {
				if needInitialHistory {
					_ = history.Record(histRoot, rel, expectedDisk, initialAt, true)
				}
				_ = history.Record(histRoot, rel, outText, time.Now(), false)
				res.historyRecorded = true
			}
		}
		ch <- res
		post(func() { d.pollAsyncSave() })
	}()
}

func (d *document) startAsyncWhiteboardAutosave(post func(func())) {
	snap := d.board.SceneSnapshot()
	prevBaseline := d.boardBaseline

	spClone := *d.space
	if d.space.ExternalFiles != nil {
		spClone.ExternalFiles = make(map[string]string, len(d.space.ExternalFiles))
		for k, v := range d.space.ExternalFiles {
			spClone.ExternalFiles[k] = v
		}
	}
	rel := d.rel
	expectedDisk := d.diskText
	historyOff := d.historyOff
	histRoot := d.historyBase()
	needInitialHistory := !d.historyOff && !d.historyStarted && expectedDisk != ""
	fullPath := d.fullPath()
	ver := d.version
	rev := d.board.Revision()
	ch := make(chan asyncSaveResult, 1)
	d.saving = true
	d.saveDone = ch

	go func() {
		preBaseline := snap.Digest()
		if preBaseline == prevBaseline {
			ch <- asyncSaveResult{
				unchanged: true,
				board:     true,
				baseline:  preBaseline,
				version:   ver,
				revision:  rev,
			}
			post(func() { d.pollAsyncSave() })
			return
		}
		outText, prepErr := encodeWhiteboardFile(rel, snap)
		res := asyncSaveResult{
			text:     outText,
			baseline: preBaseline,
			board:    true,
			version:  ver,
			revision: rev,
		}
		if prepErr != nil {
			res.err = prepErr
			ch <- res
			post(func() { d.pollAsyncSave() })
			return
		}
		disk, err := readFile(&spClone, rel)
		switch {
		case isMissingDocFile(&spClone, rel, err):
			res.missing = true
		case err != nil:
			res.err = err
		case disk != expectedDisk:
			res.conflict, res.diskNow = true, disk
		default:
			var initialAt time.Time
			if needInitialHistory {
				initialAt = time.Now().Add(-time.Second)
				if info, stErr := os.Stat(fullPath); stErr == nil && info.ModTime().Before(initialAt) {
					initialAt = info.ModTime()
				}
			}
			if wErr := writeFile(&spClone, rel, outText); wErr != nil {
				res.err = wErr
			} else if !historyOff {
				if needInitialHistory {
					_ = history.Record(histRoot, rel, expectedDisk, initialAt, true)
				}
				_ = history.Record(histRoot, rel, outText, time.Now(), false)
				res.historyRecorded = true
			}
		}
		ch <- res
		post(func() { d.pollAsyncSave() })
	}()
}

func (d *document) startAsyncDatabaseAutosave(post func(func())) {
	store := d.dbView.Store
	prevBaseline := d.dbBaseline
	dirty := d.databaseDirty()

	spClone := *d.space
	if d.space.ExternalFiles != nil {
		spClone.ExternalFiles = make(map[string]string, len(d.space.ExternalFiles))
		for k, v := range d.space.ExternalFiles {
			spClone.ExternalFiles[k] = v
		}
	}
	rel := d.rel
	expectedDisk := d.diskText
	historyOff := d.historyOff
	histRoot := d.historyBase()
	needInitialHistory := !d.historyOff && !d.historyStarted && expectedDisk != ""
	fullPath := d.fullPath()
	ver := d.version
	rev := store.Revision()
	ch := make(chan asyncSaveResult, 1)
	d.saving = true
	d.saveDone = ch

	go func() {
		dbSnap := store.Database()
		preBaseline := dbSnap.Digest()
		if !dirty && preBaseline == prevBaseline {
			ch <- asyncSaveResult{
				unchanged: true,
				db:        true,
				baseline:  preBaseline,
				version:   ver,
				revision:  rev,
			}
			post(func() { d.pollAsyncSave() })
			return
		}
		outText, prepErr := store.EncodeMarkdown(time.Now())
		res := asyncSaveResult{
			text:     outText,
			baseline: preBaseline,
			db:       true,
			version:  ver,
			revision: rev,
		}
		if prepErr != nil {
			res.err = prepErr
			ch <- res
			post(func() { d.pollAsyncSave() })
			return
		}
		disk, err := readFile(&spClone, rel)
		switch {
		case isMissingDocFile(&spClone, rel, err):
			res.missing = true
		case err != nil:
			res.err = err
		case disk != expectedDisk:
			res.conflict, res.diskNow = true, disk
		default:
			var initialAt time.Time
			if needInitialHistory {
				initialAt = time.Now().Add(-time.Second)
				if info, stErr := os.Stat(fullPath); stErr == nil && info.ModTime().Before(initialAt) {
					initialAt = info.ModTime()
				}
			}
			if wErr := writeFile(&spClone, rel, outText); wErr != nil {
				res.err = wErr
			} else if !historyOff {
				if needInitialHistory {
					_ = history.Record(histRoot, rel, expectedDisk, initialAt, true)
				}
				_ = history.Record(histRoot, rel, outText, time.Now(), false)
				res.historyRecorded = true
			}
		}
		ch <- res
		post(func() { d.pollAsyncSave() })
	}()
}

// imageDecodeSem bounds concurrent background image decodes so rapid navigation
// across image-heavy documents cannot fan out hundreds of simultaneous decoders.
var (
	imageDecodeSem     = make(chan struct{}, 2)
	activeImageDecodes atomic.Int32
)

const (
	maxResidentDocImages = 16
	maxDocBitmapBytes    = 32 << 20
)

// Use actual display pixels, not the source dimensions or file size. Scaled
// bitmaps keep their pixels even after ReleasePixels. A GIF or WebP uses its
// first frame as the poster, and an adaptive SVG may have a second raster.
func bitmapBytes(r editor.ImageResource) int64 {
	size := func(b *ui.Bitmap) int64 {
		if b == nil {
			return 0
		}
		w, h := b.Size()
		return int64(w) * int64(h) * 4
	}
	n := size(r.Bitmap)
	if r.BitmapDark != r.Bitmap {
		n += size(r.BitmapDark)
	}
	for _, frame := range r.Frames {
		if frame != r.Bitmap && frame != r.BitmapDark {
			n += size(frame)
		}
	}
	return n
}

func (d *document) close() {
	if d == nil {
		return
	}
	d.closed.Store(true)
	clear(d.imgCache)
	d.imgCache = nil
	clear(d.imgDims)
	d.imgDims = nil
	if d.pdf != nil {
		d.pdf.Close()
	}
	if d.book != nil {
		d.book.Close()
	}
	if d.mdz != nil {
		d.mdz.close()
	}
	if d.ed != nil {
		d.ed.ClearImages()
	}
	d.closeComments()
	d.releaseSourcePreview()
}

// Suspend rendering while preserving the document, scroll, caret and undo.
func (d *document) suspendRendering() {
	if d == nil {
		return
	}
	if d.ed.IsMounted() || d.sourcePreviewEd.IsMounted() {
		// Window maintenance runs before DynamicOn unmounts the outgoing view.
		// Defer cache eviction until the view finishes unmounting so d.imgCache
		// and d.ed.images stay in lockstep.
		d.suspendWhenUnmounted = true
		d.ed.SetOnUnmount(d.onEditorUnmounted)
		d.sourcePreviewEd.SetOnUnmount(d.onEditorUnmounted)
		return
	}
	d.suspendWhenUnmounted = false
	if len(d.imgCache) > 0 {
		for _, c := range d.imgCache {
			if c.loading {
				return
			}
		}
		clear(d.imgCache)
		d.imgCache = nil
	}
	d.ed.Suspend()
	d.sourcePreviewEd.Suspend()
}

func (d *document) onEditorUnmounted() {
	if d == nil || !d.suspendWhenUnmounted {
		return
	}
	if d.ed.IsMounted() || d.sourcePreviewEd.IsMounted() {
		return
	}
	d.suspendRendering()
}

func (d *document) trimImages(keep map[string]bool) []string {
	if d == nil || len(d.imgCache) == 0 {
		return nil
	}
	d.imgClock++
	var rasterBytes int64
	for u, c := range d.imgCache {
		rasterBytes += bitmapBytes(c.resource)
		if keep[u] {
			c.lastUsed = d.imgClock
			d.imgCache[u] = c
		}
	}
	if len(d.imgCache) <= maxResidentDocImages && rasterBytes <= maxDocBitmapBytes {
		return nil
	}
	type cand struct {
		url      string
		lastUsed uint64
	}
	var cands []cand
	for u, c := range d.imgCache {
		// The preloaded viewport may exceed the budget. Evicting any of
		// those pictures would immediately schedule another decode.
		if c.loading || keep[u] {
			continue
		}
		cands = append(cands, cand{url: u, lastUsed: c.lastUsed})
	}
	slices.SortFunc(cands, func(a, b cand) int {
		if a.lastUsed < b.lastUsed {
			return -1
		}
		if a.lastUsed > b.lastUsed {
			return 1
		}
		return strings.Compare(a.url, b.url)
	})
	var evicted []string
	for _, c := range cands {
		// Keep recently scrolled-off small images warm unless over budget.
		if rasterBytes <= maxDocBitmapBytes && (len(d.imgCache) <= maxResidentDocImages || d.imgClock-c.lastUsed <= 4) {
			break
		}
		rasterBytes -= bitmapBytes(d.imgCache[c.url].resource)
		delete(d.imgCache, c.url)
		evicted = append(evicted, c.url)
	}
	return evicted
}

func (d *document) releaseSourcePreview() {
	if d == nil {
		return
	}
	if d.sourcePreviewEd != nil {
		d.sourcePreviewEd.ClearImages()
		d.sourcePreviewEd = nil
	}
	d.sourcePreviewText = ""
	d.sourcePreviewRawBase = ""
	d.sourcePreviewSyncedVer = 0
	d.sourcePreviewMap = nil
	d.sourcePreviewDirty = false
	d.sourcePreviewAt = time.Time{}
	d.sourcePreviewRichDirty = false
	d.sourcePreviewRichAt = time.Time{}
	d.sourcePreviewLine = 0
	d.sourcePreviewCaret = -1
	d.sourcePreviewBlock = ""
	d.sourcePreviewClickSeq = 0
	d.sourceActiveSide = sourceSideCode
	d.sourceClickPending = false
	d.previewClickPending = false
	d.sourceInRichStreak = false
	d.sourceRichReplacePending = false
	d.sourceRichReplaceText = ""
	d.sourceScrollLeader = sourceScrollNone
	d.sourceScrollSuppress = sourceScrollNone
	d.sourceScrollSuppressY = 0
	d.sourceSyncCacheValid = false
	d.sourceSyncAnchors = nil
	d.sourceFlash = sourceFlashState{}
}

// releaseShownImagePixels drops retained CPU RGBA buffers once GPU upload has
// had a chance to consume decoded bitmaps, keeping compressed source bytes in
// Bitmap's remake closure for on-demand restoration if evicted from VRAM.
func (d *document) releaseShownImagePixels(now time.Time) {
	if d == nil || len(d.imgCache) == 0 {
		return
	}
	for url, c := range d.imgCache {
		if c.pixelsReleased || c.loading || c.resource.Bitmap == nil || c.resource.SVG != nil || len(c.resource.Frames) > 0 || c.resource.LoadedAt.IsZero() {
			continue
		}
		if now.Sub(c.resource.LoadedAt) >= 200*time.Millisecond {
			c.resource.Bitmap.ReleasePixels()
			c.pixelsReleased = true
			d.imgCache[url] = c
		}
	}
}

func (d *document) loadImage(url string) *ui.Bitmap {
	return d.imageResource(url).Bitmap
}

func (d *document) imageResource(url string) editor.ImageResource {
	return d.imageResourceWith(url, nil)
}

// thumbImageResource decodes local images scaled down to thumbnail dimensions
// so sidebar hover previews never allocate full-resolution multi-megabyte
// bitmaps or multi-frame animation buffers.
func (d *document) thumbImageResource(url string) editor.ImageResource {
	full, err := d.displayImage(url)
	if err != nil {
		problem := editor.ImageInvalid
		if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
			problem = editor.ImageRemote
		}
		return editor.ImageResource{Problem: problem}
	}
	info, err := os.Stat(full)
	if err != nil {
		problem := editor.ImageUnreadable
		if errors.Is(err, os.ErrNotExist) {
			problem = editor.ImageMissing
		}
		return editor.ImageResource{Problem: problem, Local: true}
	}
	if !info.Mode().IsRegular() || info.Size() > maxLocalImageBytes {
		return editor.ImageResource{Problem: editor.ImageUnreadable, Local: true}
	}
	modNano, size := info.ModTime().UnixNano(), info.Size()
	if d.imgCache == nil {
		d.imgCache = make(map[string]cachedImage)
	}
	if c, ok := d.imgCache[url]; ok && c.modNano == modNano && c.size == size {
		return c.resource
	}
	res := decodeLocalImageThumb(full)
	d.imgCache[url] = cachedImage{modNano: modNano, size: size, resource: res}
	return res
}

func decodeRawImageFile(full string) image.Image {
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxLocalImageBytes {
		return nil
	}
	f, err := os.Open(full)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	finfo, err := f.Stat()
	if err != nil || !finfo.Mode().IsRegular() {
		return nil
	}
	img, _, err := imagecodec.Decode(io.LimitReader(f, maxLocalImageBytes))
	if err != nil {
		return nil
	}
	return img
}

func (d *document) rawImage(url string) image.Image {
	full, err := d.displayImage(url)
	if err != nil {
		return nil
	}
	return decodeRawImageFile(full)
}

// invalidateImage clears cached image state across every editor owned by d
// (rich editor, split source preview, and cached MDZip page editors).
func (d *document) invalidateImage(url string) {
	if d == nil {
		return
	}
	if d.onImageChange != nil {
		d.onImageChange()
	}
	if d.ed != nil {
		d.ed.InvalidateImage(url)
	}
	if d.sourcePreviewEd != nil {
		d.sourcePreviewEd.InvalidateImage(url)
	}
	if d.mdz != nil {
		for _, ed := range d.mdz.editors {
			if ed != nil {
				ed.InvalidateImage(url)
			}
		}
	}
}

// clearImageCache drops the cached bitmap and header dimensions for url so an
// in-place file replacement or reload decodes fresh pixels immediately.
func (d *document) clearImageCache(url string) {
	if d == nil {
		return
	}
	if d.imgCache != nil {
		delete(d.imgCache, url)
	}
	if full, err := d.displayImage(url); err == nil && d.imgDims != nil {
		delete(d.imgDims, full)
	}
}

func (d *document) imageResourceWith(url string, post func(func())) editor.ImageResource {
	full, err := d.displayImage(url)
	if err != nil {
		problem := editor.ImageInvalid
		if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
			problem = editor.ImageRemote
		}
		return editor.ImageResource{Problem: problem}
	}
	return d.imageResourceFrom(full, url, post)
}

// imageResourceFrom builds the resource of a picture whose file has been
// resolved already.
func (d *document) imageResourceFrom(full, url string, post func(func())) editor.ImageResource {
	if d == nil || d.closed.Load() {
		return editor.ImageResource{}
	}
	if post == nil {
		return decodeLocalImageSync(full)
	}
	info, err := os.Stat(full)
	if err != nil {
		problem := editor.ImageUnreadable
		if errors.Is(err, os.ErrNotExist) {
			problem = editor.ImageMissing
		}
		return editor.ImageResource{Problem: problem, Local: true}
	}
	if !info.Mode().IsRegular() || info.Size() > maxLocalImageBytes {
		return editor.ImageResource{Problem: editor.ImageUnreadable, Local: true}
	}
	modNano, size := info.ModTime().UnixNano(), info.Size()
	if d.imgCache == nil {
		d.imgCache = make(map[string]cachedImage)
	}
	if c, ok := d.imgCache[url]; ok && c.modNano == modNano && c.size == size {
		c.lastUsed = d.imgClock
		d.imgCache[url] = c
		return c.resource
	}

	w, h := d.probeLocalImageDims(full, modNano, size)
	placeholder := editor.ImageResource{
		Width:   w,
		Height:  h,
		Loading: true,
		Local:   true,
	}
	d.imgCache[url] = cachedImage{
		modNano:  modNano,
		size:     size,
		loading:  true,
		lastUsed: d.imgClock,
		resource: placeholder,
	}
	activeImageDecodes.Add(1)
	go func() {
		defer activeImageDecodes.Add(-1)
		if d.closed.Load() {
			return
		}
		imageDecodeSem <- struct{}{}
		if d.closed.Load() {
			<-imageDecodeSem
			return
		}
		decoded := decodeLocalImageSync(full)
		<-imageDecodeSem
		if d.closed.Load() {
			return
		}
		post(func() {
			if d.closed.Load() {
				return
			}
			if decoded.HasVisual() {
				decoded.LoadedAt = time.Now()
			}
			if d.imgCache == nil {
				d.imgCache = make(map[string]cachedImage)
			}
			d.imgCache[url] = cachedImage{
				modNano:  modNano,
				size:     size,
				lastUsed: d.imgClock,
				resource: decoded,
			}
			d.invalidateImage(url)
		})
	}()
	return placeholder
}

func (d *document) probeImageFrom(full, url string) editor.ImageResource {
	if d == nil || d.closed.Load() {
		return editor.ImageResource{}
	}
	info, err := os.Stat(full)
	if err != nil {
		problem := editor.ImageUnreadable
		if errors.Is(err, os.ErrNotExist) {
			problem = editor.ImageMissing
		}
		return editor.ImageResource{Problem: problem, Local: true}
	}
	if !info.Mode().IsRegular() || info.Size() > maxLocalImageBytes {
		return editor.ImageResource{Problem: editor.ImageUnreadable, Local: true}
	}
	modNano, size := info.ModTime().UnixNano(), info.Size()
	if c, ok := d.imgCache[url]; ok && c.modNano == modNano && c.size == size {
		return c.resource
	}
	w, h := d.probeLocalImageDims(full, modNano, size)
	return editor.ImageResource{
		Width:    w,
		Height:   h,
		Deferred: true,
		Local:    true,
	}
}

func (d *document) probeLocalImageDims(full string, modNano, size int64) (w, h int) {
	if d.imgDims != nil {
		if dim, ok := d.imgDims[full]; ok && dim.modNano == modNano && dim.size == size {
			return dim.width, dim.height
		}
	}
	f, err := os.Open(full)
	if err != nil {
		return 0, 0
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, min(size, int64(64<<10)))
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if _, err := f.Seek(0, io.SeekStart); err == nil {
		if cfg, _, cfgErr := image.DecodeConfig(f); cfgErr == nil && cfg.Width > 0 && cfg.Height > 0 {
			w, h = cfg.Width, cfg.Height
			if jpegOrientation(head) >= 5 {
				w, h = h, w
			}
		}
	}
	if d.imgDims == nil {
		d.imgDims = make(map[string]cachedImageDim)
	}
	d.imgDims[full] = cachedImageDim{modNano: modNano, size: size, width: w, height: h}
	return w, h
}

func jpegOrientation(jpg []byte) int {
	if len(jpg) < 4 || jpg[0] != 0xff || jpg[1] != 0xd8 {
		return 0
	}
	for i := 2; i+4 <= len(jpg); {
		if jpg[i] != 0xff {
			return 0
		}
		marker, size := jpg[i+1], int(binary.BigEndian.Uint16(jpg[i+2:]))
		if marker == 0xda || size < 2 || i+2+size > len(jpg) {
			return 0
		}
		seg := jpg[i+4 : i+2+size]
		if marker == 0xe1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			t := seg[6:]
			var bo binary.ByteOrder
			switch string(t[:2]) {
			case "II":
				bo = binary.LittleEndian
			case "MM":
				bo = binary.BigEndian
			default:
				return 0
			}
			ifd := int(bo.Uint32(t[4:]))
			if ifd < 8 || ifd+2 > len(t) {
				return 0
			}
			n := int(bo.Uint16(t[ifd:]))
			for e := ifd + 2; e+12 <= len(t) && n > 0; e, n = e+12, n-1 {
				if bo.Uint16(t[e:]) == 0x0112 && bo.Uint16(t[e+2:]) == 3 {
					if o := int(bo.Uint16(t[e+8:])); o >= 1 && o <= 8 {
						return o
					}
					return 0
				}
			}
			return 0
		}
		i += 2 + size
	}
	return 0
}

func looksLikeSVG(data []byte) bool {
	s := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		switch {
		case strings.HasPrefix(s, "<!--"):
			end := strings.Index(s[4:], "-->")
			if end < 0 {
				return false
			}
			s = s[4+end+3:]
		case strings.HasPrefix(s, "<?"):
			end := strings.Index(s[2:], "?>")
			if end < 0 {
				return false
			}
			s = s[2+end+2:]
		case len(s) >= 9 && strings.EqualFold(s[:9], "<!doctype"):
			end := strings.IndexByte(s, '>')
			if end < 0 {
				return false
			}
			s = s[end+1:]
		default:
			return len(s) >= 4 && strings.EqualFold(s[:4], "<svg")
		}
	}
}

const (
	maxDisplayImageWidth  = 2400
	maxDisplayImageHeight = 8192
)

func decodeImageBytes(data []byte, local bool) editor.ImageResource {
	if res, ok := editor.DecodeAnimation(data); ok {
		res.Local = local
		return res
	}
	if cfg, fmtName, cfgErr := image.DecodeConfig(bytes.NewReader(data)); cfgErr == nil && cfg.Width > 0 && cfg.Height > 0 {
		origW, origH := cfg.Width, cfg.Height
		if jpegOrientation(data) >= 5 {
			origW, origH = origH, origW
		}
		// Downscale oversized photos/screenshots for inline page display while
		// keeping tall stitched screenshots sharp up to maxDisplayImageHeight.
		// Lightbox zoom and cropping load native pixels on demand via LoadRawImage.
		if fmtName != "gif" && (origW > maxDisplayImageWidth || origH > maxDisplayImageHeight || len(data) > 6<<20 && origW*origH > maxDisplayImageWidth*1440) {
			scale := min(float64(maxDisplayImageWidth)/float64(origW), float64(maxDisplayImageHeight)/float64(origH), 1.0)
			maxSide := max(int(float64(max(origW, origH))*scale+0.5), 1)
			if bmp, err := ui.DecodeBitmapScaled(data, maxSide); err == nil {
				return editor.ImageResource{Bitmap: bmp, Width: origW, Height: origH, Local: local}
			}
		}
	}
	if bmp, err := ui.DecodeBitmap(data); err == nil {
		w, h := bmp.Size()
		return editor.ImageResource{Bitmap: bmp, Width: w, Height: h, Local: local}
	}
	if looksLikeSVG(data) {
		if svg, err := ui.ParseSVG(data); err == nil {
			adaptive := bytes.Contains(data, []byte("prefers-color-scheme")) || bytes.Contains(data, []byte("currentColor"))
			return editor.RasterizeSVGResource(svg, local, adaptive)
		}
	}
	return editor.ImageResource{Problem: editor.ImageUnsupported, Local: local}
}

const maxLocalImageBytes = 64 << 20

// readRegularImageFile reads a local regular file up to maxBytes, checking
// os.Stat before os.Open so FIFOs, directories, and device nodes never block.
func readRegularImageFile(full string, maxBytes int64) ([]byte, editor.ImageProblem, bool) {
	return readRegularImageAt(nil, full, maxBytes)
}

// A root confines attachment reads even if a path changes after resolution.
func readRegularImageAt(root *os.Root, name string, maxBytes int64) ([]byte, editor.ImageProblem, bool) {
	stat, open := os.Stat, os.Open
	if root != nil {
		stat, open = root.Stat, root.Open
	}
	info, err := stat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, editor.ImageMissing, false
		}
		return nil, editor.ImageUnreadable, false
	}
	if !info.Mode().IsRegular() {
		return nil, editor.ImageUnreadable, false
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, editor.ImageUnreadable, false
	}
	f, err := open(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, editor.ImageMissing, false
		}
		return nil, editor.ImageUnreadable, false
	}
	defer func() { _ = f.Close() }()
	finfo, err := f.Stat()
	if err != nil || !finfo.Mode().IsRegular() {
		return nil, editor.ImageUnreadable, false
	}
	if maxBytes > 0 {
		data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
		if err != nil || int64(len(data)) > maxBytes {
			return nil, editor.ImageUnreadable, false
		}
		return data, 0, true
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, editor.ImageUnreadable, false
	}
	return data, 0, true
}

func decodeLocalImageThumb(full string) editor.ImageResource {
	data, problem, ok := readRegularImageFile(full, maxLocalImageBytes)
	if !ok {
		return editor.ImageResource{Problem: problem, Local: true}
	}
	bmp, err := editor.DecodeThumbnail(data, 640)
	if err != nil {
		if looksLikeSVG(data) {
			if svg, svgErr := ui.ParseSVG(data); svgErr == nil {
				return editor.SVGImageResource(svg, true)
			}
		}
		return editor.ImageResource{Problem: editor.ImageUnsupported, Local: true}
	}
	w, h := bmp.Size()
	return editor.ImageResource{Bitmap: bmp, Width: w, Height: h, Local: true}
}

func decodeLocalImageSync(full string) editor.ImageResource {
	data, problem, ok := readRegularImageFile(full, maxLocalImageBytes)
	if !ok {
		return editor.ImageResource{Problem: problem, Local: true}
	}
	return decodeImageBytes(data, true)
}

// isMissingDocFile distinguishes a deleted document file from a non-directory
// path blocker (which Windows reports as ERROR_PATH_NOT_FOUND == os.ErrNotExist).
func isMissingDocFile(sp *space.Space, rel string, err error) bool {
	if !errors.Is(err, os.ErrNotExist) {
		return false
	}
	root, name, locErr := fileLocation(sp, rel)
	if locErr != nil {
		return false
	}
	return fsutil.IsMissingFile(filepath.Join(root, filepath.FromSlash(name)), err)
}

func unescapeImagePath(raw string) string {
	if decoded, err := neturl.PathUnescape(raw); err == nil {
		return decoded
	}
	return raw
}

func hasParentSegment(rel string) bool {
	for seg := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func hasControlByte(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func isASCIILetterByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isWindowsDriveAbsPath(s string) bool {
	return len(s) >= 3 && isASCIILetterByte(s[0]) && s[1] == ':' && (s[2] == '/' || s[2] == '\\')
}

func isDisplayImageExt(p string) bool {
	slash := strings.ReplaceAll(p, `\`, "/")
	base := path.Base(slash)
	ext := strings.ToLower(path.Ext(base))
	if base == "" || base == "." || base == ".." || len(base) <= len(ext) {
		return false
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".ico", ".tif", ".tiff", ".avif":
		return true
	default:
		return false
	}
}

func cleanWindowsDrivePath(p string) (string, bool) {
	if !isWindowsDriveAbsPath(p) || hasControlByte(p) {
		return "", false
	}
	// Reject NTFS alternate data streams (any ':' beyond the drive letter).
	if strings.Contains(p[2:], ":") {
		return "", false
	}
	drive := strings.ToUpper(p[:2])
	rest := strings.ReplaceAll(p[2:], `\`, "/")
	if strings.HasPrefix(rest, "//") {
		return "", false
	}
	cleaned := path.Clean(rest)
	if !strings.HasPrefix(cleaned, "/") || !isDisplayImageExt(cleaned) {
		return "", false
	}
	return drive + strings.ReplaceAll(cleaned, "/", `\`), true
}

func cleanPOSIXAbsPath(p string) (string, bool) {
	if p == "" || p[0] != '/' || hasControlByte(p) {
		return "", false
	}
	// Reject UNC paths (//server/share) and Windows-style prefixes (/\..., /C:/...).
	if strings.HasPrefix(p, "//") || strings.HasPrefix(p, `/\`) {
		return "", false
	}
	if len(p) >= 3 && isASCIILetterByte(p[1]) && p[2] == ':' {
		return "", false
	}
	cleaned := path.Clean(p)
	if cleaned == "/" || !strings.HasPrefix(cleaned, "/") || !isDisplayImageExt(cleaned) {
		return "", false
	}
	return cleaned, true
}

// parseAbsoluteDisplayImagePath validates a local absolute image reference
// (POSIX /..., local file:///... with empty host, or Windows C:/... / C:\... on
// Windows) strictly for read-only image rendering. UNC/device paths, non-empty
// file:// hosts, control/NUL bytes, and non-image extensions are rejected.
func parseAbsoluteDisplayImagePath(rawURL string, isWindows bool) (primary, fallback string, ok bool) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" || hasControlByte(raw) {
		return "", "", false
	}
	if strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `\\`) {
		return "", "", false
	}

	// 1. Local file:/// URI (empty host only).
	if len(raw) >= 5 && strings.EqualFold(raw[:5], "file:") {
		if len(raw) < 8 || !strings.EqualFold(raw[:8], "file:///") {
			return "", "", false
		}
		rest := raw[7:] // begins with '/'
		if strings.HasPrefix(rest, "//") || strings.HasPrefix(rest, `/\`) {
			return "", "", false
		}
		if !isDisplayImageExt(rest) {
			stripped, _, _ := strings.Cut(rest, "#")
			stripped, _, _ = strings.Cut(stripped, "?")
			if isDisplayImageExt(stripped) {
				rest = stripped
			}
		}
		decoded, err := neturl.PathUnescape(rest)
		if err != nil {
			decoded = rest
		}
		if hasControlByte(decoded) || strings.HasPrefix(decoded, "//") || strings.HasPrefix(decoded, `\\`) || strings.HasPrefix(decoded, `/\`) {
			return "", "", false
		}
		if isWindows {
			if len(decoded) < 4 || decoded[0] != '/' {
				return "", "", false
			}
			p, valid := cleanWindowsDrivePath(decoded[1:])
			if !valid {
				return "", "", false
			}
			if decoded != rest && len(rest) >= 4 && rest[0] == '/' {
				if fb, fbOK := cleanWindowsDrivePath(rest[1:]); fbOK && fb != p {
					return p, fb, true
				}
			}
			return p, "", true
		}
		p, valid := cleanPOSIXAbsPath(decoded)
		if !valid {
			return "", "", false
		}
		if decoded != rest {
			if fb, fbOK := cleanPOSIXAbsPath(rest); fbOK && fb != p {
				return p, fb, true
			}
		}
		return p, "", true
	}

	// 2. Windows drive-letter absolute path (C:/... or C:\...).
	if isWindowsDriveAbsPath(raw) {
		if !isWindows {
			return "", "", false
		}
		decoded, err := neturl.PathUnescape(raw)
		if err != nil {
			decoded = raw
		}
		p, valid := cleanWindowsDrivePath(decoded)
		if !valid {
			return "", "", false
		}
		if decoded != raw {
			if fb, fbOK := cleanWindowsDrivePath(raw); fbOK && fb != p {
				return p, fb, true
			}
		}
		return p, "", true
	}

	// 3. POSIX absolute path (/Users/.../中文-图片.png).
	if strings.HasPrefix(raw, "/") {
		if isWindows {
			return "", "", false
		}
		decoded, err := neturl.PathUnescape(raw)
		if err != nil {
			decoded = raw
		}
		p, valid := cleanPOSIXAbsPath(decoded)
		if !valid {
			return "", "", false
		}
		if decoded != raw {
			if fb, fbOK := cleanPOSIXAbsPath(raw); fbOK && fb != p {
				return p, fb, true
			}
		}
		return p, "", true
	}

	return "", "", false
}

func localDisplayImageFile(rawURL string) (string, bool) {
	primary, fallback, ok := parseAbsoluteDisplayImagePath(rawURL, runtime.GOOS == "windows")
	if !ok {
		return "", false
	}
	if fallback != "" {
		if _, err := os.Stat(primary); errors.Is(err, os.ErrNotExist) {
			if info, fbErr := os.Stat(fallback); fbErr == nil && info.Mode().IsRegular() {
				return fallback, true
			}
		}
	}
	return primary, true
}

func normalizeRelativeRef(s string) (string, bool) {
	if s == "" || strings.ContainsAny(s, ":\x00") || hasControlByte(s) {
		return "", false
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) {
		return "", false
	}
	norm := strings.ReplaceAll(s, `\`, "/")
	if path.IsAbs(norm) || filepath.IsAbs(s) || filepath.IsAbs(norm) {
		return "", false
	}
	return norm, true
}

func isSafeRelativeImageRef(s string) bool {
	_, ok := normalizeRelativeRef(s)
	return ok
}

// localImageFile resolves read-only resources against the document, not the
// Space boundary. Imported Markdown often uses ../images beside its folder.
// Writes still use vault.Resolve and may never escape the destination Space.
func localImageFile(root, rel, url string) (string, error) {
	decoded, err := neturl.PathUnescape(url)
	if err != nil {
		// Allow literal unescaped '%' in relative filenames (e.g. assets/50%-中文.png)
		// only when the raw relative path passes the same boundary checks and exists on disk.
		norm, ok := normalizeRelativeRef(url)
		if !ok {
			return "", err
		}
		file, rErr := vault.Resolve(root, rel)
		if rErr != nil {
			return "", rErr
		}
		cand := filepath.Join(filepath.Dir(file), filepath.FromSlash(norm))
		if info, stErr := os.Stat(cand); stErr == nil && !info.IsDir() {
			return cand, nil
		}
		return "", err
	}
	norm, ok := normalizeRelativeRef(decoded)
	if !ok {
		return "", errors.New("image reference must be a relative local path")
	}
	file, err := vault.Resolve(root, rel)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(file), filepath.FromSlash(norm)), nil
}

func lookupSpaceFallbackImage(sp *space.Space, root, docRel, url, decoded string) (string, bool) {
	if hasParentSegment(decoded) {
		if matches := attachmentMatches(sp, root, docRel, url); len(matches) > 0 {
			if full, ok := existingFile(root, matches[0]); ok {
				return full, true
			}
		}
		return "", false
	}
	if cand, rErr := vault.Resolve(root, decoded); rErr == nil {
		if info, stErr := os.Stat(cand); stErr == nil && !info.IsDir() {
			return cand, true
		}
	}
	if matches := attachmentMatches(sp, root, docRel, url); len(matches) > 0 {
		if full, ok := existingFile(root, matches[0]); ok {
			return full, true
		}
	}
	if !strings.Contains(decoded, "/") {
		docDir := path.Dir(filepath.ToSlash(docRel))
		aname := attachmentAssetsName(sp)
		cands := []string{
			path.Join(docDir, vault.DocAssetsDirName(docRel), decoded),
		}
		if subRel := vault.DocSubdirAssetsRel(docRel, aname); subRel != "" {
			cands = append(cands, path.Join(subRel, decoded))
		}
		cands = append(cands,
			path.Join(docDir, aname, decoded),
			path.Join(aname, decoded),
		)
		if aname != "assets" {
			cands = append(cands,
				path.Join(docDir, "assets", decoded),
				path.Join("assets", decoded),
			)
		}
		for _, candRel := range cands {
			if cand, rErr := vault.Resolve(root, candRel); rErr == nil {
				if info, stErr := os.Stat(cand); stErr == nil && !info.IsDir() {
					return cand, true
				}
			}
		}
		if found, ok := findSpaceAttachment(root, decoded); ok {
			return found, true
		}
	}
	return "", false
}

// resolveSpaceImage resolves local images relative to the document first, and
// for non-external Spaces falls back to Obsidian-style vault-root and Space
// attachment lookup when that path does not exist on disk.
func resolveSpaceImage(sp *space.Space, rel, url string) (string, error) {
	root, docRel, err := fileLocation(sp, rel)
	if err != nil {
		return "", err
	}
	direct, err := localImageFile(root, docRel, url)
	decoded, allowed := normalizeRelativeRef(unescapeImagePath(url))
	if !allowed || sp == nil || sp.IsExternal() {
		return direct, err
	}
	if err == nil {
		if info, stErr := os.Stat(direct); stErr == nil && info.Mode().IsRegular() {
			return direct, nil
		}
	}
	if found, ok := lookupSpaceFallbackImage(sp, root, docRel, url, decoded); ok {
		return found, nil
	}
	return direct, err
}

// resolveDisplayImage resolves images for read-only display, PDF rasterization,
// reveal-in-folder, and copy-on-crop. It tries resolveSpaceImage first and only
// falls back to localDisplayImageFile for safe local absolute image paths, so
// Space-scoped features (.mdz export, image-host upload, link opening, move/copy)
// keep the strict relative-only resolveSpaceImage boundary.
func resolveDisplayImage(sp *space.Space, rel, url string) (string, error) {
	full, err := resolveSpaceImage(sp, rel, url)
	if err == nil {
		return full, nil
	}
	if abs, ok := localDisplayImageFile(url); ok {
		return abs, nil
	}
	return "", err
}

func findSpaceAttachment(root, name string) (string, bool) {
	var bestPath, bestRel string
	bestExact := false
	bestDepth := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || !strings.EqualFold(d.Name(), name) {
			return nil
		}
		if info, stErr := os.Stat(p); stErr != nil || info.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		resolved, resErr := vault.Resolve(root, rel)
		if resErr != nil {
			return nil
		}
		exact := d.Name() == name
		depth := strings.Count(rel, "/")
		if bestPath == "" ||
			(exact && !bestExact) ||
			(exact == bestExact && (depth < bestDepth || (depth == bestDepth && rel < bestRel))) {
			bestPath, bestRel, bestExact, bestDepth = resolved, rel, exact, depth
		}
		return nil
	})
	return bestPath, bestPath != ""
}

// splitDocumentLink separates the fragment before decoding the filename. The
// raw file part is retained for resolvers that perform their own single decode.
func splitDocumentLink(url string) (rawFile, file, fragment string, ok bool) {
	if url == "" || strings.Contains(url, "://") || strings.HasPrefix(url, "#") || strings.HasPrefix(url, "mailto:") {
		return "", "", "", false
	}
	rawFile, fragment, _ = strings.Cut(url, "#")
	file = unescapeImagePath(rawFile)
	return rawFile, file, fragment, vault.IsDocument(file)
}

// resolveLink returns the space path a link of the document points to and
// the fragment after its "#", when it is a relative link to a document of
// the space.
func (d *document) resolveLink(url string) (rel string, fragment string, ok bool) {
	rawFile, file, fragment, ok := splitDocumentLink(url)
	if !ok {
		return "", "", false
	}
	// Only a single forward slash denotes the root of a folder space.
	fromRoot := strings.HasPrefix(file, "/")
	norm, valid := normalizeRelativeRef(strings.TrimPrefix(file, "/"))
	if !valid || fromRoot && d.space.IsExternal() {
		return "", "", false
	}
	if d.space.IsExternal() {
		// Only links to already opened files belong to this collection.
		full, err := d.localImage(rawFile)
		if err != nil {
			return "", "", false
		}
		for rel, extFile := range d.space.ExternalFiles {
			if filepath.Clean(extFile) == filepath.Clean(full) {
				return rel, fragment, true
			}
		}
		return "", "", false
	}
	if fromRoot {
		rel = path.Clean(norm)
	} else {
		rel = path.Join(path.Dir(d.rel), norm)
	}
	if _, err := resolveFile(d.space, rel); err != nil {
		return "", "", false
	}
	return rel, fragment, true
}

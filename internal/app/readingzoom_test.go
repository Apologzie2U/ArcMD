package app

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func TestPDFZoomKeepsPageFractionAcrossSwitch(t *testing.T) {
	a, tt := newTestApp(t)
	if err := os.WriteFile(filepath.Join(root(a), "Spec.pdf"), buildRichSamplePDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "Other.md", "# Other\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Spec.pdf")
	settle(tt)
	a.doc.pdf.Scroll.SetY(100)
	tt.Frame()
	page, frac := a.doc.pdf.Position()
	if frac <= 0 {
		t.Fatal("expected an offset within the first page")
	}
	a.doc.pdf.SetZoom(1.5)
	// Switch before layout consumes the pending jump.
	a.open("Other.md")
	tt.Frame()
	a.open("Spec.pdf")
	settle(tt)
	if p, f := a.doc.pdf.Position(); p != page || math.Abs(float64(f-frac)) > 0.01 {
		t.Fatalf("after zoom and switch: got (%d, %.3f), want (%d, %.3f)", p, f, page, frac)
	}
}

func TestMarkdownZoomReloadKeepsScroll(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Long.md", makeLongMarkdown("Long", 80)); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Long.md")
	a.setPageZoom(1.3)
	settle(tt)
	a.doc.ed.Scroll.SetY(320)
	tt.Frame()
	a.reload()
	settle(tt)
	if y := a.doc.ed.Scroll.Y(); math.Abs(float64(y-320)) > 2 {
		t.Fatalf("after reload at 130%%: scroll=%v, want 320", y)
	}
}

func TestPDFRemembersZoomAndFitModeAcrossSwitchAndRestart(t *testing.T) {
	a, tt := newTestApp(t)
	if err := os.WriteFile(filepath.Join(root(a), "lecture.pdf"), buildRichSamplePDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "Other.md", "# Other\n\nBody\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// 1. Stay on page 0 (top), only change zoom to 145% (free zoom).
	a.open("lecture.pdf")
	tt.Frame()
	a.doc.pdf.SetZoom(1.45)
	tt.Frame()

	// Switch away and back; zoom must survive even on page 0.
	a.open("Other.md")
	tt.Frame()
	a.open("lecture.pdf")
	tt.Frame()

	zoom, fit := a.doc.pdf.ViewState()
	if fit != editor.PDFFreeZoom || math.Abs(float64(zoom-1.45)) > 0.005 {
		t.Fatalf("after switch back: zoom=%v fit=%v; want 1.45 / PDFFreeZoom", zoom, fit)
	}

	// 2. Also navigate to page 1 and check reopenPDF + reload preserve zoom & page.
	a.doc.pdf.GoToPage(1, true)
	tt.Frame()
	a.doc.reopenPDF()
	tt.Frame()
	zoom, fit = a.doc.pdf.ViewState()
	page, _ := a.doc.pdf.Position()
	if fit != editor.PDFFreeZoom || math.Abs(float64(zoom-1.45)) > 0.005 || page != 1 {
		t.Fatalf("after reopenPDF: page=%d zoom=%v fit=%v", page, zoom, fit)
	}

	a.reload()
	tt.Frame()
	zoom, fit = a.doc.pdf.ViewState()
	page, _ = a.doc.pdf.Position()
	if fit != editor.PDFFreeZoom || math.Abs(float64(zoom-1.45)) > 0.005 || page != 1 {
		t.Fatalf("after reload: page=%d zoom=%v fit=%v", page, zoom, fit)
	}

	// 3. Flush and restart App; both page and zoom must restore from disk.
	a.flushReadingPositions()
	reloaded, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	reloaded.open("lecture.pdf")
	zoom, fit = reloaded.doc.pdf.ViewState()
	page, _ = reloaded.doc.pdf.Position()
	if fit != editor.PDFFreeZoom || math.Abs(float64(zoom-1.45)) > 0.005 || page != 1 {
		t.Fatalf("after restart: page=%d zoom=%v fit=%v; want page=1 zoom=1.45 PDFFreeZoom", page, zoom, fit)
	}

	// 4. FitPage mode on page 0 also persists across restart.
	reloaded.doc.pdf.GoToPage(0, true)
	reloaded.doc.pdf.FitMode = editor.PDFFitPage
	reloaded.doc.pdf.Zoom = 1.0
	reloaded.flushReadingPositions()

	reloaded2, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	reloaded2.open("lecture.pdf")
	_, fit2 := reloaded2.doc.pdf.ViewState()
	if fit2 != editor.PDFFitPage {
		t.Fatalf("after restart with FitPage: fit=%v; want PDFFitPage", fit2)
	}
}

func TestMarkdownPerDocumentZoomRestoredAcrossSwitchAndRestart(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Wide.md", "# Wide\n\nContent A\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "Reading.md", "# Reading\n\nContent B\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	a.open("Wide.md")
	tt.Frame()
	a.setPageZoom(0.8)

	a.open("Reading.md")
	tt.Frame()
	a.setPageZoom(1.4)

	// Switching back to Wide.md restores 80%, then back to Reading.md restores 140%.
	a.open("Wide.md")
	tt.Frame()
	if math.Abs(float64(a.pageZoom()-0.8)) > 0.005 {
		t.Fatalf("switching back to Wide.md zoom=%v; want 0.8", a.pageZoom())
	}
	a.open("Reading.md")
	tt.Frame()
	if math.Abs(float64(a.pageZoom()-1.4)) > 0.005 {
		t.Fatalf("switching back to Reading.md zoom=%v; want 1.4", a.pageZoom())
	}

	// Persists across restart.
	a.flushReadingPositions()
	reloaded, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	reloaded.open("Wide.md")
	if math.Abs(float64(reloaded.pageZoom()-0.8)) > 0.005 {
		t.Fatalf("restarted Wide.md zoom=%v; want 0.8", reloaded.pageZoom())
	}
	reloaded.open("Reading.md")
	if math.Abs(float64(reloaded.pageZoom()-1.4)) > 0.005 {
		t.Fatalf("restarted Reading.md zoom=%v; want 1.4", reloaded.pageZoom())
	}
}

func TestWhiteboardRemembersViewportZoomAcrossSwitchAndRestart(t *testing.T) {
	a, tt := newTestApp(t)
	scene := whiteboard.NewScene()
	svg, err := whiteboard.ExportEmbeddedSVG(scene, whiteboardSVGPalette(pageStyle(false).Whiteboard))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vault.CreateFile(root(a), "", "Canvas", vault.ExtWhiteboard, svg); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "Note.md", "# Note\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	boardRel := "Canvas" + vault.ExtWhiteboard
	a.open(boardRel)
	tt.Frame()
	if !a.doc.isWhiteboard() {
		t.Fatalf("expected whiteboard document, got %+v", a.doc)
	}
	a.doc.board.RestoreViewport(120, -45, 1.6)

	a.open("Note.md")
	tt.Frame()
	a.flushReadingPositions()

	reloaded, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	reloaded.open(boardRel)
	panX, panY, zoom, custom := reloaded.doc.board.Viewport()
	if !custom || math.Abs(float64(zoom-1.6)) > 0.005 || math.Abs(float64(panX-120)) > 1 || math.Abs(float64(panY+45)) > 1 {
		t.Fatalf("restored whiteboard viewport = (%v, %v, %v, custom=%v); want (120, -45, 1.6, true)", panX, panY, zoom, custom)
	}

	// Out-of-range zoom values clamp to the interactive upper bound (4.0).
	reloaded.doc.board.RestoreViewport(10, 20, 7.5)
	_, _, clampedZ, _ := reloaded.doc.board.Viewport()
	if math.Abs(float64(clampedZ-4.0)) > 0.005 {
		t.Fatalf("expected whiteboard zoom 7.5 to clamp to 4.0, got %v", clampedZ)
	}
}

func TestMarkdownExplicit100PercentZoomReloadAndSplitIsolation(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "DocA.md", "# A\n\nBody A\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "DocB.md", "# B\n\nBody B\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// 1. A=150%, B explicitly reset to 100%, return to A (150%), then back to B (must stay 100%).
	a.open("DocA.md")
	tt.Frame()
	a.setPageZoom(1.5)

	a.open("DocB.md")
	tt.Frame()
	a.resetPageZoom()

	a.open("DocA.md")
	tt.Frame()
	if math.Abs(float64(a.pageZoom()-1.5)) > 0.005 {
		t.Fatalf("DocA zoom = %v; want 1.5", a.pageZoom())
	}

	// Reload DocA and verify per-document zoom survives reload + switch + restart.
	a.reload()
	tt.Frame()
	if math.Abs(float64(a.pageZoom()-1.5)) > 0.005 {
		t.Fatalf("DocA zoom after reload = %v; want 1.5", a.pageZoom())
	}

	a.open("DocB.md")
	tt.Frame()
	if math.Abs(float64(a.pageZoom()-1.0)) > 0.005 {
		t.Fatalf("DocB explicitly reset to 100%% was polluted to %v", a.pageZoom())
	}

	// Split panes evaluate each document's own zoom independently.
	docA := a.openDoc(a.state.ActiveSpace(), "DocA.md", "# A\n\nBody A\n", false)
	a.restoreReadingPosition(docA)
	docB := a.openDoc(a.state.ActiveSpace(), "DocB.md", "# B\n\nBody B\n", false)
	a.restoreReadingPosition(docB)
	if math.Abs(float64(a.pageZoomFor(docA)-1.5)) > 0.005 || math.Abs(float64(a.pageZoomFor(docB)-1.0)) > 0.005 {
		t.Fatalf("split docs zoom = (A:%v, B:%v); want (1.5, 1.0)", a.pageZoomFor(docA), a.pageZoomFor(docB))
	}

	// Restart persistence verifies both 150% and explicit 100% survive reload.
	a.flushReadingPositions()
	reloaded, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	reloaded.open("DocA.md")
	if math.Abs(float64(reloaded.pageZoom()-1.5)) > 0.005 {
		t.Fatalf("reloaded DocA zoom = %v; want 1.5", reloaded.pageZoom())
	}
	reloaded.open("DocB.md")
	if math.Abs(float64(reloaded.pageZoom()-1.0)) > 0.005 {
		t.Fatalf("reloaded DocB zoom = %v; want 1.0", reloaded.pageZoom())
	}
}

func TestOpenDocumentBaselineIsolationAndOptionsRevisionRefresh(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "A.md", "# A\n\nBody A\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "B.md", "# B\n\nBody B\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// Both docs opened at default 100% (no explicit doc zoom yet).
	sp := a.state.ActiveSpace()
	docA := a.openDoc(sp, "A.md", "# A\n\nBody A\n", false)
	docB := a.openDoc(sp, "B.md", "# B\n\nBody B\n", false)
	a.setPageZoomFor(docA, 1.5)
	if math.Abs(float64(a.pageZoomFor(docB)-1.0)) > 0.005 {
		t.Fatalf("modifying docA polluted already-open docB zoom to %v; want 1.0", a.pageZoomFor(docB))
	}

	// Now global pref is 1.0 (from resetting docB), while docA is 1.5.
	// Resetting docA back to 1.0 leaves global pref unchanged (1.0 -> 1.0),
	// yet MUST still bump optionsRevision so mounted views & pills refresh.
	a.setPageZoomFor(docB, 1.0)
	revBefore := a.optionsRevision
	a.setPageZoomFor(docA, 1.0)
	if a.optionsRevision <= revBefore {
		t.Fatalf("optionsRevision did not increment when docA reset from 1.5 to 1.0 with global pref already 1.0")
	}

	// Opening What's New and zooming must not mutate the underlying document's zoom.
	a.open("A.md")
	tt.Frame()
	a.setPageZoom(1.2)
	a.openWhatsNew("0.9.0")
	tt.Frame()
	a.setPageZoom(1.6)
	tt.Frame()
	if math.Abs(float64(a.pageZoomFor(a.doc)-1.2)) > 0.005 {
		t.Fatalf("whatsNew zoom polluted background doc zoom to %v; want 1.2", a.pageZoomFor(a.doc))
	}
	a.closeWhatsNew()
	tt.Frame()
	if math.Abs(float64(a.pageZoom()-1.2)) > 0.005 {
		t.Fatalf("after closing whatsNew, doc zoom = %v; want 1.2", a.pageZoom())
	}
}

func TestStandaloneWindowZoomFollowsReloadedDocument(t *testing.T) {
	a, _ := newTestApp(t)
	if err := vault.Write(root(a), "WinDoc.md", "# V1\n\nHello\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	var made []*fakeWindow
	a.newWindow = func(title string, view func(), close func() bool) windowHandle {
		w := &fakeWindow{title: title, view: view, close: close}
		made = append(made, w)
		return w
	}
	sp := a.state.ActiveSpace()
	a.openInWindow(sp, "WinDoc.md")
	if len(made) != 1 || len(a.windows) != 1 {
		t.Fatalf("expected 1 standalone window, got %d / %d", len(made), len(a.windows))
	}
	wt := ui.NewTester(made[0].view, 1200, 800)
	wt.Frame()

	// Simulate an external reload replacing w.doc with a new *document instance.
	oldDoc := a.windows[0].doc
	newDoc := a.openDoc(sp, "WinDoc.md", "# V2\n\nReloaded\n", false)
	preserveDocumentViewState(oldDoc, newDoc)
	a.windows[0].doc = newDoc
	a.modelChanged()
	wt.Frame()

	wt.Key(ui.Cmd, ui.KeyEqual)
	wt.Frame()
	if math.Abs(float64(a.pageZoomFor(newDoc)-1.1)) > 0.005 {
		t.Fatalf("standalone Cmd+= did not zoom reloaded w.doc: got %v want 1.1", a.pageZoomFor(newDoc))
	}
	if !wt.HasText("110%") {
		t.Fatalf("standalone window missing 110%% pill after reload zoom: %q", wt.Texts())
	}
	if oldDoc.hasDocZoom {
		t.Fatalf("standalone Cmd+= mutated stale pre-reload document")
	}
}

func TestBookAndMDZDynamicZoomUpdatesWhileMounted(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1400, 860)
	if err := os.WriteFile(filepath.Join(root(a), "sample.epub"), buildSampleEPUB(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root(a), "manual.mdz"), buildTestProjectMDZ(t), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// 1. Mounted EPUB updates zoom dynamically and restores after switch.
	a.open("sample.epub")
	settle(tt)
	a.setPageZoom(1.3)
	tt.Frame()
	if !tt.HasText("130%") {
		t.Fatalf("mounted EPUB missing 130%% zoom pill: %q", tt.Texts())
	}

	// 2. Mounted MDZ updates zoom dynamically and remembers independently from EPUB.
	a.open("manual.mdz")
	settle(tt)
	a.setPageZoom(0.9)
	tt.Frame()
	if !tt.HasText("90%") {
		t.Fatalf("mounted MDZ missing 90%% zoom pill: %q", tt.Texts())
	}
	if ed := a.doc.mdz.activeEditor(); ed == nil {
		t.Fatal("expected active MDZ editor")
	}

	// Switching back to EPUB restores 130%.
	a.open("sample.epub")
	settle(tt)
	if math.Abs(float64(a.pageZoom()-1.3)) > 0.005 || !tt.HasText("130%") {
		t.Fatalf("switching back to EPUB zoom=%v texts=%q", a.pageZoom(), tt.Texts())
	}
}

func TestZoomPDFFitOffsetAndBoardSanitization(t *testing.T) {
	a, tt := newTestApp(t)
	if err := os.WriteFile(filepath.Join(root(a), "Doc.pdf"), buildRichSamplePDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	scene := whiteboard.NewScene()
	svg, err := whiteboard.ExportEmbeddedSVG(scene, whiteboardSVGPalette(pageStyle(false).Whiteboard))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vault.CreateFile(root(a), "", "Board", vault.ExtWhiteboard, svg); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// 1. PDF SetFitMode retains page-relative scroll offset across mode switches.
	a.open("Doc.pdf")
	settle(tt)
	a.doc.pdf.SetZoom(1.6)
	settle(tt)
	a.doc.pdf.Scroll.SetY(120)
	tt.Frame()
	wantPage, wantFrac := a.doc.pdf.Position()
	if wantFrac <= 0 {
		t.Fatal("expected non-zero PDF page fraction before SetFitMode")
	}
	a.doc.pdf.SetFitMode(editor.PDFFitWidth)
	if gotPage, gotFrac := a.doc.pdf.Position(); gotPage != wantPage || math.Abs(float64(gotFrac-wantFrac)) > 0.01 {
		t.Fatalf("SetFitMode lost PDF page offset: got (%d, %.3f), want (%d, %.3f)", gotPage, gotFrac, wantPage, wantFrac)
	}
	if _, fit := a.doc.pdf.ViewState(); fit != editor.PDFFitWidth {
		t.Fatalf("SetFitMode did not switch to PDFFitWidth: got %v", fit)
	}

	// 2. Whiteboard RestoreViewport ignores NaN/Inf and RequestFit clears custom persistence.
	a.open("Board" + vault.ExtWhiteboard)
	tt.Frame()
	a.doc.board.RestoreViewport(40, 60, 1.5)
	a.doc.board.RestoreViewport(float32(math.NaN()), 0, 2.0)
	a.doc.board.RestoreViewport(0, 0, float32(math.Inf(1)))
	px, py, z, custom := a.doc.board.Viewport()
	if !custom || math.Abs(float64(px-40)) > 0.5 || math.Abs(float64(py-60)) > 0.5 || math.Abs(float64(z-1.5)) > 0.005 {
		t.Fatalf("invalid NaN/Inf RestoreViewport corrupted board viewport: (%v, %v, %v, custom=%v)", px, py, z, custom)
	}
	a.rememberReadingPosition(a.doc)
	a.doc.board.RequestFit()
	a.rememberReadingPosition(a.doc)
	if _, exists := a.readingPos[place{a.state.ActiveSpace().ID, a.doc.rel}]; exists {
		t.Fatal("RequestFit did not clear persisted whiteboard viewport")
	}
}

func TestPDFZoomKeepsViewportAtPageBoundaries(t *testing.T) {
	a, tt := newTestApp(t)
	if err := os.WriteFile(filepath.Join(root(a), "Reading.pdf"), buildRichSamplePDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Reading.pdf")
	settle(tt)
	v := a.doc.pdf
	// The toolbar follows the most visible page before the top edge reaches it.
	v.RestorePosition(0, .84)
	settle(tt)
	tt.Advance(time.Second)
	v.Scroll.SetY(v.Scroll.Y() + 1)
	tt.Frame()
	before := v.Scroll.Y()
	if v.CurrentPage != 1 {
		t.Fatalf("expected the second page in the toolbar, got index %d", v.CurrentPage)
	}
	v.SetZoom(1.8)
	settle(tt)
	v.SetZoom(1)
	settle(tt)
	if got := v.Scroll.Y(); math.Abs(float64(got-before)) > 2 {
		t.Fatalf("zoom round trip moved the viewport from %v to %v", before, got)
	}
	// The destination after zooming lies beyond the previous canvas bounds.
	v.RestorePosition(1, .27)
	settle(tt)
	oldMax := v.Scroll.MaxY()
	v.SetZoom(2.2)
	settle(tt)
	if page, frac := v.Position(); page != 1 || math.Abs(float64(frac-.27)) > .01 || v.Scroll.Y() <= oldMax {
		t.Fatalf("after zoom: page=%d fraction=%v scroll=%v old max=%v", page, frac, v.Scroll.Y(), oldMax)
	}
}

func TestPDFIgnoresInvalidZoomAndPosition(t *testing.T) {
	a, tt := newTestApp(t)
	if err := os.WriteFile(filepath.Join(root(a), "Reading.pdf"), buildRichSamplePDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Reading.pdf")
	settle(tt)
	v := a.doc.pdf
	v.SetZoom(1.5)
	settle(tt)
	for _, invalid := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
		v.SetZoom(invalid)
		v.RestorePosition(1, invalid)
		settle(tt)
		if zoom, fit := v.ViewState(); zoom != 1.5 || fit != editor.PDFFreeZoom {
			t.Fatalf("invalid zoom %v changed view to %v / %v", invalid, zoom, fit)
		}
		if page, frac := v.Position(); page != 1 || frac != 0 {
			t.Fatalf("invalid fraction %v restored at (%d, %v)", invalid, page, frac)
		}
	}
}

func TestPDFZoomAcrossHomeAndSplitNavigation(t *testing.T) {
	for _, route := range []string{"home", "suspended", "picked", "separated"} {
		t.Run(route, func(t *testing.T) {
			a, tt := newTestApp(t)
			if err := os.WriteFile(filepath.Join(root(a), "Report.pdf"), buildRichSamplePDF(t), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"Note.md", "Other.md"} {
				if err := vault.Write(root(a), name, "Text\n"); err != nil {
					t.Fatal(err)
				}
			}
			a.refreshTree()
			sp := a.state.ActiveSpace()
			a.open("Report.pdf")
			settle(tt)
			a.doc.pdf.SetZoom(1.7)
			settle(tt)
			switch route {
			case "home":
				a.openSpaceHome()
			case "picked":
				a.open("Note.md")
				a.openPickedInSplit(sp, []string{"Report.pdf", "Other.md"})
				settle(tt)
				if a.split == nil || a.doc.rel != "Report.pdf" {
					t.Fatal("expected PDF in first pane")
				}
			case "suspended", "separated":
				a.openSplit(sp, "Note.md", false, false)
				settle(tt)
				if a.split == nil || a.doc.rel != "Note.md" {
					t.Fatal("expected Markdown as active pane")
				}
				if route == "separated" {
					a.openSplit(sp, "Other.md", false, false)
					a.separateSplit()
				} else {
					a.open("Other.md")
				}
				if a.split != nil {
					t.Fatal("old split was not suspended")
				}
			}
			settle(tt)
			a.flushReadingPositions()
			reopened, err := New(a.cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(reopened.closePlugins)
			reopened.open("Report.pdf")
			if z, m := reopened.doc.pdf.ViewState(); math.Abs(float64(z-1.7)) > .01 || m != editor.PDFFreeZoom {
				t.Fatalf("PDF zoom after restart: got %v mode %v, want 170%% free zoom", z, m)
			}
		})
	}
}

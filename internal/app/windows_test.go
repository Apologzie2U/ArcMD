package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

type fakeWindow struct {
	focused, closed int
	title           string
	view            func()
	close           func() bool
}

func (w *fakeWindow) Focus()            { w.focused++ }
func (w *fakeWindow) Close()            { w.closed++ }
func (w *fakeWindow) SetTitle(s string) { w.title = s }

func TestDocumentInItsOwnWindow(t *testing.T) {
	a, tt := newTestApp(t)
	var made []*fakeWindow
	a.newWindow = func(title string, view func(), close func() bool) windowHandle {
		w := &fakeWindow{title: title, view: view, close: close}
		made = append(made, w)
		return w
	}
	tt.Frame()
	a.open("Journal/Ideas.md")
	tt.Frame()
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "窗口里")
	moved := a.doc
	if err := tt.RightClick("Ideas"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "在新窗口中打开"); err != nil {
		t.Fatal(err, uitest.Menu(tt))
	}
	tt.Frame()
	if len(made) != 1 || len(a.windows) != 1 || a.windows[0].doc != moved {
		t.Fatal("the document moves to its window, undo and all")
	}
	if a.doc == moved {
		t.Fatal("the main window shows the document before it")
	}
	// Its window shows it.
	wt := ui.NewTester(made[0].view, 900, 700)
	wt.Frame()
	if !wt.HasText("Ideas") || !strings.Contains(moved.ed.Text(), "窗口里") {
		t.Fatal(wt.Texts())
	}
	// Opening it from the main window brings its window forward.
	a.open("Journal/Ideas.md")
	if made[0].focused != 1 || a.doc == moved || len(made) != 1 {
		t.Fatal("one file has one editor")
	}
	// Closing the window saves it.
	if !made[0].close() || len(a.windows) != 0 {
		t.Fatal("close")
	}
	text, _ := vault.Read(root(a), "Journal/Ideas.md")
	if !strings.Contains(text, "窗口里") {
		t.Fatal("saved on close")
	}
	a.open("Journal/Ideas.md")
	if a.doc == nil || a.doc.rel != "Journal/Ideas.md" {
		t.Fatal("back in the main window")
	}
}

type fakeMainWindow struct {
	shown, hidden, focused, restored int
	minimized, fullScreen            bool
}

func (w *fakeMainWindow) Show()              { w.shown++ }
func (w *fakeMainWindow) Hide()              { w.hidden++ }
func (w *fakeMainWindow) Focus()             { w.focused++ }
func (w *fakeMainWindow) Restore()           { w.restored++; w.minimized = false }
func (w *fakeMainWindow) IsMinimized() bool  { return w.minimized }
func (w *fakeMainWindow) IsFullScreen() bool { return w.fullScreen }
func (w *fakeMainWindow) SetFullScreen(v bool) {
	w.fullScreen = v
}

func TestMacOSMainWindowCloseHidesInsteadOfQuitting(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "自动保存后隐藏 ")

	mw := &fakeMainWindow{}
	// 1. On macOS, ⌘W / red close button flushes edits and hides the window without destroying/quitting.
	if a.closeMain(mw, "darwin") {
		t.Fatal("expected darwin closeMain without quit to prevent window destruction")
	}
	if mw.hidden != 1 {
		t.Fatalf("expected window to hide once, got %d", mw.hidden)
	}
	saved, err := vault.Read(root(a), "Welcome.md")
	if err != nil || !strings.Contains(saved, "自动保存后隐藏") {
		t.Fatalf("expected closeMain to flush unsaved edits before hiding: %q (%v)", saved, err)
	}

	// 2. Re-activating from the Dock or ⌘0 restores and focuses the main window.
	a.showMain(mw)
	if mw.shown != 1 || mw.focused != 1 {
		t.Fatalf("expected showMain to show and focus window: shown=%d focused=%d", mw.shown, mw.focused)
	}

	// 3. Full-screen close on macOS exits full-screen first before hiding.
	mw.fullScreen = true
	if a.closeMain(mw, "darwin") {
		t.Fatal("expected darwin full-screen close to prevent window destruction")
	}
	if mw.fullScreen || !a.hideAfterFullScreen || mw.hidden != 1 {
		t.Fatalf("expected full-screen exit before hide: fullScreen=%v hideAfter=%v hidden=%d", mw.fullScreen, a.hideAfterFullScreen, mw.hidden)
	}

	// 4. Explicit quit (⌘Q) on macOS or CloseBehaviorQuit on Windows/Linux allows window destruction.
	a.prefs.CloseBehavior = prefs.CloseBehaviorQuit
	if !a.closeMain(mw, "windows") {
		t.Fatal("expected Windows closeMain with CloseBehaviorQuit to allow window close")
	}
	a.quitting = true
	if !a.closeMain(mw, "darwin") {
		t.Fatal("expected darwin closeMain during ⌘Q quit to allow window close")
	}
}

func TestWindowViewReactivityAndMainTimers(t *testing.T) {
	a, tt := newTestApp(t)
	var view func()
	var closeFn func() bool
	a.newWindow = func(title string, v func(), cl func() bool) windowHandle {
		view = v
		closeFn = cl
		return &fakeWindow{}
	}
	tt.Frame()
	openSample(t, a, "Essay.arcmd", writingSample)
	a.openInWindow(a.state.ActiveSpace(), "Essay.arcmd")
	wt := ui.NewTester(view, 900, 640)
	wt.Frame()

	// 1. Dark mode and titlebar insets applied after mount take effect reactively.
	lightPixel := wt.Image().RGBAAt(20, 300)
	wt.SetDark(true)
	wt.SetTitleBar(ui.TitleBar{Height: 44, Left: 78})
	wt.Frame()
	darkPixel := wt.Image().RGBAAt(20, 300)
	if darkPixel == lightPixel || darkPixel.R > 80 {
		t.Fatalf("expected dark background after SetDark(true), light=%+v dark=%+v", lightPixel, darkPixel)
	}
	titleR, ok := wt.Find("Essay")
	if !ok || titleR.X < 78 {
		t.Fatalf("expected Essay title clear of left titlebar inset (>=78), got ok=%v rect=%+v", ok, titleR)
	}

	// 2. Closing secondary window leaves main window's wakeModelAfter functional.
	wt.Frame()
	revBefore := a.modelRevision.Peek()
	a.wakeModelAfter(100 * time.Millisecond)
	if !closeFn() {
		t.Fatal("expected secondary window close to succeed")
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if a.modelRevision.Peek() == revBefore {
		t.Fatalf("expected main window wakeModelAfter timer to advance modelRevision after secondary window closed (stayed %d)", revBefore)
	}
}

func TestDetachedWindowFileDrop(t *testing.T) {
	for _, choice := range []string{"already open", "external", "取消", "保存", "不保存", "conflict"} {
		t.Run(choice, func(t *testing.T) {
			a, tt := dropApp(t)
			a.newWindow = func(title string, view func(), close func() bool) windowHandle {
				return &fakeWindow{title: title, view: view, close: close}
			}
			sp := a.state.ActiveSpace()
			file := writeExternalFile(t, sp.Root, "Open.md", []byte("original\n"))
			a.refreshTree()
			a.open("Open.md")
			main := a.doc
			a.openInWindow(sp, "Journal/Ideas.md")
			w := a.windows[0]
			wt := ui.NewTester(w.win.(*fakeWindow).view, 900, 700)
			settle(wt)
			old := w.doc
			if choice != "external" {
				a.prefs.NoAutosave = true
				main.ed.ReplaceText(nil, "main draft ")
				old.ed.ReplaceText(nil, "window draft ")
			}
			if choice != "already open" {
				file = externalFile(t, "Solo.md", "external file\n")
			}
			r, ok := wt.Find("文档")
			if !ok || !wt.DropFiles(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, file) {
				t.Fatal("could not drop a file in the second window")
			}
			settle(wt)
			if choice != "already open" && choice != "external" {
				if !a.unsaved.open || len(a.unsaved.docs) != 1 || a.unsaved.docs[0] != old || w.doc != old {
					t.Fatal("expected a save decision for the detached document alone")
				}
				button := choice
				if choice == "conflict" {
					writeElsewhere(t, a, old.rel, "changed on disk\n")
					button = "保存"
				}
				if err := wt.Click(button); err != nil {
					t.Fatal(err)
				}
				settle(wt)
			}
			tt.Frame()
			if a.doc != main || a.state.ActiveSpace() != sp || a.unsaved.open {
				t.Fatal("drop changed the main document, space or pending save decision")
			}
			if choice != "external" && !main.dirty() {
				t.Fatal("the main window's draft was unexpectedly saved or discarded")
			}
			if choice == "conflict" && (!old.conflict || w.win.(*fakeWindow).focused == 0) {
				t.Fatal("a save conflict must stay in the receiving window")
			}
			if choice == "already open" || choice == "取消" || choice == "conflict" {
				if w.doc != old || !old.dirty() || len(a.residentDocuments()) != 2 {
					t.Fatal("a focus-only or cancelled drop replaced a document")
				}
				return
			}
			if !w.doc.space.IsExternal() || w.doc.rel != "Solo.md" || !wt.HasText("Solo") || !old.closed.Load() {
				t.Fatal("the receiving window did not switch to the external file")
			}
			got, err := vault.Read(sp.Root, old.rel)
			if err != nil || strings.Contains(got, "window draft") != (choice == "保存") {
				t.Fatalf("wrong save decision for the detached editor: %q, %v", got, err)
			}
		})
	}
}

func TestWindowCommandsFollowExternalReload(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.NoAutosave = true
	const rel = "Window.md"
	if err := vault.Write(root(a), rel, "Before\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.newWindow = func(title string, view func(), close func() bool) windowHandle {
		return &fakeWindow{title: title, view: view, close: close}
	}
	a.openInWindow(a.state.ActiveSpace(), rel)
	w := a.windows[0]
	tt := ui.NewTester(w.win.(*fakeWindow).view, 960, 720)
	settle(tt)
	old := w.doc
	if err := vault.Write(root(a), rel, "After\n"); err != nil {
		t.Fatal(err)
	}
	a.withDocument(old, a.checkDisk)
	a.modelChanged()
	settle(tt)
	if w.doc == old || w.doc.ed.Text() != "After" {
		t.Fatal("window did not reload the changed file")
	}
	w.doc.ed.SetSelection(w.doc.ed.Len(), w.doc.ed.Len())
	w.doc.ed.ReplaceText(nil, " edit")
	tt.Key(ui.Cmd, ui.KeyS)
	settle(tt)
	if saved, err := vault.Read(root(a), rel); err != nil || strings.TrimSpace(saved) != "After edit" {
		t.Errorf("save after reload: %q, %v", saved, err)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	settle(tt)
	if !w.doc.source || old.source {
		t.Errorf("source mode applied to wrong document: new=%t old=%t", w.doc.source, old.source)
	}
}

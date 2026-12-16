package editor

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Each mounted writing surface owns its invalidation signal. Native text input
// mutates ArcMD's document model in place, independently of the widget tree.
type editorMount struct {
	options      Options
	applyOptions func()
	surface      ui.Element
	revision     *ui.Signal[uint64]
	next         *ui.FrameLoop
	glide        *ui.FrameLoop
	due          time.Time
	cancel       func()
}

// SetOptions updates all mounted editor views, preserving composition, focus and scroll.
func (e *Editor) SetOptions(o Options) {
	if len(e.mounts) == 0 {
		if m := e.mount; m != nil {
			m.options = o
			m.applyOptions()
			e.invalidate()
		}
		return
	}
	for m := range e.mounts {
		m.options = o
		m.applyOptions()
	}
	e.invalidate()
}

// RefreshResources rechecks embedded content after a source note or asset changes.
func (e *Editor) RefreshResources() {
	e.resourceGeneration++
	e.invalidate()
	for loop := range e.mapUpdates {
		loop.Start()
	}
}

// Focus requests the native keyboard for this editor when its surface is mounted.
func (e *Editor) Focus() { e.RequestFocus = true; e.updateAfter(0) }

func (e *Editor) bindView() *editorMount {
	m := &editorMount{revision: ui.NewSignal(uint64(0))}
	m.next = ui.OnFrame(func(ui.Frame) bool { m.revision.Set(m.revision.Peek() + 1); return false })
	m.next.Stop()
	m.glide = ui.OnFrame(func(ui.Frame) bool { return e.stepScrollAnimations() })
	if !e.scrollGlide.active && e.outlineState.jump.id == "" {
		m.glide.Stop()
	}
	if e.mounts == nil {
		e.mounts = make(map[*editorMount]bool)
	}
	e.mounts[m] = true
	e.mount = m
	ui.OnCleanup(func() {
		if m.cancel != nil {
			m.cancel()
		}
		delete(e.mounts, m)
		if e.mount == m {
			e.mount = nil
			for other := range e.mounts {
				e.mount = other
				break
			}
		}
		if e.mount == nil && e.onUnmount != nil {
			e.onUnmount()
		}
	})
	return m
}

func (e *Editor) invalidate() {
	if len(e.mounts) == 0 {
		if m := e.mount; m != nil {
			m.next.Start()
		}
		return
	}
	for m := range e.mounts {
		m.next.Start()
	}
}

func (e *Editor) startScrollLoop() {
	if len(e.mounts) == 0 {
		if m := e.mount; m != nil && m.glide != nil {
			m.glide.Start()
		}
		return
	}
	for m := range e.mounts {
		if m.glide != nil {
			m.glide.Start()
		}
	}
}

func (e *Editor) stepScrollAnimations() bool {
	e.stepJump()
	e.stepScrollGlide()
	return e.scrollGlide.active || e.outlineState.jump.id != ""
}

func (e *Editor) repaintSurfaces() {
	if len(e.mounts) == 0 {
		if m := e.mount; m != nil && m.surface.Valid() {
			m.surface.Repaint()
		}
		return
	}
	for m := range e.mounts {
		if m.surface.Valid() {
			m.surface.Repaint()
		}
	}
}

// Schedule one update at the earliest requested deadline. Re-reading a layout
// before that deadline should not enqueue another timer.
func (e *Editor) updateAfter(d time.Duration) {
	if d <= 0 {
		e.invalidate()
		return
	}
	c := ui.Current()
	scheduleMount := func(m *editorMount) {
		if m == nil {
			return
		}
		due := c.Now().Add(d)
		if m.cancel != nil {
			if !due.Before(m.due) {
				return
			}
			m.cancel()
		}
		m.due = due
		m.cancel = c.After(d, func() { m.cancel = nil; m.next.Start() })
	}
	if len(e.mounts) == 0 {
		scheduleMount(e.mount)
		return
	}
	for m := range e.mounts {
		scheduleMount(m)
	}
}

// SetTextSelection implements the optional native selection protocol in UTF-16.
func (e *Editor) SetTextSelection(r ui.TextInputRange) {
	e.SetSelection(r.Start, r.End)
	e.reveal, e.vertical = true, false
	e.invalidate()
}

// Command queries or performs an edit from the native Edit menu.
func (e *Editor) Command(name string, run bool) bool {
	if e.services == nil {
		return false
	}
	selected := e.Anchor != e.Caret || len(e.blocks.ids) > 0
	if !selected {
		selected = isAtomicVisualBlock(e.Engine.LeafAt(e.Caret).Block)
	}
	enabled := false
	switch name {
	case "copy", "copyPlain":
		enabled = selected
	case "cut", "delete":
		enabled = selected && !e.ReadOnly
	case "undo":
		enabled = !e.ReadOnly && e.Engine.CanUndo()
	case "redo":
		enabled = !e.ReadOnly && e.Engine.CanRedo()
	case "selectAll":
		enabled = e.Len() > 0 || selected
	case "paste", "pasteAndMatchStyle":
		enabled = !e.ReadOnly
	case "bold", "italic", "underline", "strikethrough", "clearFormatting":
		enabled = e.canInlineFormat()
	}
	if !enabled || !run {
		return enabled
	}
	done := e.command(name, e.services.Clipboard().Text, e.services.WriteClipboard)
	if done {
		e.invalidate()
	}
	return done
}

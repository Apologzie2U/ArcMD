package editor

import "github.com/Ciao1019/ArcMD/internal/document"

// Suspend releases the drawing caches of a background editor. Keep block
// geometry and exact height hints so returning to a scrolled, virtualized page
// preserves its position. The next layout reshapes visible text on demand.
func (e *Editor) Suspend() {
	if e == nil || e.suspended {
		return
	}
	// Window maintenance may run before the old view finishes unmounting.
	// A mounted surface can still paint or serve a native text query.
	if e.mount != nil {
		return
	}
	e.suspended = true
	clear(e.cache)
	e.EvictBitmaps()
	for i := range e.rows {
		e.rows[i].layout = nil
	}
	e.uiTextCache = nil
	e.markerLayouts = nil
	e.outlineState.mathCache = nil
	e.motion = motionState{}
}

// Width changes do not change folded structure. Reuse folded and foldable
// lookups while the model is unchanged, relying on Engine's leaf index rather
// than duplicating every leaf struct in another map.
type layoutInputs struct {
	doc            *document.Document
	revision       uint64
	hidden         map[string]string
	foldable       map[string]bool
	headingNumbers map[string]string
	listNumbers    map[string]hierarchicalListNumber
}

func (in *layoutInputs) refresh(engine *document.Engine, ready bool) {
	if ready && in.doc == engine.Doc && in.revision == engine.Revision() {
		return
	}
	in.doc, in.revision = engine.Doc, engine.Revision()
	in.hidden, in.foldable = engine.HiddenBlocks(), engine.Doc.FoldableBlocks()
	in.headingNumbers = headingNumbers(engine.Doc)
	in.listNumbers = hierarchicalListNumbers(engine.Doc)
}

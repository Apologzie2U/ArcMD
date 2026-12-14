package editor

import "github.com/Ciao1019/ArcMD/internal/document"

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

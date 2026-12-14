package document

// TxKind classifies a document engine transaction event.
type TxKind string

const (
	TxCommit          TxKind = "commit"
	TxPreview         TxKind = "preview"
	TxCancel          TxKind = "cancel"
	TxUndo            TxKind = "undo"
	TxRedo            TxKind = "redo"
	TxReplaceDocument TxKind = "replace-document"
)

// TxEvent describes an atomic edit, preview, undo/redo, or full-document
// replacement observed on an Engine. Listeners can consume it without
// modifying the document model or owning engine callbacks.
type TxEvent struct {
	ID             uint64
	HistoryID      uint64
	Kind           TxKind
	BeforeRevision uint64
	AfterRevision  uint64
	BeforeVersion  uint64
	AfterVersion   uint64

	// Leaf-scoped fast path fields (populated for single-leaf edits/previews/cancels/undo/redo).
	LeafID       string
	BeforeText   string
	AfterText    string
	HasEditRange bool
	EditStart    int
	EditEnd      int
	InsertLen    int

	// Document-scoped snapshots (populated for structural edits/undo/redo/replace-document
	// when at least one transaction listener is attached).
	BeforeDoc *Document
	AfterDoc  *Document
}

type txListenerEntry struct {
	id uint64
	fn func(TxEvent)
}

// SubscribeTx registers a listener invoked synchronously after each Engine
// transaction, preview, cancel, undo/redo, or full-document replacement.
// The returned function unregisters the listener.
func (e *Engine) SubscribeTx(fn func(TxEvent)) func() {
	if fn == nil {
		return func() {}
	}
	e.nextTxSubID++
	id := e.nextTxSubID
	e.txListeners = append(e.txListeners, txListenerEntry{id: id, fn: fn})
	return func() {
		for i := range e.txListeners {
			if e.txListeners[i].id == id {
				e.txListeners = append(e.txListeners[:i], e.txListeners[i+1:]...)
				return
			}
		}
	}
}

func (e *Engine) hasTxListeners() bool {
	return len(e.txListeners) > 0
}

func (e *Engine) emitTx(ev TxEvent) {
	if len(e.txListeners) == 0 {
		return
	}
	e.nextTxID++
	ev.ID = e.nextTxID
	listeners := append([]txListenerEntry(nil), e.txListeners...)
	for _, l := range listeners {
		l.fn(ev)
	}
}

package editor

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

func TestSelectionBarCommentButtonAndCodeBlock(t *testing.T) {
	e := New("hello comment world\n\n```go\nfmt.Println(\"hi\")\n```\n")
	var got CommentSelection
	calls := 0
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{
			Width: c.Size().Get().Width,
			Theme: c.Theme(),
			OnCommentSelection: func(sel CommentSelection) {
				calls++
				got = sel
			},
		})
	}, 720, 480)
	tt.Frame()

	// 1. Prose selection triggers comment button.
	e.Focus()
	e.SetSelection(6, 13) // "comment"
	tt.Frame()
	if err := tt.Click("添加批注"); err != nil {
		t.Fatalf("expected selection bar comment button for prose selection: %v", err)
	}
	tt.Frame()
	if calls != 1 || got.BlockID != e.Doc.Blocks[0].ID || got.Start != 6 || got.End != 13 || got.Quote != "comment" {
		t.Fatalf("unexpected prose CommentSelection: calls=%d got=%+v", calls, got)
	}
	if got.AnchorRect.W <= 0 || got.AnchorRect.H <= 0 {
		t.Fatalf("expected non-zero AnchorRect, got %+v", got.AnchorRect)
	}

	// 2. Code block selection still shows compact comment button.
	codeLeaf := e.Engine.LeafAtIndex(1)
	e.SetSelection(codeLeaf.Start, codeLeaf.Start+3)
	tt.Frame()
	if err := tt.Click("添加批注"); err != nil {
		t.Fatalf("expected compact selection bar comment button inside code block: %v", err)
	}
	tt.Frame()
	if calls != 2 || got.BlockID != codeLeaf.Block.ID || got.Start != 0 || got.End != 3 || got.Quote != "fmt" {
		t.Fatalf("unexpected code CommentSelection: calls=%d got=%+v", calls, got)
	}

	// 3. Cmd+Alt+C shortcut triggers comment creation on active selection.
	tt.Key(ui.Cmd|ui.Alt, ui.KeyC)
	tt.Frame()
	if calls != 3 {
		t.Fatalf("expected Cmd+Alt+C to trigger comment selection, calls=%d", calls)
	}
}

func TestCommentHighlightClickBadgeAndScrollToFolded(t *testing.T) {
	doc := document.New()
	parent := document.NewBlock("toggle", "Toggle Header")
	parent.Folded = true
	child := document.NewBlock("paragraph", "hidden target sentence")
	child.Indent = 1
	topPara := document.NewBlock("paragraph", "visible span here")
	doc.Blocks = []*document.Block{parent, child, topPara}

	e := FromOwnedDocument(doc)
	var clickedThread string
	var clickedAnchor ui.Rect
	var clickedBlock string
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{
			Width: c.Size().Get().Width,
			Theme: c.Theme(),
			Comments: []CommentSpan{
				{ThreadID: "th-visible", BlockID: topPara.ID, Start: 8, End: 12, Active: true},
				{ThreadID: "th-second", BlockID: topPara.ID, Start: 10, End: 17},
				{ThreadID: "th-hidden", BlockID: child.ID, Start: 7, End: 13},
			},
			OnCommentClick: func(threadID string, anchor ui.Rect) {
				clickedThread = threadID
				clickedAnchor = anchor
			},
			OnCommentBlockClick: func(blockID string, anchor ui.Rect) {
				clickedBlock = blockID
			},
		})
	}, 720, 480)
	tt.Frame()

	// Verify overlapping segment classification picks overlap + active.
	spans := e.commentSpansForBlock(topPara.ID)
	fill, _, _, covered := e.commentSegmentColors(spans, 10, 12)
	if !covered || fill != e.page.Comment.OverlapActive {
		t.Fatalf("expected OverlapActive on overlapping active segment, got covered=%v fill=%+v", covered, fill)
	}

	// Click directly on "span" highlight in topPara.
	leaf, ok := e.Engine.LeafByID(topPara.ID)
	if !ok {
		t.Fatal("missing topPara leaf")
	}
	r, _, ok := e.BoundsForRange(ui.TextInputRange{Start: leaf.Start + 9, End: leaf.Start + 9})
	if !ok {
		t.Fatal("BoundsForRange failed")
	}
	surf := e.mount.surface.Bounds()
	tt.ClickAt(ui.Point{X: surf.X + r.X + 2, Y: surf.Y + r.Y + r.H/2})
	tt.Frame()
	if clickedThread != "th-visible" || clickedAnchor.W <= 0 {
		t.Fatalf("expected OnCommentClick('th-visible') with non-zero anchor, got id=%q anchor=%+v", clickedThread, clickedAnchor)
	}

	// Click the right-margin block-end comment badge for topPara.
	if len(e.commentBadges) == 0 {
		t.Fatal("expected painted comment badges")
	}
	badge := e.commentBadges[0]
	if badge.blockID != topPara.ID || badge.count != 2 {
		t.Fatalf("unexpected badge: %+v", badge)
	}
	tt.ClickAt(ui.Point{X: surf.X + badge.rect.X + badge.rect.W/2, Y: surf.Y + badge.rect.Y + badge.rect.H/2})
	tt.Frame()
	if clickedBlock != topPara.ID {
		t.Fatalf("expected OnCommentBlockClick(%q), got %q", topPara.ID, clickedBlock)
	}

	// ScrollToComment unfolds collapsed ancestor and reveals child block.
	if !e.ScrollToComment(child.ID, 7, 13) {
		t.Fatal("ScrollToComment returned false")
	}
	tt.Frame()
	if e.Engine.IsFolded(parent) {
		t.Fatal("expected collapsed toggle ancestor to unfold on ScrollToComment")
	}
	if _, hidden := e.Engine.HiddenBlocks()[child.ID]; hidden {
		t.Fatal("expected child block not hidden after ScrollToComment")
	}
	if _, ok := e.Engine.LeafByID(child.ID); !ok {
		t.Fatal("expected child leaf visible after unfolding")
	}
}

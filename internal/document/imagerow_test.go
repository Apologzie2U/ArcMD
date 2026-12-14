package document

import (
	"slices"
	"testing"
)

func imgBlock(url string) *Block {
	b := NewBlock("image", "")
	b.URL = url
	return b
}

func rowURLs(cols *Block) []string {
	var urls []string
	for _, c := range cols.Children {
		if len(c.Children) > 0 {
			urls = append(urls, c.Children[0].URL)
		}
	}
	return urls
}

func TestIsPictureBlockAndIsImageRow(t *testing.T) {
	for _, url := range []string{"assets/a.png", "photo.JPG", "clip.webp?v=1", "icon.svg#hash"} {
		if !IsPictureBlock(imgBlock(url)) {
			t.Fatalf("expected IsPictureBlock(%q) == true", url)
		}
	}
	for _, url := range []string{"assets/board.excalidraw.svg", "assets/doc.pdf#page=2", "assets/book.epub", "assets/page.html"} {
		if IsPictureBlock(imgBlock(url)) {
			t.Fatalf("expected IsPictureBlock(%q) == false", url)
		}
	}
	if IsPictureBlock(NewBlock("paragraph", "hi")) {
		t.Fatal("paragraph cannot be a picture block")
	}

	row := &Block{
		ID:   NewID(),
		Kind: "columns",
		Children: []*Block{
			{ID: NewID(), Kind: "column", Children: []*Block{imgBlock("a.png")}},
			{ID: NewID(), Kind: "column", Children: []*Block{imgBlock("b.png")}},
		},
	}
	if !IsImageRow(row) {
		t.Fatal("expected IsImageRow == true")
	}
	mixed := &Block{
		ID:   NewID(),
		Kind: "columns",
		Children: []*Block{
			{ID: NewID(), Kind: "column", Children: []*Block{imgBlock("a.png")}},
			{ID: NewID(), Kind: "column", Children: []*Block{NewBlock("paragraph", "caption")}},
		},
	}
	if IsImageRow(mixed) {
		t.Fatal("expected mixed columns not to be an image row")
	}
}

func TestPlaceSideBySideInsertReorderExtractSplitAndUndo(t *testing.T) {
	a := imgBlock("a.png")
	a.ImageWidth = 240
	a.Align = "left"
	b := imgBlock("b.png")
	b.ImageWidth = 300
	b.Align = "right"
	c := imgBlock("c.png")
	d := imgBlock("d.png")
	p := NewBlock("paragraph", "notes")

	doc := &Document{
		Format:  "arcmd",
		Version: CurrentVersion,
		Blocks:  []*Block{a, b, c, d, p},
	}
	eng := NewEngine(doc)

	// 1. Place b to the right of a -> 2-image row [a, b], clearing single-image width/align.
	if !eng.PlaceSideBySide(b.ID, a.ID, true) {
		t.Fatal("PlaceSideBySide right failed")
	}
	if err := eng.Doc.Validate(); err != nil {
		t.Fatalf("Validate after PlaceSideBySide: %v", err)
	}
	if len(eng.Doc.Blocks) != 4 || !IsImageRow(eng.Doc.Blocks[0]) {
		t.Fatalf("expected image row at index 0, got %+v", eng.Doc.Blocks)
	}
	row := eng.Doc.Blocks[0]
	if got := rowURLs(row); !slices.Equal(got, []string{"a.png", "b.png"}) {
		t.Fatalf("row URLs = %v, want [a.png b.png]", got)
	}
	gotA, gotB := row.Children[0].Children[0], row.Children[1].Children[0]
	if gotA.ImageWidth != 0 || gotA.Align != "" || gotB.ImageWidth != 0 || gotB.Align != "" {
		t.Fatalf("expected picture placement cleared, got a=(%v,%q) b=(%v,%q)", gotA.ImageWidth, gotA.Align, gotB.ImageWidth, gotB.Align)
	}

	// 2. Insert c into the middle (between a and b).
	if !eng.InsertIntoColumns(c.ID, row.ID, 1) {
		t.Fatal("InsertIntoColumns middle failed")
	}
	if err := eng.Doc.Validate(); err != nil {
		t.Fatalf("Validate after InsertIntoColumns: %v", err)
	}
	if got := rowURLs(row); !slices.Equal(got, []string{"a.png", "c.png", "b.png"}) {
		t.Fatalf("row URLs after insert = %v, want [a.png c.png b.png]", got)
	}

	// 3. Reorder within row: move c (index 1) to left of a (colIndex 0), preserving custom widths.
	eng.SetWidths(row.ID, []float32{200, 300, 100})
	if !eng.PlaceSideBySide(c.ID, a.ID, false) {
		t.Fatal("intra-row PlaceSideBySide failed")
	}
	if got := rowURLs(row); !slices.Equal(got, []string{"c.png", "a.png", "b.png"}) {
		t.Fatalf("row URLs after reorder = %v, want [c.png a.png b.png]", got)
	}
	if !slices.Equal(row.Widths, []float32{300, 200, 100}) {
		t.Fatalf("row Widths after reorder = %v, want [300 200 100]", row.Widths)
	}

	// No-op reorder must not create an undo step.
	revBefore := eng.Revision()
	if eng.InsertIntoColumns(c.ID, row.ID, 0) {
		t.Fatal("no-op InsertIntoColumns should return false")
	}
	if eng.Revision() != revBefore {
		t.Fatal("no-op InsertIntoColumns bumped revision")
	}

	// 4. Extract c to top-level after the row.
	if !eng.ExtractFromColumns(c.ID, -1) {
		t.Fatal("ExtractFromColumns failed")
	}
	if err := eng.Doc.Validate(); err != nil {
		t.Fatalf("Validate after ExtractFromColumns: %v", err)
	}
	if got := rowURLs(row); !slices.Equal(got, []string{"a.png", "b.png"}) {
		t.Fatalf("row URLs after extract = %v, want [a.png b.png]", got)
	}
	if len(row.Widths) != 0 {
		t.Fatalf("expected widths reset when image row shrinks, got %v", row.Widths)
	}
	if eng.Doc.Blocks[1].ID != c.ID {
		t.Fatalf("extracted block expected at index 1, got %v", eng.Doc.Blocks[1].ID)
	}

	// 5. Extract b -> 1 image left -> auto-unwrap into standalone [a, b, c, d, p].
	if !eng.ExtractFromColumns(b.ID, 1) {
		t.Fatal("ExtractFromColumns unwrap failed")
	}
	if err := eng.Doc.Validate(); err != nil {
		t.Fatalf("Validate after unwrap: %v", err)
	}
	if len(eng.Doc.Blocks) != 5 || eng.Doc.Blocks[0].ID != a.ID || eng.Doc.Blocks[1].ID != b.ID {
		t.Fatalf("expected unwrapped blocks [a, b, c, d, p], got len=%d", len(eng.Doc.Blocks))
	}

	// 6. Undo back to the 3-image row with custom widths.
	eng.Undo() // undo extract b
	eng.Undo() // undo extract c
	if !IsImageRow(eng.Doc.Blocks[0]) || len(eng.Doc.Blocks[0].Children) != 3 {
		t.Fatalf("undo did not restore 3-image row: %+v", eng.Doc.Blocks[0])
	}

	// 7. SplitColumns unwraps all 3 images cleanly.
	if !eng.SplitColumns(eng.Doc.Blocks[0].ID) {
		t.Fatal("SplitColumns failed")
	}
	if err := eng.Doc.Validate(); err != nil {
		t.Fatalf("Validate after SplitColumns: %v", err)
	}
	if len(eng.Doc.Blocks) != 5 || eng.Doc.Blocks[0].URL != "c.png" || eng.Doc.Blocks[1].URL != "a.png" || eng.Doc.Blocks[2].URL != "b.png" {
		t.Fatalf("SplitColumns produced unexpected blocks: %+v", eng.Doc.Blocks)
	}
}

func TestMergeBlocksIntoColumnsMaxColumnsAndRemoveAutoUnwrap(t *testing.T) {
	imgs := []*Block{
		imgBlock("1.png"),
		imgBlock("2.png"),
		imgBlock("3.png"),
		imgBlock("4.png"),
		imgBlock("5.png"),
		imgBlock("6.png"),
	}
	eng := NewEngine(&Document{
		Format:  "arcmd",
		Version: CurrentVersion,
		Blocks:  append([]*Block(nil), imgs...),
	})

	// Merging 6 exceeds MaxColumns (5).
	allIDs := make([]string, len(imgs))
	for i, b := range imgs {
		allIDs[i] = b.ID
	}
	if eng.MergeBlocksIntoColumns(allIDs) {
		t.Fatal("MergeBlocksIntoColumns should reject > MaxColumns")
	}

	// Merging 5 succeeds.
	if !eng.MergeBlocksIntoColumns(allIDs[:5]) {
		t.Fatal("MergeBlocksIntoColumns(5) failed")
	}
	if err := eng.Doc.Validate(); err != nil {
		t.Fatalf("Validate after merge: %v", err)
	}
	row := eng.Doc.Blocks[0]
	if !IsImageRow(row) || len(row.Children) != 5 {
		t.Fatalf("expected 5-column image row, got %+v", row)
	}
	// Adding a 6th fails.
	if eng.InsertIntoColumns(imgs[5].ID, row.ID, 5) || eng.PlaceSideBySide(imgs[5].ID, imgs[0].ID, false) {
		t.Fatal("inserting 6th image into full 5-column row should fail")
	}

	// Removing images down to 1 auto-unwraps cleanly.
	for i := 0; i < 4; i++ {
		eng.RemoveBlock(imgs[i].ID, true)
		if err := eng.Doc.Validate(); err != nil {
			t.Fatalf("Validate after RemoveBlock %d: %v", i, err)
		}
	}
	if len(eng.Doc.Blocks) != 2 || eng.Doc.Blocks[0].ID != imgs[4].ID || eng.Doc.Blocks[1].ID != imgs[5].ID {
		t.Fatalf("expected unwrapped [5.png, 6.png], got %+v", eng.Doc.Blocks)
	}

	// ReadOnly refuses all mutations.
	eng.ReadOnly = true
	if eng.PlaceSideBySide(imgs[5].ID, imgs[4].ID, true) || eng.MergeBlocksIntoColumns([]string{imgs[4].ID, imgs[5].ID}) {
		t.Fatal("ReadOnly should refuse image row mutations")
	}
}

package space

import (
	"path/filepath"
	"testing"
)

func TestHideExternalRemovesBuiltInCollection(t *testing.T) {
	st := &State{}
	root := t.TempDir()
	ext := st.EnsureExternal("External", root)
	work := st.Add("Work", t.TempDir())
	rel := ext.AddExternal(filepath.Join(root, "one", "README.md"))
	st.ToggleFavorite(ext.ID, rel)
	st.AddBookmark(Bookmark{Space: ext.ID, Path: rel, Block: "b1"})
	if err := st.Remove(ext.ID); err != ErrBuiltIn {
		t.Fatalf("Remove(external) = %v, want ErrBuiltIn", err)
	}
	if err := st.HideExternal(); err != nil {
		t.Fatal(err)
	}
	if st.Get(ExternalID) != nil || len(st.Spaces) != 1 || st.Spaces[0] != work {
		t.Fatalf("after HideExternal: %+v", st.Spaces)
	}
	if len(st.Favorites) != 0 || len(st.Bookmarks) != 0 {
		t.Fatalf("hide left favorites %v or bookmarks %v", st.Favorites, st.Bookmarks)
	}
	if err := st.HideExternal(); err != ErrNotFound {
		t.Fatalf("second HideExternal = %v, want ErrNotFound", err)
	}
}

func TestExternalSpacePersistsAndCannotBeRemoved(t *testing.T) {
	st := &State{}
	root := t.TempDir()
	sp := st.EnsureExternal("External", root)
	first := filepath.Join(root, "one", "README.md")
	second := filepath.Join(root, "two", "README.md")
	a, b := sp.AddExternal(first), sp.AddExternal(second)
	if a == b || a == "" || b == "" || sp.AddExternal(first) != a {
		t.Fatal("file identity was not stable")
	}
	if st.EnsureExternal("External", root) != sp || len(st.Spaces) != 1 {
		t.Fatal("duplicate built-in")
	}
	if err := st.Remove(sp.ID); err != ErrBuiltIn {
		t.Fatal("removed built-in", err)
	}
	store := NewStore(filepath.Join(root, "spaces.json"))
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Get(ExternalID).ExternalFiles[b] != second {
		t.Fatal("file reference not persisted")
	}
	if sp.AddExternal("relative.md") != "" {
		t.Fatal("accepted relative file")
	}
}

func TestTemporaryExternalSpaceAndFilesOmittedOnSave(t *testing.T) {
	st := &State{}
	work := st.Add("Work", t.TempDir())
	if err := st.SetActive(work.ID); err != nil {
		t.Fatal(err)
	}

	extRoot := t.TempDir()
	ext := st.EnsureExternal("External", extRoot)
	ext.TemporarySpace = true
	if err := st.SetActive(ext.ID); err != nil {
		t.Fatal(err)
	}
	tempPath := filepath.Join(t.TempDir(), "OneOff.md")
	tempRel := ext.AddExternalTemporary(tempPath)
	if !ext.IsTemporaryExternal(tempRel) {
		t.Fatal("expected temporary external file")
	}
	ext.LastOpen = tempRel
	st.ToggleFavorite(ext.ID, tempRel)
	st.AddBookmark(Bookmark{Space: ext.ID, Path: tempRel, Block: "b1"})

	store := NewStore(filepath.Join(extRoot, "spaces.json"))
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	// In-memory state must remain intact.
	if st.Get(ExternalID) == nil || st.Active != ExternalID || !ext.IsTemporaryExternal(tempRel) {
		t.Fatal("Save mutated in-memory temporary state")
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Get(ExternalID) != nil {
		t.Fatalf("temporary-only External Space was persisted: %+v", loaded.Get(ExternalID))
	}
	if loaded.Active != work.ID {
		t.Fatalf("loaded.Active = %q, want %q", loaded.Active, work.ID)
	}
	if len(loaded.Favorites) != 0 || len(loaded.Bookmarks) != 0 {
		t.Fatalf("temporary favorite/bookmark persisted: fav=%v bm=%v", loaded.Favorites, loaded.Bookmarks)
	}
}

func TestMixedPermanentAndTemporaryExternalFilesOnSave(t *testing.T) {
	st := &State{}
	extRoot := t.TempDir()
	ext := st.EnsureExternal("External", extRoot)

	savedPath := filepath.Join(t.TempDir(), "Saved.md")
	savedRel := ext.AddExternal(savedPath)
	// Opening an already permanent file temporarily must keep it permanent.
	if got := ext.AddExternalTemporary(savedPath); got != savedRel || ext.IsTemporaryExternal(savedRel) {
		t.Fatalf("AddExternalTemporary downgraded permanent entry: got=%q temp=%v", got, ext.IsTemporaryExternal(savedRel))
	}

	tempPath := filepath.Join(t.TempDir(), "Temp.md")
	tempRel := ext.AddExternalTemporary(tempPath)
	ext.LastOpen = tempRel

	store := NewStore(filepath.Join(extRoot, "spaces.json"))
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	loadedExt := loaded.Get(ExternalID)
	if loadedExt == nil {
		t.Fatal("missing permanent External Space after load")
	}
	if len(loadedExt.ExternalFiles) != 1 || loadedExt.ExternalFiles[savedRel] != savedPath {
		t.Fatalf("loaded ExternalFiles = %+v, want only %q", loadedExt.ExternalFiles, savedRel)
	}
	if loadedExt.LastOpen != "" {
		t.Fatalf("loaded LastOpen = %q, want empty", loadedExt.LastOpen)
	}

	// Promoting the temporary file persists it.
	if !ext.PromoteExternal(tempRel) || ext.IsTemporaryExternal(tempRel) {
		t.Fatal("PromoteExternal failed")
	}
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	reloaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Get(ExternalID).ExternalFiles) != 2 {
		t.Fatalf("expected 2 persisted external files after promote, got %+v", reloaded.Get(ExternalID).ExternalFiles)
	}
}

func TestRegularSpaceSplitDropsTemporaryExternalOnSave(t *testing.T) {
	st := &State{}
	work := st.Add("Work", t.TempDir())
	extRoot := t.TempDir()
	ext := st.EnsureExternal("External", extRoot)

	savedPath := filepath.Join(t.TempDir(), "Saved.md")
	savedRel := ext.AddExternal(savedPath)
	tempPath := filepath.Join(t.TempDir(), "Temp.md")
	tempRel := ext.AddExternalTemporary(tempPath)

	work.Split = &Split{
		Panes: []SplitPane{
			{Path: "Note.md"},
			{Space: ExternalID, Path: savedRel},
			{Space: ExternalID, Path: tempRel},
		},
	}

	store := NewStore(filepath.Join(extRoot, "spaces.json"))
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	if len(work.Split.Panes) != 3 || work.Split.Panes[2].Path != tempRel {
		t.Fatalf("Save mutated in-memory Work.Split: %+v", work.Split)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	loadedWork := loaded.Get(work.ID)
	if loadedWork == nil || loadedWork.Split == nil || len(loadedWork.Split.Panes) != 3 {
		t.Fatalf("unexpected loaded Work.Split: %+v", loadedWork)
	}
	if loadedWork.Split.Panes[0].Path != "Note.md" {
		t.Fatalf("pane 0 lost: %+v", loadedWork.Split.Panes[0])
	}
	if loadedWork.Split.Panes[1].Space != ExternalID || loadedWork.Split.Panes[1].Path != savedRel {
		t.Fatalf("permanent external pane 1 lost: %+v", loadedWork.Split.Panes[1])
	}
	if loadedWork.Split.Panes[2].Space != "" || loadedWork.Split.Panes[2].Path != "" {
		t.Fatalf("temporary external pane 2 persisted on save: %+v", loadedWork.Split.Panes[2])
	}
}

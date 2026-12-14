package fontlib

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func fontFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestImportDeduplicatesAndRestoresFonts(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	source := fontFile(t, "我的字体.ttf", goregular.TTF)
	registered := false
	asset, added, err := s.Import(source, func(a Asset) error {
		registered = bytes.Equal(a.Data, goregular.TTF) && len(a.Faces) == 1 && a.Faces[0].Family == "Go"
		return nil
	})
	if err != nil || !added || !registered {
		t.Fatalf("import: added=%v registered=%v err=%v", added, registered, err)
	}
	other := fontFile(t, "renamed.TTF", goregular.TTF)
	duplicate, added, err := s.Import(other, nil)
	if err != nil || added || duplicate.ID != asset.ID {
		t.Fatalf("duplicate: %v %v %+v", added, err, duplicate)
	}
	assets, err := s.Load()
	if err != nil || len(assets) != 1 || assets[0].ID != asset.ID || !bytes.Equal(assets[0].Data, goregular.TTF) {
		t.Fatalf("restored: %v %+v", err, assets)
	}
	if err := s.Remove(asset.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(source); err != nil || !bytes.Equal(data, goregular.TTF) {
		t.Fatalf("original changed: %v", err)
	}
	if assets, err := s.Load(); err != nil || len(assets) != 0 {
		t.Fatalf("removed font restored: %v %+v", err, assets)
	}
}

func TestFontMetadataAndInvalidImports(t *testing.T) {
	a, err := Inspect(gomono.TTF)
	if err != nil || len(a.Faces) != 1 || a.Faces[0].Family != "Go Mono" || !a.Faces[0].Monospaced {
		t.Fatalf("monospaced font: %v %+v", err, a)
	}
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"broken.ttf", []byte("not a font")},
		{"empty.otf", nil},
		{"archive.zip", goregular.TTF},
	} {
		if _, _, err := s.Import(fontFile(t, tc.name, tc.data), nil); err == nil {
			t.Errorf("accepted %s", tc.name)
		}
	}
	if err := s.Remove("../original.ttf"); err == nil {
		t.Fatal("accepted an external removal path")
	}
	assets, err := s.Load()
	if err != nil || len(assets) != 0 {
		t.Fatalf("invalid imports left files: %v %+v", err, assets)
	}
}

func TestRegistrationFailureDoesNotPersistFont(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	want := errors.New("registration failed")
	_, _, err := s.Import(fontFile(t, "regular.ttf", goregular.TTF), func(Asset) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("registration error: %v", err)
	}
	if assets, err := s.Load(); err != nil || len(assets) != 0 {
		t.Fatalf("failed font persisted: %v %+v", err, assets)
	}
}

func TestOversizedFontIsRejectedBeforeReading(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	file := fontFile(t, "large.ttf", nil)
	if err := os.Truncate(file, MaxFontBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Import(file, nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized font: %v", err)
	}
}

func TestFontCollectionKeepsEachFamilyAndFaceIndex(t *testing.T) {
	fonts := [][]byte{goregular.TTF, gomono.TTF}
	header := 12 + 4*len(fonts)
	data := make([]byte, header)
	copy(data, "ttcf")
	binary.BigEndian.PutUint32(data[4:], 0x00010000)
	binary.BigEndian.PutUint32(data[8:], uint32(len(fonts)))
	for i, original := range fonts {
		for len(data)%4 != 0 {
			data = append(data, 0)
		}
		start := len(data)
		binary.BigEndian.PutUint32(data[12+4*i:], uint32(start))
		face := bytes.Clone(original)
		for table := 0; table < int(binary.BigEndian.Uint16(face[4:])); table++ {
			offset := 12 + table*16 + 8
			binary.BigEndian.PutUint32(face[offset:], binary.BigEndian.Uint32(face[offset:])+uint32(start))
		}
		data = append(data, face...)
	}
	asset, err := Inspect(data)
	if err != nil || asset.Ext != ".ttc" || len(asset.Faces) != 2 || asset.Faces[0].Family != "Go" || asset.Faces[1].Family != "Go Mono" || asset.Faces[1].Index != 1 {
		t.Fatalf("collection metadata: %+v %v", asset, err)
	}
	s := Store{Dir: filepath.Join(t.TempDir(), "fonts")}
	if _, added, err := s.Import(fontFile(t, "collection.TTC", data), nil); err != nil || !added {
		t.Fatalf("collection import: added=%v %v", added, err)
	}
	loaded, err := s.Load()
	if err != nil || len(loaded) != 1 || len(loaded[0].Faces) != 2 {
		t.Fatalf("collection restore: %+v %v", loaded, err)
	}
}

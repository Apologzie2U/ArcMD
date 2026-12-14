// Package fontlib keeps validated local font files in ArcMD's configuration
// directory. Importing copies a font; its original file is never changed.
package fontlib

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"golang.org/x/image/font/sfnt"
)

const MaxFontBytes int64 = 64 << 20

var ErrTooLarge = errors.New("font file exceeds 64 MiB")

// Face describes one face of a TrueType/OpenType font or collection.
type Face struct {
	Family     string
	Style      string
	Index      int
	Monospaced bool
	Bold       bool
	Italic     bool
}

// Asset owns immutable font bytes and their metadata. ID is a content hash,
// so renaming a source font cannot create another copy in the library.
type Asset struct {
	ID    string
	Ext   string
	Faces []Face
	Data  []byte
}

func (a Asset) Families() []string {
	var names []string
	for _, face := range a.Faces {
		if !slices.Contains(names, face.Family) {
			names = append(names, face.Family)
		}
	}
	return names
}

// Inspect validates every face before the native text engine sees the data.
func Inspect(data []byte) (Asset, error) {
	if int64(len(data)) > MaxFontBytes {
		return Asset{}, ErrTooLarge
	}
	collection, err := sfnt.ParseCollection(data)
	if err != nil {
		return Asset{}, fmt.Errorf("invalid font: %w", err)
	}
	if collection.NumFonts() == 0 {
		return Asset{}, errors.New("font contains no faces")
	}
	loaders, err := opentype.NewLoaders(bytes.NewReader(data))
	if err != nil || len(loaders) != collection.NumFonts() {
		return Asset{}, errors.New("invalid font metadata")
	}
	hash := sha256.Sum256(data)
	a := Asset{ID: hex.EncodeToString(hash[:]), Ext: ".ttf", Data: data}
	if len(data) >= 4 {
		switch string(data[:4]) {
		case "OTTO":
			a.Ext = ".otf"
		case "ttcf":
			a.Ext = ".ttc"
		}
	}
	var buffer sfnt.Buffer
	for i := range collection.NumFonts() {
		parsed, err := collection.Font(i)
		if err != nil {
			return Asset{}, fmt.Errorf("invalid font face %d: %w", i, err)
		}
		description, _ := font.Describe(loaders[i], nil)
		family := description.Family
		if family == "" {
			family, _ = parsed.Name(&buffer, sfnt.NameIDFamily)
		}
		if family == "" {
			family, _ = parsed.Name(&buffer, sfnt.NameIDTypographicFamily)
		}
		family = strings.TrimSpace(family)
		if family == "" || len(family) > 512 || strings.ContainsFunc(family, unicode.IsControl) {
			return Asset{}, errors.New("font has no usable family name")
		}
		subfamily, _ := parsed.Name(&buffer, sfnt.NameIDSubfamily)
		subfamily = strings.TrimSpace(subfamily)
		if len(subfamily) > 128 || strings.ContainsFunc(subfamily, unicode.IsControl) {
			subfamily = ""
		}
		face := Face{Family: family, Style: subfamily, Index: i,
			Bold:   description.Aspect.Weight >= font.WeightSemibold,
			Italic: description.Aspect.Style != font.StyleNormal}
		if post := parsed.PostTable(); post != nil {
			face.Monospaced = post.IsFixedPitch
		}
		a.Faces = append(a.Faces, face)
	}
	return a, nil
}

type Store struct{ Dir string }

func supportedExtension(ext string) bool {
	return ext == ".ttf" || ext == ".otf" || ext == ".ttc" || ext == ".otc"
}

func readFont(file string) (Asset, error) {
	f, err := os.Open(file)
	if err != nil {
		return Asset{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Asset{}, err
	}
	if !info.Mode().IsRegular() {
		return Asset{}, errors.New("font is not a regular file")
	}
	if info.Size() > MaxFontBytes {
		return Asset{}, ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFontBytes+1))
	if err != nil {
		return Asset{}, err
	}
	return Inspect(data)
}

// Import registers a valid font before publishing the private copy. A rejected
// font leaves no library entry. Existing identical bytes are never overwritten.
func (s Store) Import(file string, accept func(Asset) error) (Asset, bool, error) {
	if !supportedExtension(strings.ToLower(filepath.Ext(file))) {
		return Asset{}, false, errors.New("use a TTF, OTF, TTC or OTC font")
	}
	a, err := readFont(file)
	if err != nil {
		return Asset{}, false, err
	}
	if accept != nil {
		if err := accept(a); err != nil {
			return Asset{}, false, err
		}
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return Asset{}, false, err
	}
	err = fsutil.CreateFileAtomic(filepath.Join(s.Dir, a.ID+a.Ext), a.Data, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return a, false, nil
	}
	return a, err == nil, err
}

// Load restores valid content-addressed files, reporting damaged entries while
// still returning the fonts that can be used.
func (s Store) Load() ([]Asset, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var assets []Asset
	var failures []error
	for _, entry := range entries {
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		id := strings.TrimSuffix(name, filepath.Ext(name))
		if !entry.Type().IsRegular() || !validID(id) || !supportedExtension(ext) {
			continue
		}
		a, err := readFont(filepath.Join(s.Dir, name))
		if err == nil && a.ID != id {
			err = errors.New("font content changed")
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
			continue
		}
		assets = append(assets, a)
	}
	return assets, errors.Join(failures...)
}

func validID(id string) bool {
	if len(id) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && id == strings.ToLower(id)
}

// Remove only touches managed copies, never a source file chosen for import.
func (s Store) Remove(id string) error {
	if !validID(id) {
		return errors.New("invalid font ID")
	}
	for _, ext := range []string{".ttf", ".otf", ".ttc", ".otc"} {
		if err := os.Remove(filepath.Join(s.Dir, id+ext)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

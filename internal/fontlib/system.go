package fontlib

import (
	"io"
	"log"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
)

// SystemFace locates an installed face for vector PDF export. The native UI
// enumerates families; fontscan supplies files without depending on MyGo.
type SystemFace struct {
	File         string
	Index        int
	Family       string
	Bold, Italic bool
}

// FindSystemFaces scans and caches font metadata off the window thread. Font
// files stay on disk and are opened by the PDF writer only when a glyph needs
// them, so large CJK collections are not copied into memory.
func FindSystemFaces(families []string, cacheDir string) ([]SystemFace, error) {
	wanted := map[string]string{}
	for _, family := range families {
		if family != "" {
			wanted[font.NormalizeFamily(family)] = family
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	fonts, err := fontscan.SystemFonts(log.New(io.Discard, "", 0), cacheDir)
	if err != nil {
		return nil, err
	}
	var out []SystemFace
	for _, f := range fonts {
		if family, ok := wanted[f.Family]; ok {
			out = append(out, SystemFace{File: f.Location.File, Index: int(f.Location.Index), Family: family,
				Bold: f.Aspect.Weight >= font.WeightSemibold, Italic: f.Aspect.Style != font.StyleNormal})
		}
	}
	return out, nil
}

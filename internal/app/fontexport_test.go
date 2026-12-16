package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/fontlib"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func TestFontPreferencesReachHTMLAndDOCX(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.FontFamily, a.prefs.LatinFontFamily, a.prefs.CodeFontFamily = "Source Han Serif SC", "Georgia", "JetBrains Mono"
	a.exportDOCX()
	opts := a.docxExport.buildDOCXOptions()
	if opts.FontFamily != a.prefs.FontFamily || opts.LatinFontFamily != a.prefs.LatinFontFamily || opts.CodeFontFamily != a.prefs.CodeFontFamily {
		t.Fatalf("DOCX fonts: %+v", opts)
	}
	css := a.htmlFontCSS()
	if !strings.Contains(css, `body { font-family: "Georgia", "Source Han Serif SC", sans-serif; }`) || !strings.Contains(css, `pre, code { font-family: "JetBrains Mono", monospace; }`) {
		t.Fatalf("HTML fonts: %s", css)
	}
	malicious := &App{prefs: &prefs.Prefs{FontFamily: `</style><script>alert(1)</script>`, LatinFontFamily: `</style><script>alert(2)</script>`}}
	if strings.Contains(malicious.htmlFontCSS(), "</style>") {
		t.Fatal("font name escaped the HTML style element")
	}
}

func TestImportedFontsAreUsedInPDF(t *testing.T) {
	a, tt := newTestApp(t)
	for _, data := range [][]byte{goregular.TTF, gomono.TTF} {
		asset, err := fontlib.Inspect(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.registerFontAsset(asset); err != nil {
			t.Fatal(err)
		}
		a.fonts.assets = append(a.fonts.assets, asset)
	}
	a.prefs.FontFamily, a.prefs.CodeFontFamily = "Go", "Go Mono"
	if err := vault.Write(root(a), "Font.md", "Body words\n\n```go\nfmt.Println(123)\n```\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Font.md")
	a.exportPDF()
	job := a.pdfExport
	finishTestPDF(t, a, tt)
	if !job.opts.PDFBodyFont || !job.opts.PDFCodeFont || !strings.Contains(job.opts.FontFamily, `"Go"`) || !strings.Contains(job.opts.CodeFontFamily, `"Go Mono"`) {
		t.Fatalf("PDF font options: %+v", job.opts)
	}
	data, err := os.ReadFile(filepath.Join(root(a), "Font.pdf"))
	if err != nil || !bytes.Contains(data, []byte("/Subtype /Type3")) || !bytes.Contains(data, []byte("/ToUnicode")) {
		t.Fatalf("PDF did not embed selectable font outlines: %v", err)
	}
}

func TestImportedLatinOnlyFontUsedInPDF(t *testing.T) {
	a, tt := newTestApp(t)
	asset, err := fontlib.Inspect(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.registerFontAsset(asset); err != nil {
		t.Fatal(err)
	}
	a.fonts.assets = append(a.fonts.assets, asset)
	a.prefs.LatinFontFamily = "Go"
	if err := vault.Write(root(a), "LatinFont.md", "Latin body words\n"); err != nil {
		t.Fatal(err)
	}
	a.open("LatinFont.md")
	a.exportPDF()
	job := a.pdfExport
	finishTestPDF(t, a, tt)
	if !job.opts.PDFBodyFont || !strings.Contains(job.opts.FontFamily, `"Go"`) {
		t.Fatalf("PDF latin font options: %+v", job.opts)
	}
	data, err := os.ReadFile(filepath.Join(root(a), "LatinFont.pdf"))
	if err != nil || !bytes.Contains(data, []byte("/Subtype /Type3")) || !bytes.Contains(data, []byte("/ToUnicode")) {
		t.Fatalf("PDF did not embed selectable latin font outlines: %v", err)
	}
}

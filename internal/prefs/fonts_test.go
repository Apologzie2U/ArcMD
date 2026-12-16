package prefs

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomFontFamiliesRoundTrip(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	p := &Prefs{Font: "serif", UIFontFamily: "Inter", FontFamily: "思源宋体", LatinFontFamily: "Georgia", CodeFontFamily: "JetBrains Mono"}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got.Font != "serif" || got.UIFontFamily != p.UIFontFamily || got.FontFamily != p.FontFamily || got.LatinFontFamily != p.LatinFontFamily || got.CodeFontFamily != p.CodeFontFamily {
		t.Fatalf("font preferences: %+v %v", got, err)
	}
	if !strings.HasPrefix(got.UIFamily(), `"Inter"`) || got.BodyFamily() != `"Georgia", "思源宋体", system-ui` || !strings.Contains(got.CodeFamily(), "JetBrains Mono") {
		t.Fatalf("family lists: %q %q %q", got.UIFamily(), got.BodyFamily(), got.CodeFamily())
	}
	got.LatinFontFamily = "思源宋体"
	if got.BodyFamily() != `"思源宋体", system-ui` {
		t.Fatalf("duplicate body/latin family not deduplicated: %q", got.BodyFamily())
	}
	got.LatinFontFamily = "Inter"
	got.FontFamily = ""
	if (&Prefs{}).UIFamily() != "" || !strings.HasPrefix(got.BodyFamily(), `"Inter", Georgia`) || (&Prefs{}).CodeFamily() != "monospace" {
		t.Fatal("legacy fonts or defaults changed")
	}
	onlyLatin := &Prefs{LatinFontFamily: "Inter"}
	if onlyLatin.BodyFamily() != `"Inter", system-ui` {
		t.Fatalf("latin only body family: %q", onlyLatin.BodyFamily())
	}
}

func TestInvalidFontNamesUseDefaults(t *testing.T) {
	for _, name := range []string{"bad\nfont", "bad\x00font", strings.Repeat("a", 513)} {
		p := &Prefs{UIFontFamily: name, FontFamily: name, LatinFontFamily: name, CodeFontFamily: name}
		p.normalize()
		if p.UIFontFamily != "" || p.FontFamily != "" || p.LatinFontFamily != "" || p.CodeFontFamily != "" {
			t.Fatalf("invalid family preserved: %q", name)
		}
	}
}

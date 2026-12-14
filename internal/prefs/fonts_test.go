package prefs

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomFontFamiliesRoundTrip(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	p := &Prefs{Font: "serif", FontFamily: "思源宋体", CodeFontFamily: "JetBrains Mono"}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got.Font != "serif" || got.FontFamily != p.FontFamily || got.CodeFontFamily != p.CodeFontFamily {
		t.Fatalf("font preferences: %+v %v", got, err)
	}
	if !strings.HasPrefix(got.BodyFamily(), `"思源宋体"`) || !strings.Contains(got.CodeFamily(), "JetBrains Mono") {
		t.Fatalf("family lists: %q %q", got.BodyFamily(), got.CodeFamily())
	}
	got.FontFamily = ""
	if !strings.HasPrefix(got.BodyFamily(), "Georgia") || (&Prefs{}).CodeFamily() != "monospace" {
		t.Fatal("legacy fonts or code default changed")
	}
}

func TestInvalidFontNamesUseDefaults(t *testing.T) {
	for _, name := range []string{"bad\nfont", "bad\x00font", strings.Repeat("a", 513)} {
		p := &Prefs{FontFamily: name, CodeFontFamily: name}
		p.normalize()
		if p.FontFamily != "" || p.CodeFontFamily != "" {
			t.Fatalf("invalid family preserved: %q", name)
		}
	}
}

package app

import (
	"strings"

	"github.com/Ciao1019/ArcMD/internal/prefs"
)

func (a *App) htmlFontCSS() string {
	var css strings.Builder
	// CSS strings escape HTML delimiters too, so a family name cannot close
	// the exported page's style element.
	quote := strings.NewReplacer("<", `\3c `, ">", `\3e `, "&", `\26 `)
	if a.prefs.LatinFontFamily != "" || a.prefs.FontFamily != "" {
		css.WriteString("body { font-family: ")
		css.WriteString(quote.Replace(prefs.FontFamilyChain("sans-serif", a.prefs.LatinFontFamily, a.prefs.FontFamily)))
		css.WriteString("; }\n")
	}
	if a.prefs.CodeFontFamily != "" {
		css.WriteString("pre, code { font-family: ")
		css.WriteString(quote.Replace(prefs.FontFamilyList(a.prefs.CodeFontFamily, "monospace")))
		css.WriteString("; }\n")
	}
	return css.String()
}

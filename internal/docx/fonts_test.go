package docx

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestExportedFontNamesAndXMLValidity(t *testing.T) {
	body, code := `My "Body" & Serif`, "JetBrains Mono"
	styles := buildStylesXML(DefaultLightPalette(), "zh-CN", body, code)
	if !strings.Contains(string(styles), `w:ascii="My &quot;Body&quot; &amp; Serif"`) || !strings.Contains(string(styles), `w:eastAsia="JetBrains Mono"`) {
		t.Fatalf("font names missing from styles: %s", styles)
	}
	table := buildFontTableXML("zh-CN", body, code)
	if !strings.Contains(string(table), `w:name="JetBrains Mono"`) {
		t.Fatal("font absent from font table")
	}
	var run bytes.Buffer
	writeRPr(&run, runProps{monospace: true, fontFamily: code})
	if !strings.Contains(run.String(), `w:ascii="JetBrains Mono"`) {
		t.Fatal("code runs did not use the selected font")
	}
	for _, data := range [][]byte{styles, table} {
		decoder := xml.NewDecoder(bytes.NewReader(data))
		for {
			_, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("font name produced invalid XML: %v", err)
			}
		}
	}
}

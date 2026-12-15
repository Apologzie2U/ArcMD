package wiki

import (
	"slices"
	"testing"
)

func TestLinks(t *testing.T) {
	text := "See [[Trip Plan]] and [[Ideas|my ideas]], [[Notes#Today]]; not [[]] or [[a\nb]]. [[x [[Inner]]"
	var got []string
	for _, l := range Links(text) {
		got = append(got, l.Target+"="+l.Label+"="+text[l.Start:l.End])
	}
	want := []string{
		"Trip Plan=Trip Plan=[[Trip Plan]]",
		"Ideas=my ideas=[[Ideas|my ideas]]",
		"Notes=Notes=[[Notes#Today]]",
		"Inner=Inner=[[Inner]]",
	}
	if !slices.Equal(got, want) {
		t.Errorf("links = %q, want %q", got, want)
	}
	if !LinksTo(text, "trip plan ") || LinksTo(text, "Trip") {
		t.Error("LinksTo")
	}
}

func TestObsidianEmbedsIgnoredByWikiLinks(t *testing.T) {
	text := "![[Pasted image 20261027110938.png]]\n![[chart.png|360]] and see [[Trip Plan]]"
	var got []string
	for _, l := range Links(text) {
		got = append(got, l.Target)
	}
	if !slices.Equal(got, []string{"Trip Plan"}) {
		t.Fatalf("Links = %q, want [Trip Plan]", got)
	}
	if LinksTo(text, "Pasted image 20261027110938.png") || LinksTo(text, "chart.png") {
		t.Fatal("embed matched LinksTo")
	}
	if renamed, ok := Rename("![[chart.png]] and [[chart.png]]", "chart.png", "diagram.png"); !ok || renamed != "![[chart.png]] and [[diagram.png]]" {
		t.Fatalf("Rename altered embed: %q (ok=%v)", renamed, ok)
	}
	if _, _, embed, ok := Open("![[Pasted"); !ok || !embed {
		t.Fatal("Open did not recognize Obsidian embed prefix ![[")
	}
}

func TestRename(t *testing.T) {
	got, ok := Rename("[[Old]], [[old|alias]], [[Old#h]] and [[Older]]", "Old", "New")
	if !ok || got != "[[New]], [[New|alias]], [[New#h]] and [[Older]]" {
		t.Errorf("rename = %q %v", got, ok)
	}
	if _, ok := Rename("[[Other]]", "Old", "New"); ok {
		t.Error("renamed a link to another document")
	}
}

func TestTags(t *testing.T) {
	text := "#idea at start, (#草稿) and #work/2026 but not C# a#b #1 http://x/#frag #end-。#旅行"
	var got []string
	for _, tag := range Tags(text) {
		got = append(got, tag.Name+"="+text[tag.Start:tag.End])
	}
	want := []string{"idea=#idea", "草稿=#草稿", "work/2026=#work/2026", "end=#end", "旅行=#旅行"}
	if !slices.Equal(got, want) {
		t.Errorf("tags = %q, want %q", got, want)
	}
	if names := TagNames("#a #B #b #c"); !slices.Equal(names, []string{"a", "B", "c"}) {
		t.Errorf("names = %q", names)
	}
}

func TestOpen(t *testing.T) {
	if at, typed, embed, ok := Open("see [[Pro"); !ok || embed || at != 4 || typed != "Pro" {
		t.Errorf("open = %d %q %v", at, typed, ok)
	}
	if _, _, _, ok := Open("see [[Done]] after"); ok {
		t.Error("a finished link is open")
	}
	if _, typed, _, ok := Open("[["); !ok || typed != "" {
		t.Error("just the brackets")
	}
}

func TestRenameTag(t *testing.T) {
	got, ok := RenameTag("去 #工作 和 #工作/2026，不是 #工作室 也不是 C#工作", "工作", "职场")
	if !ok || got != "去 #职场 和 #职场/2026，不是 #工作室 也不是 C#工作" {
		t.Fatal(got)
	}
	if _, ok := RenameTag("#Go", "go", ""); ok {
		t.Fatal("no empty name")
	}
	if got, _ := RenameTag("#Go #go", "GO", "golang"); got != "#golang #golang" {
		t.Fatal("ignores case", got)
	}
	if !ValidTag("旅行/2026") || ValidTag("两 个") || ValidTag("123") || ValidTag("") {
		t.Fatal("valid tags")
	}
}

func TestTagsAndLinksExcluding(t *testing.T) {
	// Boundary cases: `code`#tag is allowed, #foo`code` yields #foo, and unclosed <!-- inside skip doesn't swallow prose.
	c1 := "<!-- unclosed in code"
	c2 := "code"
	c3 := "bar"
	c4 := "#ignored [[IgnoredLink]]"
	plain := c1 + " #prose1 " + c2 + "#after " + "#inside" + " #foo" + c3 + " " + c4 + " [[RealLink]]"
	p1 := [2]int{0, len(c1)}
	p2Start := len(c1) + len(" #prose1 ")
	p2 := [2]int{p2Start, p2Start + len(c2)}
	p3Start := p2[1] + len("#after ")
	p3 := [2]int{p3Start, p3Start + len("#inside")}
	p4Start := p3[1] + len(" #foo")
	p4 := [2]int{p4Start, p4Start + len(c3)}
	p5Start := p4[1] + 1
	p5 := [2]int{p5Start, p5Start + len(c4)}

	spans := [][2]int{p1, p2, p3, p4, p5}
	gotTags := TagNamesExcluding(plain, spans)
	wantTags := []string{"prose1", "after", "foo"}
	if !slices.Equal(gotTags, wantTags) {
		t.Fatalf("TagNamesExcluding = %q, want %q", gotTags, wantTags)
	}
	gotLinks := LinksExcluding(plain, spans)
	if len(gotLinks) != 1 || gotLinks[0].Target != "RealLink" {
		t.Fatalf("LinksExcluding = %+v, want [RealLink]", gotLinks)
	}

	// Out-of-order / overlapping / out-of-bounds spans are safely normalized.
	if got := TagNamesExcluding("#a #b #c", [][2]int{{-5, 2}, {2, 5}, {100, 200}}); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("normalized TagNamesExcluding = %q, want [c]", got)
	}
}

func TestMarkdownTagsAndLinks(t *testing.T) {
	md := "# 26 - 如何提高 JSON 解析的性能?\n\n" +
		"```cpp\n" +
		"#include \"simdjson/jsonparser.h\"\n" +
		"[[NotALink]]\n" +
		"<!-- unclosed in code\n" +
		"```\n\n" +
		"行内代码 `#define FOO` 和双反引号 `` `nested` #not-tag `` 与 `<kbd>#shortcut</kbd>` 和 <code>#htmlcode</code>。\n\n" +
		"> 引用中的代码块：\n" +
		"> ```c\n" +
		"> #pragma once\n" +
		"> ```\n" +
		"> 引用正文 #quote-tag\n\n" +
		"- 列表中的代码块：\n" +
		"  ~~~bash\n" +
		"  #shell-comment\n" +
		"  ~~~\n\n" +
		"$$\n#math-block\n$$\n\n" +
		"单行公式 $$#inline-math$$ 后接 `#code`#after-inline 与正文 #性能优化 [[RealDoc]]。\n"

	gotTags := MarkdownTagNames(md)
	wantTags := []string{"quote-tag", "after-inline", "性能优化"}
	if !slices.Equal(gotTags, wantTags) {
		t.Fatalf("MarkdownTagNames = %q, want %q", gotTags, wantTags)
	}

	gotLinks := MarkdownLinks(md)
	if len(gotLinks) != 1 || gotLinks[0].Target != "RealDoc" {
		t.Fatalf("MarkdownLinks = %+v, want [RealDoc]", gotLinks)
	}
}

func TestRenameManyAndReferencesAny(t *testing.T) {
	src := "See [[Notes/Ref]], [[Notes/Ref.md#Sec|别名]], [[Ref#Top]], ![[Notes/Ref#Sec]] and [[Other]]."
	if !ReferencesAny(src, "Notes/Ref", "Ref") {
		t.Fatal("ReferencesAny should match path and title links")
	}
	if ReferencesAny("![[chart.png]]", "chart.png") {
		t.Fatal("ReferencesAny should ignore image embeds")
	}
	got, ok := RenameMany(src, [][2]string{
		{"Notes/Ref", "Notes/RefV2"},
		{"Notes/Ref.md", "Notes/RefV2.md"},
		{"Ref", "RefV2"},
	})
	want := "See [[Notes/RefV2]], [[Notes/RefV2.md#Sec|别名]], [[RefV2#Top]], ![[Notes/RefV2#Sec]] and [[Other]]."
	if !ok || got != want {
		t.Fatalf("RenameMany = %q (ok=%v)\nwant:        %q", got, ok, want)
	}
	// Single-pass rewrite must not chain pair 1 output into pair 2 input.
	chained, ok := RenameMany("[[A]] and [[B]]", [][2]string{{"A", "B"}, {"B", "C"}})
	if !ok || chained != "[[B]] and [[C]]" {
		t.Fatalf("RenameMany chained unexpectedly: %q (ok=%v)", chained, ok)
	}
}

package search

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/Ciao1019/ArcMD/internal/vault"
)

// plain treats a file's content as its text, counting reads.
type plain struct{ reads int }

func (p *plain) extract(name, content string) (Extracted, error) {
	p.reads++
	if strings.Contains(content, "BROKEN") {
		return Extracted{}, errors.New("broken")
	}
	icon, _, _ := strings.Cut(content, "ICON:")
	if !strings.Contains(content, "ICON:") {
		icon = ""
	}
	return Extracted{Text: content, Icon: icon}, nil
}

func TestExplicitFilesDoNotScanTheirParents(t *testing.T) {
	root := t.TempDir()
	write(t, root, "chosen.md", "allowed text")
	write(t, root, "sibling.md", "private text")
	p := &plain{}
	files := vault.Files{"chosen.md": filepath.Join(root, "chosen.md")}
	ix := Refresh(nil, []Root{{Space: "external", Path: root, Files: files}}, p.extract)
	if ix.Len() != 1 || len(ix.Search("private", nil, 10)) != 0 || len(ix.Search("allowed", nil, 10)) != 1 {
		t.Fatal("collection included an unopened file")
	}
	ix = Refresh(ix, []Root{{Space: "external", Path: root, Files: vault.Files{}}}, p.extract)
	if ix.Len() != 0 {
		t.Fatal("empty collection scanned a directory")
	}
}

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshAndSearch(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	write(t, a, "Notes.arcmd", "Quiet writing\nA calm place to write.")
	write(t, a, "Journal/Day.md", "Nothing here")
	write(t, a, ".hidden/Secret.md", "calm")
	write(t, a, "image.png", "calm")
	write(t, a, "Bad.arcmd", "calm BROKEN")
	write(t, b, "Plan.arcmd", "Calm, calm, CALM.")
	p := &plain{}
	roots := []Root{{Space: "a", Path: a}, {Space: "b", Path: b}}
	ix := Refresh(nil, roots, p.extract)
	if ix.Len() != 3 || p.reads != 4 {
		t.Fatalf("indexed %d documents with %d reads, want 3 and 4", ix.Len(), p.reads)
	}
	hits := ix.Search("calm", nil, 10)
	if len(hits) != 2 {
		t.Fatalf("hits = %+v", hits)
	}
	// More matches first.
	if hits[0].Path != "Plan.arcmd" || hits[0].Space != "b" || hits[0].Count != 3 {
		t.Errorf("first hit = %+v", hits[0])
	}
	if top := ix.Search("calm", nil, 1); len(top) != 1 || top[0] != hits[0] || cap(top) != 1 {
		t.Errorf("limited results retain extra hits or lost their ranking: %+v (cap %d)", top, cap(top))
	}
	h := hits[1]
	if h.Path != "Notes.arcmd" || h.Snippet != "A calm place to write." || h.Snippet[h.Match[0]:h.Match[1]] != "calm" {
		t.Errorf("second hit = %+v, match %q", h, h.Snippet[h.Match[0]:h.Match[1]])
	}

	// Unchanged files are not read again; a changed one is.
	p.reads = 0
	later := time.Now().Add(time.Minute)
	write(t, a, "Journal/Day.md", "Calm now")
	os.Chtimes(filepath.Join(a, "Journal/Day.md"), later, later)
	os.Remove(filepath.Join(b, "Plan.arcmd"))
	ix = Refresh(ix, roots, p.extract)
	if p.reads != 2 { // Day.md, and Bad.arcmd, which never made it in
		t.Errorf("reads = %d, want 2", p.reads)
	}
	hits = ix.Search("calm", nil, 10)
	if len(hits) != 2 || hits[0].Path != "Notes.arcmd" || hits[1].Path != "Journal/Day.md" {
		t.Errorf("after refresh: %+v", hits)
	}
}

func TestSearchLiveAndLimits(t *testing.T) {
	a := t.TempDir()
	write(t, a, "Notes.arcmd", "saved words")
	p := &plain{}
	ix := Refresh(nil, []Root{{Space: "a", Path: a}}, p.extract)
	live := &Live{Space: "a", Path: "Notes.arcmd", Text: "unsaved words"}
	if hits := ix.Search("unsaved", live, 10); len(hits) != 1 {
		t.Errorf("live text not searched: %+v", hits)
	}
	if hits := ix.Search("saved words", live, 10); len(hits) != 1 || hits[0].Snippet != "unsaved words" {
		t.Errorf("indexed text searched in place of the live: %+v", hits)
	}
	// A document not yet indexed is searched too.
	fresh := &Live{Space: "a", Path: "New.arcmd", Text: "brand new"}
	if hits := ix.Search("brand", fresh, 10); len(hits) != 1 || hits[0].Path != "New.arcmd" {
		t.Errorf("new live document: %+v", hits)
	}
	if hits := ix.Search("w", nil, 10); hits != nil {
		t.Error("one ASCII letter searched")
	}
	if !Worth("字") || Worth(" a ") || !Worth("ab") {
		t.Error("Worth")
	}
	var empty *Index
	if empty.Search("words", nil, 10) != nil || empty.Len() != 0 {
		t.Error("nil index")
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("前文", 30) + "\n第二行 关键词 在这里" + strings.Repeat("后", 80)
	q := []rune("关键词")
	count, first := find(long, q)
	if count != 1 {
		t.Fatal(count)
	}
	s, m := snip(long, first, len(q))
	if !strings.HasPrefix(s, "第二行 ") || !strings.HasSuffix(s, "…") || s[m[0]:m[1]] != "关键词" {
		t.Errorf("snippet %q, match %q", s, s[m[0]:m[1]])
	}
	s, m = snip(strings.Repeat("x", 40)+"hit", 40, 3)
	if !strings.HasPrefix(s, "…") || s[m[0]:m[1]] != "hit" {
		t.Errorf("cut start: %q", s)
	}
}

// Backlinks, tags and icons come from the same snapshot.
func TestLinksTagsAndIcons(t *testing.T) {
	a := t.TempDir()
	write(t, a, "Plan.arcmd", "🚀ICON:# Plan\nsee [[Notes]] #work")
	write(t, a, "Notes.arcmd", "# Notes\n[[notes]] self #work/2026 #idea")
	write(t, a, "Other.arcmd", "nothing #Idea")
	var p plain
	ix := Refresh(nil, []Root{{Space: "s", Path: a}}, p.extract)
	hits := ix.Backlinks("Notes", Live{Space: "s", Path: "Notes.arcmd"}, nil)
	if len(hits) != 1 || hits[0].Path != "Plan.arcmd" || hits[0].Snippet[hits[0].Match[0]:hits[0].Match[1]] != "[[Notes]]" {
		t.Fatalf("backlinks = %+v", hits)
	}
	live := &Live{Space: "s", Path: "Other.arcmd", Text: "now [[Notes|n]]"}
	if hits := ix.Backlinks("notes", Live{Space: "s", Path: "Notes.arcmd"}, live); len(hits) != 2 {
		t.Errorf("live backlink missing: %+v", hits)
	}
	if hits := ix.Tagged("#work", nil); len(hits) != 2 {
		t.Errorf("tagged work = %+v", hits)
	}
	tags := ix.Tags(nil)
	if len(tags) != 3 || tags[0].Name != "idea" || tags[0].Count != 2 {
		t.Errorf("tags = %+v", tags)
	}
	if ix.Icon("s", "Plan.arcmd") != "🚀" || ix.Icon("s", "Notes.arcmd") != "" {
		t.Error("icons")
	}
}

func TestSearchMultiAndDiskCache(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "A.md", "Alpha topic\nLater unrelated line\nBeta outcome")
	write(t, dir, "B.md", "First line\nAlpha and Beta together here")
	write(t, dir, "C.md", "Only Alpha here")

	p := &plain{}
	roots := []Root{{Space: "s", Path: dir}}
	ix, changed := RefreshChanged(nil, roots, p.extract)
	if !changed || ix.Len() != 3 || p.reads != 3 {
		t.Fatalf("initial RefreshChanged: changed=%v len=%d reads=%d", changed, ix.Len(), p.reads)
	}

	if !WorthMulti("a 发布") || WorthMulti("a b") {
		t.Fatal("WorthMulti failed")
	}
	hits := ix.SearchMulti("Beta Alpha", nil, 10)
	if len(hits) != 2 || hits[0].Path != "B.md" {
		t.Fatalf("expected co-occurring B.md first, got %+v", hits)
	}
	for _, h := range hits {
		sub := h.Snippet[h.Match[0]:h.Match[1]]
		if !strings.EqualFold(sub, h.Term) {
			t.Fatalf("invalid snippet match %q for term %q", sub, h.Term)
		}
	}
	// Literal Search must still reject out-of-order multi-keyword queries (for replace.go).
	if lit := ix.Search("Beta Alpha", nil, 10); len(lit) != 0 {
		t.Fatalf("literal Search unexpectedly matched out-of-order terms: %+v", lit)
	}

	// Save & reload disk cache; second RefreshChanged should perform zero disk reads.
	cachePath := filepath.Join(t.TempDir(), "search-cache.bin")
	if err := SaveCache(cachePath, ix); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("cache permissions = %o, want 0600", mode)
		}
	}
	loaded, err := LoadCache(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	p.reads = 0
	ix2, changed2 := RefreshChanged(loaded, roots, p.extract)
	if changed2 || p.reads != 0 || ix2.Len() != 3 {
		t.Fatalf("cached RefreshChanged: changed=%v reads=%d len=%d", changed2, p.reads, ix2.Len())
	}

	// Corrupt cache fails gracefully without erroring caller assumptions.
	if err := os.WriteFile(cachePath, []byte("BAD_DATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(cachePath); err == nil {
		t.Fatal("expected LoadCache to reject corrupt data")
	}
}

func TestSearchMultiAnchor(t *testing.T) {
	for _, tt := range []struct {
		text, query string
		term, match string
		count       int
	}{
		{"📄续\n独立 Alpha\n\n目标 ÉTÉ 与 ALPHA", "alpha été 目标", "目标", "目标", 4},
		{"📄\r\n\n🎉 🐳ab 发布", "发布 AB", "AB", "ab", 2},
		{"prefix\nABab", "a AB ab", "AB", "AB", 4},
		{"x\n📌 后文\nEnding", "x ending 后文", "ending", "Ending", 3},
		{"短\n🎉 AB 乙\n乙 ab\n尾", "AB 乙 尾", "AB", "AB", 5},
		{strings.Repeat("巷", 20000) + "Kite ✨", "✨ kite", "kite", "Kite", 2},
	} {
		hits := (*Index)(nil).SearchMulti(tt.query, &Live{Text: tt.text}, 1)
		if len(hits) != 1 {
			t.Fatalf("query %q returned %d hits", tt.query, len(hits))
		}
		h := hits[0]
		if h.Term != tt.term || h.Snippet[h.Match[0]:h.Match[1]] != tt.match || h.Count != tt.count {
			t.Fatalf("query %q returned %+v", tt.query, h)
		}
	}
}

func TestMultiSnippetAnchorDoesNotCopyDocument(t *testing.T) {
	text := "前言\n章节 alpha\n" + strings.Repeat("文档内容", 16<<10)
	terms := []string{"alpha", "章节"}
	queries := [][]rune{[]rune("alpha"), []rune("章节")}
	firstHits := []int{6, 3}
	allocs := testing.AllocsPerRun(20, func() {
		term, pos, count := bestMultiSnippetAnchor(text, queries, terms, firstHits)
		if term != 1 || pos != 3 || count != 2 {
			t.Fatalf("unexpected anchor: %d, %d, %d", term, pos, count)
		}
	})
	if allocs != 0 {
		t.Fatalf("anchor scan allocated %g times per document", allocs)
	}
}

func BenchmarkSearchMultiWorkspace(b *testing.B) {
	var docs []Live
	body := strings.Repeat("第 1 段，This is a simple note with mixed text. 本文主要记录在不同情况下的内存变化，试验可以重复。\n", 64)
	for i := range 120 {
		docs = append(docs, Live{Space: "s", Path: fmt.Sprintf("Note-%03d.md", i), Text: body})
	}
	ix := (*Index)(nil).WithLive(docs)
	b.ReportAllocs()
	b.SetBytes(int64(len(body) * len(docs)))
	for b.Loop() {
		if len(ix.SearchMulti("note 1", nil, 5)) != 5 {
			b.Fatal("missing matches")
		}
	}
}

func TestCacheStreamsLargeTextAndRejectsTrailingBytes(t *testing.T) {
	dir := t.TempDir()
	text := strings.Repeat("chapter text\n", 100_000)
	k := key{"s", "Big.md"}
	ix := &Index{
		entries: map[key]*entry{
			k: {
				file:  filepath.Join(dir, "Big.md"),
				text:  text,
				size:  int64(len(text)),
				mod:   time.Unix(1, 0),
				space: "s",
				path:  "Big.md",
			},
		},
		order: []key{k},
	}
	cachePath := filepath.Join(dir, "search-cache.bin")
	if err := SaveCache(cachePath, ix); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCache(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.entries[k]
	if got == nil {
		t.Fatal("large text entry missing from the cache")
	}
	if got.text != text {
		t.Fatalf("large text did not survive the cache: %d bytes", len(got.text))
	}

	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, 0)
	if err := os.WriteFile(cachePath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(cachePath); err == nil {
		t.Fatal("expected LoadCache to reject trailing bytes")
	}
}

func TestSearchUTF8ZeroCopyAndLiveOverlay(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "A.md", "第一行标题\n第二行包含 Windows Direct3D 11 纹理与 [[B]] 链接 #Perf/GPU\n第三行结尾")
	write(t, dir, "B.md", "普通笔记内容")
	roots := []Root{{Space: "s", Path: dir}}
	base := Refresh(nil, roots, func(_, s string) (Extracted, error) { return Extracted{Text: s}, nil })

	hits := base.SearchMulti("direct3d 纹理", nil, 5)
	if len(hits) != 1 || hits[0].Path != "A.md" {
		t.Fatalf("SearchMulti hits = %+v", hits)
	}
	gotMatch := hits[0].Snippet[hits[0].Match[0]:hits[0].Match[1]]
	if !strings.EqualFold(gotMatch, "Direct3D") && gotMatch != "纹理" {
		t.Fatalf("unexpected snippet match %q in %q", gotMatch, hits[0].Snippet)
	}

	over := base.WithLive([]Live{
		{Space: "s", Path: "B.md", Text: "未保存修改包含 Direct3D 纹理"},
		{Space: "s", Path: "NewUnsaved.md", Text: "新建未落盘 Direct3D 纹理"},
	})
	if over.Len() != 3 {
		t.Fatalf("expected overlay Len() == 3, got %d", over.Len())
	}
	if txt, ok := over.TextOf("s", "B.md"); !ok || !strings.Contains(txt, "未保存修改") {
		t.Fatalf("expected overlay TextOf B.md, got %q (%v)", txt, ok)
	}
	if txt, _ := base.TextOf("s", "B.md"); txt != "普通笔记内容" {
		t.Fatalf("base index mutated by WithLive: %q", txt)
	}
	liveHits := over.SearchMulti("direct3d 纹理", nil, 10)
	if len(liveHits) != 3 {
		t.Fatalf("expected 3 hits across base + modified + unsaved live docs, got %+v", liveHits)
	}
}

// An extractor may return a frontmatter icon or a short searchable caption
// sliced from a much larger Markdown file. Check ownership directly so the
// regression does not depend on GC timing or platform memory counters.
func TestIndexReleasesExtractionBuffers(t *testing.T) {
	const icon = "📄"
	const caption = "caption"
	dir := t.TempDir()
	write(t, dir, "Note.md", "icon: "+icon+" "+caption+strings.Repeat(" ", 64<<10))
	roots := []Root{{Space: "sp", Path: dir}}
	for _, mode := range []string{"memory", "inline", "spilled"} {
		t.Run(mode, func(t *testing.T) {
			var srcIcon, srcText string
			extract := func(_, source string) (Extracted, error) {
				srcIcon = source[len("icon: ") : len("icon: ")+len(icon)]
				srcText = source[len("icon: ")+len(icon)+1:][:len(caption)]
				return Extracted{Icon: srcIcon, Text: srcText}, nil
			}
			if mode == "spilled" {
				budget := inlineTextBudget
				inlineTextBudget = 1
				t.Cleanup(func() { inlineTextBudget = budget })
			}
			var path string
			if mode != "memory" {
				path = filepath.Join(t.TempDir(), "search-cache.bin")
			}
			ix, _ := RefreshToCache(nil, roots, path, extract, nil)
			gotIcon := ix.Icon("sp", "Note.md")
			gotText, ok := ix.TextOf("sp", "Note.md")
			if !ok || gotText != caption || gotIcon != icon {
				t.Fatalf("indexed icon %q and text %q, found %t", gotIcon, gotText, ok)
			}
			if unsafe.StringData(gotIcon) == unsafe.StringData(srcIcon) {
				t.Error("indexed icon retains its source buffer")
			}
			if unsafe.StringData(gotText) == unsafe.StringData(srcText) {
				t.Error("indexed text retains its source buffer")
			}
		})
	}
}

func TestDiskBackedCacheSearchBacklinksTagsAndIncrementalRefresh(t *testing.T) {
	prevBudget := inlineTextBudget
	inlineTextBudget = 2048
	t.Cleanup(func() { inlineTextBudget = prevBudget })

	dir := t.TempDir()
	cachePath := filepath.Join(t.TempDir(), "search-cache.bin")
	pad := strings.Repeat("普通知识库段落用于触发磁盘外置缓存路径。\n", 40)

	write(t, dir, "Alpha.md", "🚀\n"+pad+"这里提到关键特性 QuantumCache 以及链接 [[Beta]] 和标签 #Work/2026 #Perf")
	write(t, dir, "Beta.md", pad+"关于 Beta 的详细说明，包含 #Perf 标签")
	write(t, dir, "Gamma.md", pad+"第三篇文档同时链接 [[Beta|别名]] 与 [[Alpha#节]]，含关键字 QuantumCache 和 #Archive")

	reads := 0
	extract := func(_, content string) (Extracted, error) {
		reads++
		icon := ""
		if strings.HasPrefix(content, "🚀\n") {
			icon = "🚀"
			content = strings.TrimPrefix(content, "🚀\n")
		}
		return Extracted{Text: content, Icon: icon}, nil
	}
	roots := []Root{{Space: "sp", Path: dir}}

	ix, changed := RefreshToCache(nil, roots, cachePath, extract, nil)
	if !changed || ix.Len() != 3 || reads != 3 {
		t.Fatalf("cold RefreshToCache: changed=%v len=%d reads=%d", changed, ix.Len(), reads)
	}
	if ix.cachePath != cachePath || ix.cacheGen == 0 {
		t.Fatalf("expected disk-backed index for >2KiB corpus, got cachePath=%q gen=%d", ix.cachePath, ix.cacheGen)
	}
	for _, k := range ix.order {
		e := ix.entries[k]
		if !e.diskBacked || e.text != "" {
			t.Fatalf("expected entry %v text spilled to disk, diskBacked=%v textLen=%d", k, e.diskBacked, len(e.text))
		}
	}

	verify := func(label string, idx *Index) {
		t.Helper()
		if !idx.Has("sp", "Alpha.md") || idx.Has("sp", "Missing.md") {
			t.Fatalf("%s: Has mismatch", label)
		}
		if got := idx.Icon("sp", "Alpha.md"); got != "🚀" {
			t.Fatalf("%s: Icon = %q, want 🚀", label, got)
		}
		if txt, ok := idx.TextOf("sp", "Beta.md"); !ok || !strings.Contains(txt, "Beta 的详细说明") {
			t.Fatalf("%s: TextOf(Beta) = %q, %v", label, txt, ok)
		}
		if hits := idx.Search("QuantumCache", nil, 10); len(hits) != 2 {
			t.Fatalf("%s: Search(QuantumCache) = %+v, want 2 hits", label, hits)
		}
		if hits := idx.SearchMulti("QuantumCache 别名", nil, 10); len(hits) != 1 || hits[0].Path != "Gamma.md" {
			t.Fatalf("%s: SearchMulti = %+v, want Gamma.md", label, hits)
		}
		if bl := idx.Backlinks("Beta", Live{Space: "sp", Path: "Beta.md"}, nil); len(bl) != 2 {
			t.Fatalf("%s: Backlinks(Beta) = %+v, want 2 hits", label, bl)
		}
		if bl := idx.Backlinks("Alpha", Live{Space: "sp", Path: "Alpha.md"}, nil); len(bl) != 1 || bl[0].Path != "Gamma.md" {
			t.Fatalf("%s: Backlinks(Alpha) = %+v, want Gamma.md", label, bl)
		}
		if tagged := idx.Tagged("work", nil); len(tagged) != 1 || tagged[0].Path != "Alpha.md" {
			t.Fatalf("%s: Tagged(work) = %+v, want Alpha.md", label, tagged)
		}
		tags := idx.Tags(nil)
		if len(tags) != 3 || tags[0].Name != "Perf" || tags[0].Count != 2 {
			t.Fatalf("%s: Tags = %+v", label, tags)
		}
	}

	verify("cold-RefreshToCache", ix)

	// Unchanged RefreshToCache reuses the exact snapshot with zero file reads.
	reads = 0
	ixSame, changedSame := RefreshToCache(ix, roots, cachePath, extract, nil)
	if changedSame || ixSame != ix || reads != 0 {
		t.Fatalf("unchanged RefreshToCache: changed=%v samePtr=%v reads=%d", changedSame, ixSame == ix, reads)
	}

	// Reloading from disk keeps text off-heap and preserves all query features.
	loaded, err := LoadCache(cachePath)
	if err != nil {
		t.Fatalf("LoadCache: %v", err)
	}
	for _, k := range loaded.order {
		e := loaded.entries[k]
		if !e.diskBacked || e.text != "" {
			t.Fatalf("LoadCache did not keep %v disk-backed: diskBacked=%v textLen=%d", k, e.diskBacked, len(e.text))
		}
	}
	verify("LoadCache", loaded)

	// WithLive overlays unsaved edits over a disk-backed snapshot without loading disk text.
	over := loaded.WithLive([]Live{{Space: "sp", Path: "Beta.md", Text: "实时未保存编辑 QuantumCache [[Alpha]] #LiveOnly"}})
	if hits := over.Search("QuantumCache", nil, 10); len(hits) != 3 {
		t.Fatalf("WithLive Search = %+v, want 3 hits", hits)
	}
	if bl := over.Backlinks("Alpha", Live{Space: "sp", Path: "Alpha.md"}, nil); len(bl) != 2 {
		t.Fatalf("WithLive Backlinks(Alpha) = %+v, want 2 hits", bl)
	}
	if tagged := over.Tagged("LiveOnly", nil); len(tagged) != 1 || tagged[0].Path != "Beta.md" {
		t.Fatalf("WithLive Tagged(LiveOnly) = %+v", tagged)
	}

	// Incremental update: editing 1 file reads only that file and streams unchanged texts from disk cache.
	reads = 0
	write(t, dir, "Beta.md", pad+"更新后的 Beta 文档，新增 UpdatedNeedle 关键词与 [[Alpha]] #Perf")
	if err := os.Chtimes(filepath.Join(dir, "Beta.md"), time.Now().Add(2*time.Second), time.Now().Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	ixNext, changedNext := RefreshToCache(loaded, roots, cachePath, extract, nil)
	if !changedNext || reads != 1 || ixNext.cacheGen == loaded.cacheGen {
		t.Fatalf("incremental RefreshToCache: changed=%v reads=%d sameGen=%v", changedNext, reads, ixNext.cacheGen == loaded.cacheGen)
	}
	if hits := ixNext.Search("UpdatedNeedle", nil, 10); len(hits) != 1 || hits[0].Path != "Beta.md" {
		t.Fatalf("incremental Search(UpdatedNeedle) = %+v", hits)
	}
	if bl := ixNext.Backlinks("Alpha", Live{Space: "sp", Path: "Alpha.md"}, nil); len(bl) != 2 {
		t.Fatalf("incremental Backlinks(Alpha) = %+v, want 2 hits", bl)
	}

	// Missing cache file triggers clean self-healing rebuild on next RefreshToCache.
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}
	reads = 0
	healed, changedHealed := RefreshToCache(ixNext, roots, cachePath, extract, nil)
	if !changedHealed || reads != 3 {
		t.Fatalf("self-heal RefreshToCache: changed=%v reads=%d", changedHealed, reads)
	}
	if hits := healed.Search("UpdatedNeedle", nil, 10); len(hits) != 1 {
		t.Fatalf("healed Search = %+v", hits)
	}
}

func TestCodeSpansExcludeCodeTagsAndLinksButKeepFullTextSearch(t *testing.T) {
	dir := t.TempDir()
	codeOnly := "#include \"simdjson/jsonparser.h\"\n[[NotALink]]\n正文 #性能优化"
	bothCodeAndProse := "#include \"foo.h\"\n正文讨论 #include 和 #性能优化"
	write(t, dir, "CodeOnly.md", codeOnly)
	write(t, dir, "Both.md", bothCodeAndProse)
	write(t, dir, "NotALink.md", "target doc")

	extract := func(_, content string) (Extracted, error) {
		var spans [][2]int
		if idx := strings.Index(content, "\n"); idx >= 0 && strings.HasPrefix(content, "#include") {
			line1End := idx
			spans = append(spans, [2]int{0, line1End})
		}
		if idx := strings.Index(content, "[[NotALink]]"); idx >= 0 {
			spans = append(spans, [2]int{idx, idx + len("[[NotALink]]")})
		}
		return Extracted{Text: content, CodeSpans: spans}, nil
	}
	roots := []Root{{Space: "sp", Path: dir}}

	checkIndex := func(label string, idx *Index) {
		t.Helper()
		// Full-text search still finds simdjson inside code.
		if hits := idx.Search("simdjson", nil, 10); len(hits) != 1 || hits[0].Path != "CodeOnly.md" {
			t.Fatalf("%s: Search(simdjson) = %+v", label, hits)
		}
		// Tag listing ignores #include in CodeOnly.md, keeps #include in Both.md prose, and keeps #性能优化 in both.
		tags := idx.Tags(nil)
		tagCounts := map[string]int{}
		for _, tc := range tags {
			tagCounts[tc.Name] = tc.Count
		}
		if tagCounts["性能优化"] != 2 || tagCounts["include"] != 1 {
			t.Fatalf("%s: Tags = %+v, want 性能优化=2 include=1", label, tags)
		}
		// Tagged("include") hits only Both.md with Count==1 and snippet pointing to prose, not code.
		hits := idx.Tagged("include", nil)
		if len(hits) != 1 || hits[0].Path != "Both.md" || hits[0].Count != 1 || !strings.Contains(hits[0].Snippet, "正文讨论") {
			t.Fatalf("%s: Tagged(include) = %+v", label, hits)
		}
		// TagsOf excludes code tags.
		docTags, ok := idx.TagsOf("sp", "CodeOnly.md")
		if !ok || len(docTags) != 1 || docTags[0] != "性能优化" {
			t.Fatalf("%s: TagsOf(CodeOnly.md) = %v, %v", label, docTags, ok)
		}
		// Backlinks ignores [[NotALink]] inside CodeSpans.
		if bl := idx.Backlinks("NotALink", Live{Space: "sp", Path: "NotALink.md"}, nil); len(bl) != 0 {
			t.Fatalf("%s: Backlinks(NotALink) = %+v, want 0", label, bl)
		}
	}

	// 1. Inline cache mode.
	cachePath := filepath.Join(t.TempDir(), "inline-cache.bin")
	ix, _ := RefreshToCache(nil, roots, cachePath, extract, nil)
	checkIndex("inline-refresh", ix)
	loadedInline, err := LoadCache(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	checkIndex("inline-loaded", loadedInline)

	// 2. Disk-backed spilled cache mode.
	prevBudget := inlineTextBudget
	inlineTextBudget = 1
	t.Cleanup(func() { inlineTextBudget = prevBudget })
	spilledPath := filepath.Join(t.TempDir(), "spilled-cache.bin")
	ixSpilled, _ := RefreshToCache(nil, roots, spilledPath, extract, nil)
	checkIndex("spilled-refresh", ixSpilled)
	loadedSpilled, err := LoadCache(spilledPath)
	if err != nil {
		t.Fatal(err)
	}
	checkIndex("spilled-loaded", loadedSpilled)

	// 3. WithLive overlay respects CodeSpans.
	liveText := "#define BAR\n[[NotALink]]\n#live-tag"
	over := loadedSpilled.WithLive([]Live{{
		Space:     "sp",
		Path:      "CodeOnly.md",
		Text:      liveText,
		CodeSpans: [][2]int{{0, len("#define BAR\n[[NotALink]]")}},
	}})
	if dt, ok := over.TagsOf("sp", "CodeOnly.md"); !ok || len(dt) != 1 || dt[0] != "live-tag" {
		t.Fatalf("WithLive TagsOf = %v, %v", dt, ok)
	}
	if hits := over.Tagged("define", nil); len(hits) != 0 {
		t.Fatalf("WithLive Tagged(define) = %+v, want 0", hits)
	}
	if bl := over.Backlinks("NotALink", Live{Space: "sp", Path: "NotALink.md"}, nil); len(bl) != 0 {
		t.Fatalf("WithLive Backlinks = %+v, want 0", bl)
	}
}

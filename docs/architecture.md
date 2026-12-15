# Architecture

ArcMD is one Go binary with no web stack: [MyGo](https://github.com/egoist/mygo)
opens the window and draws the interface on the GPU from Go (`package ui`).

```
cmd/arcmd ──▶ internal/app ──▶ internal/space       spaces and spaces.json (v10)
    │              │      ├──▶ internal/vault       documents and file ops inside a Space
    │              │      ├──▶ internal/document    rich document model, codec and transactions
    │              │      ├──▶ internal/editor      native layout, input and Markdown interchange
    │              │      ├──▶ internal/whiteboard  hand-drawn .excalidraw.svg scene & Rough engine
    │              │      ├──▶ internal/database    amphibious .db.md schema, query, Formula 2.0 & sync
    │              │      ├──▶ internal/dbview      native 9-view database UI and spring motion engine
    │              │      ├──▶ internal/mindmap     native document mind-map layout & navigation
    │              │      ├──▶ internal/pdf / pdfdoc / bookdoc   vector PDF writer & PDF/EPUB/HTML readers
    │              │      ├──▶ internal/agent / spacefs          read-only Space Q&A loop & Markdown projection
    │              │      ├──▶ internal/plugin      marketplace catalog, install, wazero WASM sandbox
    │              │      └──▶ internal/fuzzy / search           command bar ranking & incremental index
    ├──▶ internal/agentmcp     stdio MCP server, SKILL.md installer & rich format guide
    ├──▶ internal/clipper      browser Web Clipper Native Messaging framing, host manifests & image validation
    ├──▶ internal/telemetry    privacy-first local-aggregated anonymous usage stats & plaintext JSON preview
    ├──▶ internal/sysproxy     system proxy auto-detection for HTTP transports
    ▼
github.com/egoist/mygo (mygo, ui)
```

The domain packages never import MyGo, so they test without a window and serve
both the GUI, the CLI (`arcmd ask`, `arcmd space/doc/board/db`), the stdio MCP
server (`arcmd mcp`), and the plugin host. When a desktop window is open, CLI
and MCP commands synchronize live over a loopback Bearer-token IPC endpoint
(`agentctl_ipc.go`), falling back to headless disk operations when closed.

## The UI layer

`internal/app` follows MyGo's immediate mode: `App` is the state, and
`App.View(c)` rebuilds the window from it every frame.

On Windows and on KDE Wayland with alpha compositing, the main and detached
document windows place minimize, maximize, and close inside ArcMD's existing
top chrome (`windowbuttons.go`). Windows keeps `TitleBarHidden` with
`HideWindowButtons: true` (retaining native shadow, rounded corners, vibrancy,
and top-edge resizing) and marks maximize with `ui.Element.MaximizeButton` for
Windows 11 Snap Layouts; KDE Wayland requests frameless client decorations and
draws the rounded frame. The main window anchors the buttons outside animated
panels so they stay accessible while the layout changes. Alt or F10 opens the
native menu without a permanent menu row. Other sessions keep their existing
window frame. Use a desktop capture to check the outer corners; in-app snapshots
cannot show the compositor's decorations.

| File | Role |
| --- | --- |
| `app.go` | State, first run, window options, actions (open, new, switch space, pin, trash) |
| `view.go` | Window layout, shortcuts, sidebar folding and peeking, toolbar and address, the card, writing surface |
| `sidebar.go` | Space header, pinned rows, folder tree, drag/drop, space bar |
| `icons.go` | Lucide icons |
| `palette.go` | Command bar: actions, fuzzy ranking, keyboard navigation |
| `dialogs.go`, `spacedraft.go`, `spaceeditor.go`, `spaceicons.go` | Space drafts and anchored property editors |
| `favorites.go`, `library.go` | Global favorite tiles and the library |
| `openfile.go` | System file-open routing and external-folder spaces |
| `relocate.go` | Document moves with attachments, undo states and snapshots |
| `pdfexport.go` | Cancellable, page-by-page PDF export and printing |
| `document.go`, `source.go` | The open rich document and editable Markdown source mode: dirty tracking, autosave, syntax highlighting, find/replace, images, links |
| `split.go`, `splitview.go`, `splitstore.go` | Document pane lifecycle, native split cards and dividers, saved layout |
| `database.go`, `newmodal.go` | Database workspace host, side/center peek drawers, sidebar view tree, unified new-item modal |
| `agentctl*.go` | Local CLI/MCP loopback IPC server and live/headless Space, Markdown, whiteboard & database controllers |
| `clipper.go` | Web Clipper control endpoints (`clip.ping/context/check_url/upload_asset/save/ai`) and Settings › AI host installer UI |
| `theme.go` | Design tokens: the space-tinted theme and chrome colors |

### Window

A hidden title bar with the traffic lights over the sidebar, and the
sidebar vibrancy material washed with the space's color. The document sits
in a rounded card, as Arc's web content does.

### Split documents

Each Space remembers one group of up to four panes. `splitGroup` owns each
pane's document, navigation history and size share; `App.doc/history/at` are
aliases for the focused pane so existing commands target it. Rendering uses
explicit document pointers, never temporary swaps of the active document.
Each editor retains its own caret, selection, scroll, composition and undo.
A document already visible is focused instead of receiving a second writer.

Cra's layout provides independent rounded cards, a 2 DIP active outline,
10 DIP gaps, 200 DIP minimum lengths where space permits, six-point equal-pair
snapping, and draggable/keyboard-accessible dividers. The toolbar adds an empty
pane with a document picker, flips orientation, reorders, separates and closes
panes. Sidebar document drops select the nearest edge; the file stays put.
Ordinary grouped documents occupy a segmented sidebar row; pins and favorites
keep their own rows. Opening an unrelated document suspends the group, which
its row or a return to the Space restores. Links and history stay in a pane.

All retained editors participate in saving, conflict detection, path changes
and link rewrites. File watches include suspended groups. Save failures keep
the group intact and reveal the affected document. `search.Index.WithLive`
provides an immutable overlay of open edits for search, tags and backlinks.
`space.Split` stores only pane paths, size shares, orientation, active pane and
whether the group was shown in `spaces.json`; missing files reopen as empty
panes. Editor undo history remains in memory only.

### Editing

The primary file is a standard `.md` Markdown document, edited and autosaved
directly in place. Rich ArcMD attributes that exceed basic CommonMark—page
icons, covers, word goals and heading numbering (YAML frontmatter), text colors, highlights and
hand-drawn annotations (`<mark>` / `<span>` with CSS fallbacks and `data-*`
attributes), `<kbd>` keycaps, inline and block HTML comments, callouts with
custom emoji (`> [!NOTE]` alerts), disclosures
(`<details>`), resized or aligned figures, rich tables (`<table>` with widths,
spans and cell backgrounds) and multi-column layouts (`<div class="arcmd-columns">`)—
round-trip losslessly through `internal/editor/markdown.go` while degrading
cleanly in other Markdown readers. Unmodified top-level blocks retain their
original author Markdown bytes via `ImportSource` chunk matching. Legacy
`.arcmd` JSON files (format `"arcmd"`, version `13` with v1–v12 migration and
stable block IDs) remain supported in place for backwards compatibility.
`internal/document` contains
the model, validation, cloning, structural editing and one shared undo history.
It uses the standard library and can be tested without the UI toolkit.

Text blocks contain runs with bold, italic, underline, strike, code, keycap (`kbd`) and link
attributes. A blockquote containing a list keeps its editable child blocks.
Tables contain rows and cells. Column groups contain column
containers and their child blocks. UTF-16 ranges form the native text-service
view of the tree. A transaction changes the model and selection atomically.
Nested operations form one undo step. IDs survive ordinary edits and history,
and duplicates and pasted structures receive fresh IDs.

`internal/editor` adapts MyGo's native text-input client, shapes styled runs,
and draws the editor. Text layout is cached by block ID, runs, metrics and
width. Selection moves reuse layout geometry. Tables share the document's
input and undo path. Their column widths are stored in the model. Narrow
windows stack columns vertically. Toolbars, slash commands and block gestures
invoke the same engine operations as the command palette.

The outline and the optional document minimap reserve room beside the text
column before layout: the outline takes its room first, on the chosen side,
then the minimap takes 64 DIP at the right edge and hides when less than 560
DIP would remain for the page. The minimap does not shape a second document.
It derives a normalized 600-row profile from the top-level block geometry the
layout already keeps (scaled to the full scroll height so short pages, footers
and typewriter padding stay aligned with the viewport thumb), caches it against
the document, revision, width, height, content end, total height, block count
and lazy-Y state, and paints at most 600 bars per frame plus an accent viewport
thumb. This keeps its cost independent of document length; materialization and lazy-Y offsets are read through the same
indexed geometry as hit-testing. Clicking or dragging the strip maps the
pointer to the scroll offset without stealing editor focus.

The engine indexes leaf IDs and keeps UTF-16 and UTF-8 lengths in two Fenwick
trees. Text edits update lengths in logarithmic time; absolute positions are
resolved on demand instead of rewriting every following leaf. Input range
conversion and word navigation read only intersecting leaves. A flattened
display string is materialized only for consumers that need the whole value.
The writing surface supplies its accessibility value through MyGo's lazy
`Access` callback. Ordinary documents expose the full display text, including
preedit. Large documents expose a cached window around the selection. MyGo
keeps the callback's node type internal, so a generic bridge infers the type
and sets its exported `Value` field through reflection.

Consecutive text-only revisions reshape the affected top-level block and
resolve retained rows' text positions lazily. A heading also updates its
outline label; a table rebuilds its own geometry with the shared merged-cell
layouter. Height changes translate following geometry without reshaping
unrelated blocks. This translation remains linear in the following geometry;
unchanged-height edits skip it. Columns, structural edits and missed revisions
use the complete-layout fallback. Spatial bounding trees select visible rows
and decorations in paint order and prune caret hit-test candidates, including
columns and merged cells. Height changes refit the actual translated float32
rectangles so hit tests retain the previous tie and rounding behavior. Long
outlines remain virtualized during dragging while retaining the keyed source
row outside the viewport.

Find uses a Unicode-aware KMP matcher with the existing case-folding and
nonoverlapping-match rules. Text-only edits rescan one leaf and adjust later
matches; query or structural changes rebuild matches. Footnote references
are cached by block ID and reparsed only for the edited leaf; reference changes
recompute numbering, while formatting and structural changes rebuild the
index. Text-only undo owns affected runs; bounded history evicts old entries
without shifting the entire history slice. These caches do not alter the saved
format or the committed-text contract.

IME preedit edits a temporary model. Candidate updates within a leaf use the
same local text and layout path, without creating history or advancing the
committed version. Composition start and commit still retain full snapshots.
The save path and dirty-state cache read the committed snapshot until the
composition commits as one transaction. Clipboard data includes a
validated native fragment plus Markdown, semantic HTML and a Markdown text
alternative (verbatim selections keep their source). Whole selected tables and
columns retain their structure. Markdown pastes recognize headings, lists,
tables and code while literal editing contexts preserve source.

Markdown serialization and parsing live in `internal/editor/markdown.go`.
Existing `.md`, `.markdown` and `.mdx` files open in memory and save edits
directly back to the original file in place, never creating sidecar `.arcmd`
duplicates. Unedited blocks preserve the author's original Markdown formatting
from `ImportSource`.

Legacy `.arcmd` decode rejects unknown versions, fields, block types and invalid IDs or
table shapes. The app displays a read error and disables editing for that file.
Exports create a separate `.md` with a unique name. Unsupported imported HTML
and extensions are opaque text blocks. The editor supports merged table cells,
cell backgrounds, and structured HTML clipboard imports. Block formulas use
`internal/tex` for layout with embedded KaTeX fonts. Following Textus, formulas
are centered without a background at rest; focusing one reveals a bordered
source panel and a separate live preview with reserved space below. Complete
`$$` or `\[...\]` clipboard formulas import as math, and a copied math block
retains its type. Typing `$$` then Enter opens a math block; Enter on a closing
`$$` line returns to a paragraph. Inline `$...$` formulas use the same fonts in
text style. Both forms support the group-scoped `\rm` declaration for upright
Latin letters, the ordering relations `\preceq` and `\succeq`, and all 26
Latin capitals in `\mathcal` (for example, `\mathcal I` and `\mathcal{XYZ}`).
A retained layout wrapper maps model UTF-16 ranges to native object
positions for selection, caret placement, search and print output. Clicking a
formula reveals source until the caret leaves. Escaped dollars retain a literal
mark. This is native
Go rendering of the supported TeX subset, not the KaTeX JavaScript engine.

Autosave waits 700 ms using the frame clock. Writes use atomic replacement.
New files use atomic exclusive publication to avoid import/export collisions.
Switching documents, switching Spaces and closing the window flush first.

### Font preferences

Settings offers separate body and Markdown source/code families. Native
`ui.FontFamilies` enumeration runs lazily off the window thread; the searchable,
virtualized glass picker keeps the existing body presets and supports common
Chinese aliases for Windows family names. `prefs.FontFamily` and
`prefs.CodeFontFamily` preserve the chosen names without changing Markdown.

`internal/fontlib` validates TTF/OTF/TTC/OTC files with the existing pure Go sfnt
parser, keeps content-addressed copies under `<config>/fonts`, and restores them
with `ui.RegisterFont` before opening documents. Imports never modify the source
file. Removing a copy resets its active preferences when no other imported face
of the family remains. Font changes invalidate retained editor geometry,
including embedded note sections, without entering the document undo history.

Long images use the same native font registration. PDF exports register imported
faces or lazily opened installed font files for Type 3 vector subsets; installed
file lookup uses the existing go-text fontscan dependency in a background task.
HTML and DOCX exports retain the selected font names; their reader supplies fonts
that are not embedded in those formats.

### Note section transclusion

Standalone `![[note#heading]]` paragraphs reuse the atomic image-block model,
but retain their Obsidian syntax on Markdown export. `internal/wiki` parses
section references without treating them as ordinary backlinks;
`internal/document.NamedSection` clones the first matching heading and its
descendants up to the next same-or-higher-level heading. Matching uses visible
heading text with NFC and whitespace normalization.

`internal/app/note_section.go` resolves source-relative paths and note names,
prefers resident rich/source-mode edits over disk, and caches source documents
and selected sections by revision. It injects source-relative resource loaders
through `editor.Options.LoadNoteSection`, keeping filesystem and Space policy
out of the editor. Source-header navigation returns to the original heading.

`internal/editor/note_section.go` lays out a cloned read-only child editor in a
themed card. It never adds the expanded content to the host document or undo
history. Revision changes, missing/recovered sources and pending images trigger
refresh; canonical source/heading ancestry prevents cycles and limits nesting
to eight levels. Initial child layout is complete; painting restricts child
rows to the host viewport. Mind maps and vector PDF export reuse the same
section layout, with translated geometry, selectable text and page breaks.

Rename/move/copy handlers rebase references rather than copying notes as image
attachments. Bare names retain ordinary wiki lookup's source-Space preference
and cross-Space fallback; this is not a new globally unique reference scheme.
Heading renames have no stable-ID redirect, and expanded content is not
recursively added to the host's search/backlink index.

### Spaces

A space is a folder plus a name, glyph, color and attachments folder, kept in
`<config>/ArcMD/spaces.json` with the order, the active space, pins and the
last open document of each. New attachments go to the folder chosen from the
space's menu or the command bar; empty keeps the older `assets/` beside each
document. Image URLs are relative to the document (`../attachments/x.png`
from a subfolder), so the Markdown also shows them in GitHub, VS Code and the
HTML export, and moving a document inside the space only recomputes the
relative path instead of copying the file. The folder is hidden from the
sidebar tree, follows renames, and is cleared when it is deleted. The same file keeps bookmarks: places marked in
documents by top-level block ID, with an excerpt that finds the block again
in a Markdown file read afresh. They live outside the document so marking a
place never edits or converts it. Switching a space swaps the document list, the
theme's accent and the chrome tint, and reopens the space's last document.

### Moving documents and links

`relocate.go` moves files and folders with their local image and cover resources.
Shared source attachments remain available. Conflicting destination pictures
receive distinct names, and URLs are rebased in current content, composition,
undo/redo states and saved versions for both `.md` and legacy `.arcmd`
documents. A resource failure rolls back the file move. Existing broken image
references are not repaired by moving a document.

Local images resolve relative to the document's directory, including URL-encoded
names and `../images` resources outside its Space. This is a read-only exception:
resource writes remain inside the destination Space, using `assets/` or the
space's attachments folder and rebasing native document URLs when a parent
reference would escape. Cross-space moves copy pictures into the destination
space's attachment folder (numbering conflicts inside it). When a space names
an attachments folder, references that no longer resolve where the document
points are also looked up there; real move and create watch events rewrite the
documents' references (`relinkAttachments`) — ArcMD's own saves and asset
writes never trigger a scan, rewrites follow the events' old→new paths and
only fall back to name matching when exactly one file matches, closed
documents are rescanned and rewritten in the background with a kept history
snapshot of the previous content — while reading alone already resolves them,
so opening a document never writes it. missing pictures keep their negative
resolution in a cache cleared on file events, so a broken reference does not
walk the folder every frame. GIF and animated WebP play in view. The renderer
samples long animations within a shared frame budget. Thumbnails, print and
reduced motion use the first composited frame.

`editor/images.go` owns image layout, recovery cards, focus targets and the
image preview. Figures follow Textus: natural size, centered in the column,
rounded corners and a soft shadow. Alt text remains in the model and is shown
in a failed-image card or while explicitly editing the description. Recovery
cards distinguish missing files, unreadable files, decode failures and unsupported
references, wrapping their actions on narrow panes. `imageactions.go` binds the
file picker to the original document and stable block ID; a replacement retains
the description and is one undo transaction. File-manager actions locate the
nearest existing parent when a picture is missing. Printing omits recovery
actions and limits a tall picture to the page height.

History transfer merges timestamp collisions without overwriting snapshots.
Source history is removed only after the destination has been populated. Links
resolve relative to their source document's space, then the saved space order.
Rename captures that resolution first, so another space's same-named document
keeps its links. Unopened native documents receive conflict-checked saves.

### System file opening

MyGo's `OnOpenFile` handles installed file associations and Dock drops. A single
instance forwards later opens to the existing window. Development command-line
runs also accept document paths. The deepest matching Space owns an opened file;
external files belong to a single built-in External space, created on first use.
Clearing and hiding it drops only the registered references; opening another
external file creates the space again. State version 10 stores an explicit local-name to
absolute-file map alongside per-Space `attachmentsDir` settings. This collection never scans parent directories: sidebar,
library, search and agent tools see only registered files. Duplicate basenames
receive distinct list names. A single-file watcher follows each entry; file
reads, in-place saves, images and exports use the original location.
Private version history lives under the configuration directory. Removing an
entry closes it after saving and drops only the reference; the built-in space
still refuses ordinary removal, while the explicit clear-and-hide action drops
every reference and hides it. Opening alone never modifies or copies the file,
and save conflicts block navigation.

### PDF export and printing

An isolated editor snapshots the document and paginates it on A4 paper. The UI
renders one page at a time; native runs encode and write it on a worker before
scheduling the next page. The progress dialog allows cancellation, which removes
its temporary output. A completed export is published under an exclusive,
numbered filename, never over an existing PDF. Printing opens a unique temporary
PDF in the system viewer.

`internal/pdf.Writer` streams pure-Go vector PDF objects directly: glyph outlines
from embedded KaTeX and system fonts are emitted as Type 3 font subsets with
`/ToUnicode` CMaps for crisp zoom, selection, copying and search; headings
produce hierarchical `/Outlines` bookmarks; external URLs and internal heading
anchors emit clickable `/Link` annotations; tables, code blocks, formulas,
Mermaid diagrams and whiteboards render as vector paths while raster images embed
directly.

## Plugins

See [plugins.md](plugins.md).

### Reading and inline editing

Legacy `.arcmd` format version 9 supports `Style.Script` (`sup`/`sub`), `Style.NoMath` for literal
Markdown dollars, `Block.ImageWidth`, footnote blocks with `NoteLabel`, hand-drawn annotations,
custom callout emoji, `toggle` disclosures, and document word `goal`s.
Versions 1–8 migrate in memory; older versions claiming newer attributes are
rejected. Footnote definitions keep styled text, references stay lossless in
runs, and numbering follows first reference order. Jump/return remembers the
originating reference. Scripts use native inline objects per grapheme so the editor can draw each
glyph at its specified baseline displacement.
The layout mapping preserves selection boundaries and the PDF text layer.

`linkpopover.go` edits a captured range beside the link. A revision check
cancels stale edits. Local wiki previews wait 450ms, prefer retained live
editors, and disappear on scrolling or Escape. They never create documents.
`autopair.go` tracks only generated closers, wraps existing styled selections,
and pairs IME text only on commit. Paste bypasses pairing.

Image resizing previews a width outside the document and commits once on
release; arrow keys resize and Home restores natural size. The preview supports
5%–800% continuous zoom at the pointer, pan, fit and original-size controls.
Reading font size and line height are global preferences, separate from fixed
PDF paper metrics. Each retained editor has a session reading lock. The engine
rejects text and structural transactions, composition, undo and redo while
locked; selection, copy, search and navigation remain available.

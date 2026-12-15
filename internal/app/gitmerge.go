package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/merge"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/Ciao1019/ArcMD/internal/vault"
	uiglass "github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const mergeRowH float32 = 22

var conflictCopyPattern = regexp.MustCompile(`^(.*) \(冲突副本 [^)]+\)(\.[^./]+)$`)

// persistedConflict matches plugins/cloud-sync's conflicts.json schema.
type persistedConflict struct {
	SpaceID          string `json:"spaceId"`
	SpaceName        string `json:"spaceName"`
	Path             string `json:"path"`
	ConflictCopyPath string `json:"conflictCopyPath,omitempty"`
	BaseText         string `json:"baseText"`
	LocalText        string `json:"localText"`
	RemoteText       string `json:"remoteText"`
	RemoteSize       int64  `json:"remoteSize,omitempty"`
	RemoteETag       string `json:"remoteEtag,omitempty"`
	RemoteModUnix    int64  `json:"remoteModUnix,omitempty"`
	CreatedUnix      int64  `json:"createdUnix"`
}

type persistedBaseline struct {
	Version int                             `json:"version"`
	Target  string                          `json:"target,omitempty"`
	Files   map[string]persistedBaselineRow `json:"files"`
}

type persistedBaselineRow struct {
	LocalSize     int64  `json:"localSize"`
	LocalModNano  int64  `json:"localModNano"`
	LocalSHA256   string `json:"localSha256"`
	RemoteSize    int64  `json:"remoteSize"`
	RemoteETag    string `json:"remoteEtag,omitempty"`
	RemoteModUnix int64  `json:"remoteModUnix,omitempty"`
}

// gitChangeEntry is one changed or conflicted file shown in the Git Changes modal.
type gitChangeEntry struct {
	Key              string
	SpaceID          string
	SpaceName        string
	Path             string
	ConflictCopyPath string
	RemoteSize       int64
	RemoteETag       string
	RemoteModUnix    int64
	Status           merge.FileStatus
	BaseText         string
	OldText          string
	NewText          string
	RemoteText       string
	Diff             merge.FileDiff
	Collapsed        bool
	ExpandedSkips    map[int]bool
}

type gitChangesState struct {
	revision    uint64
	open        bool
	items       []gitChangeEntry
	copiedKey   string
	copiedUntil time.Time
	scroll      uistate.ScrollPosition
}

type threeWayMergeState struct {
	revision         uint64
	open             bool
	spaceID          string
	spaceName        string
	rel              string
	conflictCopyPath string
	remoteSize       int64
	remoteETag       string
	remoteModUnix    int64
	hasRemoteMeta    bool
	diskConflictDoc  *document

	leftTitle  string
	rightTitle string

	session     *merge.Session
	editMode    int // 0 = 3-pane IDEA merge, 1 = full result editor
	rawResult   string
	editingLine int
	lineBuf     string
	focusChunk  int
	scroll      uistate.ScrollPosition
}

// parseConflictCopyPath checks whether rel is a "(冲突副本 ...)" file and
// returns the original target document path if so.
func parseConflictCopyPath(rel string) (origRel string, ok bool) {
	dir := path.Dir(rel)
	base := path.Base(rel)
	// Handle compound extensions like .excalidraw.svg first.
	if strings.HasSuffix(strings.ToLower(base), ".excalidraw.svg") {
		stem := base[:len(base)-len(".excalidraw.svg")]
		if idx := strings.LastIndex(stem, " (冲突副本 "); idx > 0 && strings.HasSuffix(stem, ")") {
			orig := stem[:idx] + ".excalidraw.svg"
			if dir != "." {
				return dir + "/" + orig, true
			}
			return orig, true
		}
	}
	m := conflictCopyPattern.FindStringSubmatch(base)
	if len(m) != 3 {
		return "", false
	}
	orig := m[1] + m[2]
	if dir != "." {
		return dir + "/" + orig, true
	}
	return orig, true
}

func (a *App) cloudSyncStateDir() string {
	if a.pluginsUI.cfg == nil {
		return ""
	}
	p, err := a.pluginsUI.cfg.StatePath(cloudSyncPluginID, "conflicts.json")
	if err != nil {
		return ""
	}
	return filepath.Dir(p)
}

type docConflictSyncCache struct {
	doc     *document
	spaceID string
	rel     string
	gen     uint64
	docRev  uint64
	cf      persistedConflict
	ok      bool
	valid   bool
}

func (a *App) invalidateConflictsCache() {
	a.conflictsValid = false
	a.conflictsCache = nil
	a.docConflictGen++
	a.docConflict = docConflictSyncCache{}
}

func (a *App) loadPersistedConflicts() []persistedConflict {
	if a.conflictsValid {
		return a.conflictsCache
	}
	dir := a.cloudSyncStateDir()
	if dir == "" {
		a.conflictsCache = nil
		a.conflictsValid = true
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "conflicts.json"))
	if err != nil || len(raw) == 0 {
		a.conflictsCache = nil
		a.conflictsValid = true
		return nil
	}
	var items []persistedConflict
	if json.Unmarshal(raw, &items) != nil {
		a.conflictsCache = nil
		a.conflictsValid = true
		return nil
	}
	// Filter out entries whose conflict copy was already deleted manually and
	// whose main file is clean.
	var valid []persistedConflict
	for _, it := range items {
		sp := a.state.Get(it.SpaceID)
		if sp == nil || sp.Root == "" {
			continue
		}
		if it.ConflictCopyPath != "" {
			cfFull, err := vault.Resolve(sp.Root, it.ConflictCopyPath)
			if err != nil {
				continue
			}
			if _, statErr := os.Stat(cfFull); os.IsNotExist(statErr) {
				continue
			}
		} else {
			mainFull, err := vault.Resolve(sp.Root, it.Path)
			if err != nil {
				continue
			}
			if _, statErr := os.Stat(mainFull); os.IsNotExist(statErr) {
				continue
			}
		}
		valid = append(valid, it)
	}
	a.conflictsCache = valid
	a.conflictsValid = true
	return valid
}

func (a *App) savePersistedConflicts(items []persistedConflict) {
	a.invalidateConflictsCache()
	dir := a.cloudSyncStateDir()
	if dir == "" {
		return
	}
	file := filepath.Join(dir, "conflicts.json")
	if len(items) == 0 {
		_ = os.Remove(file)
		return
	}
	if out, err := json.Marshal(items); err == nil {
		_ = fsutil.WriteFileAtomic(file, out, 0o600)
	}
}

func (a *App) removePersistedConflict(spaceID, rel string) {
	a.invalidateConflictsCache()
	dir := a.cloudSyncStateDir()
	if dir == "" {
		return
	}
	file := filepath.Join(dir, "conflicts.json")
	raw, err := os.ReadFile(file)
	if err != nil || len(raw) == 0 {
		return
	}
	var items []persistedConflict
	if json.Unmarshal(raw, &items) != nil {
		return
	}
	var kept []persistedConflict
	for _, it := range items {
		if it.SpaceID == spaceID && (it.Path == rel || it.ConflictCopyPath == rel) {
			continue
		}
		kept = append(kept, it)
	}
	a.savePersistedConflicts(kept)
}

func readCloudBaseSnapshot(stateDir, spaceID, rel string) (string, bool) {
	if stateDir == "" {
		return "", false
	}
	sum := sha256.Sum256([]byte(spaceID + "\x00" + rel))
	key := "base_" + hex.EncodeToString(sum[:])[:32] + ".txt"
	b, err := os.ReadFile(filepath.Join(stateDir, key))
	if err != nil {
		return "", false
	}
	return string(b), true
}

func writeCloudBaseSnapshot(stateDir, spaceID, rel, content string) {
	if stateDir == "" {
		return
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return
	}
	sum := sha256.Sum256([]byte(spaceID + "\x00" + rel))
	key := "base_" + hex.EncodeToString(sum[:])[:32] + ".txt"
	_ = fsutil.WriteFileAtomic(filepath.Join(stateDir, key), []byte(content), 0o600)
}

func readCloudBaseline(stateDir, spaceID string) (persistedBaseline, bool) {
	if stateDir == "" {
		return persistedBaseline{}, false
	}
	safe := strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, spaceID)
	b, err := os.ReadFile(filepath.Join(stateDir, "baseline_"+safe+".json"))
	if err != nil || len(b) == 0 {
		return persistedBaseline{}, false
	}
	var pb persistedBaseline
	if json.Unmarshal(b, &pb) != nil || pb.Files == nil {
		return persistedBaseline{}, false
	}
	return pb, true
}

// markBaselineResolvedAgainstRemote updates baseline_<spaceID>.json so that the
// immediate post-merge sync sees Remote as unchanged (unless a newer ETag arrived)
// and uploads the freshly merged local document cleanly.
func markBaselineResolvedAgainstRemote(stateDir, spaceID, rel string, rSize int64, rETag string, rModUnix int64) {
	if stateDir == "" {
		return
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return
	}
	safe := strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, spaceID)
	file := filepath.Join(stateDir, "baseline_"+safe+".json")
	pb, ok := readCloudBaseline(stateDir, spaceID)
	if !ok || pb.Files == nil {
		pb = persistedBaseline{Version: 1, Files: map[string]persistedBaselineRow{}}
	}
	row := pb.Files[rel]
	row.LocalSize = -1
	row.LocalModNano = 0
	row.LocalSHA256 = "resolved-pending-upload"
	row.RemoteSize = rSize
	row.RemoteETag = rETag
	row.RemoteModUnix = rModUnix
	pb.Files[rel] = row
	if out, err := json.Marshal(pb); err == nil {
		_ = fsutil.WriteFileAtomic(file, out, 0o600)
	}
}

func isDiffableDocPath(rel string) bool {
	ext := strings.ToLower(path.Ext(rel))
	switch ext {
	case ".md", ".markdown", ".mdx", ".arcmd", ".txt":
		return true
	}
	return false
}

func (a *App) currentDocumentText(sp *space.Space, rel string) (string, bool) {
	for _, d := range a.residentDocuments() {
		if d.space != nil && d.space.ID == sp.ID && d.rel == rel && d.loadErr == nil && !d.isWhiteboard() {
			return d.text(), true
		}
	}
	full, err := vault.Resolve(sp.Root, rel)
	if err != nil {
		return "", false
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// findConflictForDoc returns a Cloud Sync conflict or orphan "(冲突副本 ...)"
// match for the given document if one exists.
func (a *App) findConflictForDoc(d *document) (persistedConflict, bool) {
	if d == nil || d.space == nil || d.space.IsExternal() || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() {
		return persistedConflict{}, false
	}
	for _, it := range a.loadPersistedConflicts() {
		if it.SpaceID == d.space.ID && (it.Path == d.rel || (it.ConflictCopyPath != "" && it.ConflictCopyPath == d.rel)) {
			// Refresh LocalText from live editor / current main file so edits made since sync are kept.
			if cur, ok := a.currentDocumentText(d.space, it.Path); ok {
				it.LocalText = cur
			}
			if it.ConflictCopyPath != "" {
				if rem, ok := a.currentDocumentText(d.space, it.ConflictCopyPath); ok {
					it.RemoteText = rem
				}
			}
			return it, true
		}
	}

	// Also detect any standalone "(冲突副本 ...)" file or its sibling main file on disk.
	if origRel, ok := parseConflictCopyPath(d.rel); ok {
		origText, hasOrig := a.currentDocumentText(d.space, origRel)
		copyText, hasCopy := a.currentDocumentText(d.space, d.rel)
		if hasOrig && hasCopy {
			baseText, _ := readCloudBaseSnapshot(a.cloudSyncStateDir(), d.space.ID, origRel)
			return persistedConflict{
				SpaceID:          d.space.ID,
				SpaceName:        d.space.Name,
				Path:             origRel,
				ConflictCopyPath: d.rel,
				BaseText:         baseText,
				LocalText:        origText,
				RemoteText:       copyText,
			}, true
		}
	}
	return persistedConflict{}, false
}

// openGitChanges scans synced / active Spaces and opens the Git-style Changes & Diff modal.
func (a *App) openGitChanges() {
	a.refreshGitChanges()
	a.gitChanges.open = true
}

func (a *App) refreshGitChanges() {
	defer func() { a.gitChanges.revision++; a.modelChanged() }()
	a.invalidateConflictsCache()
	prevCollapsed := map[string]bool{}
	prevSkips := map[string]map[int]bool{}
	for _, old := range a.gitChanges.items {
		prevCollapsed[old.Key] = old.Collapsed
		prevSkips[old.Key] = old.ExpandedSkips
	}

	stateDir := a.cloudSyncStateDir()
	var entries []gitChangeEntry
	seenConflict := map[string]bool{}

	addEntry := func(e gitChangeEntry) {
		if c, ok := prevCollapsed[e.Key]; ok {
			e.Collapsed = c
		}
		if sk, ok := prevSkips[e.Key]; ok && sk != nil {
			e.ExpandedSkips = sk
		} else {
			e.ExpandedSkips = map[int]bool{}
		}
		entries = append(entries, e)
	}

	// 1. Open editor external-disk conflicts (watch.go d.conflict).
	for _, d := range a.residentDocuments() {
		if d.space == nil || !d.conflict || d.isWhiteboard() || d.isDatabase() {
			continue
		}
		key := "disk-conflict:" + d.space.ID + ":" + d.rel
		seenConflict[d.space.ID+":"+d.rel] = true
		mine := d.text()
		fd := merge.UnifiedDiff(d.diskNow, mine, 3)
		addEntry(gitChangeEntry{
			Key:        key,
			SpaceID:    d.space.ID,
			SpaceName:  d.space.Name,
			Path:       d.rel,
			Status:     merge.StatusConflict,
			BaseText:   d.diskText,
			OldText:    d.diskNow,
			NewText:    mine,
			RemoteText: d.diskNow,
			Diff:       fd,
		})
	}

	// 2. Cloud Sync persisted conflicts.
	for _, cf := range a.loadPersistedConflicts() {
		sp := a.state.Get(cf.SpaceID)
		if sp == nil {
			continue
		}
		localText := cf.LocalText
		if cur, ok := a.currentDocumentText(sp, cf.Path); ok {
			localText = cur
		}
		remoteText := cf.RemoteText
		if cf.ConflictCopyPath != "" {
			if curRem, ok := a.currentDocumentText(sp, cf.ConflictCopyPath); ok {
				remoteText = curRem
			}
		}
		seenConflict[cf.SpaceID+":"+cf.Path] = true
		if cf.ConflictCopyPath != "" {
			seenConflict[cf.SpaceID+":"+cf.ConflictCopyPath] = true
		}
		key := "sync-conflict:" + cf.SpaceID + ":" + cf.Path
		addEntry(gitChangeEntry{
			Key:              key,
			SpaceID:          cf.SpaceID,
			SpaceName:        sp.Name,
			Path:             cf.Path,
			ConflictCopyPath: cf.ConflictCopyPath,
			RemoteSize:       cf.RemoteSize,
			RemoteETag:       cf.RemoteETag,
			RemoteModUnix:    cf.RemoteModUnix,
			Status:           merge.StatusConflict,
			BaseText:         cf.BaseText,
			OldText:          remoteText,
			NewText:          localText,
			RemoteText:       remoteText,
			Diff:             merge.UnifiedDiff(remoteText, localText, 3),
		})
	}

	// 3. Per-space Git working-tree changes against Cloud Sync baseline (or session history fallback).
	for _, sp := range a.state.Spaces {
		if sp.IsExternal() || sp.Root == "" {
			continue
		}
		baseManifest, hasCloudBase := readCloudBaseline(stateDir, sp.ID)

		// Walk current syncable text documents in the Space.
		var curPaths []string
		_ = filepath.WalkDir(sp.Root, func(full string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			relOS, rerr := filepath.Rel(sp.Root, full)
			if rerr != nil || relOS == "." {
				return nil
			}
			rel := filepath.ToSlash(relOS)
			if d.IsDir() {
				if rel == ".git" || rel == "node_modules" || rel == ".arcmd/history" ||
					(strings.HasPrefix(path.Base(rel), ".") && rel != ".arcmd") {
					return filepath.SkipDir
				}
				return nil
			}
			if plugin.IsSyncPath(rel) && isDiffableDocPath(rel) {
				curPaths = append(curPaths, rel)
			}
			return nil
		})
		sort.Strings(curPaths)
		curSet := make(map[string]bool, len(curPaths))
		for _, rel := range curPaths {
			curSet[rel] = true
		}

		// Detect standalone "(冲突副本 ...)" files not in conflicts.json.
		for _, rel := range curPaths {
			origRel, isCopy := parseConflictCopyPath(rel)
			if !isCopy || seenConflict[sp.ID+":"+origRel] || seenConflict[sp.ID+":"+rel] {
				continue
			}
			origText, hasOrig := a.currentDocumentText(sp, origRel)
			copyText, hasCopy := a.currentDocumentText(sp, rel)
			if !hasOrig || !hasCopy {
				continue
			}
			seenConflict[sp.ID+":"+origRel] = true
			seenConflict[sp.ID+":"+rel] = true
			baseText, _ := readCloudBaseSnapshot(stateDir, sp.ID, origRel)
			addEntry(gitChangeEntry{
				Key:              "copy-conflict:" + sp.ID + ":" + origRel,
				SpaceID:          sp.ID,
				SpaceName:        sp.Name,
				Path:             origRel,
				ConflictCopyPath: rel,
				Status:           merge.StatusConflict,
				BaseText:         baseText,
				OldText:          copyText,
				NewText:          origText,
				RemoteText:       copyText,
				Diff:             merge.UnifiedDiff(copyText, origText, 3),
			})
		}

		if hasCloudBase {
			for _, rel := range curPaths {
				if seenConflict[sp.ID+":"+rel] {
					continue
				}
				curText, ok := a.currentDocumentText(sp, rel)
				if !ok {
					continue
				}
				bRow, tracked := baseManifest.Files[rel]
				if !tracked {
					addEntry(gitChangeEntry{
						Key:       "added:" + sp.ID + ":" + rel,
						SpaceID:   sp.ID,
						SpaceName: sp.Name,
						Path:      rel,
						Status:    merge.StatusAdded,
						OldText:   "",
						NewText:   curText,
						Diff:      merge.UnifiedDiff("", curText, 3),
					})
					continue
				}
				sum := sha256.Sum256([]byte(curText))
				if hex.EncodeToString(sum[:]) == bRow.LocalSHA256 {
					continue
				}
				oldText, _ := readCloudBaseSnapshot(stateDir, sp.ID, rel)
				addEntry(gitChangeEntry{
					Key:       "mod:" + sp.ID + ":" + rel,
					SpaceID:   sp.ID,
					SpaceName: sp.Name,
					Path:      rel,
					Status:    merge.StatusModified,
					BaseText:  oldText,
					OldText:   oldText,
					NewText:   curText,
					Diff:      merge.UnifiedDiff(oldText, curText, 3),
				})
			}

			// Deleted locally since last Cloud Sync.
			var basePaths []string
			for rel := range baseManifest.Files {
				if isDiffableDocPath(rel) && !curSet[rel] && !seenConflict[sp.ID+":"+rel] {
					basePaths = append(basePaths, rel)
				}
			}
			sort.Strings(basePaths)
			for _, rel := range basePaths {
				oldText, _ := readCloudBaseSnapshot(stateDir, sp.ID, rel)
				addEntry(gitChangeEntry{
					Key:       "del:" + sp.ID + ":" + rel,
					SpaceID:   sp.ID,
					SpaceName: sp.Name,
					Path:      rel,
					Status:    merge.StatusDeleted,
					BaseText:  oldText,
					OldText:   oldText,
					NewText:   "",
					Diff:      merge.UnifiedDiff(oldText, "", 3),
					Collapsed: true,
				})
			}
			continue
		}

		// Local-only Space fallback: compare active/edited documents against their
		// session-opening snapshot in .arcmd/history so Git Diff works even before
		// setting up Cloud Sync.
		if a.state.ActiveSpace() == nil || a.state.ActiveSpace().ID != sp.ID {
			continue
		}
		for _, rel := range curPaths {
			if seenConflict[sp.ID+":"+rel] {
				continue
			}
			curText, ok := a.currentDocumentText(sp, rel)
			if !ok {
				continue
			}
			histRoot := a.historyRoot(sp)
			vers, err := history.List(histRoot, rel)
			if err != nil || len(vers) == 0 {
				continue
			}
			// Compare against the oldest kept session-start version or latest milestone.
			pickVer := vers[0]
			for _, v := range vers {
				if v.Kept {
					pickVer = v
					break
				}
			}
			oldText, rerr := history.Read(histRoot, rel, pickVer)
			if rerr != nil || oldText == curText {
				continue
			}
			addEntry(gitChangeEntry{
				Key:       "hist:" + sp.ID + ":" + rel,
				SpaceID:   sp.ID,
				SpaceName: sp.Name,
				Path:      rel,
				Status:    merge.StatusModified,
				BaseText:  oldText,
				OldText:   oldText,
				NewText:   curText,
				Diff:      merge.UnifiedDiff(oldText, curText, 3),
			})
		}
	}

	a.gitChanges.items = entries
}

// openThreeWayMerge initializes the IntelliJ IDEA-style 3-way merge workspace.
func (a *App) openThreeWayMerge(spaceID, spaceName, rel, conflictCopyRel, baseText, localText, remoteText, leftTitle, rightTitle string, diskConflictDoc *document) {
	sess := merge.NewSession(baseText, localText, remoteText)
	sess.ApplyNonConflicting()

	if leftTitle == "" {
		leftTitle = i18n.T("本地版本 (Yours)")
	}
	if rightTitle == "" {
		rightTitle = i18n.T("云端版本 (Theirs)")
	}

	firstConflict := 0
	for i := range sess.Chunks {
		if sess.Chunks[i].Kind == merge.ChunkConflict {
			firstConflict = i
			break
		}
	}

	a.mergeUI = threeWayMergeState{
		open:             true,
		spaceID:          spaceID,
		spaceName:        spaceName,
		rel:              rel,
		conflictCopyPath: conflictCopyRel,
		diskConflictDoc:  diskConflictDoc,
		leftTitle:        leftTitle,
		rightTitle:       rightTitle,
		session:          sess,
		rawResult:        sess.ResultText(),
		editingLine:      -1,
		focusChunk:       firstConflict,
	}
}

func (a *App) openMergeForConflict(cf persistedConflict) {
	a.telemetryInc(telemetry.FeatHistoryMerge)
	sp := a.state.Get(cf.SpaceID)
	spName := cf.SpaceName
	localText := cf.LocalText
	remoteText := cf.RemoteText
	if sp != nil {
		spName = sp.Name
		if cur, ok := a.currentDocumentText(sp, cf.Path); ok {
			localText = cur
		}
		if cf.ConflictCopyPath != "" {
			if rem, ok := a.currentDocumentText(sp, cf.ConflictCopyPath); ok {
				remoteText = rem
			}
		}
	}
	a.openThreeWayMerge(
		cf.SpaceID,
		spName,
		cf.Path,
		cf.ConflictCopyPath,
		cf.BaseText,
		localText,
		remoteText,
		i18n.T("本地版本 (Yours)"),
		i18n.T("云端版本 (Theirs)"),
		nil,
	)
	if cf.RemoteETag != "" || cf.RemoteSize > 0 || cf.RemoteModUnix > 0 {
		a.mergeUI.remoteSize = cf.RemoteSize
		a.mergeUI.remoteETag = cf.RemoteETag
		a.mergeUI.remoteModUnix = cf.RemoteModUnix
		a.mergeUI.hasRemoteMeta = true
	}
}

func (a *App) openMergeForDiskConflict(d *document) {
	if d == nil || d.space == nil || !d.conflict {
		return
	}
	a.telemetryInc(telemetry.FeatHistoryMerge)
	a.openThreeWayMerge(
		d.space.ID,
		d.space.Name,
		d.rel,
		"",
		d.diskText,
		d.text(),
		d.diskNow,
		i18n.T("编辑器修改 (Yours)"),
		i18n.T("磁盘版本 (Theirs)"),
		d,
	)
}

func (a *App) commitThreeWayMerge() {
	ms := &a.mergeUI
	if !ms.open || ms.session == nil {
		return
	}
	if ms.editingLine >= 0 {
		a.commitInlineMergeLine()
	}
	mergedText := ms.session.ResultText()
	if ms.editMode == 1 {
		mergedText = ms.rawResult
	}

	// Case 1: External disk conflict on a live document.
	if ms.diskConflictDoc != nil {
		d := ms.diskConflictDoc
		a.activateDocument(d)
		if !d.isWhiteboard() && !d.isDatabase() && d.ed != nil {
			doc := editor.ImportMarkdown(mergedText)
			d.ed.Engine.ReplaceDocument(doc)
			if d.source {
				d.refreshSourceFromModel()
			}
		} else if d.isDatabase() {
			reloaded := openDatabaseDocument(d.space, d.rel, mergedText)
			d.dbView = reloaded.dbView
			d.loadErr = reloaded.loadErr
			d.dbDirtySnapshot = true
		}
		if err := d.write(true); err != nil {
			a.notify("保存合并结果失败。%v", err)
			return
		}
		ms.open = false
		a.refreshTree()
		if a.gitChanges.open {
			a.refreshGitChanges()
		}
		a.notify("已完成「%s」的三栏合并并保存。", d.title())
		return
	}

	// Case 2: Space / Cloud Sync conflict.
	sp := a.state.Get(ms.spaceID)
	if sp == nil || sp.Root == "" {
		ms.open = false
		return
	}

	var openTarget *document
	for _, d := range a.residentDocuments() {
		if d.space != nil && d.space.ID == sp.ID && d.rel == ms.rel {
			openTarget = d
			break
		}
	}

	if openTarget != nil && openTarget.loadErr == nil && !openTarget.isWhiteboard() && openTarget.ed != nil {
		a.withDocument(openTarget, func() {
			if openTarget.isDatabase() {
				reloaded := openDatabaseDocument(sp, ms.rel, mergedText)
				openTarget.dbView = reloaded.dbView
				openTarget.loadErr = reloaded.loadErr
				openTarget.dbDirtySnapshot = true
				_ = openTarget.write(true)
			} else {
				doc := editor.ImportMarkdown(mergedText)
				openTarget.ed.Engine.ReplaceDocument(doc)
				if openTarget.source {
					openTarget.refreshSourceFromModel()
				}
				_ = openTarget.write(true)
			}
		})
	} else {
		if !vault.IsDatabase(ms.rel) && !vault.IsWhiteboard(ms.rel) && !strings.EqualFold(path.Ext(ms.rel), ".arcmd") {
			prevDisk, _ := vault.Read(sp.Root, ms.rel)
			mergedText = editor.NormalizeLineEndings(mergedText, editor.ResolveLineEnding(a.lineEndingPref(), prevDisk))
		}
		if err := vault.Write(sp.Root, ms.rel, mergedText); err != nil {
			a.notify("保存合并结果失败。%v", err)
			return
		}
	}

	// Clean up the companion "(冲突副本 ...)" file via Trashbin + system Trash.
	if ms.conflictCopyPath != "" && ms.conflictCopyPath != ms.rel {
		wasViewingCopy := a.doc != nil && a.doc.space != nil && a.doc.space.ID == sp.ID && a.doc.rel == ms.conflictCopyPath
		for _, d := range a.residentDocuments() {
			if d.space != nil && d.space.ID == sp.ID && d.rel == ms.conflictCopyPath {
				a.replaceReferences(d, nil)
			}
		}
		a.state.Forget(sp.ID, ms.conflictCopyPath)
		if cfFull, err := vault.Resolve(sp.Root, ms.conflictCopyPath); err == nil {
			if _, statErr := os.Stat(cfFull); statErr == nil {
				kept, addErr := a.bin.Add(sp.ID, sp.Name, sp.Root, ms.conflictCopyPath, time.Now())
				if terr := a.trashItem(cfFull); terr != nil && addErr == nil {
					_ = a.bin.Forget(kept)
				}
			}
		}
		if wasViewingCopy {
			a.openIn(sp, ms.rel)
		}
	}

	hasRemoteMeta := ms.hasRemoteMeta
	rSize, rETag, rModUnix := ms.remoteSize, ms.remoteETag, ms.remoteModUnix
	mergedRel := ms.rel

	a.removePersistedConflict(sp.ID, mergedRel)
	stateDir := a.cloudSyncStateDir()
	if hasRemoteMeta {
		markBaselineResolvedAgainstRemote(stateDir, sp.ID, mergedRel, rSize, rETag, rModUnix)
	} else {
		writeCloudBaseSnapshot(stateDir, sp.ID, mergedRel, mergedText)
	}

	delete(a.pageTrees, sp.ID)
	a.saveState()
	a.refreshTree()
	a.refreshSearch()
	if a.gitChanges.open {
		a.refreshGitChanges()
	}

	// If more synced files are waiting in the conflict queue, advance straight to the next one!
	if remaining := a.loadPersistedConflicts(); len(remaining) > 0 {
		a.openMergeForConflict(remaining[0])
		a.notify("已保存「%s」，继续合并下一处冲突（剩余 %d 篇）。", vault.Title(mergedRel), len(remaining))
		return
	}

	ms.open = false
	a.notify("已完成「%s」的三栏合并并保存。", vault.Title(mergedRel))

	// Push resolved result back to cloud automatically when Cloud Sync is active.
	if hasRemoteMeta {
		if p := a.findInstalledPlugin(cloudSyncPluginID); p != nil && p.Enabled {
			a.runPluginCommand(p, "sync-now", map[string]any{"trigger": "post-merge"}, true)
		}
	}
}

// spaceModal is every dialog: a Space-themed frosted glass panel instead of a
// generic pure-white / pure-black surface, keeping buttons, inputs, and
// scrollbars tinted to the active Space's palette, over the dimmed window
// (styleModalBackdrop). Clicking outside it or pressing Escape sets
// *open to false.
func (a *App) spaceModal(key string, open *bool, fn func(mt *ui.Theme), customize ...func(ui.Element)) {
	a.spaceModalWithDismiss(key, open, func() { *open = false }, fn, customize...)
}

func (a *App) spaceModalWithDismiss(key string, open *bool, dismiss func(), fn func(*ui.Theme), customize ...func(ui.Element)) {
	c := ui.Current()
	if !*open {
		return
	}
	look := a.look
	base := c.Theme()
	mt := spaceModalTheme(base, look)
	shadow := settingsColors(base, look).shadow

	size := c.Size()
	const radius float32 = 16
	a.dialog(key, open, dismiss, func(backdrop, panel ui.Element) {
		styleModalBackdrop(backdrop, base, look)
		panel.Style(s.Padding(20)).Style(s.Gap(12)).Style(s.Radius(radius)).
			Style(s.MaxWidth(func() float32 { return size.Get().Width - 40 }), s.MaxHeight(func() float32 { return size.Get().Height - 40 })).
			Style(s.Background(s.Transparent)).
			Material(uiglass.Blur{Radius: 22}).
			Style(s.BorderWidth(1)).
			Style(ui.BorderGradient(pluginCardRimGradient(mt))).
			Style(s.Shadow(s.BoxShadow{X: 0, Y: 24, Blur: 64, Spread: -12, Color: shadow})).
			Draw(func(pt *ui.Painter, r ui.Rect) {
				paintSpaceModal(pt, r, radius, mt, look)
			}).
			Style(modalTransition)
		for _, stylePanel := range customize {
			stylePanel(panel)
		}
		ui.Themed(mt).Style(s.Background(s.Transparent)).Children(func() {
			fn(mt)
		})
	})
}

// syncConflictBarFor renders a top banner on documents that have an unresolved
// Cloud Sync conflict (or are themselves a "(冲突副本 ...)" document).
func (a *App) syncConflictBarFor(d *document) {
	c := ui.Current()
	if d == nil || d.space == nil || d.conflict || d.missing {
		return
	}
	var rev uint64
	if d.ed != nil {
		rev = d.ed.Revision()
	}
	var cf persistedConflict
	var ok bool
	if a.docConflict.valid &&
		a.docConflict.doc == d &&
		a.docConflict.spaceID == d.space.ID &&
		a.docConflict.rel == d.rel &&
		a.docConflict.gen == a.docConflictGen &&
		a.docConflict.docRev == rev {
		cf, ok = a.docConflict.cf, a.docConflict.ok
	} else {
		cf, ok = a.findConflictForDoc(d)
		a.docConflict = docConflictSyncCache{
			doc:     d,
			spaceID: d.space.ID,
			rel:     d.rel,
			gen:     a.docConflictGen,
			docRev:  rev,
			cf:      cf,
			ok:      ok,
			valid:   true,
		}
	}
	if !ok {
		return
	}
	t := c.Theme()
	dl := gitDiffColors(t, a.look)
	isCopy := cf.ConflictCopyPath != "" && d.rel == cf.ConflictCopyPath
	msg := fmt.Sprintf(i18n.T("「%s」存在同步冲突（本地与云端均已修改）。"), vault.Title(cf.Path))
	if isCopy {
		msg = fmt.Sprintf(i18n.T("这是「%s」的云端冲突副本，可通过三栏合并将改动归并回原文档。"), vault.Title(cf.Path))
	}

	ui.Row().Key("sync-conflict-bar").Style(s.Padding(9, 16), s.Gap(10), s.Align(s.Center), s.Background(dl.conflictBadgeBg)).Role(ui.RoleStatus).Children(func() {
		ui.Icon(iconGitMerge).Style(s.FontSize(15), s.TextColor(dl.conflictInk))
		ui.Text(msg).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0))
		a.button("view-diff", i18n.T("查看差异"), sbtnSecondary, false).OnClick(func() {
			a.openGitChanges()
		})
		a.button("open-3way", i18n.T("三栏合并…"), sbtnPrimary, false).OnClick(func() {
			if fresh, ok2 := a.findConflictForDoc(d); ok2 {
				cf = fresh
			}
			a.openMergeForConflict(cf)
		})
	})
}

type cloudStatus struct {
	enabled, busy          bool
	busyLabel, status, err string
	lastSyncAt             time.Time
}

func (a *App) cloudStatus() cloudStatus {
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil || !p.Enabled {
		return cloudStatus{}
	}
	st := a.pluginRunState(cloudSyncPluginID)
	return cloudStatus{enabled: true, busy: st.busy, busyLabel: st.busyLabel, status: st.status, err: st.err, lastSyncAt: st.lastSyncAt}
}

func (st cloudStatus) message() string {
	switch {
	case st.busy && st.busyLabel != "":
		return st.busyLabel
	case st.busy:
		return i18n.T("正在同步云端空间…")
	case st.err != "":
		return st.err
	case st.status != "" && !st.lastSyncAt.IsZero():
		return st.status + " · " + st.lastSyncAt.Format("15:04")
	default:
		return st.status
	}
}

// gitToolbarButton renders a quiet Git Changes & Merge button in the top toolbar
// with a conflict indicator dot when unresolved sync conflicts exist.
func (a *App) gitToolbarButton() {
	c := ui.Current()
	st := a.cloudStatus()
	conflicts := a.loadPersistedConflicts()
	hasDocConflict := a.doc != nil && a.doc.conflict
	if !st.enabled && len(conflicts) == 0 && !hasDocConflict {
		return
	}
	t := c.Theme()
	tip := i18n.T("变更与冲突 (Git 视图)")
	switch {
	case len(conflicts) > 0:
		tip = fmt.Sprintf(i18n.T("变更与冲突 · %d 处待合并冲突"), len(conflicts))
	case st.err != "" && !st.busy:
		tip = fmt.Sprintf(i18n.T("变更与冲突 · 同步异常：%s"), st.err)
	case st.message() != "":
		tip = i18n.T("变更与冲突") + " · " + st.message()
	}
	btn := iconButton("git-changes", iconGitCompare, i18n.T("变更与冲突"), tip, false)
	if a.gitChanges.open || a.mergeUI.open {
		btn.Style(s.Background(glass(t)))
	}
	switch {
	case len(conflicts) > 0 || hasDocConflict:
		danger := t.Danger
		btn.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			pt.FillPath((&ui.Path{}).Circle(r.X+r.W-7, r.Y+7, 3.2), danger)
		})
	case st.err != "":
		warn := t.Warning
		btn.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			pt.FillPath((&ui.Path{}).Circle(r.X+r.W-7, r.Y+7, 3.2), warn)
		})
	case st.busy:
		acc := t.Accent
		btn.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			pt.FillPath((&ui.Path{}).Circle(r.X+r.W-7, r.Y+7, 3.2), acc)
		})
	}
	btn.OnClick(func() {
		a.openGitChanges()
	})
}

// gitChangesView renders the Git-style Changes & Diff Viewer modal inspired by
// fredrikalindh/ui (CollapsibleCard + DiffViewer + SkipBlockRow + ScrollEdge).
func (a *App) gitChangesView() {
	c := ui.Current()
	gc := &a.gitChanges
	if !gc.open {
		if len(gc.items) > 0 {
			gc.items = nil
		}
		return
	}

	a.spaceModal("git-changes-modal", &gc.open, func(t *ui.Theme) {
		ui.DynamicOn(func() uint64 { a.watchModel(); return gc.revision }, func(uint64) {
			winW, winH := c.Size().Peek().Width, c.Size().Peek().Height

			conflictCount, changeCount, totalAdd, totalDel := 0, 0, 0, 0
			for _, it := range gc.items {
				if it.Status == merge.StatusConflict {
					conflictCount++
				} else {
					changeCount++
				}
				totalAdd += it.Diff.Added
				totalDel += it.Diff.Removed
			}

			dl := gitDiffColors(t, a.look)
			ui.Column().Key("git-changes-body").
				Style(s.Width(min(920, winW-t.Space(16))), s.Height(min(640, winH-t.Space(16)))).Style(s.Gap(12)).Children(func() {
				// Header
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(32), s.Height(32)).Style(s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Background(t.Accent.Alpha(0.14))).Children(func() {
						ui.Icon(iconGitCompare).Style(s.FontSize(16), s.TextColor(t.Accent))
					})
					ui.Text(i18n.T("变更与冲突")).Style(s.FontSize(17), s.FontWeight(600))
					if conflictCount > 0 {
						ui.Row().Style(s.Padding(2, 8), s.Radius(6), s.Gap(4), s.Align(s.Center), s.Background(dl.conflictBadgeBg)).Children(func() {
							ui.Textf(i18n.T("%d 处冲突"), conflictCount).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(dl.conflictInk))
						})
					}
					if changeCount > 0 {
						ui.Row().Style(s.Padding(2, 8), s.Radius(6), s.Gap(4), s.Align(s.Center), s.Background(dl.modBadgeBg)).Children(func() {
							ui.Textf(i18n.T("%d 个文件变更"), changeCount).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(dl.modBadgeInk))
						})
					}
					if totalAdd > 0 || totalDel > 0 {
						ui.Textf("+%d", totalAdd).Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(600), s.TextColor(dl.addInk))
						ui.Textf("−%d", totalDel).Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(600), s.TextColor(dl.delInk))
					}
					ui.Spacer()
					iconButton("refresh-git", iconRefresh, i18n.T("刷新变更"), i18n.T("刷新变更列表"), false).Style(s.Width(28), s.Height(28)).OnClick(func() {
						a.refreshGitChanges()
					})
					modelView(a, a.cloudStatus, func() {
						st := a.cloudStatus()
						if !st.enabled {
							return
						}
						label := i18n.T("立即同步")
						if st.busy {
							label = i18n.T("同步中…")
						}
						a.button("git-sync-now", label, sbtnPrimary, st.busy).OnClick(func() {
							a.runPluginCommand(a.findInstalledPlugin(cloudSyncPluginID), "sync-now", nil, false)
						})
					})
					iconButton("close-git", iconX, i18n.T("关闭"), i18n.T("关闭"), false).Style(s.Width(28), s.Height(28)).OnClick(func() {
						gc.open = false
					})
				})

				modelView(a, a.cloudStatus, func() {
					st := a.cloudStatus()
					msg := st.message()
					if msg == "" {
						return
					}
					color := t.TextMuted
					if st.busy {
						color = t.Accent
					} else if st.err != "" {
						color = t.Danger
					}
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(color)).Selectable()
				})
				ui.Box().Style(s.Height(1), s.Background(dl.cardBorder))

				if len(gc.items) == 0 {
					ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
						ui.Icon(iconCheck).Style(s.FontSize(28), s.TextColor(dl.addInk))
						ui.Text(i18n.T("工作区干净，暂无未同步的变更或冲突")).Style(s.FontSize(14), s.FontWeight(500))
						ui.Text(i18n.T("修改文档或同步遇到双端冲突时，这里会以 Git 差异卡片展示每处新增与删除。")).
							Style(s.FontSize(12), s.TextColor(t.TextMuted))
					})
					return
				}

				scrollWrap := ui.Box().Key("git-cards-wrap").Style(s.Grow(1), s.MinHeight(0))
				scrollWrap.Children(func() {
					ui.ScrollView().Key("git-cards-scroll").Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(2, 4, 14, 0), s.Gap(12)).TrackScroll(gc.scroll.Track()).Children(func() {
						for idx := range gc.items {
							a.gitCollapsibleDiffCard(idx, dl)
						}
					})
					if gc.scroll.Y() > 2 {
						ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(18)).PassThrough(true).
							Material(uiglass.ScrollEdge{Background: t.Background})
					}
				})
			})
		})
	})
}

func (a *App) gitCollapsibleDiffCard(idx int, dl gitDiffLook) {
	c := ui.Current()
	t := c.Theme()
	gc := &a.gitChanges
	item := &gc.items[idx]

	badgeText, badgeBg, badgeInk := i18n.T("修改"), dl.modBadgeBg, dl.modBadgeInk
	switch item.Status {
	case merge.StatusConflict:
		badgeText, badgeBg, badgeInk = i18n.T("冲突"), dl.conflictBadgeBg, dl.conflictInk
	case merge.StatusAdded:
		badgeText, badgeBg, badgeInk = i18n.T("新增"), dl.addRow, dl.addInk
	case merge.StatusDeleted:
		badgeText, badgeBg, badgeInk = i18n.T("删除"), dl.delRow, dl.delInk
	}

	borderCol := dl.cardBorder
	if item.Status == merge.StatusConflict {
		borderCol = dl.conflictInk.Alpha(0.35)
	}

	ui.Column().Key("diff-card-"+item.Key).Style(s.Radius(12), s.Background(dl.cardBg), s.BorderWidth(1), s.BorderColor(borderCol), s.Overflow(s.Clip)).Children(func() {
		// CollapsibleCardHeader
		hdr := ui.Row().Key("hdr").Style(s.Height(44), s.Padding(0, 12, 0, 12), s.Gap(8), s.Align(s.Center))
		hoveredHdr := hoverState(hdr)
		hdr.Style(s.Hover(s.Background(dl.headerHover)))
		hdr.Children(func() {
			chev := iconChevronDown
			if item.Collapsed {
				chev = iconChevronRight
			}
			toggleBtn := ui.Box().Key("collapse").Style(s.Width(26), s.Height(26)).Style(s.NoShrink(true), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Focusable().Role(ui.RoleButton).
				Label(i18n.T("折叠或展开 ") + item.Path)
			toggleBtn.Style(s.Hover(s.Background(hoverFill(t))))
			toggleBtn.Children(func() {
				ui.Icon(chev).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
			})
			toggleBtn.OnClick(func() {
				item.Collapsed = !item.Collapsed
				gc.revision++
				a.modelChanged()
			})

			ui.Box().Style(s.Padding(2, 6), s.Radius(5), s.Background(badgeBg)).Children(func() {
				ui.Text(badgeText).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(badgeInk), s.NoWrap(true))
			})

			ui.Text(item.SpaceName+" /").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			ui.Text(item.Path).Style(s.Font("monospace"), s.FontSize(12.5), s.FontWeight(500), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))

			// CopyButton (matches fredrikalindh/ui CopyButton)
			copied := gc.copiedKey == item.Key && c.Now().Before(gc.copiedUntil)
			if copied {
				a.wakeModelAfter(gc.copiedUntil.Sub(c.Now()))
			}
			copyBtn := ui.Box().Key("copy-path").Style(s.Width(24), s.Height(24)).Style(s.NoShrink(true), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Focusable().Role(ui.RoleButton).
				Label(i18n.T("复制路径 ") + item.Path).Tooltip(i18n.T("复制文件路径"))
			copyBtn.Style(s.Hover(s.Background(hoverFill(t))))
			focused := ui.NewSignal(false)
			copyBtn.OnFocus(focused.Set)
			copyBtn.Style(s.Opacity(func() float32 { return b2f(hoveredHdr.Get() || copied || focused.Get()) }))
			copyBtn.Children(func() {
				if copied {
					ui.Icon(iconCheck).Style(s.FontSize(13), s.TextColor(dl.addInk))
				} else {
					ui.Icon(iconCopy).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				}
			})
			copyBtn.OnClick(func() {
				c.WriteClipboard(item.Path)
				gc.copiedKey = item.Key
				gc.copiedUntil = c.Now().Add(1500 * time.Millisecond)
			})

			ui.Spacer()

			if item.Diff.Added > 0 {
				ui.Textf("+%d", item.Diff.Added).Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(600), s.TextColor(dl.addInk), s.NoWrap(true))
			}
			if item.Diff.Removed > 0 {
				ui.Textf("−%d", item.Diff.Removed).Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(600), s.TextColor(dl.delInk), s.NoWrap(true))
			}

			if item.Status == merge.StatusConflict {
				a.button("merge-btn", i18n.T("三栏合并…"), sbtnPrimary, false).OnClick(func() {
					if strings.HasPrefix(item.Key, "disk-conflict:") {
						for _, d := range a.residentDocuments() {
							if d.space != nil && d.space.ID == item.SpaceID && d.rel == item.Path && d.conflict {
								a.openMergeForDiskConflict(d)
								break
							}
						}
					} else {
						a.openThreeWayMerge(
							item.SpaceID,
							item.SpaceName,
							item.Path,
							item.ConflictCopyPath,
							item.BaseText,
							item.NewText,
							item.RemoteText,
							i18n.T("本地版本 (Yours)"),
							i18n.T("云端版本 (Theirs)"),
							nil,
						)
						if item.RemoteETag != "" || item.RemoteSize > 0 || item.RemoteModUnix > 0 {
							a.mergeUI.remoteSize = item.RemoteSize
							a.mergeUI.remoteETag = item.RemoteETag
							a.mergeUI.remoteModUnix = item.RemoteModUnix
							a.mergeUI.hasRemoteMeta = true
						}
						gc.open = false
					}
				})
			} else if item.Status != merge.StatusDeleted {
				a.button("open-doc", i18n.T("打开"), sbtnSecondary, false).OnClick(func() {
					if sp := a.state.Get(item.SpaceID); sp != nil {
						gc.open = false
						a.openIn(sp, item.Path)
					}
				})
			}
		})

		if item.Collapsed {
			return
		}
		ui.Box().Style(s.Height(1), s.Background(dl.cardBorder))

		// Diff Table Body (fredrikalindh/ui style)
		ui.Column().Key("diff-table").Style(s.Padding(4, 0)).Children(func() {
			for bIdx, blk := range item.Diff.Blocks {
				if blk.IsSkip && !item.ExpandedSkips[bIdx] {
					blockIndex := bIdx
					skipRow := ui.Row().Key("skip-"+strconv.Itoa(bIdx)).Style(s.Height(30), s.Align(s.Center), s.Background(dl.skipBg), s.Cursor(s.CursorPointer)).Focusable().Role(ui.RoleButton).
						Label(fmt.Sprintf(i18n.T("展开隐藏的 %d 行"), blk.HiddenCount))
					skipRow.Style(s.Hover(s.Background(dl.skipHover)))
					skipRow.Children(func() {
						ui.Box().Style(s.Width(3), s.NoShrink(true))
						ui.Box().Style(s.Width(44), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Icon(iconChevronsUpDown).Style(s.FontSize(13), s.TextColor(dl.skipText))
						})
						ui.Textf(i18n.T("展开隐藏的 %d 行未改动内容"), blk.HiddenCount).
							Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(dl.skipText))
					})
					skipRow.OnClick(func() {
						item.ExpandedSkips[blockIndex] = true
						gc.revision++
						a.modelChanged()
					})
					continue
				}

				for lIdx, line := range blk.Lines {
					a.gitDiffLineRow(strconv.Itoa(bIdx)+"-"+strconv.Itoa(lIdx), line, item.Status, dl)
				}
			}
		})
	})
}

func (a *App) gitDiffLineRow(key string, line merge.DiffLine, fileStatus merge.FileStatus, dl gitDiffLook) {
	rowBg := s.Transparent
	barCol := s.Transparent
	sign := " "
	signCol := dl.lineNum
	numStr := strconv.Itoa(line.NewNum)

	switch line.Kind {
	case merge.LineInsert:
		barCol = dl.addBar
		if fileStatus != merge.StatusAdded {
			rowBg = dl.addRow
		}
		sign = "+"
		signCol = dl.addInk
	case merge.LineDelete:
		barCol = dl.delBar
		if fileStatus != merge.StatusDeleted {
			rowBg = dl.delRow
		}
		sign = "−"
		signCol = dl.delInk
		numStr = "–"
	}

	ui.Row().Key("dl-"+key).Style(s.MinHeight(22), s.Align(s.Stretch), s.Background(rowBg)).Children(func() {
		// 3px left accent border bar (fredrikalindh/ui td:first-child border-l-3)
		ui.Box().Style(s.Width(3), s.NoShrink(true), s.Background(barCol))
		// Tabular line number gutter
		ui.Box().Style(s.Width(44), s.NoShrink(true), s.Padding(2, 6), s.Align(s.End), s.Justify(s.Center)).Children(func() {
			ui.Text(numStr).Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(dl.lineNum), s.NoWrap(true))
		})
		// +/- indicator
		ui.Box().Style(s.Width(16), s.NoShrink(true), s.Padding(2, 0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(sign).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(signCol), s.NoWrap(true))
		})
		// Code / Markdown line with intra-line grapheme highlights (no strikethrough)
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Padding(2, 14, 2, 2), s.Align(s.Center)).Children(func() {
			if len(line.Spans) > 0 {
				wordBg := dl.addWord
				if line.Kind == merge.LineDelete {
					wordBg = dl.delWord
				}
				spans := make([]ui.Span, 0, len(line.Spans))
				for _, sp := range line.Spans {
					us := ui.Span{
						Text: sp.Text,
						Style: s.Of(s.Font("monospace"),
							s.TextColor(dl.codeText)),
					}
					if sp.Changed {
						us.Style = s.Of(us.Style, s.Background(wordBg))
						us.Style = s.Of(us.Style, s.Radius(3))
					}
					spans = append(spans, us)
				}
				ui.Spans(spans).Key("rt").Style(s.FontSize(12.5), s.Grow(1), s.MinWidth(0))
			} else {
				txt := line.Text
				if txt == "" {
					txt = " "
				}
				ui.Text(txt).Style(s.Font("monospace"), s.FontSize(12.5), s.TextColor(dl.codeText), s.Grow(1), s.MinWidth(0))
			}
		})
	})
}

func (a *App) commitInlineMergeLine() {
	ms := &a.mergeUI
	if ms.session == nil || ms.editingLine < 0 {
		ms.editingLine = -1
		return
	}
	target := ms.editingLine
	ms.editingLine = -1
	for i := range ms.session.Chunks {
		ch := &ms.session.Chunks[i]
		if target >= ch.CenterStart && target < ch.CenterEnd {
			relIdx := target - ch.CenterStart
			ch.ResultLines[relIdx] = ms.lineBuf
			if ch.Kind == merge.ChunkConflict {
				ch.LeftAccepted = true
			}
			ms.session.ResultLines[target] = ms.lineBuf
			break
		}
	}
}

func (a *App) stepMergeChunk(delta int) {
	ms := &a.mergeUI
	if ms.session == nil || len(ms.session.Chunks) == 0 {
		return
	}
	var actionable []int
	for i := range ms.session.Chunks {
		if ms.session.Chunks[i].Kind != merge.ChunkUnchanged {
			actionable = append(actionable, i)
		}
	}
	if len(actionable) == 0 {
		return
	}
	pos := 0
	for i, cIdx := range actionable {
		if cIdx == ms.focusChunk {
			pos = i
			break
		}
	}
	pos = (pos + delta + len(actionable)) % len(actionable)
	ms.focusChunk = actionable[pos]
	ch := ms.session.Chunks[ms.focusChunk]
	ms.scroll.SetY(max(0, float32(ch.CenterStart)*mergeRowH-66))
}

// mergeView renders the JetBrains IntelliJ IDEA-style 3-Way Merge modal:
// Left (Yours) | Bezier Gutter (» ×) | Center (Editable Result) | Bezier Gutter (« ×) | Right (Theirs).
func (a *App) mergeView() {
	c := ui.Current()
	ms := &a.mergeUI
	if !ms.open || ms.session == nil {
		if !ms.open && (ms.session != nil || ms.diskConflictDoc != nil || ms.rawResult != "") {
			old := ms.diskConflictDoc
			*ms = threeWayMergeState{}
			a.retireClosedDocuments(old)
		}
		return
	}

	a.spaceModal("three-way-merge", &ms.open, func(t *ui.Theme) {
		type display struct {
			revision   uint64
			mode, line int
		}
		ui.DynamicOn(func() display { a.watchModel(); return display{ms.revision, ms.editMode, ms.editingLine} }, func(display) {
			winW, winH := c.Size().Peek().Width, c.Size().Peek().Height
			sess := ms.session
			unresolved := sess.UnresolvedConflicts()
			pending := sess.PendingChanges()
			queuedTotal := 0
			if ms.diskConflictDoc == nil {
				queuedTotal = len(a.loadPersistedConflicts())
			}

			ml := ideaMergeColors(t, a.look)
			ui.Column().Key("merge-body").
				Style(s.Width(min(1180, winW-t.Space(12))), s.Height(min(700, winH-t.Space(12)))).Style(s.Gap(10)).Children(func() {
				// Top IDEA Merge Toolbar
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(30), s.Height(30)).Style(s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Background(t.Accent.Alpha(0.14))).Children(func() {
						ui.Icon(iconGitMerge).Style(s.FontSize(16), s.TextColor(t.Accent))
					})
					ui.Text(i18n.T("三栏合并 · ")+vault.Title(ms.rel)).Style(s.FontSize(16), s.FontWeight(600), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))

					if queuedTotal > 1 {
						ui.Box().Style(s.Padding(3, 8), s.Radius(6), s.Background(t.Accent.Alpha(0.14))).Children(func() {
							ui.Textf(i18n.T("待合并 %d 篇"), queuedTotal).
								Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(t.Accent), s.NoWrap(true))
						})
					}

					if unresolved > 0 {
						ui.Box().Style(s.Padding(3, 9), s.Radius(6), s.Background(ml.conflictRow)).Children(func() {
							ui.Textf(i18n.T("剩余 %d 处冲突"), unresolved).
								Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(ml.conflictInk), s.NoWrap(true))
						})
					} else {
						ui.Box().Style(s.Padding(3, 9), s.Radius(6), s.Background(ml.insRow)).Children(func() {
							ui.Text(i18n.T("✓ 所有冲突已解决")).
								Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(ml.insInk), s.NoWrap(true))
						})
					}

					iconButton("prev-chunk", iconArrowUp, i18n.T("上一处差异"), i18n.T("跳转到上一处冲突或变更"), false).Style(s.Width(28), s.Height(28)).OnClick(func() {
						a.stepMergeChunk(-1)
					})
					iconButton("next-chunk", iconArrowDown, i18n.T("下一处差异"), i18n.T("跳转到下一处冲突或变更"), false).Style(s.Width(28), s.Height(28)).OnClick(func() {
						a.stepMergeChunk(1)
					})

					ui.Spacer()

					if ms.editMode == 0 {
						a.button("auto-non-conflict", i18n.T("自动合并非冲突项"), sbtnSecondary, pending == 0).OnClick(func() {
							sess.ApplyNonConflicting()
							ms.revision++
							a.modelChanged()
							ms.rawResult = sess.ResultText()
						})
						a.button("accept-all-left", i18n.T("全部采用本地"), sbtnSecondary, false).OnClick(func() {
							sess.AcceptAllLeft()
							ms.revision++
							a.modelChanged()
							ms.rawResult = sess.ResultText()
						})
						a.button("accept-all-right", i18n.T("全部采用云端"), sbtnSecondary, false).OnClick(func() {
							sess.AcceptAllRight()
							ms.revision++
							a.modelChanged()
							ms.rawResult = sess.ResultText()
						})
					}

					mode := ui.NewSignal(ms.editMode)
					ui.Segmented(mode, i18n.T("三栏对比"), i18n.T("自由编辑结果")).Key("merge-mode").Label(i18n.T("合并视图模式")).OnChange(func() {
						ms.editMode = mode.Peek()
						if ms.editMode == 1 {
							if ms.editingLine >= 0 {
								a.commitInlineMergeLine()
							}
							ms.rawResult = sess.ResultText()
						}
						a.modelChanged()
					})
				})

				ui.DynamicOn(func() int { a.watchModel(); return ms.editMode }, func(mode int) {
					if mode == 1 {
						ui.Column().Key("merge-raw-editor").Style(s.Grow(1), s.MinHeight(0), s.Radius(10), s.BorderWidth(1), s.BorderColor(ml.border), s.Background(ml.centerBg), s.Padding(10)).Children(func() {
							a.textArea(&ms.rawResult).Style(s.Font("monospace"), s.FontSize(13), s.Grow(1)).Label(i18n.T("合并结果全文编辑"))
						})
					} else {
						a.mergeThreePanesView(ml)
					}
				})
				// Footer Bar
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(i18n.T("点击中间连接带上的 » / « 采纳对应修改（冲突处连续点两侧可同时保留两段）；单击中间任意行可直接微调文字。")).
						Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					a.button("cancel-merge", i18n.T("取消"), sbtnSecondary, false).OnClick(func() {
						ms.open = false
					})
					a.button("apply-merge", i18n.T("完成合并并保存"), sbtnPrimary, false).OnClick(func() {
						a.commitThreeWayMerge()
					})
				})
			})
		})
	})
}

func chunkPalette(ch *merge.Chunk, ml mergeLook) (rowBg, wordBg, ribbonFill, stroke s.Color) {
	switch ch.VisualTag() {
	case merge.TagConflict:
		return ml.conflictRow, ml.conflictWord, ml.conflictRibbon, ml.conflictStroke
	case merge.TagInsert:
		return ml.insRow, ml.insWord, ml.insRibbon, ml.insStroke
	case merge.TagDelete:
		return ml.delRow, ml.modWord, ml.delRibbon, ml.delStroke
	case merge.TagModify:
		if ch.Kind == merge.ChunkConflict && ch.Resolved() {
			return ml.insRow, ml.insWord, ml.insRibbon, ml.insStroke
		}
		return ml.modRow, ml.modWord, ml.modRibbon, ml.modStroke
	default:
		return s.Transparent, s.Transparent, s.Transparent, s.Transparent
	}
}

func paintPaneChunks(pt *ui.Painter, r ui.Rect, chunks []merge.Chunk, which int, ml mergeLook) {
	for i := range chunks {
		ch := &chunks[i]
		if ch.Kind == merge.ChunkUnchanged {
			continue
		}
		rowBg, _, _, stroke := chunkPalette(ch, ml)
		var sLine, eLine int
		switch which {
		case 0:
			sLine, eLine = ch.LeftStart, ch.LeftEnd
		case 1:
			sLine, eLine = ch.CenterStart, ch.CenterEnd
		case 2:
			sLine, eLine = ch.RightStart, ch.RightEnd
		}
		y0 := r.Y + float32(sLine)*mergeRowH
		y1 := r.Y + float32(eLine)*mergeRowH
		if eLine > sLine {
			pt.Fill(ui.Rect{X: r.X, Y: y0, W: r.W, H: y1 - y0}, rowBg, 0)
			pt.Fill(ui.Rect{X: r.X, Y: y0, W: r.W, H: 1}, stroke.Alpha(0.35), 0)
			pt.Fill(ui.Rect{X: r.X, Y: y1 - 1, W: r.W, H: 1}, stroke.Alpha(0.35), 0)
		} else {
			// Empty insertion anchor line (2px bar as in IDEA).
			pt.Fill(ui.Rect{X: r.X, Y: max(r.Y, y0-1), W: r.W, H: 2}, stroke, 0)
		}
	}
}

func paintBezierRibbon(pt *ui.Painter, x0, ly0, ly1, x1, ry0, ry1 float32, fill, stroke s.Color) {
	xm := (x0 + x1) * 0.5
	if ly1-ly0 < 2 {
		ly1 = ly0 + 2
	}
	if ry1-ry0 < 2 {
		ry1 = ry0 + 2
	}
	ribbon := &ui.Path{}
	ribbon.MoveTo(x0, ly0)
	ribbon.CubeTo(xm, ly0, xm, ry0, x1, ry0)
	ribbon.LineTo(x1, ry1)
	ribbon.CubeTo(xm, ry1, xm, ly1, x0, ly1)
	ribbon.Close()
	pt.FillPath(ribbon, fill)

	topEdge := &ui.Path{}
	topEdge.MoveTo(x0, ly0)
	topEdge.CubeTo(xm, ly0, xm, ry0, x1, ry0)
	pt.StrokePath(topEdge, 1, stroke)

	botEdge := &ui.Path{}
	botEdge.MoveTo(x0, ly1)
	botEdge.CubeTo(xm, ly1, xm, ry1, x1, ry1)
	pt.StrokePath(botEdge, 1, stroke)
}

func (a *App) mergeThreePanesView(ml mergeLook) {
	c := ui.Current()
	ms := &a.mergeUI
	sess := ms.session
	t := c.Theme()

	winH := c.Size().Peek().Height

	maxLines := max(len(sess.LeftLines), max(len(sess.ResultLines), len(sess.RightLines)))
	modalH := min(700, winH-t.Space(12))
	viewportMinH := max(float32(380), modalH-118)
	contentH := max(float32(maxLines)*mergeRowH+28, viewportMinH)

	ui.Column().Key("merge-3pane-frame").Style(s.Grow(1), s.MinHeight(0), s.Radius(10), s.BorderWidth(1), s.BorderColor(ml.border), s.Overflow(s.Clip)).Children(func() {
		// Column Titles Header
		ui.Row().Key("merge-col-headers").Style(s.Height(30), s.NoShrink(true), s.Background(ml.headerBg), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 12, 0, 12)).Children(func() {
				ui.Text(ms.leftTitle).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(ml.muted), s.SingleLine(true))
			})
			ui.Box().Style(s.Width(50), s.NoShrink(true), s.Height(30), s.Background(ml.gutterBg), s.BorderColor(ml.border)).Style(s.BorderWidth(0, 1))
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 12, 0, 12)).Children(func() {
				ui.Text(i18n.T("合并结果 (Result · 单击行可微调)")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.SingleLine(true))
			})
			ui.Box().Style(s.Width(50), s.NoShrink(true), s.Height(30), s.Background(ml.gutterBg), s.BorderColor(ml.border)).Style(s.BorderWidth(0, 1))
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 12, 0, 12)).Children(func() {
				ui.Text(ms.rightTitle).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(ml.muted), s.SingleLine(true))
			})
		})
		ui.Box().Style(s.Height(1), s.Background(ml.border))

		// Synchronized 3-pane + 2 Bezier-gutter scroll body
		ui.ScrollView().Key("merge-panes-scroll").Style(s.Grow(1), s.MinHeight(0)).TrackScroll(ms.scroll.Track()).Children(func() {
			ui.Row().Key("merge-panes-row").Style(s.Height(contentH), s.Align(s.Stretch)).Children(func() {
				// 1. LEFT PANE (Yours)
				leftCol := ui.Column().Key("pane-left").Style(s.Grow(1), s.MinWidth(0), s.Background(ml.paneBg), s.Overflow(s.Clip))
				leftCol.Draw(func(pt *ui.Painter, r ui.Rect) {
					paintPaneChunks(pt, r, sess.Chunks, 0, ml)
				})
				leftCol.Children(func() {
					a.renderReadOnlyMergeLines("L", sess.Chunks, true, ml)
				})

				// 2. LEFT BEZIER GUTTER (Left -> Center)
				leftGut := ui.Box().Key("gutter-left").Style(s.Width(50), s.NoShrink(true), s.Background(ml.gutterBg), s.BorderColor(ml.border)).Style(s.BorderWidth(0, 1))
				leftGut.Draw(func(pt *ui.Painter, r ui.Rect) {
					for i := range sess.Chunks {
						ch := &sess.Chunks[i]
						if ch.Kind == merge.ChunkUnchanged || ch.Kind == merge.ChunkRightOnly {
							continue
						}
						_, _, ribFill, stroke := chunkPalette(ch, ml)
						ly0 := r.Y + float32(ch.LeftStart)*mergeRowH
						ly1 := r.Y + float32(ch.LeftEnd)*mergeRowH
						cy0 := r.Y + float32(ch.CenterStart)*mergeRowH
						cy1 := r.Y + float32(ch.CenterEnd)*mergeRowH
						paintBezierRibbon(pt, r.X, ly0, ly1, r.X+r.W, cy0, cy1, ribFill, stroke)
					}
				})
				leftGut.Children(func() {
					for i := range sess.Chunks {
						ch := sess.Chunks[i]
						if !ch.LeftActionable() {
							continue
						}
						chunkIdx := i
						yTop := float32(ch.LeftStart) * mergeRowH
						ui.Row().Key("lg-act-"+strconv.Itoa(chunkIdx)).Style(s.Position(s.Absolute), s.Left(3), s.Top(yTop+1), s.Gap(2)).Children(func() {
							mergeGutterIconBtn("ignore-l-"+strconv.Itoa(chunkIdx), iconX, i18n.T("忽略左侧修改"), ml).OnClick(func() {
								sess.IgnoreLeft(chunkIdx)
								ms.revision++
								a.modelChanged()
							})
							tip := i18n.T("采纳左侧修改")
							if ch.Kind == merge.ChunkConflict && ch.RightAccepted {
								tip = i18n.T("同时保留左侧修改")
							}
							mergeGutterIconBtn("accept-l-"+strconv.Itoa(chunkIdx), iconChevronsRight, tip, ml).OnClick(func() {
								sess.AcceptLeft(chunkIdx)
								ms.revision++
								a.modelChanged()
							})
						})
					}
				})

				// 3. CENTER PANE (Editable Result)
				centerCol := ui.Column().Key("pane-center").Style(s.Grow(1), s.MinWidth(0), s.Background(ml.centerBg), s.Overflow(s.Clip))
				centerCol.Draw(func(pt *ui.Painter, r ui.Rect) {
					paintPaneChunks(pt, r, sess.Chunks, 1, ml)
				})
				centerCol.Children(func() {
					a.renderCenterResultLines(sess.ResultLines, ml)
				})

				// 4. RIGHT BEZIER GUTTER (Center <- Right)
				rightGut := ui.Box().Key("gutter-right").Style(s.Width(50), s.NoShrink(true), s.Background(ml.gutterBg), s.BorderColor(ml.border)).Style(s.BorderWidth(0, 1))
				rightGut.Draw(func(pt *ui.Painter, r ui.Rect) {
					for i := range sess.Chunks {
						ch := &sess.Chunks[i]
						if ch.Kind == merge.ChunkUnchanged || ch.Kind == merge.ChunkLeftOnly {
							continue
						}
						_, _, ribFill, stroke := chunkPalette(ch, ml)
						cy0 := r.Y + float32(ch.CenterStart)*mergeRowH
						cy1 := r.Y + float32(ch.CenterEnd)*mergeRowH
						ry0 := r.Y + float32(ch.RightStart)*mergeRowH
						ry1 := r.Y + float32(ch.RightEnd)*mergeRowH
						paintBezierRibbon(pt, r.X, cy0, cy1, r.X+r.W, ry0, ry1, ribFill, stroke)
					}
				})
				rightGut.Children(func() {
					for i := range sess.Chunks {
						ch := sess.Chunks[i]
						if !ch.RightActionable() {
							continue
						}
						chunkIdx := i
						yTop := float32(ch.RightStart) * mergeRowH
						ui.Row().Key("rg-act-"+strconv.Itoa(chunkIdx)).Style(s.Position(s.Absolute), s.Left(3), s.Top(yTop+1), s.Gap(2)).Children(func() {
							tip := i18n.T("采纳右侧修改")
							if ch.Kind == merge.ChunkConflict && ch.LeftAccepted {
								tip = i18n.T("追加右侧修改（保留双方）")
							}
							mergeGutterIconBtn("accept-r-"+strconv.Itoa(chunkIdx), iconChevronsLeft, tip, ml).OnClick(func() {
								sess.AcceptRight(chunkIdx)
								ms.revision++
								a.modelChanged()
							})
							mergeGutterIconBtn("ignore-r-"+strconv.Itoa(chunkIdx), iconX, i18n.T("忽略右侧修改"), ml).OnClick(func() {
								sess.IgnoreRight(chunkIdx)
								ms.revision++
								a.modelChanged()
							})
						})
					}
				})

				// 5. RIGHT PANE (Theirs)
				rightCol := ui.Column().Key("pane-right").Style(s.Grow(1), s.MinWidth(0), s.Background(ml.paneBg), s.Overflow(s.Clip))
				rightCol.Draw(func(pt *ui.Painter, r ui.Rect) {
					paintPaneChunks(pt, r, sess.Chunks, 2, ml)
				})
				rightCol.Children(func() {
					a.renderReadOnlyMergeLines("R", sess.Chunks, false, ml)
				})
			})
		})
	})
}

func mergeGutterIconBtn(key string, icon *ui.SVG, label string, ml mergeLook) ui.Element {
	b := ui.Box().Key(key).Style(s.Width(21), s.Height(20)).Style(s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Background(ml.actionBg), s.BorderWidth(0.5), s.BorderColor(ml.border), s.Cursor(s.CursorPointer)).Focusable().Role(ui.RoleButton).Label(label).Tooltip(label)
	b.Style(s.Hover(s.Background(ml.actionHover)))
	b.Children(func() {
		ui.Icon(icon).Style(s.FontSize(12), s.TextColor(ml.actionInk))
	})
	return b
}

func (a *App) renderReadOnlyMergeLines(prefix string, chunks []merge.Chunk, isLeft bool, ml mergeLook) {
	lineNum := 0
	for cIdx := range chunks {
		ch := &chunks[cIdx]
		lines := ch.RightLines
		spansSlice := ch.RightSpans
		if isLeft {
			lines = ch.LeftLines
			spansSlice = ch.LeftSpans
		}
		_, wordBg, _, _ := chunkPalette(ch, ml)

		for k, text := range lines {
			lineNum++
			ln := lineNum
			var spans []ui.Span
			if k < len(spansSlice) && len(spansSlice[k]) > 0 {
				spans = make([]ui.Span, 0, len(spansSlice[k]))
				for _, sp := range spansSlice[k] {
					us := ui.Span{
						Text: sp.Text,
						Style: s.Of(s.Font("monospace"),
							s.TextColor(ml.text)),
					}
					if sp.Changed && wordBg.A > 0 {
						us.Style = s.Of(us.Style, s.Background(wordBg))
						us.Style = s.Of(us.Style, s.Radius(3))
					}
					spans = append(spans, us)
				}
			}
			ui.Row().Key(prefix+"-"+strconv.Itoa(ln)).Style(s.Height(mergeRowH), s.NoShrink(true), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(34), s.NoShrink(true), s.PaddingEnd(6), s.Align(s.End)).Children(func() {
					ui.Text(strconv.Itoa(ln)).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(ml.lineNum), s.NoWrap(true))
				})
				if len(spans) > 0 {
					ui.Spans(spans).Key("rt").Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.PaddingEnd(8))
				} else {
					disp := text
					if disp == "" {
						disp = " "
					}
					ui.Text(disp).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(ml.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.PaddingEnd(8))
				}
			})
		}
	}
}

func (a *App) renderCenterResultLines(lines []string, ml mergeLook) {
	c := ui.Current()
	ms := &a.mergeUI
	t := c.Theme()

	for idx, text := range lines {
		lineIndex := idx
		ln := idx + 1
		if ms.editingLine == lineIndex {
			ui.Row().Key("C-edit-"+strconv.Itoa(ln)).Style(s.Height(mergeRowH), s.NoShrink(true), s.Align(s.Center), s.Background(s.Palette.Accent.Alpha(0.08))).Children(func() {
				ui.Box().Style(s.Width(34), s.NoShrink(true), s.PaddingEnd(6), s.Align(s.End)).Children(func() {
					ui.Text(strconv.Itoa(ln)).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent), s.NoWrap(true))
				})
				in := a.textInput(&ms.lineBuf)
				in.Style(s.Font("monospace"), s.FontSize(12), s.Height(20), s.Padding(0, 4), s.Grow(1), s.MinWidth(0)).AutoFocus().Label(fmt.Sprintf(i18n.T("编辑第 %d 行"), ln))
				in.OnSubmit(func() {
					a.commitInlineMergeLine()
				})
			})
			continue
		}

		row := ui.Row().Key("C-"+strconv.Itoa(ln)).Style(s.Height(mergeRowH), s.NoShrink(true), s.Align(s.Center), s.Cursor(s.CursorText))
		row.Style(s.Hover(s.Background(hoverFill(t))))
		row.Children(func() {
			ui.Box().Style(s.Width(34), s.NoShrink(true), s.PaddingEnd(6), s.Align(s.End)).Children(func() {
				ui.Text(strconv.Itoa(ln)).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(ml.lineNum), s.NoWrap(true))
			})
			disp := text
			if disp == "" {
				disp = " "
			}
			ui.Text(disp).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(ml.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.PaddingEnd(8))
		})
		row.OnClick(func() {
			if ms.editingLine >= 0 {
				a.commitInlineMergeLine()
			}
			ms.editingLine = lineIndex
			ms.lineBuf = strings.Clone(text)
		})
	}
}

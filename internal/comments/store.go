package comments

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

const (
	maxIdempotency = 64
	defaultListLim = 50
	maxListLimit   = 200
)

// SidecarPath returns the deterministic sidecar JSON path for a Space-relative document.
func SidecarPath(spaceRoot, relPath string) string {
	norm := NormalizeRelPath(relPath)
	sum := sha256.Sum256([]byte(norm))
	name := hex.EncodeToString(sum[:16]) + ".json"
	return filepath.Join(spaceRoot, Dir, name)
}

// Load reads the sidecar file for relPath. If no sidecar exists, it returns a
// fresh empty DocumentComments without error. If the JSON is corrupt, it preserves
// a deduplicated .corrupt backup and returns ErrCorruptSidecar.
func Load(spaceRoot, relPath string) (*DocumentComments, error) {
	p := SidecarPath(spaceRoot, relPath)
	return loadFromPath(p, NormalizeRelPath(relPath))
}

func loadFromPath(sidecarPath, normRel string) (*DocumentComments, error) {
	raw, err := os.ReadFile(sidecarPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &DocumentComments{
				SchemaVersion: SchemaVersion,
				RelPath:       normRel,
			}, nil
		}
		return nil, err
	}
	var dc DocumentComments
	if err := json.Unmarshal(raw, &dc); err != nil {
		writeCorruptBackupOnce(sidecarPath, raw)
		return nil, fmt.Errorf("%w: %v", ErrCorruptSidecar, err)
	}
	if err := validateSchema(dc.SchemaVersion); err != nil {
		return nil, err
	}
	if dc.SchemaVersion == 0 {
		dc.SchemaVersion = SchemaVersion
	}
	if dc.RelPath == "" {
		dc.RelPath = normRel
	}
	return &dc, nil
}

func validateSchema(version int) error {
	if version != 0 && version != SchemaVersion {
		return fmt.Errorf("%w: %d", ErrUnsupportedSchema, version)
	}
	return nil
}

func writeCorruptBackupOnce(sidecarPath string, raw []byte) {
	sum := sha256.Sum256(raw)
	tag := hex.EncodeToString(sum[:6])
	backup := fmt.Sprintf("%s.corrupt.%s", sidecarPath, tag)
	if existing, err := os.ReadFile(backup); err == nil && bytes.Equal(existing, raw) {
		return
	}
	_ = fsutil.WriteFileAtomic(backup, raw, 0o644)
}

// UpdateOptions configures atomic optimistic-concurrency and idempotency checks.
type UpdateOptions struct {
	ExpectedRev    *uint64
	IdempotencyKey string
}

// Update performs an OS-locked, atomic read-check-modify-write on the sidecar for
// relPath. When mutate returns no error and madeChanges is true (default),
// CommentsRevision is incremented and persisted.
func Update(spaceRoot, relPath string, expectedRev uint64, mutate func(*DocumentComments) error) (*DocumentComments, error) {
	var expPtr *uint64
	if expectedRev > 0 {
		v := expectedRev
		expPtr = &v
	}
	return UpdateWithOptions(spaceRoot, relPath, UpdateOptions{ExpectedRev: expPtr}, func(dc *DocumentComments) (bool, error) {
		return true, mutate(dc)
	})
}

// UpdateWithOptions is the full-featured locked sidecar update supporting
// optional ExpectedRev (distinguishing nil from 0) and non-mutating idempotent
// replays (returning changed=false without incrementing revision).
func UpdateWithOptions(spaceRoot, relPath string, opts UpdateOptions, mutate func(*DocumentComments) (changed bool, err error)) (*DocumentComments, error) {
	norm := NormalizeRelPath(relPath)
	p := SidecarPath(spaceRoot, norm)
	unlock, err := acquireFileLock(p + ".lock")
	if err != nil {
		return nil, err
	}
	defer unlock()

	dc, err := loadFromPath(p, norm)
	if err != nil {
		return nil, err
	}
	if opts.ExpectedRev != nil && dc.CommentsRevision != *opts.ExpectedRev {
		return nil, fmt.Errorf("%w: expected %d, got %d", ErrRevisionConflict, *opts.ExpectedRev, dc.CommentsRevision)
	}
	changed, err := mutate(dc)
	if err != nil {
		return nil, err
	}
	if !changed {
		return dc, nil
	}
	dc.SchemaVersion = SchemaVersion
	dc.RelPath = norm
	dc.CommentsRevision++

	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	encoded, err := json.MarshalIndent(dc, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := fsutil.WriteFileAtomic(p, append(encoded, '\n'), 0o644); err != nil {
		return nil, err
	}
	return dc, nil
}

// UpdateIdempotent checks idempotencyKey BEFORE enforcing ExpectedRev so a retried
// request whose first attempt already succeeded never fails with ErrRevisionConflict.
// When op/fingerprint are provided, reusing a key with different parameters returns
// ErrIdempotencyMismatch.
func UpdateIdempotent(spaceRoot, relPath string, expectedRev *uint64, idempotencyKey string, onReplay func(*DocumentComments, string) (bool, error), mutate func(*DocumentComments) error) (*DocumentComments, error) {
	return UpdateIdempotentTyped(spaceRoot, relPath, expectedRev, idempotencyKey, "", "", onReplay, mutate)
}

// UpdateIdempotentTyped checks idempotencyKey + op + request fingerprint before ExpectedRev.
func UpdateIdempotentTyped(spaceRoot, relPath string, expectedRev *uint64, idempotencyKey, op, fingerprint string, onReplay func(*DocumentComments, string) (bool, error), mutate func(*DocumentComments) error) (*DocumentComments, error) {
	norm := NormalizeRelPath(relPath)
	p := SidecarPath(spaceRoot, norm)
	unlock, err := acquireFileLock(p + ".lock")
	if err != nil {
		return nil, err
	}
	defer unlock()

	dc, err := loadFromPath(p, norm)
	if err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		if rec, ok := dc.IdempotencyRecords[idempotencyKey]; ok {
			if (op != "" && rec.Op != "" && rec.Op != op) || (fingerprint != "" && rec.Fingerprint != "" && rec.Fingerprint != fingerprint) {
				return nil, fmt.Errorf("%w: key %q", ErrIdempotencyMismatch, idempotencyKey)
			}
			if onReplay != nil {
				if handled, rErr := onReplay(dc, rec.ResultID); rErr != nil {
					return nil, rErr
				} else if handled {
					return dc, nil
				}
			}
		} else if existingID, ok := dc.IdempotencyKeys[idempotencyKey]; ok && onReplay != nil {
			if handled, rErr := onReplay(dc, existingID); rErr != nil {
				return nil, rErr
			} else if handled {
				return dc, nil
			}
		}
	}
	if expectedRev != nil && dc.CommentsRevision != *expectedRev {
		return nil, fmt.Errorf("%w: expected %d, got %d", ErrRevisionConflict, *expectedRev, dc.CommentsRevision)
	}
	if err := mutate(dc); err != nil {
		return nil, err
	}
	dc.SchemaVersion = SchemaVersion
	dc.RelPath = norm
	dc.CommentsRevision++

	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	encoded, err := json.MarshalIndent(dc, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := fsutil.WriteFileAtomic(p, append(encoded, '\n'), 0o644); err != nil {
		return nil, err
	}
	return dc, nil
}

// RecordIdempotency stores a request key -> result ID mapping, bounded to maxIdempotency entries.
func RecordIdempotency(dc *DocumentComments, key, resultID string) {
	RecordIdempotencyTyped(dc, key, "", "", resultID)
}

// RecordIdempotencyTyped stores a request key -> op/fingerprint/result ID mapping.
func RecordIdempotencyTyped(dc *DocumentComments, key, op, fingerprint, resultID string) {
	if key == "" {
		return
	}
	if dc.IdempotencyKeys == nil {
		dc.IdempotencyKeys = make(map[string]string)
	}
	if dc.IdempotencyRecords == nil {
		dc.IdempotencyRecords = make(map[string]IdempotencyRecord)
	}
	if len(dc.IdempotencyKeys) >= maxIdempotency {
		for k := range dc.IdempotencyKeys {
			delete(dc.IdempotencyKeys, k)
			delete(dc.IdempotencyRecords, k)
			if len(dc.IdempotencyKeys) < maxIdempotency {
				break
			}
		}
	}
	dc.IdempotencyKeys[key] = resultID
	dc.IdempotencyRecords[key] = IdempotencyRecord{Op: op, Fingerprint: fingerprint, ResultID: resultID}
}

// RenameDoc idempotently moves the sidecar from oldRel to newRel.
// If the source sidecar does not exist (e.g. repeated rename notifications),
// it returns nil without touching any already-migrated destination sidecar.
func RenameDoc(srcSpaceRoot, oldRel, dstSpaceRoot, newRel string) error {
	_, err := TransferDoc(srcSpaceRoot, oldRel, dstSpaceRoot, newRel, false)
	return err
}

// TransferDoc publishes one moved sidecar without changing thread, reply or
// request IDs. Cross-device moves keep the original until the body is trashed.
// The result reports whether a destination was created for rollback.
func TransferDoc(srcSpaceRoot, oldRel, dstSpaceRoot, newRel string, keepSource bool) (bool, error) {
	oldNorm := NormalizeRelPath(oldRel)
	newNorm := NormalizeRelPath(newRel)
	srcPath := SidecarPath(srcSpaceRoot, oldNorm)
	dstPath := SidecarPath(dstSpaceRoot, newNorm)
	if srcPath == dstPath {
		return false, nil
	}
	if _, err := os.Stat(srcPath); os.IsNotExist(err) {
		return false, nil
	}

	firstLock, secondLock := srcPath+".lock", dstPath+".lock"
	if secondLock < firstLock {
		firstLock, secondLock = secondLock, firstLock
	}
	u1, err := acquireFileLock(firstLock)
	if err != nil {
		return false, err
	}
	defer u1()
	u2, err := acquireFileLock(secondLock)
	if err != nil {
		return false, err
	}
	defer u2()

	if _, err := os.Stat(srcPath); os.IsNotExist(err) {
		return false, nil
	}
	dc, err := loadFromPath(srcPath, oldNorm)
	if err != nil {
		return false, err
	}
	if _, statErr := os.Lstat(dstPath); statErr == nil {
		return false, fmt.Errorf("comments: destination %s already has a sidecar: %w", newNorm, os.ErrExist)
	} else if !os.IsNotExist(statErr) {
		return false, statErr
	}
	dc.RelPath = newNorm
	dc.CommentsRevision++
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return false, err
	}
	encoded, err := json.MarshalIndent(dc, "", "  ")
	if err != nil {
		return false, err
	}
	if err := fsutil.WriteFileAtomic(dstPath, append(encoded, '\n'), 0o644); err != nil {
		return false, err
	}
	if !keepSource {
		if err := os.Remove(srcPath); err != nil && !os.IsNotExist(err) {
			return false, errors.Join(err, os.Remove(dstPath))
		}
	}
	return true, nil
}

// MoveDir migrates all sidecars whose RelPath falls under oldDir to newDir.
func MoveDir(srcSpaceRoot, oldDir, dstSpaceRoot, newDir string) error {
	oldPrefix := strings.TrimSuffix(NormalizeRelPath(oldDir), "/")
	newPrefix := strings.TrimSuffix(NormalizeRelPath(newDir), "/")
	if oldPrefix == "" || (srcSpaceRoot == dstSpaceRoot && oldPrefix == newPrefix) {
		return nil
	}
	dir := filepath.Join(srcSpaceRoot, Dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var pairs [][2]string
	for _, ent := range entries {
		if ent.IsDir() || filepath.Ext(ent.Name()) != ".json" {
			continue
		}
		dc, loadErr := loadFromPath(filepath.Join(dir, ent.Name()), "")
		if loadErr != nil || dc.RelPath == "" {
			continue
		}
		rel := NormalizeRelPath(dc.RelPath)
		if rel == oldPrefix || strings.HasPrefix(rel, oldPrefix+"/") {
			suffix := strings.TrimPrefix(rel, oldPrefix)
			dstRel := newPrefix + suffix
			pairs = append(pairs, [2]string{rel, dstRel})
		}
	}
	for _, pair := range pairs {
		if err := RenameDoc(srcSpaceRoot, pair[0], dstSpaceRoot, pair[1]); err != nil {
			return err
		}
	}
	return nil
}

// CopyDoc duplicates comments from srcRel to dstRel with fresh Thread and Reply IDs.
func CopyDoc(srcSpaceRoot, srcRel, dstSpaceRoot, dstRel string) error {
	srcNorm := NormalizeRelPath(srcRel)
	dstNorm := NormalizeRelPath(dstRel)
	srcPath := SidecarPath(srcSpaceRoot, srcNorm)
	if _, err := os.Stat(srcPath); os.IsNotExist(err) {
		return nil
	}
	dc, err := Load(srcSpaceRoot, srcNorm)
	if err != nil {
		return err
	}
	if len(dc.Threads) == 0 {
		return nil
	}
	_, err = Update(dstSpaceRoot, dstNorm, 0, func(dst *DocumentComments) error {
		dst.BaseDocumentDigest = dc.BaseDocumentDigest
		dst.Threads = make([]Thread, len(dc.Threads))
		for i, th := range dc.Threads {
			cp := th.Clone()
			cp.ID = NewID()
			for j := range cp.Replies {
				cp.Replies[j].ID = NewID()
			}
			dst.Threads[i] = cp
		}
		return nil
	})
	return err
}

// CopyDir duplicates all sidecars under oldDir to newDir with fresh IDs.
func CopyDir(srcSpaceRoot, oldDir, dstSpaceRoot, newDir string) error {
	oldPrefix := strings.TrimSuffix(NormalizeRelPath(oldDir), "/")
	newPrefix := strings.TrimSuffix(NormalizeRelPath(newDir), "/")
	if oldPrefix == "" || (srcSpaceRoot == dstSpaceRoot && oldPrefix == newPrefix) {
		return nil
	}
	dir := filepath.Join(srcSpaceRoot, Dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, ent := range entries {
		if ent.IsDir() || filepath.Ext(ent.Name()) != ".json" {
			continue
		}
		dc, loadErr := loadFromPath(filepath.Join(dir, ent.Name()), "")
		if loadErr != nil || dc.RelPath == "" {
			continue
		}
		rel := NormalizeRelPath(dc.RelPath)
		if rel == oldPrefix || strings.HasPrefix(rel, oldPrefix+"/") {
			suffix := strings.TrimPrefix(rel, oldPrefix)
			dstRel := newPrefix + suffix
			if err := CopyDoc(srcSpaceRoot, rel, dstSpaceRoot, dstRel); err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteDoc removes the sidecar for relPath.
func DeleteDoc(spaceRoot, relPath string) error {
	p := SidecarPath(spaceRoot, relPath)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return nil
	}
	unlock, err := acquireFileLock(p + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// DeleteDocOrDir removes the sidecar for relPath or all sidecars under relPath/.
func DeleteDocOrDir(spaceRoot, relPath string) error {
	norm := strings.TrimSuffix(NormalizeRelPath(relPath), "/")
	if err := DeleteDoc(spaceRoot, norm); err != nil {
		return err
	}
	dir := filepath.Join(spaceRoot, Dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, ent := range entries {
		if ent.IsDir() || filepath.Ext(ent.Name()) != ".json" {
			continue
		}
		dc, loadErr := loadFromPath(filepath.Join(dir, ent.Name()), "")
		if loadErr != nil || dc.RelPath == "" {
			continue
		}
		rel := NormalizeRelPath(dc.RelPath)
		if strings.HasPrefix(rel, norm+"/") {
			if err := DeleteDoc(spaceRoot, rel); err != nil {
				return err
			}
		}
	}
	return nil
}

type trashArchive struct {
	OrigRel   string             `json:"origRel,omitempty"`
	TargetRel string             `json:"targetRel,omitempty"`
	Items     []DocumentComments `json:"items"`
}

// BackupTrash copies the sidecar(s) for relPath (single doc or folder subtree)
// into a trash archive WITHOUT removing the source sidecar(s).
func BackupTrash(spaceRoot, relPath, archiveID string) error {
	norm := strings.TrimSuffix(NormalizeRelPath(relPath), "/")
	var items []DocumentComments

	srcPath := SidecarPath(spaceRoot, norm)
	if _, err := os.Stat(srcPath); err == nil {
		dc, loadErr := loadFromPath(srcPath, norm)
		if loadErr != nil {
			return loadErr
		}
		if len(dc.Threads) > 0 || len(dc.IdempotencyKeys) > 0 {
			items = append(items, *dc)
		}
	}

	dir := filepath.Join(spaceRoot, Dir)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || filepath.Ext(ent.Name()) != ".json" {
				continue
			}
			dc, loadErr := loadFromPath(filepath.Join(dir, ent.Name()), "")
			if loadErr != nil || dc.RelPath == "" {
				continue
			}
			rel := NormalizeRelPath(dc.RelPath)
			if strings.HasPrefix(rel, norm+"/") && (len(dc.Threads) > 0 || len(dc.IdempotencyKeys) > 0) {
				items = append(items, *dc)
			}
		}
	}

	if len(items) == 0 {
		return nil
	}
	archivePath := filepath.Join(spaceRoot, Dir, "trash", archiveID+".json")
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(trashArchive{Items: items}, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(archivePath, append(encoded, '\n'), 0o644)
}

// ArchiveMissing detaches a confirmed external deletion from its reusable
// path. Keep the original bytes, even for an unsupported schema.
func ArchiveMissing(spaceRoot, rel string) error {
	p := SidecarPath(spaceRoot, rel)
	if _, err := os.Lstat(p); os.IsNotExist(err) {
		return nil
	}
	unlock, err := acquireFileLock(p + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	raw, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	dir := filepath.Join(spaceRoot, Dir, "trash")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, NewID()+".json")
	if err := fsutil.WriteFileAtomic(dst, raw, 0o600); err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		return errors.Join(err, os.Remove(dst))
	}
	return nil
}

// DiscardTrashBackup removes a companion archive along with its bin entry.
func DiscardTrashBackup(spaceRoot, archiveID string) error {
	if archiveID == "" {
		return nil
	}
	if !filepath.IsLocal(archiveID) || filepath.Base(archiveID) != archiveID {
		return os.ErrInvalid
	}
	err := os.Remove(filepath.Join(spaceRoot, Dir, "trash", archiveID+".json"))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// PruneTrash applies the same retention to archives without a body backup
// (e.g. externally removed or oversized documents). Never expire a retry.
func PruneTrash(spaceRoot string, cutoff time.Time, kept map[string]bool) error {
	dir := filepath.Join(spaceRoot, Dir, "trash")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs error
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || kept[id] || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			errs = errors.Join(errs, err)
			continue
		}
		var header struct {
			TargetRel string `json:"targetRel"`
		}
		if json.Unmarshal(raw, &header) != nil || header.TargetRel != "" {
			continue
		}
		errs = errors.Join(errs, DiscardTrashBackup(spaceRoot, id))
	}
	return errs
}

// RestoreTrash restores archived sidecar(s) from archiveID, remapping paths
// from origRel to targetRel (handling single docs, renamed directories, and
// legacy single-DocumentComments archives). Uses incremental merge so retrying
// after partial failure never overwrites comments added in the meantime.
func RestoreTrash(spaceRoot, archiveID, origRel, targetRel string) error {
	archivePath := filepath.Join(spaceRoot, Dir, "trash", archiveID+".json")
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var probe struct {
		SchemaVersion int                 `json:"schemaVersion"`
		OrigRel       string              `json:"origRel"`
		TargetRel     string              `json:"targetRel"`
		Items         *[]DocumentComments `json:"items"`
		Threads       *[]Thread           `json:"threads"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return fmt.Errorf("%w: invalid trash archive %s: %v", ErrCorruptSidecar, archiveID, err)
	}
	if err := validateSchema(probe.SchemaVersion); err != nil {
		return err
	}
	var arch trashArchive
	switch {
	case probe.Items != nil:
		arch.Items = *probe.Items
		arch.OrigRel = probe.OrigRel
		arch.TargetRel = probe.TargetRel
	case probe.Threads != nil:
		var single DocumentComments
		if err := json.Unmarshal(raw, &single); err != nil {
			return fmt.Errorf("%w: invalid legacy trash archive %s: %v", ErrCorruptSidecar, archiveID, err)
		}
		if len(single.Threads) > 0 {
			arch.Items = []DocumentComments{single}
		}
	default:
		return fmt.Errorf("%w: unrecognized trash archive format %s", ErrCorruptSidecar, archiveID)
	}

	for _, item := range arch.Items {
		if err := validateSchema(item.SchemaVersion); err != nil {
			return err
		}
	}
	origNorm := strings.TrimSuffix(NormalizeRelPath(origRel), "/")
	if origNorm == "" {
		origNorm = strings.TrimSuffix(NormalizeRelPath(arch.OrigRel), "/")
	}
	targetNorm := strings.TrimSuffix(NormalizeRelPath(targetRel), "/")
	if targetNorm == "" {
		targetNorm = strings.TrimSuffix(NormalizeRelPath(arch.TargetRel), "/")
	}

	// Persist TargetRel checkpoint BEFORE writing individual sidecars so any
	// partial or checkpoint-write failure preserves full recovery mapping.
	if len(arch.Items) > 0 && (arch.TargetRel != targetNorm || arch.OrigRel != origNorm) {
		arch.OrigRel = origNorm
		arch.TargetRel = targetNorm
		if enc, encErr := json.MarshalIndent(arch, "", "  "); encErr != nil {
			return encErr
		} else if wErr := fsutil.WriteFileAtomic(archivePath, append(enc, '\n'), 0o644); wErr != nil {
			return wErr
		}
	}

	var remaining []DocumentComments
	var firstErr error
	for idx, dc := range arch.Items {
		docRel := NormalizeRelPath(dc.RelPath)
		dstRel := targetNorm
		if docRel != origNorm && strings.HasPrefix(docRel, origNorm+"/") {
			dstRel = targetNorm + strings.TrimPrefix(docRel, origNorm)
		}
		srcItem := dc
		_, uErr := UpdateWithOptions(spaceRoot, dstRel, UpdateOptions{}, func(cur *DocumentComments) (bool, error) {
			if cur.BaseDocumentDigest == "" && srcItem.BaseDocumentDigest != "" {
				cur.BaseDocumentDigest = srcItem.BaseDocumentDigest
			}
			existing := make(map[string]bool, len(cur.Threads))
			for _, t := range cur.Threads {
				existing[t.ID] = true
			}
			added := false
			// Keep retry results (including tombstones) across delete/restore.
			for key, id := range srcItem.IdempotencyKeys {
				if _, ok := cur.IdempotencyKeys[key]; ok {
					continue
				}
				rec, typed := srcItem.IdempotencyRecords[key]
				RecordIdempotencyTyped(cur, key, rec.Op, rec.Fingerprint, id)
				if !typed {
					delete(cur.IdempotencyRecords, key)
				}
				added = true
			}
			for _, t := range srcItem.Threads {
				if !existing[t.ID] {
					cur.Threads = append(cur.Threads, t.Clone())
					added = true
				}
			}
			return added || len(cur.Threads) == 0, nil
		})
		if uErr != nil {
			if firstErr == nil {
				firstErr = uErr
			}
			remaining = append(remaining, arch.Items[idx:]...)
			break
		}
	}

	if firstErr != nil {
		// Persist remaining items with OrigRel/TargetRel so retry can resume safely.
		arch.OrigRel = origNorm
		arch.TargetRel = targetNorm
		arch.Items = remaining
		if enc, encErr := json.MarshalIndent(arch, "", "  "); encErr == nil {
			_ = fsutil.WriteFileAtomic(archivePath, append(enc, '\n'), 0o644)
		}
		return firstErr
	}
	return DiscardTrashBackup(spaceRoot, archiveID)
}

// RetryPendingTrashRestores retries any trash comment archives that previously
// recorded a TargetRel after document restoration succeeded.
func RetryPendingTrashRestores(spaceRoot string) error {
	trashDir := filepath.Join(spaceRoot, Dir, "trash")
	entries, err := os.ReadDir(trashDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var firstErr error
	for _, ent := range entries {
		if ent.IsDir() || filepath.Ext(ent.Name()) != ".json" {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(trashDir, ent.Name()))
		if rErr != nil {
			continue
		}
		var hdr struct {
			OrigRel   string `json:"origRel"`
			TargetRel string `json:"targetRel"`
		}
		if json.Unmarshal(raw, &hdr) == nil && hdr.TargetRel != "" {
			targetFull := filepath.Join(spaceRoot, filepath.FromSlash(NormalizeRelPath(hdr.TargetRel)))
			if _, stErr := os.Lstat(targetFull); stErr != nil {
				// Target document/folder does not exist at TargetRel; keep archive intact
				// instead of consuming it before trashbin re-restores the body.
				if firstErr == nil {
					firstErr = fmt.Errorf("comments: target %q missing for pending restore %s", hdr.TargetRel, ent.Name())
				}
				continue
			}
			id := strings.TrimSuffix(ent.Name(), ".json")
			if err := RestoreTrash(spaceRoot, id, hdr.OrigRel, hdr.TargetRel); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// ListOptions filters and paginates Space-wide or per-document comment summaries.
type ListOptions struct {
	RelPath      string
	Status       ThreadStatus // "" means all
	AnchorStatus AnchorStatus // "" means all
	Author       string
	Limit        int
	Offset       int
}

// ListSpace returns compact comment summaries sorted stably by (UpdatedAt desc, ThreadID asc).
func ListSpace(spaceRoot string, opts ListOptions) ([]Summary, int, error) {
	items, total, _, err := ListSpaceWithErrors(spaceRoot, opts)
	return items, total, err
}

// ListSpaceWithErrors is like ListSpace, also reporting non-fatal corrupt sidecar
// errors encountered during a Space-wide scan.
func ListSpaceWithErrors(spaceRoot string, opts ListOptions) ([]Summary, int, []string, error) {
	if opts.Limit < 0 || opts.Offset < 0 {
		return nil, 0, nil, errors.New("comments: limit and offset must be non-negative")
	}
	var docs []*DocumentComments
	var partialErrs []string
	if opts.RelPath != "" {
		dc, err := Load(spaceRoot, opts.RelPath)
		if err != nil {
			return nil, 0, nil, err
		}
		docs = []*DocumentComments{dc}
	} else {
		dir := filepath.Join(spaceRoot, Dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, 0, nil, nil
			}
			return nil, 0, nil, err
		}
		for _, ent := range entries {
			if ent.IsDir() || filepath.Ext(ent.Name()) != ".json" {
				continue
			}
			dc, err := loadFromPath(filepath.Join(dir, ent.Name()), "")
			if err != nil {
				partialErrs = append(partialErrs, fmt.Sprintf("%s: %v", ent.Name(), err))
				continue
			}
			docs = append(docs, dc)
		}
	}

	var all []Summary
	for _, dc := range docs {
		for _, th := range dc.Threads {
			if opts.Status != "" && th.Status != opts.Status {
				continue
			}
			if opts.AnchorStatus != "" && th.Anchor.Status != opts.AnchorStatus {
				continue
			}
			if opts.Author != "" && !threadHasAuthor(th, opts.Author) {
				continue
			}
			var author, source, preview string
			if len(th.Replies) > 0 {
				author = th.Replies[0].Author
				source = th.Replies[0].Source
				preview = truncatePreview(th.Replies[len(th.Replies)-1].Body, 120)
			}
			all = append(all, Summary{
				ThreadID:        th.ID,
				RelPath:         dc.RelPath,
				Status:          th.Status,
				AnchorStatus:    th.Anchor.Status,
				Quote:           truncatePreview(th.Anchor.Quote, 80),
				ReplyCount:      len(th.Replies),
				Author:          author,
				Source:          source,
				LastBodyPreview: preview,
				CreatedAt:       th.CreatedAt,
				UpdatedAt:       th.UpdatedAt,
			})
		}
	}

	slices.SortFunc(all, func(a, b Summary) int {
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ThreadID, b.ThreadID)
	})

	total := len(all)
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultListLim
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	offset := opts.Offset
	if offset >= total {
		return nil, total, partialErrs, nil
	}
	end := min(total, offset+limit)
	return all[offset:end], total, partialErrs, nil
}

func threadHasAuthor(th Thread, author string) bool {
	for _, r := range th.Replies {
		if strings.EqualFold(r.Author, author) {
			return true
		}
	}
	return false
}

// BatchResolve resolves or reopens multiple threadIDs in one document atomically,
// deduplicating IDs and reporting per-thread outcomes.
func BatchResolve(spaceRoot, relPath string, threadIDs []string, reopen bool, actor string, now time.Time, expectedRev *uint64) ([]BatchItemResult, uint64, error) {
	seen := make(map[string]struct{}, len(threadIDs))
	unique := make([]string, 0, len(threadIDs))
	for _, id := range threadIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return nil, 0, errors.New("comments: at least one non-empty threadId is required")
	}
	results := make([]BatchItemResult, len(unique))
	target := StatusResolved
	if reopen {
		target = StatusOpen
	}

	dc, err := UpdateWithOptions(spaceRoot, relPath, UpdateOptions{ExpectedRev: expectedRev}, func(dc *DocumentComments) (bool, error) {
		byID := make(map[string]int, len(dc.Threads))
		for i := range dc.Threads {
			byID[dc.Threads[i].ID] = i
		}
		anyChanged := false
		for i, id := range unique {
			idx, ok := byID[id]
			if !ok {
				results[i] = BatchItemResult{ThreadID: id, OK: false, Error: ErrThreadNotFound.Error()}
				continue
			}
			th := &dc.Threads[idx]
			if th.Status == target {
				results[i] = BatchItemResult{ThreadID: id, OK: true, Changed: false}
				continue
			}
			th.Status = target
			th.UpdatedAt = now
			if reopen {
				th.ResolvedAt = nil
				th.ResolvedBy = ""
				th.ResolvedSource = ""
			} else {
				ts := now
				th.ResolvedAt = &ts
				th.ResolvedBy = actor
				th.ResolvedSource = "mcp"
			}
			results[i] = BatchItemResult{ThreadID: id, OK: true, Changed: true}
			anyChanged = true
		}
		return anyChanged, nil
	})
	if err != nil {
		return nil, 0, err
	}
	return results, dc.CommentsRevision, nil
}

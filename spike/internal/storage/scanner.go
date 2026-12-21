package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"lukechampine.com/blake3"

	"reelkeeping-spike/internal/catalog"
)

const MarkerFileName = ".reelkeeping-volume.json"

type volumeMarker struct {
	VolumeID string `json:"volume_id"`
}

var allowedExtensions = map[string]bool{
	".mp4":  true,
	".mkv":  true,
	".ts":   true,
	".webm": true,
}

// ScanResult summarizes a completed or aborted volume scan.
type ScanResult struct {
	VolumeID   string `json:"volumeId"`
	ScanID     string `json:"scanId"`
	State      string `json:"state"`
	Discovered int    `json:"discovered"`
	NewItems   int    `json:"newItems"`
	Renamed    int    `json:"renamed"`
	Missing    int    `json:"missing"`
	Message    string `json:"message"`
}

// JobEnqueuer allows the scanner to queue background probe jobs for newly discovered/changed files.
type JobEnqueuer interface {
	EnqueueProbe(fileID, volumeID string, priority int) error
}

// Scanner owns volume marker verification, offline-safe scanning, blake3 fingerprinting,
// and fsnotify watching for inbox volumes.
type Scanner struct {
	db       *catalog.DB
	enqueuer JobEnqueuer
	onChange func()

	scanMu sync.Mutex // overlapping scans would mark each other's files missing

	mu      sync.Mutex
	watcher *fsnotify.Watcher
	watched map[string]string // mountPath -> volumeID
	cancel  context.CancelFunc
}

// NewScanner constructs a Scanner bound to the catalog DB.
func NewScanner(db *catalog.DB, enqueuer JobEnqueuer, onChange func()) *Scanner {
	return &Scanner{
		db:       db,
		enqueuer: enqueuer,
		onChange: onChange,
		watched:  map[string]string{},
	}
}

// RegisterVolume validates the directory, writes or reads its marker file, and persists the volume.
func (s *Scanner) RegisterVolume(mountPath, label, kind, role string) (*catalog.Volume, error) {
	abs, err := filepath.Abs(mountPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("volume path is not an accessible directory: %s", abs)
	}
	if label == "" {
		label = filepath.Base(abs)
	}
	if kind == "" {
		kind = "internal"
	}
	if role == "" {
		role = "library"
	}

	volID, err := readOrCreateMarker(abs)
	if err != nil {
		return nil, err
	}
	v := catalog.Volume{
		ID:        volID,
		Label:     label,
		Kind:      kind,
		Role:      role,
		MountPath: abs,
		Online:    true,
	}
	if err := s.db.UpsertVolume(v); err != nil {
		return nil, err
	}
	if role == "inbox" {
		_ = s.WatchInbox(v.ID, v.MountPath)
	}
	return &v, nil
}

func readOrCreateMarker(root string) (string, error) {
	markerPath := filepath.Join(root, MarkerFileName)
	data, err := os.ReadFile(markerPath)
	if err == nil {
		var m volumeMarker
		if json.Unmarshal(data, &m) == nil && m.VolumeID != "" {
			return m.VolumeID, nil
		}
		return "", fmt.Errorf("invalid volume marker file at %s", markerPath)
	}
	if !os.IsNotExist(err) {
		return "", fmt.Errorf("read marker file: %w", err)
	}
	id := catalog.NewID()
	payload, _ := json.MarshalIndent(volumeMarker{VolumeID: id}, "", "  ")
	if err := os.WriteFile(markerPath, payload, 0o644); err != nil {
		return "", fmt.Errorf("write marker file: %w", err)
	}
	return id, nil
}

func verifyMarker(root, expectedID string) bool {
	data, err := os.ReadFile(filepath.Join(root, MarkerFileName))
	if err != nil {
		return false
	}
	var m volumeMarker
	if err := json.Unmarshal(data, &m); err != nil {
		return false
	}
	return m.VolumeID == expectedID
}

type foundFile struct {
	absPath string
	relPath string
	size    int64
	mtimeMs int64
}

type locRow struct {
	id      string
	relPath string
	fileID  sql.NullString
	size    int64
	mtimeMs int64
	state   string
}

// volumeScan holds the state of one ScanVolume run.
type volumeScan struct {
	raw       *sql.DB
	enqueuer  JobEnqueuer
	volumeID  string
	mountPath string
	scanID    string
	priority  int
	existing  map[string]locRow
	seen      map[string]bool
	res       ScanResult
}

// ScanVolume runs an offline-safe scan. Locations are marked missing ONLY if the volume
// marker file matches both before and after walking the entire tree without read errors.
func (s *Scanner) ScanVolume(volumeID string) (ScanResult, error) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()

	raw := s.db.Raw()
	var mountPath, role string
	err := raw.QueryRow(`SELECT mount_path, role FROM volume WHERE id = ?`, volumeID).Scan(&mountPath, &role)
	if err != nil {
		return ScanResult{VolumeID: volumeID, State: "aborted", Message: err.Error()}, err
	}

	scanID := catalog.NewID()
	_, _ = raw.Exec(`INSERT INTO scan(id, volume_id, state, started_at) VALUES (?, ?, 'running', ?)`, scanID, volumeID, time.Now().UnixMilli())

	vs := &volumeScan{
		raw:       raw,
		enqueuer:  s.enqueuer,
		volumeID:  volumeID,
		mountPath: mountPath,
		scanID:    scanID,
		priority:  10,
		seen:      map[string]bool{},
		res:       ScanResult{VolumeID: volumeID, ScanID: scanID, State: "aborted"},
	}
	if role == "inbox" {
		vs.priority = 20
	}

	// Confirm volume marker before touching anything.
	if !verifyMarker(mountPath, volumeID) {
		return vs.abort("volume marker absent or mismatched; nothing marked missing"), nil
	}
	found, err := walkMedia(mountPath)
	if err != nil {
		return vs.abort(fmt.Sprintf("directory walk failed (%v); scan aborted", err)), nil
	}
	if vs.existing, err = loadLocations(raw, volumeID); err != nil {
		return vs.abort(fmt.Sprintf("reading known files failed (%v); scan aborted", err)), nil
	}
	for _, f := range found {
		vs.processFile(f)
	}
	// Confirm volume marker AGAIN before marking unseen locations missing.
	if !verifyMarker(mountPath, volumeID) {
		return vs.abort("volume disappeared during scan; nothing marked missing"), nil
	}
	vs.complete()
	if s.onChange != nil {
		s.onChange()
	}
	return vs.res, nil
}

// walkMedia lists every video under root. Any read error fails the walk.
func walkMedia(root string) ([]foundFile, error) {
	var found []foundFile
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if isSystemDir(d) {
			return filepath.SkipDir
		}
		if err != nil {
			return err
		}
		if d.IsDir() || !allowedExtensions[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		found = append(found, foundFile{
			absPath: p,
			relPath: filepath.ToSlash(rel),
			size:    info.Size(),
			mtimeMs: info.ModTime().UnixMilli(),
		})
		return nil
	})
	return found, err
}

// isSystemDir matches Windows folders that are unreadable on drive roots, or full of deleted files.
func isSystemDir(d os.DirEntry) bool {
	return d != nil && d.IsDir() &&
		(strings.EqualFold(d.Name(), "System Volume Information") || strings.EqualFold(d.Name(), "$RECYCLE.BIN"))
}

// loadLocations returns the known locations of a volume by relative path, to skip unchanged files and detect renames.
func loadLocations(raw *sql.DB, volumeID string) (map[string]locRow, error) {
	rows, err := raw.Query(`
		SELECT id, relative_path, file_id, size_bytes, mtime_ms, state
		FROM location WHERE volume_id = ?
	`, volumeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byPath := map[string]locRow{}
	for rows.Next() {
		var lr locRow
		if err := rows.Scan(&lr.id, &lr.relPath, &lr.fileID, &lr.size, &lr.mtimeMs, &lr.state); err != nil {
			return nil, err
		}
		byPath[lr.relPath] = lr
	}
	return byPath, rows.Err()
}

func (vs *volumeScan) abort(message string) ScanResult {
	vs.res.Message = message
	_, _ = vs.raw.Exec(`UPDATE scan SET state = 'aborted', finished_at = ? WHERE id = ?`, time.Now().UnixMilli(), vs.scanID)
	return vs.res
}

// processFile skips an unchanged or busy file, otherwise fingerprints it and matches it to the catalog.
func (vs *volumeScan) processFile(f foundFile) {
	vs.res.Discovered++
	vs.seen[f.relPath] = true

	prev, known := vs.existing[f.relPath]
	if known {
		// Bump even if the file is busy or unreadable below: it was seen, so it is not missing.
		_, _ = vs.raw.Exec(`UPDATE location SET last_scan_id = ? WHERE id = ?`, vs.scanID, prev.id)
		if prev.size == f.size && prev.mtimeMs == f.mtimeMs && prev.state == "present" {
			return
		}
	}
	if !isSettled(f) {
		return
	}
	qHash, err := QuickHash(f.absPath, f.size)
	if err != nil {
		return
	}

	var matchedFileID string // empty when this content is not in the catalog yet
	_ = vs.raw.QueryRow(`SELECT id FROM file WHERE size_bytes = ? AND quick_hash = ? LIMIT 1`, f.size, qHash).Scan(&matchedFileID)
	switch {
	case known && vs.updateKnownPath(f, prev, qHash, matchedFileID):
	case matchedFileID != "":
		vs.linkKnownContent(f, matchedFileID)
	default:
		vs.insertNew(f, qHash)
	}
}

// isSettled rejects zero-byte and actively changing files.
func isSettled(f foundFile) bool {
	if f.size <= 0 {
		return false
	}
	time.Sleep(15 * time.Millisecond)
	info, err := os.Stat(f.absPath)
	return err == nil && info.Size() == f.size && info.ModTime().UnixMilli() == f.mtimeMs
}

// updateKnownPath handles changed content at a known path. It reports false if the path has no item to attach to.
func (vs *volumeScan) updateKnownPath(f foundFile, prev locRow, qHash, matchedFileID string) bool {
	if !prev.fileID.Valid {
		return false
	}
	if matchedFileID == prev.fileID.String {
		_, _ = vs.raw.Exec(`UPDATE location SET mtime_ms = ?, state = 'present', last_scan_id = ? WHERE id = ?`, f.mtimeMs, vs.scanID, prev.id)
		return true
	}
	// Content replaced at same path: keep item metadata intact, create new file record.
	var itemID string
	if vs.raw.QueryRow(`SELECT item_id FROM file WHERE id = ?`, prev.fileID.String).Scan(&itemID) != nil {
		return false
	}
	newFileID := catalog.NewID()
	_, _ = vs.raw.Exec(`INSERT INTO file(id, item_id, size_bytes, quick_hash, probe_state) VALUES (?, ?, ?, ?, 'pending')`,
		newFileID, itemID, f.size, qHash)
	_, _ = vs.raw.Exec(`UPDATE item SET primary_file_id = ?, updated_at = ? WHERE id = ?`, newFileID, time.Now().UnixMilli(), itemID)
	_, _ = vs.raw.Exec(`UPDATE location SET file_id = ?, size_bytes = ?, mtime_ms = ?, state = 'present', last_scan_id = ? WHERE id = ?`,
		newFileID, f.size, f.mtimeMs, vs.scanID, prev.id)
	vs.enqueueProbe(newFileID)
	return true
}

// linkKnownContent handles a new path whose content is already in the catalog: a rename or a copy.
func (vs *volumeScan) linkKnownContent(f foundFile, fileID string) {
	var oldLocID, oldRelPath string
	err := vs.raw.QueryRow(`
		SELECT id, relative_path FROM location
		WHERE volume_id = ? AND file_id = ? AND state IN ('present','missing')
		LIMIT 1
	`, vs.volumeID, fileID).Scan(&oldLocID, &oldRelPath)
	if err == nil && !vs.seen[oldRelPath] {
		if _, statErr := os.Stat(filepath.Join(vs.mountPath, filepath.FromSlash(oldRelPath))); os.IsNotExist(statErr) {
			// Moved or renamed on same volume: move location row to new path, preserving item/tags/markers.
			_, _ = vs.raw.Exec(`
				UPDATE location
				SET relative_path = ?, size_bytes = ?, mtime_ms = ?, state = 'present', last_scan_id = ?
				WHERE id = ?
			`, f.relPath, f.size, f.mtimeMs, vs.scanID, oldLocID)
			vs.res.Renamed++
			vs.seen[oldRelPath] = true
			return
		}
	}
	// Otherwise treat as a copy: add a second location pointing to the same file.
	_, _ = vs.raw.Exec(`
		INSERT INTO location(id, volume_id, relative_path, file_id, size_bytes, mtime_ms, state, last_scan_id)
		VALUES (?, ?, ?, ?, ?, ?, 'present', ?)
	`, catalog.NewID(), vs.volumeID, f.relPath, fileID, f.size, f.mtimeMs, vs.scanID)
}

// insertNew creates the item, file and location of a brand new video.
func (vs *volumeScan) insertNew(f foundFile, qHash string) {
	itemID := catalog.NewID()
	fileID := catalog.NewID()
	title := strings.TrimSuffix(filepath.Base(f.relPath), filepath.Ext(f.relPath))
	ts := time.Now().UnixMilli()

	tx, err := vs.raw.Begin()
	if err != nil {
		return
	}
	_, err1 := tx.Exec(`INSERT INTO item(id, title, primary_file_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		itemID, title, fileID, ts, ts)
	_, err2 := tx.Exec(`INSERT INTO file(id, item_id, size_bytes, quick_hash, probe_state) VALUES (?, ?, ?, ?, 'pending')`,
		fileID, itemID, f.size, qHash)
	_, err3 := tx.Exec(`INSERT INTO location(id, volume_id, relative_path, file_id, size_bytes, mtime_ms, state, last_scan_id) VALUES (?, ?, ?, ?, ?, ?, 'present', ?)`,
		catalog.NewID(), vs.volumeID, f.relPath, fileID, f.size, f.mtimeMs, vs.scanID)
	if err1 != nil || err2 != nil || err3 != nil {
		_ = tx.Rollback()
		return
	}
	if err := tx.Commit(); err != nil {
		return
	}
	vs.res.NewItems++
	vs.enqueueProbe(fileID)
}

func (vs *volumeScan) enqueueProbe(fileID string) {
	if vs.enqueuer != nil {
		_ = vs.enqueuer.EnqueueProbe(fileID, vs.volumeID, vs.priority)
	}
}

// complete marks unseen previously-present locations missing and closes the scan in one short transaction.
func (vs *volumeScan) complete() {
	vs.res.State = "complete"
	tx, err := vs.raw.Begin()
	if err != nil {
		return
	}
	upd, _ := tx.Exec(`
		UPDATE location SET state = 'missing'
		WHERE volume_id = ? AND state = 'present' AND (last_scan_id IS NULL OR last_scan_id != ?)
	`, vs.volumeID, vs.scanID)
	if upd != nil {
		n, _ := upd.RowsAffected()
		vs.res.Missing = int(n)
	}
	now := time.Now().UnixMilli()
	_, _ = tx.Exec(`UPDATE volume SET last_seen_at = ? WHERE id = ?`, now, vs.volumeID)
	_, _ = tx.Exec(`UPDATE scan SET state = 'complete', finished_at = ? WHERE id = ?`, now, vs.scanID)
	_ = tx.Commit()
}

// QuickHash computes a blake3 hint hash from file size plus the first and last 64 KB.
func QuickHash(path string, size int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := blake3.New(32, nil)
	var sizeBuf [8]byte
	for i := range 8 {
		sizeBuf[i] = byte(size >> (8 * i))
	}
	_, _ = h.Write(sizeBuf[:])

	const chunk = 64 * 1024
	buf := make([]byte, chunk)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", err
	}
	_, _ = h.Write(buf[:n])

	if size > chunk {
		if _, err := f.Seek(size-chunk, io.SeekStart); err == nil {
			n2, err2 := io.ReadFull(f, buf)
			if err2 == nil || err2 == io.EOF || err2 == io.ErrUnexpectedEOF {
				_, _ = h.Write(buf[:n2])
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// StartWatcher begins listening for fsnotify events on inbox volumes.
func (s *Scanner) StartWatcher() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watcher != nil {
		return nil
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.watcher = w
	s.cancel = cancel

	go s.watchLoop(ctx, w)
	return nil
}

// WatchInbox adds an inbox volume root to the active watcher.
func (s *Scanner) WatchInbox(volumeID, mountPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watcher == nil {
		return nil
	}
	clean := filepath.Clean(mountPath)
	if _, ok := s.watched[clean]; ok {
		return nil
	}
	if err := s.watcher.Add(clean); err != nil {
		return err
	}
	s.watched[clean] = volumeID
	return nil
}

// StopWatcher shuts down the fsnotify watcher cleanly.
func (s *Scanner) StopWatcher() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.watcher != nil {
		_ = s.watcher.Close()
		s.watcher = nil
	}
}

func (s *Scanner) watchLoop(ctx context.Context, w *fsnotify.Watcher) {
	pending := map[string]*time.Timer{}
	var pmu sync.Mutex

	trigger := func(volumeID string) {
		pmu.Lock()
		defer pmu.Unlock()
		if t, ok := pending[volumeID]; ok {
			t.Reset(900 * time.Millisecond)
			return
		}
		pending[volumeID] = time.AfterFunc(900*time.Millisecond, func() {
			pmu.Lock()
			delete(pending, volumeID)
			pmu.Unlock()
			_, _ = s.ScanVolume(volumeID)
		})
	}

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			ext := strings.ToLower(filepath.Ext(ev.Name))
			if !allowedExtensions[ext] {
				continue
			}
			dir := filepath.Clean(filepath.Dir(ev.Name))
			s.mu.Lock()
			volID := s.watched[dir]
			s.mu.Unlock()
			if volID != "" {
				trigger(volID)
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		}
	}
}

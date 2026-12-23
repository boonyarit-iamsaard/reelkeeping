package internal_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"reelkeeping/internal/catalog"
	"reelkeeping/internal/jobs"
	"reelkeeping/internal/storage"
	"reelkeeping/internal/tools"
)

func TestOfflineSafeScanAndRenamePreservesMetadata(t *testing.T) {
	db, volDir := newTestLibrary(t)

	// Create a dummy file > 64KB so quick hash reads head+tail.
	data := make([]byte, 160*1024)
	for i := range data {
		data[i] = byte(i % 251)
	}
	origPath := filepath.Join(volDir, "first-name.mp4")
	must(t, os.WriteFile(origPath, data, 0o644))

	scanner := storage.NewScanner(db, nil, nil)
	vol, err := scanner.RegisterVolume(volDir, "TestVol", "usb", "library")
	must(t, err)

	res, err := scanner.ScanVolume(vol.ID)
	if err != nil || res.State != "complete" || res.NewItems != 1 {
		t.Fatalf("expected complete scan with 1 new item, got %+v err=%v", res, err)
	}

	items, err := db.ListItems(catalog.ListFilter{})
	must(t, err)
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	itemID := items[0].ID

	// Attach tag and scene marker.
	must(t, db.AddTag(itemID, "favorite"))
	_, err = db.AddMarker(itemID, "Best scene", 42000)
	must(t, err)

	// 1. Offline-safe test: remove marker file and verify scan aborts without marking missing.
	markerPath := filepath.Join(volDir, storage.MarkerFileName)
	markerBytes, err := os.ReadFile(markerPath)
	must(t, err)
	must(t, os.Remove(markerPath))
	resAbort, err := scanner.ScanVolume(vol.ID)
	if err != nil || resAbort.State != "aborted" || resAbort.Missing != 0 {
		t.Fatalf("expected aborted scan with 0 missing when marker absent, got %+v err=%v", resAbort, err)
	}
	afterAbort, _ := db.GetItemDetail(itemID)
	if afterAbort.LocationState != "present" {
		t.Fatalf("expected location to stay present after aborted scan, got %s", afterAbort.LocationState)
	}

	// Restore marker.
	must(t, os.WriteFile(markerPath, markerBytes, 0o644))

	// 2. Rename file outside app and confirm tag + marker survive.
	renamedPath := filepath.Join(volDir, "renamed-outside.mp4")
	must(t, os.Rename(origPath, renamedPath))
	resRename, err := scanner.ScanVolume(vol.ID)
	if err != nil || resRename.State != "complete" || resRename.Renamed != 1 || resRename.Missing != 0 {
		t.Fatalf("expected rename detected with 0 missing, got %+v err=%v", resRename, err)
	}

	detail, err := db.GetItemDetail(itemID)
	must(t, err)
	if len(detail.Tags) != 1 || detail.Tags[0] != "favorite" {
		t.Fatalf("expected favorite tag to survive rename, got %v", detail.Tags)
	}
	if len(detail.Markers) != 1 || detail.Markers[0].Title != "Best scene" {
		t.Fatalf("expected marker to survive rename, got %+v", detail.Markers)
	}
	if detail.RelativePath != "renamed-outside.mp4" {
		t.Fatalf("expected updated relative path, got %s", detail.RelativePath)
	}
}

func TestRemoveMissingItem(t *testing.T) {
	db, volDir := newTestLibrary(t)
	clip := filepath.Join(volDir, "clip.mp4")
	must(t, os.WriteFile(clip, []byte("clip"), 0o644))
	scanner := storage.NewScanner(db, nil, nil)
	vol, err := scanner.RegisterVolume(volDir, "", "", "")
	must(t, err)
	_, err = scanner.ScanVolume(vol.ID)
	must(t, err)
	items, err := db.ListItems(catalog.ListFilter{})
	must(t, err)
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	itemID := items[0].ID
	must(t, db.AddTag(itemID, "favorite"))
	cover := filepath.Join(t.TempDir(), "cover.jpg")
	must(t, os.WriteFile(cover, []byte("jpg"), 0o644))
	must(t, db.SetCustomCover(itemID, "frame", nil, cover))

	if db.RemoveMissingItem(itemID) == nil {
		t.Fatal("removed an item whose file is still present")
	}

	must(t, os.Remove(clip))
	if res, err := scanner.ScanVolume(vol.ID); err != nil || res.Missing != 1 {
		t.Fatalf("expected 1 missing, got %+v err=%v", res, err)
	}
	must(t, db.RemoveMissingItem(itemID))
	if items, err := db.ListItems(catalog.ListFilter{}); err != nil || len(items) != 0 {
		t.Fatalf("expected an empty library, got %+v err=%v", items, err)
	}
	if _, err := os.Stat(cover); !os.IsNotExist(err) {
		t.Fatalf("cover image was left behind: %v", err)
	}

	// The same file coming back is a new video.
	must(t, os.WriteFile(clip, []byte("clip"), 0o644))
	if res, err := scanner.ScanVolume(vol.ID); err != nil || res.NewItems != 1 {
		t.Fatalf("expected the restored file to be added again, got %+v err=%v", res, err)
	}
}

func TestClearCustomCover(t *testing.T) {
	db, dir := newTestLibrary(t)
	_, err := db.Raw().Exec(`INSERT INTO item(id, title, created_at, updated_at) VALUES ('1', 'clip', 0, 0)`)
	must(t, err)
	cover := filepath.Join(dir, "cover.jpg")
	must(t, os.WriteFile(cover, []byte("jpg"), 0o644))
	must(t, db.SetCustomCover("1", "frame", nil, cover))

	must(t, db.ClearCustomCover("1"))
	detail, err := db.GetItemDetail("1")
	must(t, err)
	if detail.HasCustom {
		t.Fatal("custom cover is still set")
	}
	if _, err := os.Stat(cover); !os.IsNotExist(err) {
		t.Fatalf("cover image was left behind: %v", err)
	}
	must(t, db.ClearCustomCover("1")) // nothing set: no error
}

func TestVolumeSurvivesReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "library.db")
	db, err := catalog.Open(dbPath)
	must(t, err)
	if v := db.Volume(); v != 100 {
		t.Fatalf("expected default volume 100, got %v", v)
	}
	must(t, db.SaveVolume(50))
	must(t, db.SaveVolume(10))
	must(t, db.Close())

	db, err = catalog.Open(dbPath)
	must(t, err)
	defer db.Close()
	if v := db.Volume(); v != 10 {
		t.Fatalf("expected volume 10 after reopening, got %v", v)
	}
}

func TestThaiAndEnglishFTS5Search(t *testing.T) {
	tmp := t.TempDir()
	db, err := catalog.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UnixMilli()
	_, err = db.Raw().Exec(`
		INSERT INTO item(id, title, notes, created_at, updated_at) VALUES
		('1', 'ตัวอย่าง วิดีโอ ทดสอบ', 'คลิปภาษาไทย', ?, ?),
		('2', 'Midnight Demo Reel', 'english sample', ?, ?)
	`, now, now, now, now)
	if err != nil {
		t.Fatal(err)
	}

	// >=3 chars hits FTS5 trigram
	thai, err := db.ListItems(catalog.ListFilter{Query: "วิดีโอ"})
	if err != nil || len(thai) != 1 || thai[0].ID != "1" {
		t.Fatalf("expected Thai FTS5 match for วิดีโอ, got %+v err=%v", thai, err)
	}
	eng, err := db.ListItems(catalog.ListFilter{Query: "Demo"})
	if err != nil || len(eng) != 1 || eng[0].ID != "2" {
		t.Fatalf("expected English FTS5 match for Demo, got %+v err=%v", eng, err)
	}

	// <3 chars falls back to LIKE
	shortThai, err := db.ListItems(catalog.ListFilter{Query: "ทด"})
	if err != nil || len(shortThai) != 1 || shortThai[0].ID != "1" {
		t.Fatalf("expected LIKE fallback for ทด, got %+v err=%v", shortThai, err)
	}
}

func TestRealSampleMediaProbeCoverAndStoryboard(t *testing.T) {
	sampleDir, err := filepath.Abs("../sample-media")
	must(t, err)
	if _, err := os.Stat(sampleDir); err != nil {
		t.Skip("sample-media not found")
	}

	tPaths := tools.Resolve()
	if tPaths.FFmpeg == "" || tPaths.FFprobe == "" {
		t.Skip("ffmpeg/ffprobe not installed")
	}

	db, _ := newTestLibrary(t)
	queue := jobs.NewQueue(db, t.TempDir(), tPaths, nil)
	must(t, queue.Start())
	defer queue.Stop()

	scanner := storage.NewScanner(db, queue, nil)
	vol, err := scanner.RegisterVolume(sampleDir, "Sample", "internal", "inbox")
	must(t, err)
	res, err := scanner.ScanVolume(vol.ID)
	if err != nil || res.NewItems < 4 {
		t.Fatalf("expected 4 sample videos discovered, got %+v err=%v", res, err)
	}

	// Wait up to 60s for probe + cover + storyboard jobs across all 4 files.
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		items, err := db.ListItems(catalog.ListFilter{})
		if err == nil && len(items) == 4 && allProcessed(items) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}

	items, _ := db.ListItems(catalog.ListFilter{})
	for _, it := range items {
		t.Logf("item=%q probe=%s codec=%s/%s %dx%d dur=%dms cover=%v sb=%v",
			it.Title, it.ProbeState, it.VideoCodec, it.AudioCodec, it.Width, it.Height, it.DurationMs, it.HasCover, it.HasStoryboard)
	}
	t.Fatalf("timed out waiting for probe+cover+storyboard on all 4 sample videos")
}

func allProcessed(items []catalog.ItemSummary) bool {
	for _, it := range items {
		if it.ProbeState != "ok" || !it.HasCover || !it.HasStoryboard {
			return false
		}
	}
	return true
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newTestLibrary(t *testing.T) (*catalog.DB, string) {
	t.Helper()
	tmp := t.TempDir()
	db, err := catalog.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	volDir := filepath.Join(tmp, "media")
	if err := os.MkdirAll(volDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return db, volDir
}

func TestScanSkipsRecycleBinAndKeepsBusyFilesPresent(t *testing.T) {
	db, volDir := newTestLibrary(t)
	bin := filepath.Join(volDir, "$RECYCLE.BIN")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	clip := filepath.Join(volDir, "clip.mp4")
	for _, p := range []string{clip, filepath.Join(bin, "deleted.mp4")} {
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	scanner := storage.NewScanner(db, nil, nil)
	vol, err := scanner.RegisterVolume(volDir, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := scanner.ScanVolume(vol.ID); err != nil || res.NewItems != 1 {
		t.Fatalf("expected only clip.mp4, got %+v err=%v", res, err)
	}

	// A file being rewritten is skipped by the settle check but was still seen.
	if err := os.WriteFile(clip, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := scanner.ScanVolume(vol.ID); err != nil || res.State != "complete" || res.Missing != 0 {
		t.Fatalf("busy file was marked missing: %+v err=%v", res, err)
	}
}

func TestStopAndOfflineVolumeDoNotUseUpAttempts(t *testing.T) {
	db, volDir := newTestLibrary(t)
	for _, name := range []string{"a.mp4", "b.mp4", "c.mp4"} {
		if err := os.WriteFile(filepath.Join(volDir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	queue := jobs.NewQueue(db, t.TempDir(), tools.Paths{}, nil)
	scanner := storage.NewScanner(db, queue, nil)
	vol, err := scanner.RegisterVolume(volDir, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scanner.ScanVolume(vol.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(volDir, volDir+"-unplugged"); err != nil {
		t.Fatal(err)
	}
	if err := queue.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	queue.Stop()

	var intact int
	if err := db.Raw().QueryRow(`SELECT COUNT(*) FROM job WHERE state = 'queued' AND attempts = 0`).Scan(&intact); err != nil {
		t.Fatal(err)
	}
	if intact != 3 {
		t.Fatalf("expected 3 untouched queued jobs, got %d", intact)
	}
}

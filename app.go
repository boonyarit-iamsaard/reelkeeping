package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"reelkeeping/internal/catalog"
	"reelkeeping/internal/jobs"
	"reelkeeping/internal/player"
	"reelkeeping/internal/storage"
	"reelkeeping/internal/tools"
)

// App binds the Go core to the Wails frontend.
type App struct {
	ctx      context.Context
	vaultDir string
	db       *catalog.DB
	scanner  *storage.Scanner
	queue    *jobs.Queue
	mpv      *player.MPV
	tools    tools.Paths

	mu          sync.Mutex
	lastSaveAt  time.Time
	currentItem string
}

// NewApp constructs the application controller.
func NewApp(vaultDir string) *App {
	return &App{
		vaultDir: vaultDir,
		tools:    tools.Resolve(),
	}
}

// startup initializes SQLite, job workers, inbox watcher, sample-media auto-registration, and mpv host.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	dbPath := filepath.Join(a.vaultDir, "library.db")
	db, err := catalog.Open(dbPath)
	if err != nil {
		_, _ = wailsRuntime.MessageDialog(ctx, wailsRuntime.MessageDialogOptions{
			Type: wailsRuntime.ErrorDialog, Title: "Cannot open library", Message: fmt.Sprintf("%s\n\n%v", dbPath, err),
		})
		wailsRuntime.Quit(ctx)
		return
	}
	a.db = db

	cacheDir := filepath.Join(a.vaultDir, "cache")
	a.queue = jobs.NewQueue(db, cacheDir, a.tools, func(fileID string) {
		wailsRuntime.EventsEmit(ctx, "media:updated", fileID)
	})
	_ = a.queue.Start()

	a.scanner = storage.NewScanner(db, a.queue, func() {
		wailsRuntime.EventsEmit(ctx, "library:changed")
	})
	_ = a.scanner.StartWatcher()

	a.mpv = player.NewMPV(a.tools.MPV, db.Volume(), func(st player.State) {
		wailsRuntime.EventsEmit(ctx, "player:state", st)
		a.mu.Lock()
		shouldSave := st.ItemID != "" && time.Since(a.lastSaveAt) > 2*time.Second
		if shouldSave {
			a.lastSaveAt = time.Now()
		}
		a.mu.Unlock()
		if shouldSave {
			_ = a.db.SavePlaybackState(st.ItemID, st.PositionMs, false)
			_ = a.db.SaveVolume(st.Volume)
		}
	})

	a.initVolumes()
}

// initVolumes registers existing inbox volumes with the watcher, or auto-adds sample-media on first run.
func (a *App) initVolumes() {
	vols, _ := a.db.ListVolumes()
	if len(vols) > 0 {
		for _, v := range vols {
			if v.Role == "inbox" && v.Online {
				_ = a.scanner.WatchInbox(v.ID, v.MountPath)
			}
		}
		go a.RescanAll()
		return
	}
	sampleDir := findSampleMediaDir()
	if sampleDir == "" {
		return
	}
	if v, err := a.scanner.RegisterVolume(sampleDir, "Sample Inbox", "internal", "inbox"); err == nil {
		go func() { _, _ = a.scanner.ScanVolume(v.ID) }()
	}
}

func findSampleMediaDir() string {
	for _, b := range tools.CandidateBases() {
		cand := filepath.Join(b, "sample-media")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			return cand
		}
	}
	return ""
}

func (a *App) shutdown(ctx context.Context) {
	if a.mpv != nil {
		st := a.mpv.CurrentState()
		_ = a.db.SaveVolume(st.Volume)
		if st.ItemID != "" && a.db != nil {
			_ = a.db.SavePlaybackState(st.ItemID, st.PositionMs, false)
		}
		a.mpv.Close()
	}
	if a.scanner != nil {
		a.scanner.StopWatcher()
	}
	if a.queue != nil {
		a.queue.Stop()
	}
	if a.db != nil {
		_ = a.db.Close()
	}
}

// MediaHandler serves covers and storyboards strictly by ID with Cache-Control: no-store.
func (a *App) MediaHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/media/cover/", func(w http.ResponseWriter, r *http.Request) {
		if a.db == nil {
			http.NotFound(w, r)
			return
		}
		itemID := strings.TrimPrefix(r.URL.Path, "/media/cover/")
		if itemID == "" || strings.Contains(itemID, "/") || strings.Contains(itemID, "..") {
			http.NotFound(w, r)
			return
		}
		p, err := a.db.CoverPathForItem(itemID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("/media/storyboard/", func(w http.ResponseWriter, r *http.Request) {
		if a.db == nil {
			http.NotFound(w, r)
			return
		}
		fileID := strings.TrimPrefix(r.URL.Path, "/media/storyboard/")
		if fileID == "" || strings.Contains(fileID, "/") || strings.Contains(fileID, "..") {
			http.NotFound(w, r)
			return
		}
		p, err := a.db.StoryboardPathForFile(fileID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, p)
	})
	return mux
}

// --- Bindings exposed to the React frontend ---

func (a *App) GetToolStatus() map[string]string {
	return map[string]string{
		"ffmpeg":  a.tools.FFmpeg,
		"ffprobe": a.tools.FFprobe,
		"mpv":     a.tools.MPV,
		"vault":   a.vaultDir,
	}
}

func (a *App) ListVolumes() ([]catalog.Volume, error) {
	return a.db.ListVolumes()
}

func (a *App) AddVolumeWithDialog(role string) (*storage.ScanResult, error) {
	dir, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select media folder",
	})
	if err != nil || dir == "" {
		return nil, err
	}
	if role != "inbox" && role != "archive" {
		role = "library"
	}
	v, err := a.scanner.RegisterVolume(dir, filepath.Base(dir), "internal", role)
	if err != nil {
		return nil, err
	}
	res, err := a.scanner.ScanVolume(v.ID)
	return &res, err
}

func (a *App) RescanAll() []storage.ScanResult {
	vols, err := a.db.ListVolumes()
	if err != nil {
		return nil
	}
	var out []storage.ScanResult
	for _, v := range vols {
		res, _ := a.scanner.ScanVolume(v.ID)
		out = append(out, res)
	}
	return out
}

func (a *App) ListItems(filter catalog.ListFilter) ([]catalog.ItemSummary, error) {
	items, err := a.db.ListItems(filter)
	if items == nil {
		items = []catalog.ItemSummary{}
	}
	return items, err
}

func (a *App) GetItemDetail(itemID string) (*catalog.ItemDetail, error) {
	return a.db.GetItemDetail(itemID)
}

func (a *App) ListTags() ([]catalog.Tag, error) {
	tags, err := a.db.ListTags()
	if tags == nil {
		tags = []catalog.Tag{}
	}
	return tags, err
}

func (a *App) ListPerformers() ([]catalog.Performer, error) {
	p, err := a.db.ListPerformers()
	if p == nil {
		p = []catalog.Performer{}
	}
	return p, err
}

func (a *App) UpdateItemMeta(itemID, title string, rating int, notes string) error {
	var r *int
	if rating >= 1 && rating <= 5 {
		v := rating
		r = &v
	}
	return a.db.UpdateItemMeta(itemID, title, r, notes)
}

func (a *App) RemoveMissingItem(itemID string) error {
	return a.db.RemoveMissingItem(itemID)
}

func (a *App) AddTag(itemID, tagName string) error {
	return a.db.AddTag(itemID, tagName)
}

func (a *App) RemoveTag(itemID, tagName string) error {
	return a.db.RemoveTag(itemID, tagName)
}

func (a *App) AddPerformer(itemID, name string) error {
	return a.db.AddPerformer(itemID, name)
}

func (a *App) RemovePerformer(itemID, name string) error {
	return a.db.RemovePerformer(itemID, name)
}

func (a *App) AddMarker(itemID, title string, positionMs int64) (*catalog.Marker, error) {
	return a.db.AddMarker(itemID, title, positionMs)
}

func (a *App) DeleteMarker(markerID string) error {
	return a.db.DeleteMarker(markerID)
}

// --- Player bindings ---

func (a *App) PlayItem(itemID string) error {
	fullPath, err := a.db.ResolveItemPath(itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("file is missing or its drive is disconnected")
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(fullPath); err != nil {
		return fmt.Errorf("file is not available (is the drive connected?): %w", err)
	}
	detail, err := a.db.GetItemDetail(itemID)
	if err != nil {
		return err
	}
	if detail.DurationMs > 0 && detail.PositionMs > detail.DurationMs*98/100 {
		detail.PositionMs = 0 // finished last time: start over
	}
	a.mu.Lock()
	a.currentItem = itemID
	a.mu.Unlock()
	_ = a.db.SavePlaybackState(itemID, detail.PositionMs, true)
	return a.mpv.Load(itemID, fullPath, detail.PositionMs)
}

func (a *App) PlayerSetBounds(x, y, w, h, dpr float64) {
	if dpr <= 0 {
		dpr = 1
	}
	a.mpv.SetBounds(int32(x*dpr), int32(y*dpr), int32(w*dpr), int32(h*dpr))
}

func (a *App) PlayerHide() {
	a.mpv.Hide()
}

func (a *App) PlayerStop() error {
	st := a.mpv.CurrentState()
	if st.ItemID != "" {
		_ = a.db.SavePlaybackState(st.ItemID, st.PositionMs, false)
	}
	a.mu.Lock()
	a.currentItem = ""
	a.mu.Unlock()
	return a.mpv.Command("stop", 0)
}

func (a *App) PlayerCommand(action string, value float64) error {
	return a.mpv.Command(action, value)
}

func (a *App) CaptureFrameCover(itemID string) error {
	dest := filepath.Join(a.vaultDir, "custom_covers", itemID+".jpg")
	posMs, err := a.mpv.CaptureFrame(dest)
	if err != nil {
		return err
	}
	if err := a.db.SetCustomCover(itemID, "frame", &posMs, dest); err != nil {
		return err
	}
	wailsRuntime.EventsEmit(a.ctx, "media:updated", itemID)
	return nil
}

func (a *App) ClearCustomCover(itemID string) error {
	return a.db.ClearCustomCover(itemID)
}

func (a *App) BossKeyActivate() {
	if a.mpv != nil {
		a.mpv.BossHide()
	}
}

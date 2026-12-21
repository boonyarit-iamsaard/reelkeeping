package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"reelkeeping-spike/internal/catalog"
	"reelkeeping-spike/internal/tools"
)

const settingsVersion = 1

// Queue manages persistent SQLite-backed media jobs (probe, cover, storyboard)
// with a global cap of 2 FFmpeg workers and at most 1 active job per volume.
type Queue struct {
	db        *catalog.DB
	cacheDir  string
	tools     tools.Paths
	onUpdated func(fileID string)

	mu            sync.Mutex
	activeVolumes map[string]bool
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	wake          chan struct{}
}

// NewQueue constructs a job queue using the given cache directory.
func NewQueue(db *catalog.DB, cacheDir string, t tools.Paths, onUpdated func(fileID string)) *Queue {
	return &Queue{
		db:            db,
		cacheDir:      cacheDir,
		tools:         t,
		onUpdated:     onUpdated,
		activeVolumes: map[string]bool{},
		wake:          make(chan struct{}, 1),
	}
}

// Start resets any interrupted running jobs back to queued and starts 2 workers.
func (q *Queue) Start() error {
	if err := os.MkdirAll(filepath.Join(q.cacheDir, "covers"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(q.cacheDir, "storyboards"), 0o755); err != nil {
		return err
	}
	_, _ = q.db.Raw().Exec(`UPDATE job SET state = 'queued' WHERE state = 'running'`)
	// Give failed jobs a fresh try each launch; nothing else ever re-enqueues them.
	_, _ = q.db.Raw().Exec(`UPDATE OR IGNORE job SET state = 'queued', attempts = 0, run_after = 0 WHERE state = 'failed'`)

	ctx, cancel := context.WithCancel(context.Background())
	q.cancel = cancel
	for range 2 {
		q.wg.Add(1)
		go q.worker(ctx)
	}
	q.notify()
	return nil
}

// Stop signals all worker goroutines to exit and waits for them.
func (q *Queue) Stop() {
	if q.cancel != nil {
		q.cancel()
	}
	q.wg.Wait()
}

func (q *Queue) notify() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// EnqueueProbe queues an ffprobe job for fileID.
func (q *Queue) EnqueueProbe(fileID, volumeID string, priority int) error {
	return q.enqueue("probe", fileID, volumeID, priority)
}

func (q *Queue) enqueue(kind, fileID, volumeID string, priority int) error {
	dedupe := fmt.Sprintf("%s:%s:v%d", kind, fileID, settingsVersion)
	payload, _ := json.Marshal(map[string]string{"file_id": fileID})
	_, err := q.db.Raw().Exec(`
		INSERT OR IGNORE INTO job(id, kind, dedupe_key, volume_id, payload, priority, state, attempts, run_after)
		VALUES (?, ?, ?, ?, ?, ?, 'queued', 0, ?)
	`, catalog.NewID(), kind, dedupe, volumeID, string(payload), priority, time.Now().UnixMilli())
	q.notify()
	return err
}

type claimedJob struct {
	id       string
	kind     string
	volumeID string
	fileID   string
	attempts int
}

func (q *Queue) claimNext() *claimedJob {
	q.mu.Lock()
	defer q.mu.Unlock()

	raw := q.db.Raw()
	candidates, invalidIDs, err := q.loadCandidates()
	if err != nil {
		return nil
	}
	for _, id := range invalidIDs {
		_, _ = raw.Exec(`UPDATE job SET state = 'failed', error = 'invalid payload' WHERE id = ?`, id)
	}
	for _, j := range candidates {
		if _, err := raw.Exec(`UPDATE job SET state = 'running', attempts = attempts + 1 WHERE id = ?`, j.id); err != nil {
			continue
		}
		if j.volumeID != "" {
			q.activeVolumes[j.volumeID] = true
		}
		j.attempts++
		return &j
	}
	return nil
}

// loadCandidates returns the runnable jobs on idle volumes, plus the ids of jobs with an unusable payload.
func (q *Queue) loadCandidates() (candidates []claimedJob, invalidIDs []string, err error) {
	rows, err := q.db.Raw().Query(`
		SELECT id, kind, COALESCE(volume_id,''), payload, attempts
		FROM job
		WHERE state = 'queued' AND run_after <= ?
		ORDER BY priority DESC, run_after ASC
		LIMIT 20
	`, time.Now().UnixMilli())
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var j claimedJob
		var payload string
		if err := rows.Scan(&j.id, &j.kind, &j.volumeID, &payload, &j.attempts); err != nil {
			continue
		}
		if j.volumeID != "" && q.activeVolumes[j.volumeID] {
			continue
		}
		var p struct {
			FileID string `json:"file_id"`
		}
		if json.Unmarshal([]byte(payload), &p) != nil || p.FileID == "" {
			invalidIDs = append(invalidIDs, j.id)
			continue
		}
		j.fileID = p.FileID
		candidates = append(candidates, j)
	}
	return candidates, invalidIDs, rows.Err()
}

func (q *Queue) releaseVolume(volID string) {
	if volID == "" {
		return
	}
	q.mu.Lock()
	delete(q.activeVolumes, volID)
	q.mu.Unlock()
	q.notify()
}

func (q *Queue) worker(ctx context.Context) {
	defer q.wg.Done()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for ctx.Err() == nil {
		j := q.claimNext()
		if j == nil {
			select {
			case <-ctx.Done():
				return
			case <-q.wake:
			case <-ticker.C:
			}
			continue
		}

		err := q.execute(ctx, j)
		q.finish(ctx, j, err)
		q.releaseVolume(j.volumeID)
	}
}

func (q *Queue) volumeOnline(volID string) bool {
	var mountPath string
	if q.db.Raw().QueryRow(`SELECT mount_path FROM volume WHERE id = ?`, volID).Scan(&mountPath) != nil {
		return true
	}
	_, err := os.Stat(mountPath)
	return err == nil
}

func (q *Queue) finish(ctx context.Context, j *claimedJob, err error) {
	raw := q.db.Raw()
	if err == nil {
		_, _ = raw.Exec(`UPDATE job SET state = 'done', error = NULL WHERE id = ?`, j.id)
		if q.onUpdated != nil {
			q.onUpdated(j.fileID)
		}
		return
	}
	// App shutdown or an unplugged drive is not the file's fault: requeue without using up an attempt.
	if ctx.Err() != nil || !q.volumeOnline(j.volumeID) {
		runAfter := time.Now().Add(30 * time.Second).UnixMilli()
		_, _ = raw.Exec(`UPDATE job SET state = 'queued', attempts = attempts - 1, run_after = ? WHERE id = ?`, runAfter, j.id)
		return
	}
	if j.attempts < 2 {
		runAfter := time.Now().Add(time.Duration(j.attempts*2) * time.Second).UnixMilli()
		_, _ = raw.Exec(`UPDATE job SET state = 'queued', run_after = ?, error = ? WHERE id = ?`, runAfter, err.Error(), j.id)
		return
	}
	_, _ = raw.Exec(`UPDATE job SET state = 'failed', error = ? WHERE id = ?`, err.Error(), j.id)
	if j.kind == "probe" {
		_, _ = raw.Exec(`UPDATE file SET probe_state = 'failed' WHERE id = ?`, j.fileID)
	}
	if q.onUpdated != nil {
		q.onUpdated(j.fileID)
	}
}

func (q *Queue) execute(ctx context.Context, j *claimedJob) error {
	fullPath, volID, err := q.db.ResolveFilePath(j.fileID)
	if err != nil {
		return fmt.Errorf("resolve file path: %w", err)
	}
	switch j.kind {
	case "probe":
		return q.runProbe(ctx, j.fileID, volID, fullPath)
	case "cover":
		return q.runCover(ctx, j.fileID, fullPath)
	case "storyboard":
		return q.runStoryboard(ctx, j.fileID, fullPath)
	default:
		return fmt.Errorf("unknown job kind: %s", j.kind)
	}
}

type ffprobeOutput struct {
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		CodecType string `json:"codec_type"`
		CodecName string `json:"codec_name"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	} `json:"streams"`
}

func (q *Queue) runProbe(ctx context.Context, fileID, volumeID, fullPath string) error {
	if q.tools.FFprobe == "" {
		return fmt.Errorf("ffprobe not found")
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(pctx, q.tools.FFprobe,
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		tools.FFmpegInputArg(fullPath),
	)
	tools.HideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("ffprobe failed: %w", err)
	}

	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return fmt.Errorf("parse ffprobe json: %w", err)
	}

	var vCodec, aCodec string
	var width, height int
	for _, st := range parsed.Streams {
		if st.CodecType == "video" && vCodec == "" {
			vCodec = st.CodecName
			width = st.Width
			height = st.Height
		}
		if st.CodecType == "audio" && aCodec == "" {
			aCodec = st.CodecName
		}
	}
	var durationMs int64
	if sec, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && sec > 0 {
		durationMs = int64(sec * 1000)
	}
	container, _, _ := strings.Cut(parsed.Format.FormatName, ",")

	_, err = q.db.Raw().Exec(`
		UPDATE file
		SET container = ?, video_codec = ?, audio_codec = ?,
		    width = ?, height = ?, duration_ms = ?,
		    probe_json = ?, probe_state = 'ok'
		WHERE id = ?
	`, container, vCodec, aCodec, width, height, durationMs, string(out), fileID)
	if err != nil {
		return err
	}

	_ = q.enqueue("cover", fileID, volumeID, 15)
	_ = q.enqueue("storyboard", fileID, volumeID, 5)
	return nil
}

func (q *Queue) runCover(ctx context.Context, fileID, fullPath string) error {
	if q.tools.FFmpeg == "" {
		return fmt.Errorf("ffmpeg not found")
	}
	var durationMs int64
	_ = q.db.Raw().QueryRow(`SELECT COALESCE(duration_ms, 0) FROM file WHERE id = ?`, fileID).Scan(&durationMs)
	seekSec := 1.0
	if durationMs > 0 {
		seekSec = (float64(durationMs) / 1000.0) * 0.15
	}

	dest := filepath.Join(q.cacheDir, "covers", fileID+".jpg")
	tmp := dest + ".tmp.jpg"
	pctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	cmd := exec.CommandContext(pctx, q.tools.FFmpeg,
		"-nostdin", "-y",
		"-ss", fmt.Sprintf("%.2f", seekSec),
		"-i", tools.FFmpegInputArg(fullPath),
		"-frames:v", "1",
		"-vf", "scale=480:-2",
		"-q:v", "3",
		tmp,
	)
	tools.HideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cover ffmpeg failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	return q.upsertArtifact(fileID, "cover", dest)
}

func (q *Queue) runStoryboard(ctx context.Context, fileID, fullPath string) error {
	if q.tools.FFmpeg == "" {
		return fmt.Errorf("ffmpeg not found")
	}
	var durationMs int64
	_ = q.db.Raw().QueryRow(`SELECT COALESCE(duration_ms, 0) FROM file WHERE id = ?`, fileID).Scan(&durationMs)
	if durationMs <= 0 {
		return fmt.Errorf("cannot build storyboard without duration")
	}

	dest := filepath.Join(q.cacheDir, "storyboards", fileID+".jpg")
	tmp := dest + ".tmp.jpg"
	durSec := float64(durationMs) / 1000.0

	// One fast-seeking input per tile; decoding a full-length video would hit the timeout.
	const tiles = 25
	args := []string{"-nostdin", "-y", "-v", "error"}
	var graph, labels strings.Builder
	for i := range tiles {
		args = append(args, "-threads", "1", "-an", "-ss", fmt.Sprintf("%.3f", durSec*(float64(i)+0.5)/tiles),
			"-i", tools.FFmpegInputArg(fullPath))
		fmt.Fprintf(&graph, "[%d:v:0]trim=end_frame=1,scale=240:136:force_original_aspect_ratio=decrease,pad=240:136:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p[t%d];", i, i)
		fmt.Fprintf(&labels, "[t%d]", i)
	}
	fmt.Fprintf(&graph, "%sconcat=n=%d,tile=5x5", labels.String(), tiles)
	args = append(args, "-filter_complex", graph.String(), "-frames:v", "1", "-q:v", "4", tmp)

	pctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(pctx, q.tools.FFmpeg, args...)
	tools.HideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("storyboard ffmpeg failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	return q.upsertArtifact(fileID, "storyboard", dest)
}

func (q *Queue) upsertArtifact(fileID, kind, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	_, err = q.db.Raw().Exec(`
		INSERT INTO artifact(id, file_id, kind, settings_version, path, size_bytes, last_used_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(file_id, kind, settings_version) DO UPDATE SET
			path = excluded.path,
			size_bytes = excluded.size_bytes,
			last_used_at = excluded.last_used_at
	`, catalog.NewID(), fileID, kind, settingsVersion, path, info.Size(), time.Now().UnixMilli())
	return err
}

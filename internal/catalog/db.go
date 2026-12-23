package catalog

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

// DB owns the SQLite catalog database.
type DB struct {
	sql *sql.DB
}

// Volume represents a tracked storage root (inbox, library, or archive).
type Volume struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Kind       string `json:"kind"`
	Role       string `json:"role"`
	MountPath  string `json:"mountPath"`
	LastSeenAt *int64 `json:"lastSeenAt"`
	Online     bool   `json:"online"`
	ItemCount  int    `json:"itemCount"`
}

// Tag is a flat label attached to items or markers.
type Tag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Performer is an optional creator/performer entity.
type Performer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Aliases string `json:"aliases"`
	Notes   string `json:"notes"`
}

// Marker is a timestamped scene marker inside an item.
type Marker struct {
	ID           string  `json:"id"`
	ItemID       string  `json:"itemId"`
	Title        string  `json:"title"`
	PositionMs   int64   `json:"positionMs"`
	EndMs        *int64  `json:"endMs"`
	PrimaryTagID *string `json:"primaryTagId"`
	CreatedAt    int64   `json:"createdAt"`
}

// ItemSummary is the card payload returned for the library grid.
type ItemSummary struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Rating        *int     `json:"rating"`
	PrimaryFileID *string  `json:"primaryFileId"`
	Container     string   `json:"container"`
	VideoCodec    string   `json:"videoCodec"`
	AudioCodec    string   `json:"audioCodec"`
	Width         int      `json:"width"`
	Height        int      `json:"height"`
	DurationMs    int64    `json:"durationMs"`
	SizeBytes     int64    `json:"sizeBytes"`
	ProbeState    string   `json:"probeState"`
	VolumeID      string   `json:"volumeId"`
	VolumeLabel   string   `json:"volumeLabel"`
	VolumeRole    string   `json:"volumeRole"`
	RelativePath  string   `json:"relativePath"`
	LocationState string   `json:"locationState"`
	Online        bool     `json:"online"`
	PositionMs    int64    `json:"positionMs"`
	PlayCount     int      `json:"playCount"`
	HasCover      bool     `json:"hasCover"`
	HasCustom     bool     `json:"hasCustomCover"`
	HasStoryboard bool     `json:"hasStoryboard"`
	Tags          []string `json:"tags"`
	Performers    []string `json:"performers"`
	MarkerCount   int      `json:"markerCount"`
	CreatedAt     int64    `json:"createdAt"`
	UpdatedAt     int64    `json:"updatedAt"`
}

// ItemDetail extends ItemSummary with notes, full tag/performer objects, and markers.
type ItemDetail struct {
	ItemSummary
	Notes            string      `json:"notes"`
	TagObjects       []Tag       `json:"tagObjects"`
	PerformerObjects []Performer `json:"performerObjects"`
	Markers          []Marker    `json:"markers"`
	FullPath         string      `json:"fullPath"`
}

// ListFilter configures library grid queries.
type ListFilter struct {
	Query     string `json:"query"`
	VolumeID  string `json:"volumeId"`
	Role      string `json:"role"`
	Tag       string `json:"tag"`
	Performer string `json:"performer"`
	MinRating int    `json:"minRating"`
	Unwatched bool   `json:"unwatched"`
	Random    bool   `json:"random"`
	Limit     int    `json:"limit"`
}

// NewID returns a random 16-hex-char identifier.
func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Open initializes the SQLite database at dbPath with WAL mode and foreign keys.
func Open(dbPath string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create vault dir: %w", err)
	}
	dsn := dbPath + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single writer connection keeps WAL writes predictable and avoids SQLITE_BUSY under goroutines.
	conn.SetMaxOpenConns(1)
	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	db := &DB{sql: conn}
	if err := db.migrate(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return db, nil
}

// Close closes the underlying SQLite connection.
func (d *DB) Close() error {
	return d.sql.Close()
}

// Raw exposes the underlying *sql.DB for internal storage/jobs packages.
func (d *DB) Raw() *sql.DB {
	return d.sql
}

func (d *DB) migrate() error {
	stmts := []string{
		`PRAGMA foreign_keys = ON;`,
		`PRAGMA journal_mode = WAL;`,
		`PRAGMA busy_timeout = 5000;`,
		`CREATE TABLE IF NOT EXISTS volume (
			id           TEXT PRIMARY KEY,
			label        TEXT NOT NULL,
			kind         TEXT NOT NULL CHECK (kind IN ('internal','usb','nas')),
			role         TEXT NOT NULL DEFAULT 'library' CHECK (role IN ('inbox','library','archive')),
			mount_path   TEXT NOT NULL,
			last_seen_at INTEGER
		);`,
		`CREATE TABLE IF NOT EXISTS item (
			id              TEXT PRIMARY KEY,
			title           TEXT NOT NULL,
			rating          INTEGER CHECK (rating BETWEEN 1 AND 5),
			notes           TEXT,
			primary_file_id TEXT,
			created_at      INTEGER NOT NULL,
			updated_at      INTEGER NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS file (
			id           TEXT PRIMARY KEY,
			item_id      TEXT NOT NULL REFERENCES item(id) ON DELETE CASCADE,
			size_bytes   INTEGER NOT NULL,
			quick_hash   TEXT NOT NULL,
			full_hash    TEXT,
			container    TEXT,
			video_codec  TEXT,
			audio_codec  TEXT,
			width        INTEGER,
			height       INTEGER,
			duration_ms  INTEGER,
			probe_json   TEXT,
			probe_state  TEXT NOT NULL DEFAULT 'pending' CHECK (probe_state IN ('pending','ok','failed'))
		);`,
		`CREATE INDEX IF NOT EXISTS file_by_hash ON file(size_bytes, quick_hash);`,
		`CREATE TABLE IF NOT EXISTS scan (
			id          TEXT PRIMARY KEY,
			volume_id   TEXT NOT NULL REFERENCES volume(id) ON DELETE CASCADE,
			state       TEXT NOT NULL CHECK (state IN ('running','complete','aborted')),
			started_at  INTEGER NOT NULL,
			finished_at INTEGER
		);`,
		`CREATE TABLE IF NOT EXISTS location (
			id            TEXT PRIMARY KEY,
			volume_id     TEXT NOT NULL REFERENCES volume(id) ON DELETE CASCADE,
			relative_path TEXT NOT NULL,
			file_id       TEXT REFERENCES file(id) ON DELETE SET NULL,
			size_bytes    INTEGER NOT NULL,
			mtime_ms      INTEGER NOT NULL,
			state         TEXT NOT NULL CHECK (state IN ('present','missing','trashed')),
			last_scan_id  TEXT REFERENCES scan(id) ON DELETE SET NULL,
			UNIQUE (volume_id, relative_path)
		);`,
		`CREATE TABLE IF NOT EXISTS tag (
			id   TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE
		);`,
		`CREATE TABLE IF NOT EXISTS item_tag (
			item_id TEXT NOT NULL REFERENCES item(id) ON DELETE CASCADE,
			tag_id  TEXT NOT NULL REFERENCES tag(id) ON DELETE CASCADE,
			PRIMARY KEY (item_id, tag_id)
		);`,
		`CREATE TABLE IF NOT EXISTS performer (
			id      TEXT PRIMARY KEY,
			name    TEXT NOT NULL UNIQUE COLLATE NOCASE,
			aliases TEXT,
			notes   TEXT
		);`,
		`CREATE TABLE IF NOT EXISTS item_performer (
			item_id      TEXT NOT NULL REFERENCES item(id) ON DELETE CASCADE,
			performer_id TEXT NOT NULL REFERENCES performer(id) ON DELETE CASCADE,
			PRIMARY KEY (item_id, performer_id)
		);`,
		`CREATE TABLE IF NOT EXISTS marker (
			id             TEXT PRIMARY KEY,
			item_id        TEXT NOT NULL REFERENCES item(id) ON DELETE CASCADE,
			title          TEXT NOT NULL,
			position_ms    INTEGER NOT NULL,
			end_ms         INTEGER,
			primary_tag_id TEXT REFERENCES tag(id) ON DELETE SET NULL,
			created_at     INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS marker_by_item ON marker(item_id, position_ms);`,
		`CREATE TABLE IF NOT EXISTS playback_state (
			item_id        TEXT PRIMARY KEY REFERENCES item(id) ON DELETE CASCADE,
			position_ms    INTEGER NOT NULL DEFAULT 0,
			play_count     INTEGER NOT NULL DEFAULT 0,
			last_played_at INTEGER
		);`,
		`CREATE TABLE IF NOT EXISTS custom_cover (
			item_id  TEXT PRIMARY KEY REFERENCES item(id) ON DELETE CASCADE,
			source   TEXT NOT NULL CHECK (source IN ('frame','upload')),
			frame_ms INTEGER,
			path     TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS artifact (
			id               TEXT PRIMARY KEY,
			file_id          TEXT NOT NULL REFERENCES file(id) ON DELETE CASCADE,
			kind             TEXT NOT NULL CHECK (kind IN ('cover','storyboard')),
			settings_version INTEGER NOT NULL,
			path             TEXT NOT NULL,
			size_bytes       INTEGER NOT NULL,
			last_used_at     INTEGER,
			UNIQUE (file_id, kind, settings_version)
		);`,
		`CREATE TABLE IF NOT EXISTS job (
			id         TEXT PRIMARY KEY,
			kind       TEXT NOT NULL,
			dedupe_key TEXT NOT NULL,
			volume_id  TEXT REFERENCES volume(id) ON DELETE CASCADE,
			payload    TEXT NOT NULL,
			priority   INTEGER NOT NULL DEFAULT 0,
			state      TEXT NOT NULL CHECK (state IN ('queued','running','done','failed')),
			attempts   INTEGER NOT NULL DEFAULT 0,
			run_after  INTEGER NOT NULL,
			error      TEXT
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS job_active ON job(dedupe_key) WHERE state IN ('queued','running');`,
		`CREATE TABLE IF NOT EXISTS setting (
			key   TEXT PRIMARY KEY,
			value NOT NULL
		);`,
		// FTS5 trigram index for Thai + English substring search.
		`CREATE VIRTUAL TABLE IF NOT EXISTS item_fts USING fts5(
			item_id UNINDEXED,
			title,
			notes,
			tokenize = 'trigram'
		);`,
		`CREATE TRIGGER IF NOT EXISTS item_ai AFTER INSERT ON item BEGIN
			INSERT INTO item_fts(item_id, title, notes) VALUES (new.id, new.title, COALESCE(new.notes, ''));
		END;`,
		`CREATE TRIGGER IF NOT EXISTS item_au AFTER UPDATE OF title, notes ON item BEGIN
			DELETE FROM item_fts WHERE item_id = old.id;
			INSERT INTO item_fts(item_id, title, notes) VALUES (new.id, new.title, COALESCE(new.notes, ''));
		END;`,
		`CREATE TRIGGER IF NOT EXISTS item_ad AFTER DELETE ON item BEGIN
			DELETE FROM item_fts WHERE item_id = old.id;
		END;`,
	}
	for _, stmt := range stmts {
		if _, err := d.sql.Exec(stmt); err != nil {
			return fmt.Errorf("exec %q: %w", stmt[:min(len(stmt), 48)], err)
		}
	}
	return nil
}

// ListVolumes returns all registered volumes along with live mount existence check.
func (d *DB) ListVolumes() ([]Volume, error) {
	rows, err := d.sql.Query(`
		SELECT v.id, v.label, v.kind, v.role, v.mount_path, v.last_seen_at,
		       COUNT(DISTINCT l.file_id)
		FROM volume v
		LEFT JOIN location l ON l.volume_id = v.id AND l.state = 'present'
		GROUP BY v.id
		ORDER BY CASE v.role WHEN 'inbox' THEN 0 WHEN 'library' THEN 1 ELSE 2 END, v.label
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Volume
	for rows.Next() {
		var v Volume
		var lastSeen sql.NullInt64
		if err := rows.Scan(&v.ID, &v.Label, &v.Kind, &v.Role, &v.MountPath, &lastSeen, &v.ItemCount); err != nil {
			return nil, err
		}
		if lastSeen.Valid {
			val := lastSeen.Int64
			v.LastSeenAt = &val
		}
		if info, err := os.Stat(v.MountPath); err == nil && info.IsDir() {
			v.Online = true
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// UpsertVolume inserts or updates a volume entry.
func (d *DB) UpsertVolume(v Volume) error {
	now := time.Now().UnixMilli()
	_, err := d.sql.Exec(`
		INSERT INTO volume(id, label, kind, role, mount_path, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			label = excluded.label,
			kind = excluded.kind,
			role = excluded.role,
			mount_path = excluded.mount_path,
			last_seen_at = excluded.last_seen_at
	`, v.ID, v.Label, v.Kind, v.Role, v.MountPath, now)
	return err
}

// ListTags returns all tags sorted by name.
func (d *DB) ListTags() ([]Tag, error) {
	rows, err := d.sql.Query(`SELECT id, name FROM tag ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tag
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListPerformers returns all performers sorted by name.
func (d *DB) ListPerformers() ([]Performer, error) {
	rows, err := d.sql.Query(`SELECT id, name, COALESCE(aliases,''), COALESCE(notes,'') FROM performer ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Performer
	for rows.Next() {
		var p Performer
		if err := rows.Scan(&p.ID, &p.Name, &p.Aliases, &p.Notes); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// whereClause builds the WHERE clause (empty when nothing is filtered) and its arguments.
func (f ListFilter) whereClause() (string, []any) {
	var where []string
	var args []any

	q := strings.TrimSpace(f.Query)
	if q != "" {
		if utf8.RuneCountInString(q) >= 3 {
			// Escape double quotes for FTS5 phrase matching so punctuation never breaks queries.
			escaped := `"` + strings.ReplaceAll(q, `"`, `""`) + `"`
			where = append(where, `i.id IN (SELECT item_id FROM item_fts WHERE item_fts MATCH ?)`)
			args = append(args, escaped)
		} else {
			pattern := "%" + q + "%"
			where = append(where, `(i.title LIKE ? OR COALESCE(i.notes,'') LIKE ?)`)
			args = append(args, pattern, pattern)
		}
	}
	if f.VolumeID != "" {
		where = append(where, `l.volume_id = ?`)
		args = append(args, f.VolumeID)
	}
	if f.Role != "" {
		where = append(where, `v.role = ?`)
		args = append(args, f.Role)
	}
	if f.Tag != "" {
		where = append(where, `EXISTS (SELECT 1 FROM item_tag it JOIN tag t ON t.id = it.tag_id WHERE it.item_id = i.id AND t.name = ? COLLATE NOCASE)`)
		args = append(args, f.Tag)
	}
	if f.Performer != "" {
		where = append(where, `EXISTS (SELECT 1 FROM item_performer ip JOIN performer p ON p.id = ip.performer_id WHERE ip.item_id = i.id AND p.name = ? COLLATE NOCASE)`)
		args = append(args, f.Performer)
	}
	if f.MinRating > 0 {
		where = append(where, `COALESCE(i.rating, 0) >= ?`)
		args = append(args, f.MinRating)
	}
	if f.Unwatched {
		where = append(where, `COALESCE(ps.play_count, 0) = 0`)
	}

	if len(where) == 0 {
		return "", nil
	}
	return "WHERE " + strings.Join(where, " AND "), args
}

// ListItems queries the catalog with Thai+English FTS5 trigram search and filters.
func (d *DB) ListItems(f ListFilter) ([]ItemSummary, error) {
	whereSQL, args := f.whereClause()
	orderSQL := "ORDER BY i.created_at DESC"
	if f.Random {
		orderSQL = "ORDER BY RANDOM()"
	}
	limit := f.Limit
	if limit <= 0 || limit > 2000 {
		limit = 500
	}

	query := fmt.Sprintf(`
		SELECT
			i.id, i.title, i.rating, i.primary_file_id, i.created_at, i.updated_at,
			COALESCE(fl.container, ''), COALESCE(fl.video_codec, ''), COALESCE(fl.audio_codec, ''),
			COALESCE(fl.width, 0), COALESCE(fl.height, 0), COALESCE(fl.duration_ms, 0),
			COALESCE(fl.size_bytes, 0), COALESCE(fl.probe_state, 'pending'),
			COALESCE(v.id, ''), COALESCE(v.label, ''), COALESCE(v.role, ''), COALESCE(v.mount_path, ''),
			COALESCE(l.relative_path, ''), COALESCE(l.state, 'missing'),
			COALESCE(ps.position_ms, 0), COALESCE(ps.play_count, 0),
			EXISTS(SELECT 1 FROM custom_cover cc WHERE cc.item_id = i.id),
			EXISTS(SELECT 1 FROM artifact a WHERE a.file_id = fl.id AND a.kind = 'cover'),
			EXISTS(SELECT 1 FROM artifact a WHERE a.file_id = fl.id AND a.kind = 'storyboard'),
			(SELECT COUNT(*) FROM marker m WHERE m.item_id = i.id)
		FROM item i
		LEFT JOIN file fl ON fl.id = i.primary_file_id
		LEFT JOIN location l ON l.id = (
			SELECT l2.id FROM location l2
			WHERE l2.file_id = fl.id
			ORDER BY CASE l2.state WHEN 'present' THEN 0 ELSE 1 END, l2.mtime_ms DESC
			LIMIT 1
		)
		LEFT JOIN volume v ON v.id = l.volume_id
		LEFT JOIN playback_state ps ON ps.item_id = i.id
		%s
		%s
		LIMIT %d
	`, whereSQL, orderSQL, limit)

	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []ItemSummary
	volOnline := map[string]bool{}
	for rows.Next() {
		it, err := scanItemSummary(rows, volOnline)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Hydrate tag and performer names for the returned items.
	for i := range items {
		tags, err := d.itemTagNames(items[i].ID)
		if err == nil && tags != nil {
			items[i].Tags = tags
		}
		perfs, err := d.itemPerformerNames(items[i].ID)
		if err == nil && perfs != nil {
			items[i].Performers = perfs
		}
	}
	return items, nil
}

// scanItemSummary reads one ListItems row; volOnline caches which mount paths exist.
func scanItemSummary(rows *sql.Rows, volOnline map[string]bool) (ItemSummary, error) {
	var it ItemSummary
	var rating sql.NullInt64
	var primaryFileID sql.NullString
	var mountPath string
	var hasCustom, hasAutoCover, hasStoryboard bool

	if err := rows.Scan(
		&it.ID, &it.Title, &rating, &primaryFileID, &it.CreatedAt, &it.UpdatedAt,
		&it.Container, &it.VideoCodec, &it.AudioCodec,
		&it.Width, &it.Height, &it.DurationMs,
		&it.SizeBytes, &it.ProbeState,
		&it.VolumeID, &it.VolumeLabel, &it.VolumeRole, &mountPath,
		&it.RelativePath, &it.LocationState,
		&it.PositionMs, &it.PlayCount,
		&hasCustom, &hasAutoCover, &hasStoryboard,
		&it.MarkerCount,
	); err != nil {
		return it, err
	}
	if rating.Valid {
		r := int(rating.Int64)
		it.Rating = &r
	}
	if primaryFileID.Valid {
		id := primaryFileID.String
		it.PrimaryFileID = &id
	}
	it.HasCustom = hasCustom
	it.HasCover = hasCustom || hasAutoCover
	it.HasStoryboard = hasStoryboard

	if mountPath != "" {
		online, ok := volOnline[mountPath]
		if !ok {
			if info, err := os.Stat(mountPath); err == nil && info.IsDir() {
				online = true
			}
			volOnline[mountPath] = online
		}
		it.Online = online && it.LocationState == "present"
	}
	it.Tags = []string{}
	it.Performers = []string{}
	return it, nil
}

func (d *DB) itemTagNames(itemID string) ([]string, error) {
	rows, err := d.sql.Query(`
		SELECT t.name FROM item_tag it
		JOIN tag t ON t.id = it.tag_id
		WHERE it.item_id = ?
		ORDER BY t.name COLLATE NOCASE
	`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func (d *DB) itemPerformerNames(itemID string) ([]string, error) {
	rows, err := d.sql.Query(`
		SELECT p.name FROM item_performer ip
		JOIN performer p ON p.id = ip.performer_id
		WHERE ip.item_id = ?
		ORDER BY p.name COLLATE NOCASE
	`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// GetItemDetail loads full metadata, tags, performers, markers, and resolved disk path.
func (d *DB) GetItemDetail(itemID string) (*ItemDetail, error) {
	items, err := d.listSingleItem(itemID)
	if err != nil {
		return nil, err
	}
	var detail ItemDetail
	detail.ItemSummary = items

	var notes sql.NullString
	if err := d.sql.QueryRow(`SELECT notes FROM item WHERE id = ?`, itemID).Scan(&notes); err != nil {
		return nil, err
	}
	detail.Notes = notes.String

	// Tag objects
	tRows, err := d.sql.Query(`
		SELECT t.id, t.name FROM item_tag it JOIN tag t ON t.id = it.tag_id
		WHERE it.item_id = ? ORDER BY t.name COLLATE NOCASE
	`, itemID)
	if err == nil {
		defer tRows.Close()
		for tRows.Next() {
			var t Tag
			if err := tRows.Scan(&t.ID, &t.Name); err == nil {
				detail.TagObjects = append(detail.TagObjects, t)
			}
		}
		if err := tRows.Err(); err != nil {
			return nil, err
		}
	}
	if detail.TagObjects == nil {
		detail.TagObjects = []Tag{}
	}

	// Performer objects
	pRows, err := d.sql.Query(`
		SELECT p.id, p.name, COALESCE(p.aliases,''), COALESCE(p.notes,'')
		FROM item_performer ip JOIN performer p ON p.id = ip.performer_id
		WHERE ip.item_id = ? ORDER BY p.name COLLATE NOCASE
	`, itemID)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p Performer
			if err := pRows.Scan(&p.ID, &p.Name, &p.Aliases, &p.Notes); err == nil {
				detail.PerformerObjects = append(detail.PerformerObjects, p)
			}
		}
		if err := pRows.Err(); err != nil {
			return nil, err
		}
	}
	if detail.PerformerObjects == nil {
		detail.PerformerObjects = []Performer{}
	}

	// Markers
	mRows, err := d.sql.Query(`
		SELECT id, item_id, title, position_ms, end_ms, primary_tag_id, created_at
		FROM marker WHERE item_id = ? ORDER BY position_ms ASC
	`, itemID)
	if err == nil {
		defer mRows.Close()
		for mRows.Next() {
			var m Marker
			var endMs sql.NullInt64
			var tagID sql.NullString
			if err := mRows.Scan(&m.ID, &m.ItemID, &m.Title, &m.PositionMs, &endMs, &tagID, &m.CreatedAt); err == nil {
				if endMs.Valid {
					v := endMs.Int64
					m.EndMs = &v
				}
				if tagID.Valid {
					v := tagID.String
					m.PrimaryTagID = &v
				}
				detail.Markers = append(detail.Markers, m)
			}
		}
		if err := mRows.Err(); err != nil {
			return nil, err
		}
	}
	if detail.Markers == nil {
		detail.Markers = []Marker{}
	}

	if fullPath, err := d.ResolveItemPath(itemID); err == nil {
		detail.FullPath = fullPath
	}
	return &detail, nil
}

func (d *DB) listSingleItem(itemID string) (ItemSummary, error) {
	var it ItemSummary
	var rating sql.NullInt64
	var primaryFileID sql.NullString
	var mountPath string
	var hasCustom, hasAutoCover, hasStoryboard bool

	err := d.sql.QueryRow(`
		SELECT
			i.id, i.title, i.rating, i.primary_file_id, i.created_at, i.updated_at,
			COALESCE(fl.container, ''), COALESCE(fl.video_codec, ''), COALESCE(fl.audio_codec, ''),
			COALESCE(fl.width, 0), COALESCE(fl.height, 0), COALESCE(fl.duration_ms, 0),
			COALESCE(fl.size_bytes, 0), COALESCE(fl.probe_state, 'pending'),
			COALESCE(v.id, ''), COALESCE(v.label, ''), COALESCE(v.role, ''), COALESCE(v.mount_path, ''),
			COALESCE(l.relative_path, ''), COALESCE(l.state, 'missing'),
			COALESCE(ps.position_ms, 0), COALESCE(ps.play_count, 0),
			EXISTS(SELECT 1 FROM custom_cover cc WHERE cc.item_id = i.id),
			EXISTS(SELECT 1 FROM artifact a WHERE a.file_id = fl.id AND a.kind = 'cover'),
			EXISTS(SELECT 1 FROM artifact a WHERE a.file_id = fl.id AND a.kind = 'storyboard'),
			(SELECT COUNT(*) FROM marker m WHERE m.item_id = i.id)
		FROM item i
		LEFT JOIN file fl ON fl.id = i.primary_file_id
		LEFT JOIN location l ON l.id = (
			SELECT l2.id FROM location l2
			WHERE l2.file_id = fl.id
			ORDER BY CASE l2.state WHEN 'present' THEN 0 ELSE 1 END, l2.mtime_ms DESC
			LIMIT 1
		)
		LEFT JOIN volume v ON v.id = l.volume_id
		LEFT JOIN playback_state ps ON ps.item_id = i.id
		WHERE i.id = ?
	`, itemID).Scan(
		&it.ID, &it.Title, &rating, &primaryFileID, &it.CreatedAt, &it.UpdatedAt,
		&it.Container, &it.VideoCodec, &it.AudioCodec,
		&it.Width, &it.Height, &it.DurationMs,
		&it.SizeBytes, &it.ProbeState,
		&it.VolumeID, &it.VolumeLabel, &it.VolumeRole, &mountPath,
		&it.RelativePath, &it.LocationState,
		&it.PositionMs, &it.PlayCount,
		&hasCustom, &hasAutoCover, &hasStoryboard,
		&it.MarkerCount,
	)
	if err != nil {
		return it, err
	}
	if rating.Valid {
		r := int(rating.Int64)
		it.Rating = &r
	}
	if primaryFileID.Valid {
		id := primaryFileID.String
		it.PrimaryFileID = &id
	}
	it.HasCustom = hasCustom
	it.HasCover = hasCustom || hasAutoCover
	it.HasStoryboard = hasStoryboard
	if mountPath != "" {
		if info, err := os.Stat(mountPath); err == nil && info.IsDir() && it.LocationState == "present" {
			it.Online = true
		}
	}
	it.Tags, _ = d.itemTagNames(it.ID)
	if it.Tags == nil {
		it.Tags = []string{}
	}
	it.Performers, _ = d.itemPerformerNames(it.ID)
	if it.Performers == nil {
		it.Performers = []string{}
	}
	return it, nil
}

// ResolveItemPath maps an item ID to its absolute file path on disk, verifying volume containment.
func (d *DB) ResolveItemPath(itemID string) (string, error) {
	var mountPath, relPath string
	err := d.sql.QueryRow(`
		SELECT v.mount_path, l.relative_path
		FROM item i
		JOIN file fl ON fl.id = i.primary_file_id
		JOIN location l ON l.file_id = fl.id AND l.state = 'present'
		JOIN volume v ON v.id = l.volume_id
		WHERE i.id = ?
		ORDER BY l.mtime_ms DESC
		LIMIT 1
	`, itemID).Scan(&mountPath, &relPath)
	if err != nil {
		return "", err
	}
	joined := filepath.Clean(filepath.Join(mountPath, filepath.FromSlash(relPath)))
	root := filepath.Clean(mountPath)
	rel, err := filepath.Rel(root, joined)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("resolved path escapes volume root")
	}
	return joined, nil
}

// ResolveFilePath maps a file ID to an active absolute path and volume ID.
func (d *DB) ResolveFilePath(fileID string) (fullPath string, volumeID string, err error) {
	var mountPath, relPath string
	err = d.sql.QueryRow(`
		SELECT v.mount_path, l.relative_path, v.id
		FROM location l
		JOIN volume v ON v.id = l.volume_id
		WHERE l.file_id = ? AND l.state = 'present'
		ORDER BY l.mtime_ms DESC
		LIMIT 1
	`, fileID).Scan(&mountPath, &relPath, &volumeID)
	if err != nil {
		return "", "", err
	}
	joined := filepath.Clean(filepath.Join(mountPath, filepath.FromSlash(relPath)))
	root := filepath.Clean(mountPath)
	rel, err := filepath.Rel(root, joined)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", "", fmt.Errorf("resolved path escapes volume root")
	}
	return joined, volumeID, nil
}

// UpdateItemMeta updates an item's title, rating (nil or 1..5), and notes.
func (d *DB) UpdateItemMeta(itemID, title string, rating *int, notes string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("title cannot be empty")
	}
	if rating != nil && (*rating < 1 || *rating > 5) {
		rating = nil
	}
	now := time.Now().UnixMilli()
	_, err := d.sql.Exec(`
		UPDATE item SET title = ?, rating = ?, notes = ?, updated_at = ?
		WHERE id = ?
	`, title, rating, notes, now, itemID)
	return err
}

// RemoveMissingItem deletes an item, its metadata, and its cover images. It refuses while any copy of
// the video is still present, which includes copies on an unplugged drive.
func (d *DB) RemoveMissingItem(itemID string) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var present bool
	if err := tx.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM location l JOIN file f ON f.id = l.file_id
			WHERE f.item_id = ? AND l.state != 'missing'
		)
	`, itemID).Scan(&present); err != nil {
		return err
	}
	if present {
		return fmt.Errorf("a copy of this video is still in the library")
	}
	images, err := itemImagePaths(tx, itemID)
	if err != nil {
		return err
	}
	// A leftover location row would stop a scan from adding the file again if it comes back.
	if _, err := tx.Exec(`DELETE FROM location WHERE file_id IN (SELECT id FROM file WHERE item_id = ?)`, itemID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM item WHERE id = ?`, itemID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, p := range images {
		_ = os.Remove(p)
	}
	return nil
}

func itemImagePaths(tx *sql.Tx, itemID string) ([]string, error) {
	rows, err := tx.Query(`
		SELECT a.path FROM artifact a JOIN file f ON f.id = a.file_id WHERE f.item_id = ?
		UNION ALL
		SELECT path FROM custom_cover WHERE item_id = ?
	`, itemID, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddTag ensures the tag exists and attaches it to the item.
func (d *DB) AddTag(itemID, tagName string) error {
	name := strings.TrimSpace(tagName)
	if name == "" {
		return fmt.Errorf("tag name cannot be empty")
	}
	var tagID string
	err := d.sql.QueryRow(`SELECT id FROM tag WHERE name = ? COLLATE NOCASE`, name).Scan(&tagID)
	if err == sql.ErrNoRows {
		tagID = NewID()
		if _, err := d.sql.Exec(`INSERT INTO tag(id, name) VALUES (?, ?)`, tagID, name); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	_, err = d.sql.Exec(`INSERT OR IGNORE INTO item_tag(item_id, tag_id) VALUES (?, ?)`, itemID, tagID)
	return err
}

// RemoveTag detaches a tag by name from an item.
func (d *DB) RemoveTag(itemID, tagName string) error {
	_, err := d.sql.Exec(`
		DELETE FROM item_tag
		WHERE item_id = ? AND tag_id IN (SELECT id FROM tag WHERE name = ? COLLATE NOCASE)
	`, itemID, strings.TrimSpace(tagName))
	return err
}

// AddPerformer ensures the performer exists and attaches them to the item.
func (d *DB) AddPerformer(itemID, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("performer name cannot be empty")
	}
	var id string
	err := d.sql.QueryRow(`SELECT id FROM performer WHERE name = ? COLLATE NOCASE`, name).Scan(&id)
	if err == sql.ErrNoRows {
		id = NewID()
		if _, err := d.sql.Exec(`INSERT INTO performer(id, name) VALUES (?, ?)`, id, name); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	_, err = d.sql.Exec(`INSERT OR IGNORE INTO item_performer(item_id, performer_id) VALUES (?, ?)`, itemID, id)
	return err
}

// RemovePerformer detaches a performer by name from an item.
func (d *DB) RemovePerformer(itemID, name string) error {
	_, err := d.sql.Exec(`
		DELETE FROM item_performer
		WHERE item_id = ? AND performer_id IN (SELECT id FROM performer WHERE name = ? COLLATE NOCASE)
	`, itemID, strings.TrimSpace(name))
	return err
}

// AddMarker creates a timestamped scene marker for an item.
func (d *DB) AddMarker(itemID, title string, positionMs int64) (*Marker, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Marker"
	}
	if positionMs < 0 {
		positionMs = 0
	}
	m := &Marker{
		ID:         NewID(),
		ItemID:     itemID,
		Title:      title,
		PositionMs: positionMs,
		CreatedAt:  time.Now().UnixMilli(),
	}
	_, err := d.sql.Exec(`
		INSERT INTO marker(id, item_id, title, position_ms, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, m.ID, m.ItemID, m.Title, m.PositionMs, m.CreatedAt)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// DeleteMarker removes a scene marker by ID.
func (d *DB) DeleteMarker(markerID string) error {
	_, err := d.sql.Exec(`DELETE FROM marker WHERE id = ?`, markerID)
	return err
}

// SavePlaybackState upserts the item's resume position and optionally increments play count.
func (d *DB) SavePlaybackState(itemID string, positionMs int64, incrementPlay bool) error {
	now := time.Now().UnixMilli()
	inc := 0
	if incrementPlay {
		inc = 1
	}
	_, err := d.sql.Exec(`
		INSERT INTO playback_state(item_id, position_ms, play_count, last_played_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET
			position_ms = excluded.position_ms,
			play_count = playback_state.play_count + excluded.play_count,
			last_played_at = excluded.last_played_at
	`, itemID, max(0, positionMs), inc, now)
	return err
}

// Volume returns the saved player volume, or 100 if none is saved.
func (d *DB) Volume() float64 {
	volume := 100.0
	_ = d.sql.QueryRow(`SELECT value FROM setting WHERE key = 'volume'`).Scan(&volume)
	return volume
}

// SaveVolume stores the player volume shared by all videos.
func (d *DB) SaveVolume(volume float64) error {
	_, err := d.sql.Exec(`
		INSERT INTO setting(key, value) VALUES ('volume', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, volume)
	return err
}

// SetCustomCover records a user-selected frame or uploaded cover image.
func (d *DB) SetCustomCover(itemID, source string, frameMs *int64, path string) error {
	_, err := d.sql.Exec(`
		INSERT INTO custom_cover(item_id, source, frame_ms, path)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET
			source = excluded.source,
			frame_ms = excluded.frame_ms,
			path = excluded.path
	`, itemID, source, frameMs, path)
	return err
}

// ClearCustomCover deletes the item's custom cover and its image, so the automatic cover shows again.
func (d *DB) ClearCustomCover(itemID string) error {
	var path string
	err := d.sql.QueryRow(`DELETE FROM custom_cover WHERE item_id = ? RETURNING path`, itemID).Scan(&path)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	_ = os.Remove(path)
	return nil
}

// CoverPathForItem returns custom cover path if set, otherwise auto-generated cover path.
func (d *DB) CoverPathForItem(itemID string) (string, error) {
	var customPath string
	err := d.sql.QueryRow(`SELECT path FROM custom_cover WHERE item_id = ?`, itemID).Scan(&customPath)
	if err == nil && customPath != "" {
		if _, statErr := os.Stat(customPath); statErr == nil {
			return customPath, nil
		}
	}
	var autoPath string
	err = d.sql.QueryRow(`
		SELECT a.path
		FROM item i
		JOIN artifact a ON a.file_id = i.primary_file_id AND a.kind = 'cover'
		WHERE i.id = ?
		ORDER BY a.settings_version DESC
		LIMIT 1
	`, itemID).Scan(&autoPath)
	if err != nil {
		return "", err
	}
	return autoPath, nil
}

// StoryboardPathForFile returns the generated 5x5 storyboard sprite path for a file ID.
func (d *DB) StoryboardPathForFile(fileID string) (string, error) {
	var path string
	err := d.sql.QueryRow(`
		SELECT path FROM artifact
		WHERE file_id = ? AND kind = 'storyboard'
		ORDER BY settings_version DESC
		LIMIT 1
	`, fileID).Scan(&path)
	return path, err
}

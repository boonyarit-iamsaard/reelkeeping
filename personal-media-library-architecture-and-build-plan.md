# Personal media library: local-first desktop architecture (working draft)

Dec 21, 2026 · @Boonyarit Iamsa-ard

> **Working draft:** This replaces the earlier local web-app proposal and captures the current direction for a private, local-first desktop video library. It is not locked for the real build—stack and schema details should be validated in M0 before committing.

## Why desktop (and how this relates to Stash)

[Stash](https://github.com/stashapp/stash) is the clear domain benchmark for this space: scenes, performers, studios, tags, scene markers, hover storyboards, and perceptual duplicate detection. This app keeps the core domain ideas that matter for a solo library while replacing the web-server shell with a native desktop experience designed for private media (e.g., downloaded videos starting in `~/Downloads/Video`).

Moving to a local-first desktop app removes most of the accidental complexity from the first draft:

- **Instant native playback:** Embedded `libmpv` plays MP4, MKV, TS, WebM, HEVC, AV1, AC-3/DTS, and damaged TS directly in-window with hardware decoding. That eliminates the remux cache, codec playback matrix, HTTP range server, HLS, and external-player fallback from version one.
- **Privacy & discretion:** No `127.0.0.1` HTTP server listening on a port, no browser tabs, history, or shared cache leaks, a boss key (instant mute + hide/blur), optional PIN/password lock, and one self-contained local vault directory.
- **Inbox → Archive triage:** Built around watching `~/Downloads/Video` as an Inbox so new downloads show up immediately—hover-scrub, watch, tag, mark timestamps, rate, trash junk, or move keepers to an external USB/archive drive with a keyboard-first Eagle/Lightroom feel.
- **Offline-safe multi-volume storage:** Unplugged USB drives stay browsable (covers, storyboards, tags, markers, search) and are never treated as deleted.

## Decisions & stack options

### Open questions before the real build

- [ ] **How well does `libmpv` + WebView2 compositing feel on Windows?** Tested in the M0 spike. If overlay controls, resize, fullscreen, or boss-key hide feel clunky, pivot to a dedicated native player surface or GPUI/Qt.
- [ ] **Performers and studios as dedicated tables in v1, or start with namespaced tags?** The draft includes lightweight `performer` / `item_performer` tables; studios can stay as tags until needed.
- [ ] **Database encryption:** Rely on OS full-disk or container encryption (BitLocker / VeraCrypt) for the vault folder, or add SQLCipher for the SQLite file itself?
- [ ] **Stash interoperability:** Should we plan for importing/exporting Stash metadata (or StashDB scrapers) later?

### Desktop stack comparison

| Stack | Strengths | Trade-offs for this app |
| --- | --- | --- |
| **Tauri v2 (Rust core + React/TS UI + embedded `libmpv`)** *(current working default)* | Fast Rust file I/O, hashing, SQLite, and FFmpeg orchestration; rapid UI iteration with WebView2, mature virtualized grids, and solid Thai text/IME | Windows WebView2 + `libmpv` overlay compositing and z-order need care (validated first in M0) |
| **GPUI (pure Rust)** | Native 120 fps feel, low memory, single language end-to-end, no webview overhead | No built-in video widget (requires custom `libmpv` GPU texture pipeline); Windows UI/IME/form ecosystem is still young |
| **Electron (TS + Chromium + `libmpv`)** | Huge ecosystem and fastest pure-TS prototyping | Heavier RAM/bundle footprint; still needs native `libmpv` for MKV/TS/HEVC/AC-3 playback; Node is weaker than Rust for heavy disk scanning |

### Proposed technical defaults

| Choice | Why | Cost |
| --- | --- | --- |
| Tauri v2 + Rust backend + React/TS UI | Typed IPC commands + events; zero local HTTP server | Two languages (Rust + TypeScript) |
| Embedded `libmpv` | Hardware-accelerated playback for every format in-window, plus frame capture | Native library bundling and window/texture integration |
| SQLite (`rusqlite`) in WAL mode | Real transactions, FTS5 trigram for Thai + English, no database server | Must live on a local disk; single writer at a time |
| `blake3` | Very fast quick hash (size + first/last 64 KB) and lazy full hash | Native crate dependency (trivial in Rust) |
| `ffmpeg` / `ffprobe` as child processes | Used **only** for probing, covers, and storyboards—never playback remuxing | Needs timeouts and process cleanup on cancel/exit |

## Scope

Version one serves one user on one Windows PC, with media on internal drives (including `~/Downloads/Video`) and removable USB drives.

| Area | Version one | Later |
| --- | --- | --- |
| Browsing & triage | Inbox (`~/Downloads/Video`), library grid, folder view, Thai + English search, tags, ratings, performers, unwatched & random filters | Saved filters, playlists/collections |
| Storage | Internal and USB volumes with marker files; offline browsing | NAS volumes |
| Playback | Embedded `libmpv`, resume position, A-B loop, speed control, scene markers/timestamps, in-player tagging, frame-to-cover | External controller presets |
| Previews | Automatic or custom cover, 5×5 storyboard hover scrubbing + seek-bar thumbnails | Short animated hover clips |
| Privacy | Offline-only (zero network calls), boss key (mute + hide/blur), optional PIN lock, isolated vault folder | SQLCipher if OS encryption isn’t enough |
| Managing | Rename, Inbox → Archive move across volumes, trash/restore, exact-hash duplicate review | Perceptual duplicates (phash), bulk rename rules |
| Metadata | Manual editing + scene markers | Stash import, optional StashDB scrapers |

## Architecture

Keep the structure lean with four clear areas in the Rust core and a thin React UI. No premature cross-module lint bureaucracy—keep interfaces small and data ownership obvious.

- **UI (WebView2 / React + TS):** Virtualized card grid, hover scrubbing, filter/tag bar, in-player overlay/sidebar, and keyboard shortcuts. Communicates over typed Tauri IPC commands and events. Never sends raw filesystem paths for mutations—only IDs.
- **Rust Core (4 areas):**
  - `catalog` — SQLite schema, migrations, items, tags, performers, markers, ratings, notes, playback state, FTS5 search.
  - `storage` — Volume markers, Inbox watcher (`notify`), scanner, `blake3` fingerprinting, crash-safe file operations (`rename`, `move`, `trash`, `restore`).
  - `player` — Embedded `libmpv` lifecycle, hardware decode config, playback controls, position/state events, and frame capture for custom covers.
  - `media_jobs` — Persistent SQLite job queue, per-volume concurrency cap, and `ffprobe` / cover / storyboard workers.
- **Vault layout (one private local directory on SSD):**
  - `library.db` — SQLite database (backed up).
  - `backups/` — Scheduled SQLite online backups (mirrored to another drive).
  - `custom_covers/` — User-picked frames and uploaded covers (backed up).
  - `cache/` — Generated auto covers and 5×5 storyboards (safe to delete and rebuild; kept out of OS temp and browser caches).

## Data model (SQLite)

Separating **item** (metadata), **file** (content identity), and **location** (where that content sits) lets tags, ratings, performers, and scene markers survive renames, re-encodes, changed drive letters, and Inbox → Archive moves.

```sql
CREATE TABLE volume (
  id           TEXT PRIMARY KEY,          -- also written to the marker file
  label        TEXT NOT NULL,
  kind         TEXT NOT NULL CHECK (kind IN ('internal','usb','nas')),
  role         TEXT NOT NULL DEFAULT 'library'
               CHECK (role IN ('inbox','library','archive')),
  mount_path   TEXT NOT NULL,             -- the only absolute path stored
  last_seen_at INTEGER
);

CREATE TABLE item (
  id              TEXT PRIMARY KEY,
  title           TEXT NOT NULL,
  rating          INTEGER CHECK (rating BETWEEN 1 AND 5),
  notes           TEXT,
  primary_file_id TEXT REFERENCES file(id),
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL
);

CREATE TABLE file (
  id           TEXT PRIMARY KEY,
  item_id      TEXT NOT NULL REFERENCES item(id),
  size_bytes   INTEGER NOT NULL,
  quick_hash   TEXT NOT NULL,             -- blake3 hint, never proof
  full_hash    TEXT,                      -- blake3 full hash, filled when needed
  container    TEXT,
  video_codec  TEXT,
  audio_codec  TEXT,
  width        INTEGER,
  height       INTEGER,
  duration_ms  INTEGER,
  probe_json   TEXT,
  probe_state  TEXT NOT NULL DEFAULT 'pending'
               CHECK (probe_state IN ('pending','ok','failed'))
);
CREATE INDEX file_by_hash ON file(size_bytes, quick_hash);  -- not unique

CREATE TABLE location (
  id            TEXT PRIMARY KEY,
  volume_id     TEXT NOT NULL REFERENCES volume(id),
  relative_path TEXT NOT NULL,            -- forward slashes, case kept
  file_id       TEXT REFERENCES file(id), -- null until fingerprinted
  size_bytes    INTEGER NOT NULL,
  mtime_ms      INTEGER NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('present','missing','trashed')),
  last_scan_id  TEXT REFERENCES scan(id),
  UNIQUE (volume_id, relative_path)
);

CREATE TABLE scan (
  id          TEXT PRIMARY KEY,
  volume_id   TEXT NOT NULL REFERENCES volume(id),
  state       TEXT NOT NULL CHECK (state IN ('running','complete','aborted')),
  started_at  INTEGER NOT NULL,
  finished_at INTEGER
);

CREATE TABLE tag (
  id   TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE
);

CREATE TABLE item_tag (
  item_id TEXT NOT NULL REFERENCES item(id),
  tag_id  TEXT NOT NULL REFERENCES tag(id),
  PRIMARY KEY (item_id, tag_id)
);

CREATE TABLE performer (
  id      TEXT PRIMARY KEY,
  name    TEXT NOT NULL UNIQUE COLLATE NOCASE,
  aliases TEXT,
  notes   TEXT
);

CREATE TABLE item_performer (
  item_id      TEXT NOT NULL REFERENCES item(id),
  performer_id TEXT NOT NULL REFERENCES performer(id),
  PRIMARY KEY (item_id, performer_id)
);

CREATE TABLE marker (
  id             TEXT PRIMARY KEY,
  item_id        TEXT NOT NULL REFERENCES item(id),
  title          TEXT NOT NULL,
  position_ms    INTEGER NOT NULL,
  end_ms         INTEGER,
  primary_tag_id TEXT REFERENCES tag(id),
  created_at     INTEGER NOT NULL
);
CREATE INDEX marker_by_item ON marker(item_id, position_ms);

CREATE TABLE playback_state (
  item_id        TEXT PRIMARY KEY REFERENCES item(id),
  position_ms    INTEGER NOT NULL DEFAULT 0,
  play_count     INTEGER NOT NULL DEFAULT 0,
  last_played_at INTEGER
);

CREATE TABLE custom_cover (               -- user data: backed up
  item_id  TEXT PRIMARY KEY REFERENCES item(id),
  source   TEXT NOT NULL CHECK (source IN ('frame','upload')),
  frame_ms INTEGER,
  path     TEXT NOT NULL
);

CREATE TABLE artifact (                   -- derived: safe to delete
  id               TEXT PRIMARY KEY,
  file_id          TEXT NOT NULL REFERENCES file(id),
  kind             TEXT NOT NULL CHECK (kind IN ('cover','storyboard')),
  settings_version INTEGER NOT NULL,
  path             TEXT NOT NULL,
  size_bytes       INTEGER NOT NULL,
  last_used_at     INTEGER,
  UNIQUE (file_id, kind, settings_version)
);

CREATE TABLE job (
  id         TEXT PRIMARY KEY,
  kind       TEXT NOT NULL,
  dedupe_key TEXT NOT NULL,
  volume_id  TEXT REFERENCES volume(id),
  payload    TEXT NOT NULL,
  priority   INTEGER NOT NULL DEFAULT 0,
  state      TEXT NOT NULL CHECK (state IN ('queued','running','done','failed')),
  attempts   INTEGER NOT NULL DEFAULT 0,
  run_after  INTEGER NOT NULL,
  error      TEXT
);
CREATE UNIQUE INDEX job_active ON job(dedupe_key)
  WHERE state IN ('queued','running');

CREATE TABLE file_operation (
  id                 TEXT PRIMARY KEY,
  kind               TEXT NOT NULL CHECK (kind IN ('rename','move','trash','restore')),
  location_id        TEXT NOT NULL REFERENCES location(id),
  from_volume_id     TEXT NOT NULL REFERENCES volume(id),
  from_path          TEXT NOT NULL,
  to_volume_id       TEXT NOT NULL REFERENCES volume(id),
  to_path            TEXT NOT NULL,
  expected_full_hash TEXT,
  state              TEXT NOT NULL,
  error              TEXT,
  created_at         INTEGER NOT NULL,
  updated_at         INTEGER NOT NULL
);
```

- **Connection settings:** Enable `foreign_keys`, WAL mode, and a busy timeout every time `library.db` opens.
- **Transactions:** Keep them short. Never hold a transaction open while waiting on FFmpeg, `libmpv`, disk I/O, or a watcher event.
- **Search:** Use SQLite FTS5 with the `trigram` tokenizer so Thai and English titles both match substrings. Queries under three characters fall back to `LIKE`.

## Core mechanics

### Scanning and file identity

The worst bug this app could have is treating an unplugged drive as deleted files. A location becomes `missing` only after a complete scan of a volume confirmed online from start to finish.

1. **Confirm the volume:** Read the marker file at the volume root and compare its ID. If absent or mismatched, abort and change nothing.
2. **Walk the tree:** Record relative path, size, and modified time. If any directory cannot be read, end the scan as `aborted`.
3. **Skip unchanged files:** Matching path, size, and modified time means no further work.
4. **Wait for active files to settle:** Skip files whose size or modified time is still changing (e.g., an active download in `~/Downloads/Video`).
5. **Fingerprint:** Compute `blake3` quick hash from file size plus the first and last 64 KB.
6. **Match** by size and quick hash using the table below.
7. **Confirm the volume again,** then mark unseen locations `missing` in a single short transaction.

| What the scan finds | Meaning | Action |
| --- | --- | --- |
| New path, known content, old path gone | Moved or renamed | Point the existing location at the same file |
| New path, known content, old path present | A copy | Add a second location to the same file |
| New path, known content, old volume offline | Unknown | Treat as a copy; reconcile when the old volume returns |
| Known path, new content | Replaced or re-encoded | Add a new file to the same item and flag for review |
| New path, new content | New video | Create an item, a file, and a location |

- **Inbox watcher:** Use `notify` on the `inbox` volume (`~/Downloads/Video`) so new files appear immediately once settled. Scheduled/manual scans remain the source of truth for removable drives.
- **File types:** Accept `.mp4`, `.mkv`, `.ts`, and `.webm` by extension, then confirm with `ffprobe` (TypeScript source files also end in `.ts`).

### Playback (`libmpv`)

- Play directly from the file on disk with hardware decoding (`d3d11va` / `dxva2`). No transcoding or remux cache.
- Native handling for MP4, MKV, TS, WebM, HEVC, AV1, AC-3/DTS, and most damaged timestamps.
- Save resume position periodically and on close; support A-B loop, playback speed, volume/mute, frame step, and jumping straight to scene markers.
- One-click **Set current frame as cover** grabs the exact displayed frame into `custom_cover`.
- Show an in-player sidebar/overlay for quick tagging, rating, performer selection, and adding scene markers without leaving playback.

### Jobs and previews

Each discovered file moves through `fingerprint → probe → cover → storyboard`. Items appear in the grid right after discovery so a slow USB drive never blocks browsing.

- **Priority:** Visible items on screen first, then `inbox` items, then the backlog.
- **Limits:** One active media-reading job per USB/HDD volume, and a global cap of two FFmpeg worker processes to start.
- **Repeat safety:** Dedupe key is job kind, file ID, and settings version. Write outputs to a temp file and atomically rename.
- **Restart & failures:** Reset `running` jobs back to `queued` on startup. Retry twice with backoff, then surface the error on the item. Offline volumes pause jobs without burning retries.
- **Covers:** Auto cover is a frame at ~15% duration. User-selected frames or uploaded images go in `custom_cover` and are never overwritten.
- **Hover previews:** A single 5×5 sprite storyboard image per video powers both card hover scrubbing and seek-bar thumbnails. Always place `-ss` before `-i` so FFmpeg seeks instead of decoding the whole file. Load the storyboard only after the pointer rests on a card briefly.

### Crash-safe file operations

Disk mutations and SQLite updates cannot share one transaction. Every operation is logged to `file_operation` before touching disk, and startup completes or rolls back interrupted work.

- Same-volume rename: `planned → renamed → committed`
- Cross-volume move (e.g., Inbox → Archive): `planned → copying → verified → committed → source_removed`

| State found at startup | Recovery |
| --- | --- |
| `planned` | Check both paths. If the rename already happened, continue; otherwise cancel |
| `copying` | Delete the temporary copy and cancel; source is untouched |
| `verified` | Finish the rename at the destination, then commit |
| `renamed` | Update `location`, then commit |
| `committed` (cross-volume move) | Verify destination full hash, then remove source |
| Either volume offline | Leave pending and surface clearly in the UI |

- **Never overwrite:** Stop and ask if the destination exists.
- **Verify copies:** Read the destination back from disk and compare full `blake3` hashes before removing the source.
- **Delete means trash:** Move files to a trash folder on the same volume. Emptying trash is a separate confirmed action.
- **Duplicates:** Always compare full hashes before offering to remove a duplicate; a quick-hash match is only a hint.

### Privacy and backup

- **Offline by default:** Zero outbound network calls in v1; no local HTTP port.
- **Boss key:** Global/app hotkey that immediately mutes audio, pauses playback, and hides or blurs the window.
- **Optional app lock:** PIN/password gate on startup and after idle/boss-key resume.
- **Cache hygiene:** Keep all covers, storyboards, and DB files inside the private vault folder—never OS temp directories or browser caches.
- **Backup:** Use SQLite's online backup API to back up `library.db` and `custom_covers/` to a separate drive. Generated covers and storyboards in `cache/` can be rebuilt and are excluded.

## Build plan (proof-first, lean milestones)

Validate the desktop playback and FFmpeg risks first, get to a daily-usable app fast, and leave destructive file operations for last.

| ID | Milestone / Package | Done when |
| --- | --- | --- |
| **M0** | **Prove the risky desktop pieces** | |
| 0.1 | Tauri v2 + embedded `libmpv` spike on Windows | Plays MKV, TS, HEVC, and Thai filenames in-window with overlay controls, smooth resize/fullscreen, and boss-key hide *(go/no-go gate for Tauri vs GPUI/Qt)* |
| 0.2 | `ffprobe` + 5×5 storyboard benchmark | Tested on 20 real files (including damaged TS); logs time, size, and failures |
| **M1** | **Inbox & Watch** | |
| 1.1 | Schema, migrations, volume markers, Inbox (`~/Downloads/Video`) watcher & scanner | Unplugging a drive marks nothing missing; new settled downloads appear automatically |
| 1.2 | Job queue, `ffprobe`, auto covers, virtualized grid | 10,000 items scroll smoothly; offline items show clearly |
| 1.3 | In-window `libmpv` player & resume position | Seeks cleanly in >4 GB files and messy filenames; resumes where you stopped |
| **M2** | **Organize & Privacy** | |
| 2.1 | Tags, performers, ratings, notes, scene markers, in-player tagging | Edits and markers survive renaming a file outside the app |
| 2.2 | Thai + English FTS5 search, filters (unwatched, random, rating, tag, performer) | Partial Thai and English titles match instantly |
| 2.3 | Boss key, optional PIN lock, SQLite online backup & restore | Boss key mutes + hides instantly; restored backup preserves metadata and custom covers |
| **M3** | **Hover Previews** | |
| 3.1 | 5×5 storyboards, hover scrubbing, seek-bar thumbnails, frame-to-cover | Moving across the grid never triggers video decoding; custom covers are never overwritten |
| **M4** | **Safe File Triage** | |
| 4.1 | `file_operation` log & startup recovery | Killing the app at any state leaves one intact copy and a consistent DB |
| 4.2 | Rename, Inbox → Archive cross-volume move, trash/restore, exact-hash duplicate review | Existing destinations are never overwritten; full hash verified before source removal |

Pause after M1/M2 and use the app daily before building M4.

## Core invariants

1. Media files are read-only outside `storage` file operations.
2. Never mark a location `missing` unless its volume was confirmed online for a complete scan.
3. Never delete user metadata (tags, performers, ratings, notes, markers, custom covers) as a side effect of a scan or job.
4. Never hold a database transaction open across a process, disk, or watcher wait.
5. The UI sends IDs, never filesystem paths, for file operations or playback requests.
6. Spawn child processes (`ffmpeg`, `ffprobe`) with argument arrays, never shell strings; guard against filenames starting with `-`.
7. A quick hash is only a hint—compare full hashes before removing any duplicate or move source.

## Risks to test early

| Risk | How it shows up | Mitigation / fallback |
| --- | --- | --- |
| Windows WebView2 + `libmpv` compositing | Overlay lag, flicker on resize, fullscreen glitches, or boss-key z-order leaks | Test first in M0.1; fall back to dedicated player window or GPUI/Qt if poor |
| Damaged TS timestamps in `libmpv` | Wrong duration, choppy seek, or audio drift | Test real samples in M0.1/0.2; tune `libmpv` demuxer flags |
| Slow first scan on USB HDD | Heavy disk thrashing / long wait | Separate discovery from hashing; cap to 1 read job per USB/HDD volume |
| Quick-hash collision | Two different files share size + first/last 64 KB | Compare duration too; fall back to full `blake3` hash when in doubt |
| Thumbnail / cache privacy leaks | Covers appear in OS temp, Explorer thumbs, or WebView cache | Keep all artifacts in the private vault folder; serve images via controlled custom protocol with no disk caching |
| Scope creep before M2 | Scrapers, phash, or NAS stall the core app | Defer until M1/M2 are in daily use |

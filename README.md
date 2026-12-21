# Reelkeeping

A private, offline video library for one Windows PC. It scans folders on
internal and USB drives, makes covers and hover previews, and plays files
in-window with mpv, so you can tag, rate, and mark scenes while watching.

It is an early working build, not ready for a library you care about yet. The
design, open questions, and build plan are in
[docs/architecture.md](docs/architecture.md).

## Requirements

- Windows 10 or 11 with the WebView2 runtime (included in Windows 11)
- Go 1.26 or newer
- Node.js 24.22.1 or newer, with Corepack enabled (`corepack enable`) for pnpm
- `ffmpeg.exe`, `ffprobe.exe`, and `mpv.exe`, either on `PATH` or here:

```text
.tools/
├── ffmpeg/
│   ├── ffmpeg.exe
│   └── ffprobe.exe
└── mpv/
    └── mpv.exe
```

## Build and run

```sh
pnpm install
pnpm build
./bin/reelkeeping.exe
```

The library database and generated images go in `.vault/`. A `sample-media/`
folder in the repo root is added as an inbox on startup, if it exists.

## Checks

| Command       | What it does                                                           |
| ------------- | ---------------------------------------------------------------------- |
| `pnpm run ci` | Every lint, format, and type check, then the build and Go tests        |
| `pnpm fix`    | Fixes what Biome, Prettier, and markdownlint can fix on their own      |
| `pnpm test`   | Go tests; those needing mpv, ffmpeg, or `sample-media/` skip if absent |

Git hooks, installed by `pnpm install`, lint staged files and check the commit
message.

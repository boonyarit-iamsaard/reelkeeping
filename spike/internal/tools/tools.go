package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const toolsDir = ".tools"

// Paths holds resolved locations for external media CLI binaries.
type Paths struct {
	FFmpeg  string
	FFprobe string
	MPV     string
}

// Resolve locates ffmpeg.exe, ffprobe.exe, and mpv.exe by searching .tools/
// relative to the executable and current working directory before falling back to PATH.
func Resolve() Paths {
	return Paths{
		FFmpeg:  findBinary("ffmpeg", filepath.Join(toolsDir, "ffmpeg", "ffmpeg.exe"), "ffmpeg.exe"),
		FFprobe: findBinary("ffprobe", filepath.Join(toolsDir, "ffmpeg", "ffprobe.exe"), "ffprobe.exe"),
		MPV:     findBinary("mpv", filepath.Join(toolsDir, "mpv", "mpv.exe"), "mpv.exe"),
	}
}

func findBinary(name, relToolPath, exeName string) string {
	candidates := CandidateBases()
	for _, base := range candidates {
		p := filepath.Join(base, relToolPath)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
		// Also check nested mpv folders if extracted with a subfolder.
		if name == "mpv" {
			matches, _ := filepath.Glob(filepath.Join(base, toolsDir, "mpv", "*", exeName))
			for _, m := range matches {
				if abs, err := filepath.Abs(m); err == nil {
					return abs
				}
				return m
			}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// CandidateBases lists the folders searched for .tools, .vault and sample-media:
// the working directory and executable directory, each followed by its parent.
func CandidateBases() []string {
	seen := map[string]bool{}
	var out []string
	add := func(dir string) {
		if dir == "" {
			return
		}
		clean := filepath.Clean(dir)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}

	if cwd, err := os.Getwd(); err == nil {
		add(cwd)
		add(filepath.Dir(cwd))
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		add(dir)
		add(filepath.Dir(dir)) // e.g. spike/bin/app.exe -> spike/
	}
	return out
}

// FFmpegInputArg prefixes local paths with "file:" so FFmpeg never treats
// filenames starting with '-' as CLI flags or colons as protocol prefixes.
func FFmpegInputArg(path string) string {
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	slashed := filepath.ToSlash(path)
	if strings.HasPrefix(slashed, "file:") {
		return slashed
	}
	return "file:" + slashed
}

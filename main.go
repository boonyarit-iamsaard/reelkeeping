package main

import (
	"embed"
	"net/http"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"reelkeeping-spike/internal/tools"
)

//go:embed all:ui/dist
var assets embed.FS

const vaultDirName = ".vault"

func main() {
	vaultDir := resolveVaultDir()
	app := NewApp(vaultDir)
	mediaHandler := app.MediaHandler()

	err := wails.Run(&options.App{
		Title:            "Reelkeeping (Spike)",
		Width:            1380,
		Height:           860,
		MinWidth:         960,
		MinHeight:        620,
		Frameless:        true, // the React header is the title bar
		BackgroundColour: &options.RGBA{R: 10, G: 11, B: 14, A: 255},
		AssetServer: &assetserver.Options{
			Assets: assets,
			Middleware: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if len(r.URL.Path) >= 7 && r.URL.Path[:7] == "/media/" {
						mediaHandler.ServeHTTP(w, r)
						return
					}
					next.ServeHTTP(w, r)
				})
			},
		},
		// Two copies would share one library and attach video to each other's window.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "reelkeeping-spike",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				runtime.WindowUnminimise(app.ctx)
				runtime.Show(app.ctx)
			},
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []any{
			app,
		},
		Windows: &windows.Options{
			Theme: windows.Dark,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}

func resolveVaultDir() string {
	// Reuse an existing vault so double-clicking bin/*.exe opens the same library as running from the repo root.
	for _, base := range tools.CandidateBases() {
		dir := filepath.Join(base, vaultDirName)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return filepath.Join(cwd, vaultDirName)
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), vaultDirName)
	}
	return vaultDirName
}

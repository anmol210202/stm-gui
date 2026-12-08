package main

import (
	"embed"
	"log"
	"net"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
)

//go:embed all:frontend/dist
var assets embed.FS

func sanitizeProcessEnv() {
	_ = os.Unsetenv("LD_PRELOAD")
	_ = os.Unsetenv("LD_AUDIT")
	// Avoid blank/black WebKitGTK windows on Linux Wayland + NVIDIA hybrid GPUs.
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
}

func main() {
	// Never let inherited Steam hooks load into WebKitGTK or child processes.
	sanitizeProcessEnv()
	// Match cmd/stm: avoid pure Go resolver stalling on unreachable IPv6 nameservers.
	net.DefaultResolver.PreferGo = false

	app := NewApp()

	err := wails.Run(&options.App{
		Title:     "Steam Tool Manager",
		Width:     1120,
		Height:    760,
		MinWidth:  840,
		MinHeight: 580,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 28, G: 28, B: 28, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: false,
		},
		Linux: &linux.Options{
			ProgramName: "stm-gui",
		},
		Bind: []any{
			app,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

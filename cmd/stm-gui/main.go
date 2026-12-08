package main

import (
	"context"
	"embed"
	"encoding/json"
	"log"
	"net"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"stm/internal/paths"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/icon.png
var appIcon []byte

const (
	defaultWindowWidth  = 1120
	defaultWindowHeight = 760
	minWindowWidth      = 800
	minWindowHeight     = 560
)

type windowState struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised,omitempty"`
}

func windowStatePath() string {
	base := paths.StateHome()
	if base == "" {
		base = paths.ConfigHome()
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "stm", "gui-window.json")
}

func loadWindowState() windowState {
	st := windowState{Width: defaultWindowWidth, Height: defaultWindowHeight}
	p := windowStatePath()
	if p == "" {
		return st
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return st
	}
	var loaded windowState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return st
	}
	if loaded.Width >= minWindowWidth && loaded.Width <= 3840 {
		st.Width = loaded.Width
	}
	if loaded.Height >= minWindowHeight && loaded.Height <= 2160 {
		st.Height = loaded.Height
	}
	st.Maximised = loaded.Maximised
	return st
}

func saveWindowState(ctx context.Context) {
	p := windowStatePath()
	if p == "" || ctx == nil {
		return
	}
	if runtime.WindowIsFullscreen(ctx) {
		return
	}
	maximised := runtime.WindowIsMaximised(ctx)
	w, h := runtime.WindowGetSize(ctx)
	prev := loadWindowState()
	st := windowState{
		Width:     prev.Width,
		Height:    prev.Height,
		Maximised: maximised,
	}
	if !maximised && w >= minWindowWidth && w <= 3840 && h >= minWindowHeight && h <= 2160 {
		st.Width = w
		st.Height = h
	}
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return
	}
	if data, err := json.MarshalIndent(st, "", "  "); err == nil {
		_ = os.WriteFile(p, data, 0644)
	}
}

func sanitizeProcessEnv() {
	_ = os.Unsetenv("LD_PRELOAD")
	_ = os.Unsetenv("LD_AUDIT")
	// Avoid blank/black WebKitGTK windows on Linux Wayland + NVIDIA hybrid GPUs and VM adapters.
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
	// Optional escape hatch for Linux VMs without working OpenGL acceleration.
	if os.Getenv("STM_GUI_SOFTWARE") == "1" {
		_ = os.Setenv("WEBKIT_DISABLE_COMPOSITING_MODE", "1")
		_ = os.Setenv("LIBGL_ALWAYS_SOFTWARE", "1")
	}
}

func main() {
	// Never let inherited Steam hooks load into WebKitGTK or child processes.
	sanitizeProcessEnv()
	// Match cmd/stm: avoid pure Go resolver stalling on unreachable IPv6 nameservers.
	net.DefaultResolver.PreferGo = false

	app := NewApp()
	app.setInitialArgs(os.Args[1:])
	winState := loadWindowState()
	startState := options.Normal
	if winState.Maximised {
		startState = options.Maximised
	}

	err := wails.Run(&options.App{
		Title:            "Steam Tool Manager",
		Width:            winState.Width,
		Height:           winState.Height,
		MinWidth:         minWindowWidth,
		MinHeight:        minWindowHeight,
		WindowStartState: startState,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 28, G: 28, B: 28, A: 1},
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose: func(ctx context.Context) bool {
			saveWindowState(ctx)
			return false
		},
		OnShutdown: app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "io.stmproject.stm-gui",
			OnSecondInstanceLaunch: app.onSecondInstance,
		},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: false,
		},
		Linux: &linux.Options{
			Icon:             appIcon,
			ProgramName:      "stm-gui",
			WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand,
		},
		Bind: []any{
			app,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

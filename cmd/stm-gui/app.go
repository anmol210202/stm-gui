package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"stm/internal/appservice"
	"stm/internal/cheevo"
	"stm/internal/cloud"
	"stm/internal/config"
	"stm/internal/doctor"
	"stm/internal/metadata"
	"stm/internal/paths"
	"stm/internal/postinstall"
	"stm/internal/progress"
	"stm/internal/steam"
	"stm/internal/wrapper"
)

const Version = "4.0.3"

// ProgressPayload wraps progress.Event with a logical task identifier for the UI.
type ProgressPayload struct {
	Task  string         `json:"task"`
	Event progress.Event `json:"event"`
}

// HostEnvironment describes the Linux desktop/distro runtime environment.
type HostEnvironment struct {
	OSName       string `json:"os_name"`
	Desktop      string `json:"desktop"`
	SessionType  string `json:"session_type"`
	Has7z        bool   `json:"has_7z"`
	FlatpakSteam bool   `json:"flatpak_steam"`
	SnapSteam    bool   `json:"snap_steam"`
	SteamDir     string `json:"steam_dir,omitempty"`
	ConfigDir    string `json:"config_dir"`
	DataDir      string `json:"data_dir"`
}

// App exposes stm backend operations to the Wails frontend.
type App struct {
	ctx         context.Context
	svc         *appservice.Service
	initialArgs []string

	oauthMu        sync.Mutex
	cloudOAuthStop context.CancelFunc
	luaOAuthStop   context.CancelFunc
	luaLogin       *metadata.LuaToolsOAuthLogin
}

// NewApp creates an App wired to appservice.Service.
func NewApp() *App {
	return &App{
		svc: appservice.New(Version),
	}
}

func (a *App) setInitialArgs(args []string) {
	a.initialArgs = append([]string(nil), args...)
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) domReady(ctx context.Context) {
	if target := firstExistingImportArg(a.initialArgs); target != "" {
		runtime.EventsEmit(ctx, "app:open-file", target)
	}
}

func (a *App) onSecondInstance(data options.SecondInstanceData) {
	if a.ctx == nil {
		return
	}
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	if target := firstExistingImportArg(data.Args); target != "" {
		runtime.EventsEmit(a.ctx, "app:open-file", target)
	}
}

func firstExistingImportArg(args []string) string {
	for _, arg := range args {
		clean := strings.TrimSpace(arg)
		if clean == "" || strings.HasPrefix(clean, "-") {
			continue
		}
		if _, err := os.Stat(clean); err == nil {
			return clean
		}
	}
	return ""
}

func (a *App) shutdown(_ context.Context) {
	a.CancelCloudOAuth()
	a.CancelLuaToolsOAuth()
}

func safeErr(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s", config.RedactSecrets(err.Error()))
}

func (a *App) emitEvent(name string, data any) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, name, data)
	}
}

func (a *App) progressSink(task string) progress.Sink {
	return progress.SinkFunc(func(ev progress.Event) {
		a.emitEvent("progress:event", ProgressPayload{
			Task:  task,
			Event: ev,
		})
	})
}

// --- Library & Game Operations ---

func (a *App) ListLibrary() ([]appservice.LibraryGameSummary, error) {
	res, err := a.svc.ListLibrary()
	return res, safeErr(err)
}

func (a *App) SearchStore(query string) ([]metadata.SearchItem, error) {
	res, err := a.svc.SearchStore(query)
	return res, safeErr(err)
}

func (a *App) SearchHubcap(query string, limit int) ([]metadata.HubcapLibraryGame, error) {
	res, err := a.svc.SearchHubcap(query, limit)
	return res, safeErr(err)
}

func (a *App) ExpandPackage(packageID int) (*metadata.PackageInfo, error) {
	res, err := a.svc.ExpandPackage(packageID)
	return res, safeErr(err)
}

func (a *App) GetGameDetails(appID int, language string) (appservice.GameDetails, error) {
	res, err := a.svc.GetGameDetails(appID, language)
	return res, safeErr(err)
}

func (a *App) RefreshSteamCMDCatalog(appID int) ([]metadata.AppDepot, error) {
	res, err := a.svc.RefreshSteamCMDCatalog(appID)
	return res, safeErr(err)
}

func (a *App) BrowseLuaOrZipFile() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("window context unavailable")
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Lua script or ZIP bundle",
		Filters: []runtime.FileFilter{
			{DisplayName: "Lua & Bundle Archives (*.lua, *.zip)", Pattern: "*.lua;*.zip"},
			{DisplayName: "All Files (*)", Pattern: "*"},
		},
	})
}

func (a *App) BrowseLuaFolder() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("window context unavailable")
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Folder Containing Lua Manifest",
	})
}

func (a *App) PreviewLuaImport(source string, overrideAppID int, lockOverride int) (appservice.LuaImportPreview, error) {
	res, err := a.svc.PreviewLuaImport(source, overrideAppID, lockOverride)
	return res, safeErr(err)
}

func (a *App) AddGame(req appservice.AddGameRequest) (appservice.AddGameResult, error) {
	res, err := a.svc.AddGame(req, a.progressSink("game:add"))
	return res, safeErr(err)
}

func (a *App) VerifyGame(appID int) (appservice.VerifyResult, error) {
	res, err := a.svc.VerifyGame(appID)
	return res, safeErr(err)
}

func (a *App) RepairGame(appID int, ignoreBudget bool, metadataPriority string) (appservice.RepairResult, error) {
	res, err := a.svc.RepairGame(appID, ignoreBudget, metadataPriority)
	return res, safeErr(err)
}

func (a *App) PostInstallGame(appID int) (*postinstall.Result, error) {
	res, err := a.svc.PostInstallGame(appID)
	return res, safeErr(err)
}

func (a *App) RemoveGame(appID int) error {
	return safeErr(a.svc.RemoveGame(appID))
}

func (a *App) GenerateAchievements(appID int, all bool, lang string, force bool) ([]cheevo.GenerationResult, error) {
	res, err := a.svc.GenerateAchievements(appID, all, lang, force)
	return res, safeErr(err)
}

func (a *App) OpenExternalURL(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return fmt.Errorf("unsupported URL %q", rawURL)
	}
	if a.ctx != nil {
		runtime.BrowserOpenURL(a.ctx, parsed.String())
	}
	return nil
}

// --- Metadata & Hubcap Updates ---

func (a *App) GetMetadataOverview() appservice.MetadataOverview {
	return a.svc.GetMetadataOverview()
}

func (a *App) GetHubcapContents(appID int) (*metadata.HubcapManifestContents, error) {
	res, err := a.svc.GetHubcapContents(appID)
	return res, safeErr(err)
}

func (a *App) CheckHubcapUpdates() ([]metadata.HubcapUpdate, error) {
	res, err := a.svc.CheckHubcapUpdates()
	return res, safeErr(err)
}

func (a *App) ApplyHubcapUpdates(appIDs []int, ignoreBudget bool) []appservice.HubcapApplyResult {
	return a.svc.ApplyHubcapUpdates(appIDs, ignoreBudget)
}

func (a *App) ExplainMetadata(appID int) (appservice.MetadataExplainResult, error) {
	res, err := a.svc.ExplainMetadata(appID)
	return res, safeErr(err)
}

func (a *App) RepairManifest(req appservice.ManifestRepairRequest) (appservice.ManifestRepairResult, error) {
	res, err := a.svc.RepairManifest(req)
	return res, safeErr(err)
}

func (a *App) RequestRyuu(kind string, appID int, branch string) (string, error) {
	res, err := a.svc.RequestRyuu(kind, appID, branch)
	return res, safeErr(err)
}

// --- Cloud Saves ---

func (a *App) GetCloudOverview(waitScan bool) (appservice.CloudOverview, error) {
	res, err := a.svc.GetCloudOverview(waitScan, 0)
	return res, safeErr(err)
}

func (a *App) ScanCloudApps() (*cloud.CloudScanResult, error) {
	res, err := a.svc.ScanCloudApps(0)
	return res, safeErr(err)
}

func (a *App) StartCloudOAuth(provider string) (*cloud.LoginResult, error) {
	a.CancelCloudOAuth()

	base := a.ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, 5*time.Minute)
	a.oauthMu.Lock()
	a.cloudOAuthStop = cancel
	a.oauthMu.Unlock()
	defer func() {
		cancel()
		a.oauthMu.Lock()
		a.cloudOAuthStop = nil
		a.oauthMu.Unlock()
	}()

	res, err := a.svc.StartCloudOAuth(ctx, provider, func(authURL string) {
		a.emitEvent("cloud:oauth-url", map[string]string{
			"provider": provider,
			"url":      authURL,
		})
	})
	return res, safeErr(err)
}

func (a *App) CancelCloudOAuth() {
	a.oauthMu.Lock()
	stop := a.cloudOAuthStop
	a.cloudOAuthStop = nil
	a.oauthMu.Unlock()
	if stop != nil {
		stop()
	}
}

func (a *App) LogoutCloud(provider string, all bool) ([]*cloud.LogoutResult, error) {
	res, err := a.svc.LogoutCloud(provider, all)
	return res, safeErr(err)
}

func (a *App) SetCloudStatsSync(enabled bool) error {
	return safeErr(a.svc.SetCloudStatsSync(enabled))
}

func (a *App) ExcludeFromCloud(appIDs []int) (int, error) {
	res, err := a.svc.ExcludeFromCloud(appIDs)
	return res, safeErr(err)
}

func (a *App) ExcludeOwnedFromCloud(webToken string) (appservice.ExcludeOwnedResult, error) {
	res, err := a.svc.ExcludeOwnedFromCloud(webToken)
	return res, safeErr(err)
}

func (a *App) PruneCloudFolders(accountID string, dryRun, force bool) (appservice.PruneReport, error) {
	res, err := a.svc.PruneCloudFolders(accountID, dryRun, force)
	return res, safeErr(err)
}

func (a *App) SyncCloudApps(appIDs []int, syncAll bool, accountID string, force bool) ([]*cloud.SyncResult, error) {
	res, err := a.svc.SyncCloudApps(appIDs, syncAll, accountID, force)
	return res, safeErr(err)
}

func (a *App) PublishCloudApps(appIDs []int, accountID string) ([]*cloud.PublishResult, error) {
	res, err := a.svc.PublishCloudApps(appIDs, accountID)
	return res, safeErr(err)
}

// --- System, Doctor, Config, Support ---

func (a *App) GetSystemOverview() appservice.SystemOverview {
	return a.svc.GetSystemOverview()
}

func (a *App) DiagnoseSystem() doctor.Report {
	return a.svc.DiagnoseSystem()
}

func (a *App) InstallSystem(targetArch string) error {
	return safeErr(a.svc.InstallSystem(targetArch, a.progressSink("system:install")))
}

func (a *App) RepairSystem() error {
	return safeErr(a.svc.RepairSystem(a.progressSink("system:repair")))
}

func (a *App) CheckSystemUpdate() (GUIUpdateCheckResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res, err := checkGUIUpdate(ctx)
	return res, safeErr(err)
}

func (a *App) UpdateSystem() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return safeErr(runGUIUpdate(ctx, a.progressSink("system:update")))
}

func (a *App) RestartApp() error {
	target := wrapper.GetGUIPath()
	if _, err := os.Stat(target); err != nil {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			return safeErr(err)
		}
		target = exe
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return safeErr(err)
	}
	defer devNull.Close()

	// Brief delay allows the current instance to exit and release SingleInstanceLock cleanly.
	cmd := exec.Command("sh", "-c", `sleep 0.6 && exec "$1"`, "sh", target)
	cmd.Env = paths.SanitizedChildEnv(os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = devNull
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	if err := cmd.Start(); err != nil {
		return safeErr(err)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
	return nil
}

func (a *App) CreateSnapshot() (string, error) {
	res, err := a.svc.CreateSnapshot()
	return res, safeErr(err)
}

func (a *App) RollbackSnapshot() error {
	return safeErr(a.svc.RollbackSnapshot())
}

func (a *App) PurgeSystem() error {
	return safeErr(a.svc.PurgeSystem(a.progressSink("system:purge")))
}

func (a *App) LaunchSteam(relaunchIfUnhooked bool) (int, error) {
	pid, err := a.svc.LaunchSteam(relaunchIfUnhooked, nil)
	return pid, safeErr(err)
}

func (a *App) GetConfigSnapshot() appservice.ConfigSnapshot {
	return a.svc.GetConfigSnapshot()
}

func (a *App) SetConfigValue(key, value string) error {
	return safeErr(a.svc.SetConfigValue(key, value))
}

func (a *App) UnsetConfigValue(key string) error {
	return safeErr(a.svc.UnsetConfigValue(key))
}

func (a *App) StartLuaToolsOAuth() (string, error) {
	a.CancelLuaToolsOAuth()

	login, err := a.svc.StartLuaToolsOAuth()
	if err != nil {
		return "", safeErr(err)
	}
	base := a.ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, 5*time.Minute)

	a.oauthMu.Lock()
	a.luaOAuthStop = cancel
	a.luaLogin = login
	a.oauthMu.Unlock()

	a.emitEvent("luatools:oauth-url", login.AuthorizeURL)
	if a.ctx != nil {
		runtime.BrowserOpenURL(a.ctx, login.AuthorizeURL)
	}

	go func() {
		defer func() {
			cancel()
			_ = login.Close()
			a.oauthMu.Lock()
			if a.luaLogin == login {
				a.luaLogin = nil
				a.luaOAuthStop = nil
			}
			a.oauthMu.Unlock()
		}()

		session, waitErr := login.Wait(ctx)
		if waitErr != nil {
			a.emitEvent("luatools:oauth-done", map[string]any{
				"success": false,
				"error":   config.RedactSecrets(waitErr.Error()),
			})
			return
		}
		if saveErr := metadata.SaveLuaToolsSession(session); saveErr != nil {
			a.emitEvent("luatools:oauth-done", map[string]any{
				"success": false,
				"error":   config.RedactSecrets(saveErr.Error()),
			})
			return
		}
		a.emitEvent("luatools:oauth-done", map[string]any{
			"success": true,
		})
	}()

	return login.AuthorizeURL, nil
}

func (a *App) CancelLuaToolsOAuth() {
	a.oauthMu.Lock()
	stop := a.luaOAuthStop
	login := a.luaLogin
	a.luaOAuthStop = nil
	a.luaLogin = nil
	a.oauthMu.Unlock()
	if stop != nil {
		stop()
	}
	if login != nil {
		_ = login.Close()
	}
}

func (a *App) RedeemLuaToolsCode(code string) error {
	return safeErr(a.svc.RedeemLuaToolsCode(code))
}

func (a *App) GetSupportBundle(logLines int) appservice.SupportBundle {
	return a.svc.GetSupportBundle(logLines)
}

func (a *App) SaveSupportReportDialog() (string, error) {
	if a.ctx == nil {
		return a.svc.SaveSupportReport("stm-report.txt")
	}
	target, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save Support Bundle",
		DefaultFilename: "stm-report.txt",
	})
	if err != nil || strings.TrimSpace(target) == "" {
		return "", err
	}
	res, err := a.svc.SaveSupportReport(target)
	return res, safeErr(err)
}

func (a *App) CopyTextToClipboard(text string) error {
	if a.ctx == nil {
		return fmt.Errorf("window context unavailable")
	}
	return runtime.ClipboardSetText(a.ctx, text)
}

func (a *App) GetCredits() appservice.CreditsInfo {
	return a.svc.GetCredits()
}

// --- Window Management & Linux Host Info ---

func (a *App) ToggleFullscreen() bool {
	if a.ctx == nil {
		return false
	}
	if runtime.WindowIsFullscreen(a.ctx) {
		runtime.WindowUnfullscreen(a.ctx)
		return false
	}
	runtime.WindowFullscreen(a.ctx)
	return true
}

func (a *App) IsFullscreen() bool {
	if a.ctx == nil {
		return false
	}
	return runtime.WindowIsFullscreen(a.ctx)
}

func (a *App) ToggleMaximise() bool {
	if a.ctx == nil {
		return false
	}
	runtime.WindowToggleMaximise(a.ctx)
	return runtime.WindowIsMaximised(a.ctx)
}

func (a *App) IsMaximised() bool {
	if a.ctx == nil {
		return false
	}
	return runtime.WindowIsMaximised(a.ctx)
}

func (a *App) GetHostEnvironment() HostEnvironment {
	osName := readLinuxPrettyName()
	desktop := strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP"))
	if desktop == "" {
		desktop = strings.TrimSpace(os.Getenv("DESKTOP_SESSION"))
	}
	sessionType := strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE"))
	if sessionType == "" {
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			sessionType = "wayland"
		} else if os.Getenv("DISPLAY") != "" {
			sessionType = "x11"
		}
	}

	has7z := false
	for _, bin := range []string{"7z", "7za", "7zz"} {
		if _, err := exec.LookPath(bin); err == nil {
			has7z = true
			break
		}
	}

	home := paths.Home()
	flatpakSteam := false
	snapSteam := false
	if home != "" {
		if _, err := os.Stat(filepath.Join(home, ".var/app/com.valvesoftware.Steam")); err == nil {
			flatpakSteam = true
		}
		if _, err := os.Stat(filepath.Join(home, "snap/steam")); err == nil {
			snapSteam = true
		}
	}
	sdir, _ := steam.FindSteamDir()

	return HostEnvironment{
		OSName:       osName,
		Desktop:      desktop,
		SessionType:  sessionType,
		Has7z:        has7z,
		FlatpakSteam: flatpakSteam,
		SnapSteam:    snapSteam,
		SteamDir:     sdir,
		ConfigDir:    filepath.Join(paths.ConfigHome(), "stm"),
		DataDir:      paths.SLSsteamInstallDir(),
	}
}

func (a *App) OpenLocalFolder(target string) error {
	clean := filepath.Clean(strings.TrimSpace(target))
	if clean == "" || !filepath.IsAbs(clean) {
		return fmt.Errorf("invalid folder path")
	}
	if err := os.MkdirAll(clean, 0755); err != nil {
		return safeErr(err)
	}
	cmd := exec.Command("xdg-open", clean)
	cmd.Env = paths.SanitizedChildEnv(os.Environ())
	return safeErr(cmd.Start())
}

func readLinuxPrettyName() string {
	raw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "Linux"
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			val := strings.TrimPrefix(line, "PRETTY_NAME=")
			val = strings.Trim(val, `"'`)
			if val != "" {
				return val
			}
		}
	}
	return "Linux"
}

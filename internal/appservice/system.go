package appservice

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"stm/internal/cloudready"
	"stm/internal/config"
	"stm/internal/credits"
	"stm/internal/doctor"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/paths"
	"stm/internal/progress"
	"stm/internal/purge"
	"stm/internal/report"
	"stm/internal/slsapi"
	"stm/internal/steam"
	"stm/internal/updater"
	"stm/internal/wrapper"
)

// SystemOverview provides a complete snapshot of stm, Steam, hooks, and launcher state.
type SystemOverview struct {
	Version              string              `json:"version"`
	ActiveArch           string              `json:"active_arch"`
	InstalledAt          string              `json:"installed_at,omitempty"`
	LatestSnapshot       string              `json:"latest_snapshot,omitempty"`
	WrapperPath          string              `json:"wrapper_path"`
	WrapperDeployed      bool                `json:"wrapper_deployed"`
	LocalBinInPath       bool                `json:"local_bin_in_path"`
	SteamDir             string              `json:"steam_dir,omitempty"`
	SteamSystem          slsapi.SystemStatus `json:"steam_system"`
	CloudInjected        bool                `json:"cloud_injected"`
	CloudReady           cloudready.Status   `json:"cloud_ready"`
	SteamClientVersion   string              `json:"steam_client_version,omitempty"`
	SteamClientChannel   string              `json:"steam_client_channel,omitempty"`
	CompatibleClientVer  string              `json:"compatible_client_version,omitempty"`
	ClientVersionMatch   bool                `json:"client_version_match"`
	ManifestInfo         *config.Manifest    `json:"manifest_info,omitempty"`
}

// ConfigSnapshot holds redacted secret previews and active provider settings.
type ConfigSnapshot struct {
	HubcapKeyMasked      string   `json:"hubcap_key_masked"`
	HubcapConfigured     bool     `json:"hubcap_configured"`
	RyuuKeyMasked        string   `json:"ryuu_key_masked"`
	RyuuConfigured       bool     `json:"ryuu_configured"`
	SteamAPIKeyMasked    string   `json:"steam_api_key_masked"`
	SteamAPIConfigured   bool     `json:"steam_api_configured"`
	LuaToolsMasked       string   `json:"luatools_masked"`
	LuaToolsConfigured   bool     `json:"luatools_configured"`
	MetadataPriority     string   `json:"metadata_priority"`
	HubcapBudgetMode     string   `json:"hubcap_budget_mode"`
	ConfiguredProviders  []string `json:"configured_providers"`
	LastMetadataFallback string   `json:"last_metadata_fallback,omitempty"`
	CachedDepotKeysCount int      `json:"cached_depot_keys_count"`
}

// SupportBundle contains a generated troubleshooting report and sanitized log tail.
type SupportBundle struct {
	Report  string `json:"report"`
	LogTail string `json:"log_tail"`
}

// CreditsInfo bundles upstream authors and community testers.
type CreditsInfo struct {
	Upstream []credits.CreditItem `json:"upstream"`
	Testers  []string             `json:"testers"`
}

func maskSecretValue(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= 8 {
		return "********"
	}
	return string(runes[:4]) + "..." + string(runes[len(runes)-4:])
}

// GetSystemOverview gathers installation, Steam process, hook, client version, and cloud state.
func (s *Service) GetSystemOverview() SystemOverview {
	state, _ := config.LoadState()
	arch := state.ActiveArch
	if arch == "" {
		arch = "unmanaged"
	}

	snapDir := config.GetSnapshotDir()
	latestSnap := filepath.Join(snapDir, "latest")
	snapshotLabel := ""
	if fi, err := os.Stat(latestSnap); err == nil && fi.IsDir() {
		if target, err := filepath.EvalSymlinks(latestSnap); err == nil {
			snapshotLabel = filepath.Base(target)
		} else {
			snapshotLabel = filepath.Base(latestSnap)
		}
	}

	wPath := wrapper.GetWrapperPath()
	_, wErr := os.Stat(wPath)
	sdir, _ := steam.FindSteamDir()
	sysStatus := slsapi.GetSystemStatus()
	cloudInjected := sysStatus.SteamRunning && steam.IsCloudRedirectInjectedInRunningSteam()
	cloudReady := cloudready.ApplyOverride(cloudready.Check())

	var clientVer, clientChan string
	if sdir != "" {
		if cv, err := steam.FindClientVersion(sdir); err == nil {
			clientVer = cv.Version
			clientChan = cv.Channel
		}
	}
	compatVer := config.CompatibleSteamClientVersion()
	clientMatch := compatVer == "" || clientVer == "" || clientVer == compatVer
	manifest, _ := config.LoadManifest()

	return SystemOverview{
		Version:             s.Version,
		ActiveArch:          arch,
		InstalledAt:         state.InstalledAt,
		LatestSnapshot:      snapshotLabel,
		WrapperPath:         wPath,
		WrapperDeployed:     wErr == nil,
		LocalBinInPath:      wrapper.IsLocalBinInPath(),
		SteamDir:            sdir,
		SteamSystem:         sysStatus,
		CloudInjected:       cloudInjected,
		CloudReady:          cloudReady,
		SteamClientVersion:  clientVer,
		SteamClientChannel:  clientChan,
		CompatibleClientVer: compatVer,
		ClientVersionMatch:  clientMatch,
		ManifestInfo:        manifest,
	}
}

// DiagnoseSystem runs all 19 read-only doctor checks and returns a structured report.
func (s *Service) DiagnoseSystem() doctor.Report {
	return doctor.Diagnose()
}

// InstallSystem deploys AceSLS SLSsteam, CloudRedirect, SteamCMD, plugins, and launchers.
func (s *Service) InstallSystem(targetArch string, sink progress.Sink) error {
	return install.InstallWithProgress(targetArch, sink, s.Version)
}

// RepairSystem repairs local hooks, wrappers, plugins, CloudRedirect, and configs.
func (s *Service) RepairSystem(sink progress.Sink) error {
	return install.FixEnvironmentWithProgress(sink)
}

// CheckSystemUpdate checks whether a newer stm release is available.
func (s *Service) CheckSystemUpdate(ctx context.Context) (updater.UpdateCheckResult, error) {
	return updater.CheckUpdate(ctx, s.Version)
}

// UpdateSystem downloads/applies an stm binary update and re-applies environment fixes.
func (s *Service) UpdateSystem(sink progress.Sink) error {
	if err := updater.RunUpdateWithProgress(s.Version, sink); err != nil {
		return err
	}
	return install.FixEnvironmentWithProgress(sink)
}

// CreateSnapshot creates a safety snapshot of SLSsteam and its config.
func (s *Service) CreateSnapshot() (string, error) {
	return install.CreateSnapshot()
}

// RollbackSnapshot restores the latest safety snapshot.
func (s *Service) RollbackSnapshot() error {
	return install.Rollback()
}

// PurgeSystem removes all stm-managed hooks, configs, and state, restoring stock Steam.
func (s *Service) PurgeSystem(sink progress.Sink) error {
	return purge.DoPurgeWithProgress(sink)
}

// LaunchSteam starts Steam via the managed wrapper (optionally killing an unhooked instance first).
func (s *Service) LaunchSteam(relaunchIfUnhooked bool, forwardArgs []string) (int, error) {
	wPath := wrapper.GetWrapperPath()
	if _, err := os.Stat(wPath); os.IsNotExist(err) {
		if err := wrapper.DeployUserLauncher(); err != nil {
			return 0, fmt.Errorf("failed to deploy Steam launcher: %w", err)
		}
	}

	if steam.IsSteamRunning() && !steam.IsSLSsteamInjectedInRunningSteam() {
		if !relaunchIfUnhooked {
			return 0, fmt.Errorf("Steam is currently running unhooked; confirmation required to terminate and relaunch with hooks")
		}
		steam.KillSteam()
		if steam.IsSteamRunning() {
			return 0, fmt.Errorf("Steam is still running; refusing to relaunch")
		}
	}

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", os.DevNull, err)
	}
	defer devNull.Close()

	cmd := exec.Command(wPath, forwardArgs...)
	cmd.Env = paths.SanitizedChildEnv(os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = devNull
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
		_ = cmd.Process.Release()
	}
	return pid, nil
}

// GetConfigSnapshot returns masked configuration state and active provider metadata.
func (s *Service) GetConfigSnapshot() ConfigSnapshot {
	hubcap := config.GetHubcapKey()
	ryuu := config.GetRyuuKey()
	steamKey := config.GetSteamAPIKey()
	luaToken, _, _ := config.GetLuaToolsSession()
	luaAvailable := metadata.LuaToolsSessionAvailable()
	if luaToken == "" && luaAvailable {
		luaToken = "Lumen session"
	}

	providers := make([]string, 0, 3)
	if hubcap != "" {
		providers = append(providers, "Hubcap")
	}
	if luaAvailable {
		providers = append(providers, "lua.tools")
	}
	if ryuu != "" {
		providers = append(providers, "Ryuu")
	}

	state, _ := config.LoadState()
	keyCount := 0
	if ks, err := metadata.LoadKeyStore(); err == nil {
		keyCount = len(ks.DepotKeys)
	}

	return ConfigSnapshot{
		HubcapKeyMasked:      maskSecretValue(hubcap),
		HubcapConfigured:     hubcap != "",
		RyuuKeyMasked:        maskSecretValue(ryuu),
		RyuuConfigured:       ryuu != "",
		SteamAPIKeyMasked:    maskSecretValue(steamKey),
		SteamAPIConfigured:   steamKey != "",
		LuaToolsMasked:       maskSecretValue(luaToken),
		LuaToolsConfigured:   luaAvailable,
		MetadataPriority:     config.GetMetadataPriority(),
		HubcapBudgetMode:     config.GetHubcapBudgetMode(),
		ConfiguredProviders:  providers,
		LastMetadataFallback: state.LastMetadataFallback,
		CachedDepotKeysCount: keyCount,
	}
}

// SetConfigValue updates one supported stm configuration key.
func (s *Service) SetConfigValue(key, value string) error {
	val := strings.TrimSpace(value)
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "hubcap_key":
		return config.SetHubcapKey(val)
	case "ryuu_key":
		return config.SetRyuuKey(val)
	case "steam_api_key":
		return config.SetSteamAPIKey(val)
	case "luatools_token":
		return config.SetLuaToolsSession(val, "", 0)
	case "metadata_priority":
		return config.SetMetadataPriority(val)
	case "hubcap_budget_mode":
		return config.SetHubcapBudgetMode(val)
	default:
		return fmt.Errorf("unknown configuration key %q", key)
	}
}

// UnsetConfigValue clears one supported stm configuration key.
func (s *Service) UnsetConfigValue(key string) error {
	return s.SetConfigValue(key, "")
}

// StartLuaToolsOAuth starts the loopback Discord PKCE OAuth flow for lua.tools.
func (s *Service) StartLuaToolsOAuth() (*metadata.LuaToolsOAuthLogin, error) {
	return metadata.StartLuaToolsOAuthLogin()
}

// RedeemLuaToolsCode signs into lua.tools using a 6-character Discord /login code.
func (s *Service) RedeemLuaToolsCode(code string) error {
	session, err := metadata.SignInLuaToolsWithCode(code)
	if err != nil {
		return err
	}
	return metadata.SaveLuaToolsSession(session)
}

// GetSupportBundle generates the sanitized diagnostic report and log tail.
func (s *Service) GetSupportBundle(logLines int) SupportBundle {
	if logLines <= 0 {
		logLines = 50
	}
	return SupportBundle{
		Report:  report.GenerateReport(s.Version),
		LogTail: report.GetSanitizedLogTail(logLines),
	}
}

// SaveSupportReport writes a generated support bundle to outPath.
func (s *Service) SaveSupportReport(outPath string) (string, error) {
	if strings.TrimSpace(outPath) == "" {
		outPath = "stm-report.txt"
	}
	content := report.GenerateReport(s.Version)
	if err := report.SaveReport(content, outPath); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(outPath)
	if err != nil {
		return outPath, nil
	}
	return abs, nil
}

// GetCredits returns upstream component authors and community testers.
func (s *Service) GetCredits() CreditsInfo {
	return CreditsInfo{
		Upstream: append([]credits.CreditItem(nil), credits.UpstreamAuthors...),
		Testers:  append([]string(nil), credits.CommunityTesters...),
	}
}

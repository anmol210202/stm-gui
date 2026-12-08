package cloud

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"stm/internal/assets"
	"stm/internal/metadata"
	"stm/internal/paths"
)

// Cloud provider listings can spend several seconds per curl retry, so the
// one-minute ceiling made routine syncs fail on slower networks.
const longCommandTimeout = 6 * time.Minute

const (
	defaultScanTimeout = 60 * time.Second
	minScanTimeout     = 10 * time.Second
	maxScanTimeout     = 10 * time.Minute
	scanTimeoutEnv     = "STM_CLOUD_SCAN_TIMEOUT"
)

const statsDefaultsMarker = "stm_stats_defaults_v1"

// CloudConfig represents CloudRedirect's config.json configuration.
type CloudConfig struct {
	Provider         string            `json:"provider"`
	RemoteProvider   string            `json:"remote_provider,omitempty"`
	StatsSyncEnabled bool              `json:"stats_sync_enabled"`
	SyncAchievements bool              `json:"sync_achievements"`
	SyncPlaytime     bool              `json:"sync_playtime"`
	TokenPath        string            `json:"token_path,omitempty"`
	TokenPaths       map[string]string `json:"token_paths,omitempty"`
	SyncPath         string            `json:"sync_path,omitempty"`
}

// CloudApp represents an application with cloud save data.
type CloudApp struct {
	AccountID  string `json:"account_id"`
	AppID      int    `json:"app_id"`
	Name       string `json:"name"`
	Synced     bool   `json:"synced"`
	FileCount  int    `json:"file_count,omitempty"`
	LastSynced string `json:"last_synced,omitempty"`
}

// CloudStatus holds diagnostic and runtime cloud save information.
type CloudStatus struct {
	Provider      string     `json:"provider"`
	Authenticated bool       `json:"authenticated"`
	TokenPath     string     `json:"token_path,omitempty"`
	AccountID     string     `json:"account_id,omitempty"`
	StorageRoot   string     `json:"storage_root"`
	CLIPath       string     `json:"cli_path"`
	CLIInstalled  bool       `json:"cli_installed"`
	Apps          []CloudApp `json:"apps"`
	LastChecked   string     `json:"last_checked"`
	ScanState     string     `json:"scan_state,omitempty"`
	ScannedAt     string     `json:"scanned_at,omitempty"`
	ScanError     string     `json:"scan_error,omitempty"`
}

// CloudScanResult is a completed remote app scan.
type CloudScanResult struct {
	Provider  string
	AccountID string
	Apps      []CloudApp
	ScannedAt string
}

type cloudScanCache struct {
	Provider  string     `json:"provider"`
	AccountID string     `json:"account_id,omitempty"`
	Apps      []CloudApp `json:"apps"`
	ScannedAt string     `json:"scanned_at"`
}

var ErrScanInProgress = fmt.Errorf("cloud scan already in progress")

// SyncResult holds the result of a cloud save synchronization.
type SyncResult struct {
	Success   bool   `json:"success"`
	AppID     int    `json:"app_id"`
	AppName   string `json:"app_name"`
	HadNewer  bool   `json:"had_newer"`
	FileCount int    `json:"file_count"`
	Message   string `json:"message"`
}

type PublishResult struct {
	Success           bool   `json:"success"`
	AppID             int    `json:"app_id"`
	AppName           string `json:"app_name"`
	ManifestPublished bool   `json:"manifest_published"`
	CNPublished       bool   `json:"cn_published"`
	Drained           bool   `json:"drained"`
	Message           string `json:"message"`
}

var (
	statusCommandTimeout = 8 * time.Second
	execCommand          = exec.CommandContext
)

func runCLI(timeout time.Duration, cli string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := execCommand(ctx, cli, args...)
	baseEnv := cmd.Env
	if baseEnv == nil {
		baseEnv = os.Environ()
	}
	cmd.Env = paths.SanitizedChildEnv(baseEnv)
	out, err := cmd.CombinedOutput()
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("timed out after %s: %w", timeout, err)
	}
	return out, err
}

// ResolveCLIPath returns the candidate path for cloud_redirect_cli.
// If the binary is not found on disk, it automatically extracts the embedded 64-bit binary.
func ResolveCLIPath() string {
	installDir := paths.CloudRedirectInstallDir()
	candidates := []string{
		filepath.Join(installDir, "cloud_redirect_cli"),
		filepath.Join(paths.Home(), ".local/bin/cloud_redirect_cli"),
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}

	// Auto-extract from embedded assets into the CloudRedirect install directory.
	if err := assets.ExtractCloudRedirect("x86_64", installDir); err == nil {
		target := filepath.Join(installDir, "cloud_redirect_cli")
		if fi, err := os.Stat(target); err == nil && !fi.IsDir() {
			return target
		}
	}

	return candidates[0]
}

// ResolveCloudRoot returns the CloudRedirect config root expected by cloud_redirect_cli.
func ResolveCloudRoot() string {
	return paths.CloudRedirectConfigDir()
}

// ResolveStorageRoot returns the CloudRedirect local storage directory.
func ResolveStorageRoot() string {
	return filepath.Join(ResolveCloudRoot(), "storage")
}

// GetCloudConfig loads the configuration from CloudRedirect's config root.
func GetCloudConfig() (*CloudConfig, error) {
	cfgFile := filepath.Join(ResolveCloudRoot(), "config.json")
	data, err := os.ReadFile(cfgFile)
	if err != nil {
		defaultCfg := &CloudConfig{
			Provider:         "local",
			RemoteProvider:   "gdrive",
			StatsSyncEnabled: false,
			SyncAchievements: false,
			SyncPlaytime:     false,
		}
		if os.IsNotExist(err) {
			return defaultCfg, nil
		}
		return defaultCfg, err
	}

	var cfg CloudConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("malformed CloudRedirect config: %w", err)
	}
	if cfg.Provider == "" {
		cfg.Provider = "local"
		if cfg.RemoteProvider == "" {
			cfg.RemoteProvider = "gdrive"
		}
	}
	return &cfg, nil
}

func IsLocalProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "", "local", "folder":
		return true
	default:
		return false
	}
}

// CloudSyncProvider returns the provider used by stm's background publish and
// explicit sync commands. CloudRedirect itself runs with provider "local" so
// Steam's save RPCs never wait on the network.
func CloudSyncProvider(cfg *CloudConfig) string {
	if cfg == nil {
		cfg, _ = GetCloudConfig()
	}
	if cfg == nil {
		return ""
	}
	if cfg.RemoteProvider != "" {
		return strings.ToLower(strings.TrimSpace(cfg.RemoteProvider))
	}
	if IsLocalProvider(cfg.Provider) {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(cfg.Provider))
}

// ProviderTokenPath resolves the credential file for a provider without
// contacting the provider.
func ProviderTokenPath(cfg *CloudConfig, provider string) string {
	if cfg == nil || provider == "" {
		return ""
	}
	configDir := ResolveCloudRoot()
	if path := cfg.TokenPaths[provider]; path != "" {
		return resolveConfigPath(configDir, path)
	}
	if cfg.TokenPath != "" && (cfg.Provider == provider || cfg.RemoteProvider == provider || cfg.Provider == "") {
		return resolveConfigPath(configDir, cfg.TokenPath)
	}
	return filepath.Join(configDir, "tokens_"+provider+".json")
}

func resolveConfigPath(configDir, path string) string {
	path = strings.TrimSpace(path)
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(configDir, path)
}

// CloudSyncAvailable reports whether stm can publish queued saves without
// making CloudRedirect's in-process hook do provider work.
func CloudSyncAvailable() bool {
	cfg, err := GetCloudConfig()
	if err != nil {
		return false
	}
	provider := CloudSyncProvider(cfg)
	if provider == "" {
		return false
	}
	path := ProviderTokenPath(cfg, provider)
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

// SaveCloudConfig saves the configuration to CloudRedirect's config root.
func SaveCloudConfig(cfg *CloudConfig) error {
	cfgDir := ResolveCloudRoot()
	_ = os.MkdirAll(cfgDir, 0755)
	cfgFile := filepath.Join(cfgDir, "config.json")

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cfgFile, data, 0644)
}

// EnsureConfigDefaults keeps CloudRedirect's local save cache available without
// enabling the expensive achievement and playtime sync path. Unknown fields are
// preserved, and the first managed rewrite is backed up.
func EnsureConfigDefaults() error {
	cfgDir := ResolveCloudRoot()
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(cfgDir, "storage"), 0755); err != nil {
		return err
	}
	cfgFile := filepath.Join(cfgDir, "config.json")

	cfgMap := map[string]interface{}{}
	data, err := os.ReadFile(cfgFile)
	if err == nil {
		_ = json.Unmarshal(data, &cfgMap)
	} else if !os.IsNotExist(err) {
		return err
	} else {
		cfgMap["provider"] = "local"
		cfgMap["remote_provider"] = "gdrive"
	}

	changed := false
	provider, _ := cfgMap["provider"].(string)
	if !IsLocalProvider(provider) {
		if _, ok := cfgMap["remote_provider"].(string); !ok || cfgMap["remote_provider"] == "" {
			cfgMap["remote_provider"] = provider
			changed = true
		}
		cfgMap["provider"] = "local"
		changed = true
	}
	if provider, ok := cfgMap["remote_provider"].(string); ok && strings.EqualFold(strings.TrimSpace(provider), "local") {
		cfgMap["remote_provider"] = ""
		changed = true
	}
	migratedStats, _ := cfgMap[statsDefaultsMarker].(bool)
	for _, key := range []string{"stats_sync_enabled", "sync_achievements", "sync_playtime"} {
		enabled, ok := cfgMap[key].(bool)
		if !ok || (!migratedStats && enabled) {
			cfgMap[key] = false
			changed = true
		}
	}
	if !migratedStats {
		cfgMap[statsDefaultsMarker] = true
		changed = true
	}

	out, err := json.MarshalIndent(cfgMap, "", "  ")
	if err != nil {
		return err
	}
	if !changed && string(data) == string(out) {
		return nil
	}
	if len(data) > 0 {
		backup := cfgFile + ".bak"
		if _, err := os.Stat(backup); os.IsNotExist(err) {
			_ = os.WriteFile(backup, data, 0644)
		}
	}
	return os.WriteFile(cfgFile, out, 0644)
}

// SetStatsSync explicitly enables or disables CloudRedirect's optional
// achievement and playtime synchronization without dropping config fields.
func SetStatsSync(enabled bool) error {
	if err := EnsureConfigDefaults(); err != nil {
		return err
	}

	cfgFile := filepath.Join(ResolveCloudRoot(), "config.json")

	cfgMap := map[string]interface{}{}
	if data, err := os.ReadFile(cfgFile); err == nil {
		if err := json.Unmarshal(data, &cfgMap); err != nil {
			return fmt.Errorf("malformed CloudRedirect config: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return err
	} else {
		cfgMap["provider"] = "local"
		cfgMap["remote_provider"] = "gdrive"
	}
	for _, key := range []string{"stats_sync_enabled", "sync_achievements", "sync_playtime"} {
		cfgMap[key] = enabled
	}

	out, err := json.MarshalIndent(cfgMap, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cfgFile, out, 0644)
}

// ParseLastJSON extracts the last valid JSON line from tool output.
func ParseLastJSON(output string) string {
	lines := strings.Split(output, "\n")
	var last string
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
			last = trimmed
		}
	}
	return last
}

func scanCachePath() string {
	return filepath.Join(paths.DataHome(), "stm", "cloud-scan.json")
}

func scanLockPath() string {
	return filepath.Join(paths.DataHome(), "stm", "cloud-scan.lock")
}

// CloudScanTimeout returns the bounded timeout used for remote app scans.
func CloudScanTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv(scanTimeoutEnv))
	if raw != "" {
		if value, err := time.ParseDuration(raw); err == nil {
			if value < minScanTimeout {
				return minScanTimeout
			}
			if value > maxScanTimeout {
				return maxScanTimeout
			}
			return value
		}
	}
	return defaultScanTimeout
}

func loadCloudScanCache(provider string) *cloudScanCache {
	data, err := os.ReadFile(scanCachePath())
	if err != nil {
		return nil
	}
	var cache cloudScanCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil
	}
	if cache.Provider != provider {
		return nil
	}
	return &cache
}

func saveCloudScanCache(cache *cloudScanCache) error {
	path := scanCachePath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "cloud-scan-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func acquireScanLock() (func(), bool) {
	lock := scanLockPath()
	if err := os.MkdirAll(filepath.Dir(lock), 0755); err != nil {
		return nil, false
	}
	open := func() (*os.File, error) {
		return os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	}
	f, err := open()
	if err != nil {
		staleAfter := CloudScanTimeout() * 2
		if staleAfter < 2*time.Minute {
			staleAfter = 2 * time.Minute
		}
		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > staleAfter {
			_ = os.Remove(lock)
			f, err = open()
		}
	}
	if err != nil {
		return nil, false
	}
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	_ = f.Close()
	return func() { _ = os.Remove(lock) }, true
}

// ScanCloudApps performs a remote scan and updates the persistent cache.
func ScanCloudApps() (*CloudScanResult, error) {
	return ScanCloudAppsWithTimeout(CloudScanTimeout())
}

// ScanCloudAppsWithTimeout performs a remote scan with an explicit timeout.
func ScanCloudAppsWithTimeout(timeout time.Duration) (*CloudScanResult, error) {
	cfg, err := GetCloudConfig()
	if err != nil {
		return nil, err
	}
	provider := CloudSyncProvider(cfg)
	if provider == "" {
		return nil, fmt.Errorf("no remote cloud provider configured")
	}
	release, ok := acquireScanLock()
	if !ok {
		return nil, ErrScanInProgress
	}
	defer release()

	apps, accountID, err := ListCloudAppsWithTimeout(provider, timeout)
	if err != nil {
		return nil, err
	}
	result := &CloudScanResult{
		Provider:  provider,
		AccountID: accountID,
		Apps:      apps,
		ScannedAt: time.Now().Format(time.RFC3339),
	}
	if err := saveCloudScanCache(&cloudScanCache{
		Provider:  result.Provider,
		AccountID: result.AccountID,
		Apps:      result.Apps,
		ScannedAt: result.ScannedAt,
	}); err != nil {
		return nil, err
	}
	return result, nil
}

// GetAuthStatus checks authentication state for a given provider.
func GetAuthStatus(provider string) (bool, string, error) {
	cli := ResolveCLIPath()
	if _, err := os.Stat(cli); os.IsNotExist(err) {
		return false, "", fmt.Errorf("cloud_redirect_cli not installed at %s", cli)
	}

	out, err := runCLI(statusCommandTimeout, cli, "auth-status", provider)
	rawJSON := ParseLastJSON(string(out))
	if rawJSON == "" {
		if err != nil {
			return false, "", fmt.Errorf("failed running auth-status: %w", err)
		}
		return false, "", fmt.Errorf("no JSON status returned from cli")
	}

	var resp struct {
		Authenticated bool   `json:"authenticated"`
		TokenPath     string `json:"token_path"`
		Error         string `json:"error"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &resp); err != nil {
		return false, "", fmt.Errorf("invalid auth response: %w", err)
	}

	return resp.Authenticated, resp.TokenPath, nil
}

// ListCloudApps scans the cloud provider for backed-up applications.
func ListCloudApps(provider string) ([]CloudApp, string, error) {
	return ListCloudAppsWithTimeout(provider, CloudScanTimeout())
}

// ListCloudAppsWithTimeout scans the cloud provider with an explicit timeout.
func ListCloudAppsWithTimeout(provider string, timeout time.Duration) ([]CloudApp, string, error) {
	cli := ResolveCLIPath()
	if _, err := os.Stat(cli); os.IsNotExist(err) {
		return nil, "", fmt.Errorf("cloud_redirect_cli not found")
	}

	out, err := runCLI(timeout, cli, "scan-all", provider)
	rawJSON := ParseLastJSON(string(out))
	if rawJSON == "" {
		if err != nil {
			return nil, "", fmt.Errorf("failed running scan-all: %w", err)
		}
		return nil, "", fmt.Errorf("no scan output from cli")
	}

	var resp struct {
		Success bool `json:"success"`
		Apps    []struct {
			AccountID string `json:"account_id"`
			AppID     string `json:"app_id"`
		} `json:"apps"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &resp); err != nil {
		return nil, "", fmt.Errorf("invalid scan JSON: %w", err)
	}

	accountID := ""
	var apps []CloudApp
	seen := make(map[int]bool)

	for _, a := range resp.Apps {
		id, err := strconv.Atoi(a.AppID)
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if accountID == "" && a.AccountID != "" {
			accountID = a.AccountID
		}

		name := metadata.ResolveAppName(id)
		if name == "" {
			name = fmt.Sprintf("Steam App %d", id)
		}

		apps = append(apps, CloudApp{
			AccountID: a.AccountID,
			AppID:     id,
			Name:      name,
			Synced:    true,
		})
	}

	return apps, accountID, nil
}

// GetCloudStatus aggregates the complete status of the cloud saves integration.
func GetCloudStatus() (*CloudStatus, error) {
	cfg, _ := GetCloudConfig()
	provider := CloudSyncProvider(cfg)
	if provider == "" {
		provider = cfg.Provider
	}
	cli := ResolveCLIPath()
	cliInstalled := false
	if fi, err := os.Stat(cli); err == nil && !fi.IsDir() {
		cliInstalled = true
	}

	status := &CloudStatus{
		Provider:     provider,
		StorageRoot:  ResolveStorageRoot(),
		CLIPath:      cli,
		CLIInstalled: cliInstalled,
		LastChecked:  time.Now().Format("2006-01-02 15:04:05"),
		ScanState:    "unavailable",
	}

	if !cliInstalled {
		return status, nil
	}

	auth, tokenPath, err := GetAuthStatus(provider)
	status.Authenticated = auth
	status.TokenPath = tokenPath
	if err != nil || !auth {
		return status, nil
	}

	status.ScanState = "missing"
	if cache := loadCloudScanCache(provider); cache != nil {
		status.Apps = cache.Apps
		status.AccountID = cache.AccountID
		status.ScannedAt = cache.ScannedAt
		status.ScanState = "cached"
	}

	return status, nil
}

// SyncRemoteApp syncs a specific app from the cloud to local storage.
func SyncRemoteApp(appID int, accountID ...string) (*SyncResult, error) {
	cfg, err := GetCloudConfig()
	if err != nil {
		return nil, err
	}
	provider := CloudSyncProvider(cfg)
	if provider == "" {
		return nil, fmt.Errorf("no remote cloud provider configured")
	}

	cli := ResolveCLIPath()
	if _, err := os.Stat(cli); os.IsNotExist(err) {
		return nil, fmt.Errorf("cloud_redirect_cli not found at %s", cli)
	}

	acct := ""
	if len(accountID) > 0 && accountID[0] != "" {
		acct = accountID[0]
	} else {
		// Discover primary account
		_, discoveredAcct, err := ListCloudApps(provider)
		if err != nil || discoveredAcct == "" {
			acct = "0"
		} else {
			acct = discoveredAcct
		}
	}

	out, err := runCLI(longCommandTimeout, cli, "sync-remote-app", provider, acct, strconv.Itoa(appID), ResolveCloudRoot())
	rawJSON := ParseLastJSON(string(out))

	name := metadata.ResolveAppName(appID)
	if name == "" {
		name = fmt.Sprintf("AppID %d", appID)
	}

	if rawJSON == "" {
		if err != nil {
			return nil, fmt.Errorf("sync failed: %w (output: %s)", err, string(out))
		}
		return &SyncResult{
			Success: true,
			AppID:   appID,
			AppName: name,
			Message: "Sync completed",
		}, nil
	}

	var resp struct {
		Success   bool   `json:"success"`
		HadNewer  bool   `json:"had_newer"`
		FileCount int    `json:"local_file_count"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &resp); err != nil {
		return nil, fmt.Errorf("invalid sync JSON: %w", err)
	}

	msg := "Already up to date"
	if resp.HadNewer {
		msg = fmt.Sprintf("Downloaded %d updated file(s) from cloud", resp.FileCount)
	}

	return &SyncResult{
		Success:   resp.Success,
		AppID:     appID,
		AppName:   name,
		HadNewer:  resp.HadNewer,
		FileCount: resp.FileCount,
		Message:   msg,
	}, nil
}

// SyncAllRemoteApps synchronizes all discovered cloud-stored saves.
func SyncAllRemoteApps(accountID ...string) ([]*SyncResult, error) {
	cfg, err := GetCloudConfig()
	if err != nil {
		return nil, err
	}
	provider := CloudSyncProvider(cfg)
	if provider == "" {
		return nil, fmt.Errorf("no remote cloud provider configured")
	}

	apps, acct, err := ListCloudApps(provider)
	if err != nil {
		return nil, err
	}
	if len(accountID) > 0 && accountID[0] != "" {
		acct = accountID[0]
	}

	var results []*SyncResult
	for _, a := range apps {
		res, err := SyncRemoteApp(a.AppID, acct)
		if err != nil {
			results = append(results, &SyncResult{
				Success: false,
				AppID:   a.AppID,
				AppName: a.Name,
				Message: fmt.Sprintf("Error: %v", err),
			})
		} else {
			results = append(results, res)
		}
	}

	return results, nil
}

func discoverLocalAccountID(appID int) string {
	root := ResolveStorageRoot()
	roots := []string{filepath.Join(root, "storage"), root}
	var fallback string

	for _, scanRoot := range roots {
		entries, err := os.ReadDir(scanRoot)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if _, err := strconv.Atoi(entry.Name()); err != nil {
				continue
			}
			if fallback == "" {
				fallback = entry.Name()
			}
			if _, err := os.Stat(filepath.Join(scanRoot, entry.Name(), strconv.Itoa(appID))); err == nil {
				return entry.Name()
			}
		}
	}

	return fallback
}

func discoverAccountID(provider string, appID int) string {
	if local := discoverLocalAccountID(appID); local != "" {
		return local
	}

	apps, accountID, err := ListCloudApps(provider)
	if err == nil {
		for _, app := range apps {
			if app.AppID == appID && app.AccountID != "" {
				return app.AccountID
			}
		}
		if accountID != "" {
			return accountID
		}
	}

	return ""
}

func PublishLocalApp(appID int, accountID string) (*PublishResult, error) {
	return PublishLocalAppWithTimeout(appID, accountID, longCommandTimeout)
}

func PublishLocalAppWithTimeout(appID int, accountID string, timeout time.Duration) (*PublishResult, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}

	cfg, err := GetCloudConfig()
	if err != nil {
		return nil, err
	}
	provider := CloudSyncProvider(cfg)
	if provider == "" {
		return nil, fmt.Errorf("no remote cloud provider configured")
	}

	cli := ResolveCLIPath()
	if _, err := os.Stat(cli); os.IsNotExist(err) {
		return nil, fmt.Errorf("cloud_redirect_cli not found at %s", cli)
	}

	if accountID == "" {
		accountID = discoverAccountID(provider, appID)
		if accountID == "" {
			return nil, fmt.Errorf("no CloudRedirect account found for app %d", appID)
		}
	}

	out, err := runCLI(timeout, cli, "publish-full-manifest", provider, accountID, strconv.Itoa(appID), ResolveCloudRoot())
	rawJSON := ParseLastJSON(string(out))

	name := metadata.ResolveAppName(appID)
	if name == "" {
		name = fmt.Sprintf("AppID %d", appID)
	}

	if rawJSON == "" {
		if err != nil {
			return nil, fmt.Errorf("publish failed: %w (output: %s)", err, string(out))
		}
		return &PublishResult{
			Success: true,
			AppID:   appID,
			AppName: name,
			Message: "Cloud save state published",
		}, nil
	}

	var resp struct {
		Success           bool   `json:"success"`
		ManifestPublished bool   `json:"manifest_published"`
		CNPublished       bool   `json:"cn_published"`
		Drained           bool   `json:"drained"`
		Error             string `json:"error"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &resp); err != nil {
		return nil, fmt.Errorf("invalid publish JSON: %w", err)
	}

	msg := "Cloud save state published"
	if !resp.Drained {
		msg = "Cloud save state published but background queue did not fully drain"
	}
	if resp.Error != "" {
		msg = resp.Error
	}

	return &PublishResult{
		Success:           resp.Success,
		AppID:             appID,
		AppName:           name,
		ManifestPublished: resp.ManifestPublished,
		CNPublished:       resp.CNPublished,
		Drained:           resp.Drained,
		Message:           msg,
	}, nil
}

package cloudready

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"stm/internal/cloud"
	"stm/internal/install"
	"stm/internal/paths"
	"stm/internal/steam"
)

type Mode string

const (
	Configured  Mode = "configured"
	LocalOnly   Mode = "local-only"
	Unavailable Mode = "unavailable"
)

type Status struct {
	Mode           Mode   `json:"mode"`
	Reason         string `json:"reason,omitempty"`
	LibraryPath    string `json:"library_path,omitempty"`
	Provider       string `json:"provider,omitempty"`
	TokenPath      string `json:"token_path,omitempty"`
	StorageRoot    string `json:"storage_root,omitempty"`
	DisableFile    string `json:"disable_file,omitempty"`
	SLSDisabled    bool   `json:"sls_cloud_disabled"`
	CloudSyncReady bool   `json:"cloud_sync_ready"`
	OverrideUsed   bool   `json:"override_used,omitempty"`
}

func (s Status) Inject() bool {
	return s.Mode == Configured || s.Mode == LocalOnly
}

func Check() Status {
	status := Status{Mode: LocalOnly, StorageRoot: cloud.ResolveStorageRoot()}

	configDir := paths.CloudRedirectConfigDir()
	installDir := paths.CloudRedirectInstallDir()
	for _, candidate := range []string{
		filepath.Join(installDir, "x86_64", "cloud_redirect.so"),
		filepath.Join(installDir, "cloud_redirect.so"),
	} {
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() && fi.Size() > 0 {
			class, classErr := steam.DetectElfClass(candidate)
			if classErr == nil && class == 64 {
				status.LibraryPath = candidate
				break
			}
			status.Mode = Unavailable
			status.Reason = fmt.Sprintf("CloudRedirect hook is not a 64-bit ELF (%s)", candidate)
			return status
		}
	}
	if status.LibraryPath == "" {
		status.Mode = Unavailable
		status.Reason = "CloudRedirect hook is not installed"
		return status
	}

	disablePath := filepath.Join(configDir, "disable")
	status.DisableFile = disablePath
	if _, err := os.Stat(disablePath); err == nil {
		status.Mode = Unavailable
		status.Reason = fmt.Sprintf("CloudRedirect is disabled by %s", disablePath)
		return status
	}

	if slsCloudDisabled() {
		status.Mode = Unavailable
		status.SLSDisabled = true
		status.Reason = "SLSsteam has DisableCloud: yes"
		return status
	}

	cfg, err := cloud.GetCloudConfig()
	if err != nil {
		status.Reason = fmt.Sprintf("CloudRedirect config is unreadable (%v); using local saves only", err)
		return status
	}
	status.Provider = cfg.Provider
	status.CloudSyncReady = cloud.CloudSyncAvailable()

	if cloud.IsLocalProvider(cfg.Provider) {
		if status.CloudSyncReady {
			status.Reason = "local-first: saves are served locally and queued uploads use the remote provider"
		} else {
			status.Reason = "local-only: no authenticated remote provider"
		}
		return status
	}

	tokenPath := cloud.ProviderTokenPath(cfg, cfg.Provider)
	status.TokenPath = tokenPath
	if tokenPath == "" {
		status.Reason = "no provider credentials configured; using local saves only"
		return status
	}
	fi, err := os.Stat(tokenPath)
	if err != nil || fi.IsDir() || fi.Size() == 0 {
		status.Reason = "provider credentials are missing or empty; using local saves only"
		return status
	}

	status.Mode = Configured
	return status
}

func slsCloudDisabled() bool {
	for _, path := range install.GetSLSsteamConfigPaths() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		value, ok := install.ParseSLSConfig(string(data)).GetScalar("DisableCloud")
		if ok && strings.EqualFold(strings.TrimSpace(value), "yes") {
			return true
		}
	}
	return false
}

// ApplyOverride applies the explicit STM_CLOUDREDIRECT switch. off disables the
// hook, on defers to readiness, and force injects a known-good 64-bit library
// even when credentials, the disable file, or SLS cloud-disable settings say no.
func ApplyOverride(status Status) Status {
	override := strings.ToLower(strings.TrimSpace(os.Getenv("STM_CLOUDREDIRECT")))
	if override == "" || override == "auto" || override == "on" {
		return status
	}

	switch override {
	case "off":
		status.Mode = Unavailable
		status.Reason = "STM_CLOUDREDIRECT=off"
		status.OverrideUsed = true
	case "force":
		if status.LibraryPath == "" {
			return status
		}
		status.Mode = Configured
		status.Reason = "STM_CLOUDREDIRECT=force"
		status.OverrideUsed = true
	}
	return status
}

// Notification returns a one-line user message for a non-configured hook mode.
func Notification(status Status) (string, string) {
	switch status.Mode {
	case Unavailable:
		return "CloudRedirect hook skipped", status.Reason
	case LocalOnly:
		if status.CloudSyncReady {
			return "CloudRedirect running in local-first mode", "Saves are served from disk immediately and uploaded in the background. Startup latency is unchanged."
		}
		return "CloudRedirect running in local-only mode", status.Reason + ". Sign in with 'stm cloud auth <provider>' to enable cloud sync."
	default:
		return "", ""
	}
}

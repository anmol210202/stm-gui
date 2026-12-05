package preflight

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"stm/internal/cloud"
	"stm/internal/cloudready"
	"stm/internal/config"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/steam"
	"stm/internal/steamcmd"
)

// Severity describes whether a check is informational, a warning, or a
// blocker for the requested operation.
type Severity int

const (
	Info Severity = iota
	Warning
	Blocking
)

func (s Severity) String() string {
	switch s {
	case Blocking:
		return "blocking"
	case Warning:
		return "warning"
	default:
		return "info"
	}
}

// Action is a copy-pasteable remediation step.
type Action struct {
	Label   string
	Command string
	URL     string
	TUIKey  string
}

// Check is one prerequisite result.
type Check struct {
	ID       string
	Area     string
	Severity Severity
	Title    string
	Detail   string
	Actions  []Action
}

// Report is the ordered set of prerequisite checks.
type Report struct {
	Checks []Check
}

// Options controls which prerequisites are evaluated.
type Options struct {
	AppID            int
	AutoInstall      bool
	LibraryOnly      bool
	MetadataPriority string
	DepotKeys        map[int]string
	ManifestIDs      map[int]string
	SelectedDepots   map[int]bool
}

// Evaluate builds the current setup report.
func Evaluate(opts Options) Report {
	var checks []Check

	checks = append(checks, metadataChecks(opts)...)
	checks = append(checks, slsConfigChecks(opts)...)
	checks = append(checks, steamChecks(opts)...)
	checks = append(checks, steamClientCompatibilityChecks()...)
	checks = append(checks, saveChecks(opts)...)
	checks = append(checks, achievementChecks(opts)...)
	checks = append(checks, steamCMDChecks(opts)...)

	return Report{Checks: checks}
}

// HasBlocking reports whether any check blocks the requested operation.
func (r Report) HasBlocking() bool {
	for _, check := range r.Checks {
		if check.Severity == Blocking {
			return true
		}
	}
	return false
}

// BySeverity returns checks matching the requested severity.
func (r Report) BySeverity(severity Severity) []Check {
	result := make([]Check, 0, len(r.Checks))
	for _, check := range r.Checks {
		if check.Severity == severity {
			result = append(result, check)
		}
	}
	return result
}

func metadataChecks(opts Options) []Check {
	priority := config.ResolveMetadataPriority(opts.MetadataPriority)
	order := config.MetadataProviderOrder(priority)
	configured := make(map[string]bool, len(order))
	for _, provider := range order {
		configured[provider] = metadataProviderConfigured(provider)
	}
	hasProvider := false
	for _, value := range configured {
		if value {
			hasProvider = true
			break
		}
	}
	covered := metadataCoversSelection(opts)

	if !hasProvider {
		severity := Warning
		title := "No metadata provider is configured"
		detail := "Hubcap, lua.tools, and Ryuu are all unset. stm can still unlock the game, but it cannot fetch depot keys or manifests for a native download."
		if covered {
			severity = Info
			title = "Using imported or cached depot metadata"
			detail = "No network metadata provider is configured, but the selected depots already have keys and manifests."
		} else if opts.AutoInstall && !opts.LibraryOnly {
			severity = Blocking
		}
		return []Check{{
			ID:       "metadata.providers",
			Area:     "metadata",
			Severity: severity,
			Title:    title,
			Detail:   detail,
			Actions: []Action{
				{Label: "Set Hubcap key", Command: "stm config set hubcap_key <KEY>", URL: "https://hubcapmanifest.com/api-keys"},
				{Label: "Set lua.tools token", Command: "stm config set luatools_token <TOKEN>"},
				{Label: "Set Ryuu auth key", Command: "stm config set ryuu_key <KEY>", URL: "https://generator.ryuu.lol"},
				{Label: "Open TUI settings", Command: "stm tui", TUIKey: "4"},
			},
		}}
	}

	if !configured[priority] {
		fallback := ""
		for _, provider := range order {
			if provider != priority && configured[provider] {
				fallback = provider
				break
			}
		}
		if fallback != "" {
			return []Check{{
				ID:       "metadata.priority",
				Area:     "metadata",
				Severity: Warning,
				Title:    "Preferred provider is not configured",
				Detail: fmt.Sprintf("Metadata priority is set to %s, but it is not configured. stm will fall back to %s for this run.",
					metadataProviderName(priority), metadataProviderName(fallback)),
				Actions: []Action{
					metadataProviderSetupAction(priority),
					{Label: "Prefer " + metadataProviderName(fallback), Command: "stm config set metadata_priority " + fallback},
				},
			}}
		}
	}

	budget := metadata.RefreshBudgetCounts()
	var exhausted []string
	for _, provider := range order {
		limit := metadata.DailyRefreshLimitFor(provider)
		if budget[provider] >= limit {
			exhausted = append(exhausted, fmt.Sprintf("%s %d/%d", metadataProviderName(provider), budget[provider], limit))
		}
	}
	if len(exhausted) > 0 {
		return []Check{{
			ID:       "metadata.budget",
			Area:     "metadata",
			Severity: Warning,
			Title:    "Metadata refresh budget is exhausted",
			Detail:   strings.Join(exhausted, ", ") + ". Cached data will be reused. Set STM_METADATA_IGNORE_BUDGET=1 for one command only if you accept the provider cost.",
		}}
	}

	return nil
}

func metadataProviderConfigured(provider string) bool {
	switch provider {
	case config.MetadataPriorityHubcap:
		return strings.TrimSpace(config.GetHubcapKey()) != ""
	case config.MetadataPriorityLuaTools:
		return metadata.LuaToolsSessionAvailable()
	case config.MetadataPriorityRyuu:
		return strings.TrimSpace(config.GetRyuuKey()) != ""
	default:
		return false
	}
}

func metadataProviderName(provider string) string {
	switch provider {
	case config.MetadataPriorityLuaTools:
		return "lua.tools"
	case config.MetadataPriorityRyuu:
		return "Ryuu"
	default:
		return "Hubcap"
	}
}

func metadataProviderSetupAction(provider string) Action {
	switch provider {
	case config.MetadataPriorityLuaTools:
		return Action{Label: "Save lua.tools token", Command: "stm config set luatools_token <TOKEN>"}
	case config.MetadataPriorityRyuu:
		return Action{Label: "Set Ryuu auth key", Command: "stm config set ryuu_key <KEY>", URL: "https://generator.ryuu.lol"}
	default:
		return Action{Label: "Set Hubcap key", Command: "stm config set hubcap_key <KEY>", URL: "https://hubcapmanifest.com/api-keys"}
	}
}

func metadataCoversSelection(opts Options) bool {
	required := make(map[int]bool)
	if len(opts.SelectedDepots) > 0 {
		for depotID, selected := range opts.SelectedDepots {
			if selected && depotID > 0 {
				required[depotID] = true
			}
		}
	} else if opts.AppID > 0 {
		for _, depot := range metadata.ResolveDepotCatalog(opts.AppID) {
			if depot.ID <= 0 || depot.Shared || depot.Blacklisted || !depot.RunsOn(runtime.GOOS) {
				continue
			}
			required[depot.ID] = true
		}
	}
	if len(required) == 0 {
		return len(opts.DepotKeys) > 0 && len(opts.ManifestIDs) > 0
	}
	for depotID := range required {
		if opts.DepotKeys[depotID] == "" || opts.ManifestIDs[depotID] == "" {
			return false
		}
	}
	return true
}

type slsConfigState struct {
	found       bool
	apiEnabled  bool
	plugins     bool
	schemaTries int
}

func readSLSConfig() slsConfigState {
	state := slsConfigState{schemaTries: 10}
	for _, path := range install.GetSLSsteamConfigPaths() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		state.found = true
		mgr := install.ParseSLSConfig(string(data))
		if value, ok := mgr.GetScalar("API"); ok {
			state.apiEnabled = strings.EqualFold(strings.TrimSpace(value), "yes")
		}
		if value, ok := mgr.GetScalar("Plugins"); ok {
			state.plugins = strings.EqualFold(strings.TrimSpace(value), "yes")
		}
		if value, ok := mgr.GetScalar("MaxSchemaTries"); ok {
			if parsed, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
				state.schemaTries = parsed
			}
		}
		break
	}
	return state
}

func slsConfigChecks(opts Options) []Check {
	state := readSLSConfig()
	if !state.found {
		return []Check{{
			ID:       "steam.config",
			Area:     "steam",
			Severity: Warning,
			Title:    "SLSsteam configuration was not found",
			Detail:   "stm can create a minimal config, but hooks and the API pipe may not be installed.",
			Actions: []Action{
				{Label: "Install and repair", Command: "stm install"},
				{Label: "Run diagnostics", Command: "stm doctor"},
			},
		}}
	}
	if !state.apiEnabled {
		return []Check{{
			ID:       "steam.api",
			Area:     "steam",
			Severity: Warning,
			Title:    "SLSsteam API is disabled",
			Detail:   "Native install commands use /tmp/SLSsteam.API. stm will enable API: yes during handoff.",
			Actions:  []Action{{Label: "Repair config", Command: "stm doctor --fix"}},
		}}
	}
	if !state.plugins && opts.AutoInstall {
		return []Check{{
			ID:       "steam.plugins",
			Area:     "steam",
			Severity: Warning,
			Title:    "SLSsteam plugins are disabled",
			Detail:   "Native download interception depends on the managed Lua plugins. stm will enable Plugins: yes during handoff.",
			Actions:  []Action{{Label: "Repair config", Command: "stm doctor --fix"}},
		}}
	}
	return nil
}

func steamChecks(opts Options) []Check {
	if !opts.AutoInstall || opts.LibraryOnly {
		return nil
	}
	sdir, err := steam.FindSteamDir()
	if err != nil || sdir == "" {
		return []Check{{
			ID:       "steam.directory",
			Area:     "steam",
			Severity: Blocking,
			Title:    "Steam directory was not found",
			Detail:   "A native install requires a Steam installation. Set STEAM_DIR if Steam is in a custom location.",
			Actions: []Action{
				{Label: "Inspect diagnostics", Command: "stm doctor"},
				{Label: "Set Steam directory", Command: "export STEAM_DIR=/path/to/Steam"},
			},
		}}
	}
	if !steam.IsSteamRunning() {
		return []Check{{
			ID:       "steam.running",
			Area:     "steam",
			Severity: Blocking,
			Title:    "Steam is not running",
			Detail:   "A native install command needs a running Steam client with the SLSsteam hook loaded.",
			Actions:  []Action{{Label: "Launch Steam with hooks", Command: "stm launch"}},
		}}
	}
	if !steam.IsSLSsteamInjectedInRunningSteam() {
		return []Check{{
			ID:       "steam.hook",
			Area:     "steam",
			Severity: Blocking,
			Title:    "Steam is running without the SLSsteam hook",
			Detail:   "Restart Steam through the managed wrapper so the hook and API pipe are active.",
			Actions: []Action{
				{Label: "Restart via stm", Command: "stm launch"},
				{Label: "Repair first", Command: "stm doctor --fix"},
			},
		}}
	}
	return nil
}

func steamClientCompatibilityChecks() []Check {
	expected := config.CompatibleSteamClientVersion()
	if expected == "" {
		return nil
	}
	sdir, err := steam.FindSteamDir()
	if err != nil || sdir == "" {
		return nil
	}
	client, err := steam.FindClientVersion(sdir)
	if err != nil {
		return []Check{{
			ID:       "steam.client-version",
			Area:     "steam",
			Severity: Warning,
			Title:    "Steam client version could not be read",
			Detail:   fmt.Sprintf("Could not read the Steam client manifest: %v", err),
		}}
	}
	if client.Version == expected {
		return nil
	}
	return []Check{{
		ID:       "steam.client-version",
		Area:     "steam",
		Severity: Warning,
		Title:    "Steam client version differs from the SLSsteam compatibility pin",
		Detail: fmt.Sprintf("Installed Steam client %s is on the %s channel; the pinned compatible build is %s. SLSsteam may break after a Steam client update. Keep Steam on the pinned build or wait for an SLSsteam update.",
			client.Version, client.Channel, expected),
		Actions: []Action{
			{Label: "Check diagnostics", Command: "stm doctor"},
		},
	}}
}

func saveChecks(opts Options) []Check {
	if !opts.AutoInstall || opts.LibraryOnly {
		return nil
	}
	status := cloudready.ApplyOverride(cloudready.Check())
	if !status.Inject() {
		return []Check{{
			ID:       "saves.hook",
			Area:     "saves",
			Severity: Blocking,
			Title:    "CloudRedirect is unavailable",
			Detail:   status.Reason,
			Actions: []Action{
				{Label: "Install CloudRedirect", Command: "stm install"},
				{Label: "Run diagnostics", Command: "stm doctor"},
			},
		}}
	}
	if !status.CloudSyncReady {
		return []Check{{
			ID:       "saves.auth",
			Area:     "saves",
			Severity: Warning,
			Title:    "Cloud saves are local-only",
			Detail:   status.Reason + ". Native install can continue, but saves will not upload until a provider is authenticated.",
			Actions:  []Action{{Label: "Authenticate", Command: "stm cloud auth gdrive"}},
		}}
	}
	cloudStatus, err := cloud.GetCloudStatus()
	if err != nil || cloudStatus == nil {
		return []Check{{
			ID:       "saves.status",
			Area:     "saves",
			Severity: Warning,
			Title:    "Cloud save status could not be checked",
			Detail:   fmt.Sprintf("%v", err),
			Actions:  []Action{{Label: "Check status", Command: "stm cloud status"}},
		}}
	}
	if !cloudStatus.CLIInstalled {
		return []Check{{
			ID:       "saves.cli",
			Area:     "saves",
			Severity: Blocking,
			Title:    "CloudRedirect CLI is missing",
			Detail:   "Cloud save readiness cannot be verified without cloud_redirect_cli.",
			Actions:  []Action{{Label: "Install CloudRedirect", Command: "stm install"}},
		}}
	}
	if !cloudStatus.Authenticated {
		return []Check{{
			ID:       "saves.auth",
			Area:     "saves",
			Severity: Blocking,
			Title:    "Cloud provider is not authenticated",
			Detail:   "The native install save gate requires an authenticated CloudRedirect provider.",
			Actions: []Action{
				{Label: "Authenticate gdrive", Command: "stm cloud auth gdrive"},
				{Label: "Authenticate onedrive", Command: "stm cloud auth onedrive"},
			},
		}}
	}
	return nil
}

func achievementChecks(opts Options) []Check {
	if strings.TrimSpace(config.GetSteamAPIKey()) != "" {
		return nil
	}
	state := readSLSConfig()
	if state.schemaTries > 0 {
		return []Check{{
			ID:       "achievements.schema",
			Area:     "achievements",
			Severity: Info,
			Title:    "SLSsteam will fetch achievement schemas",
			Detail:   fmt.Sprintf("MaxSchemaTries is %d, so SLSsteam fetches schemas at game launch. A Steam Web API key is optional for offline pre-seeding.", state.schemaTries),
		}}
	}
	if opts.AutoInstall && !opts.LibraryOnly && !achievementSchemaPresent(opts.AppID) {
		return []Check{{
			ID:       "achievements.key",
			Area:     "achievements",
			Severity: Blocking,
			Title:    "Achievement schemas need a source",
			Detail:   "MaxSchemaTries is 0 and no Steam Web API key is configured. Enable SLSsteam schema fetching or set a Web API key.",
			Actions: []Action{
				{Label: "Enable SLSsteam schema fetch", Command: "stm doctor --fix"},
				{Label: "Set Steam Web API key", Command: "stm config set steam_api_key <KEY>", URL: "https://steamcommunity.com/dev/apikey"},
			},
		}}
	}
	return []Check{{
		ID:       "achievements.key",
		Area:     "achievements",
		Severity: Warning,
		Title:    "Achievement schemas are offline-cache only",
		Detail:   "MaxSchemaTries is 0 and no Steam Web API key is configured. Missing schemas will not be fetched automatically.",
		Actions: []Action{
			{Label: "Enable SLSsteam schema fetch", Command: "stm doctor --fix"},
			{Label: "Set Steam Web API key", Command: "stm config set steam_api_key <KEY>", URL: "https://steamcommunity.com/dev/apikey"},
		},
	}}
}

func achievementSchemaPresent(appID int) bool {
	if appID <= 0 {
		return false
	}
	sdir, err := steam.FindSteamDir()
	if err != nil || sdir == "" {
		return false
	}
	path := filepath.Join(sdir, "appcache", "stats", fmt.Sprintf("UserGameStatsSchema_%d.bin", appID))
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func steamCMDChecks(opts Options) []Check {
	if opts.AppID <= 0 || len(metadata.ResolveDepotCatalog(opts.AppID)) > 0 {
		return nil
	}
	if _, err := steamcmd.Path(); err == nil {
		return nil
	}
	return []Check{{
		ID:       "steamcmd.missing",
		Area:     "steamcmd",
		Severity: Warning,
		Title:    "SteamCMD metadata helper is missing",
		Detail:   "Local appinfo did not provide a depot catalog and SteamCMD is not installed. Run stm install or set STEAMCMD_PATH.",
		Actions: []Action{
			{Label: "Install SteamCMD helper", Command: "stm install"},
			{Label: "Use an existing binary", Command: "export STEAMCMD_PATH=/path/to/steamcmd.sh"},
		},
	}}
}

// Summary returns a compact plain-text description of blocking checks.
func (r Report) Summary() string {
	blocking := r.BySeverity(Blocking)
	if len(blocking) == 0 {
		return ""
	}
	parts := make([]string, 0, len(blocking))
	for _, check := range blocking {
		parts = append(parts, check.Title)
	}
	return strings.Join(parts, "; ")
}

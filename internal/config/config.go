package config

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"stm/internal/filelock"
	"stm/internal/paths"
)

//go:embed manifest.json
var DefaultManifestBytes []byte

var DefaultRemoteManifestURL = "https://gitlab.com/stmproject/stm/-/raw/master/manifest.json"

func GetRemoteManifestURL() string {
	if u := os.Getenv("STM_MANIFEST_URL"); u != "" {
		return u
	}
	return DefaultRemoteManifestURL
}

func manifestOverridePath() string {
	return filepath.Join(paths.ConfigHome(), "stm", "manifest.json")
}

type Component struct {
	Version     string `json:"version"`
	Arch        string `json:"arch"`
	Upstream    string `json:"upstream,omitempty"`
	PrimaryURL  string `json:"primary_url,omitempty"`
	FallbackURL string `json:"fallback_url,omitempty"`
	SoURL       string `json:"so_url,omitempty"`
	CliURL      string `json:"cli_url,omitempty"`
	SoSHA256    string `json:"so_sha256,omitempty"`
	CliSHA256   string `json:"cli_sha256,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
}

type SteamClientCompatibility struct {
	CompatibleVersion string `json:"compatible_version,omitempty"`
	Channel           string `json:"channel,omitempty"`
}

type Manifest struct {
	SchemaVersion    string                    `json:"schema_version"`
	Name             string                    `json:"name"`
	UpdatedAt        string                    `json:"updated_at"`
	LatestSTMVersion string                    `json:"latest_stm_version,omitempty"`
	SteamClient      *SteamClientCompatibility `json:"steam_client,omitempty"`
	Components       map[string]Component      `json:"components"`
}

type State struct {
	ActiveArch           string         `json:"active_arch"`
	InstalledAt          string         `json:"installed_at"`
	LastBackup           string         `json:"last_backup"`
	SteamAPIKey          string         `json:"steam_api_key,omitempty"`
	HubcapAPIKey         string         `json:"hubcap_api_key,omitempty"`
	RyuuAuthKey          string         `json:"ryuu_auth_key,omitempty"`
	HubcapBudgetMode     string         `json:"hubcap_budget_mode,omitempty"`
	LuaToolsToken        string         `json:"luatools_token,omitempty"`
	LuaToolsRefreshToken string         `json:"luatools_refresh_token,omitempty"`
	LuaToolsExpiresAt    int64          `json:"luatools_expires_at,omitempty"`
	MetadataPriority     string         `json:"metadata_priority,omitempty"`
	LastMetadataPriority string         `json:"last_metadata_priority,omitempty"`
	LastMetadataFallback string         `json:"last_metadata_fallback,omitempty"`
	FamilyOwnedApps      map[int]string `json:"family_owned_apps,omitempty"`
}

// GetSteamAPIKey resolves the Steam Web API key from environment, state.json,
// or existing SLS-AH .config/SLSsteam/.env configuration.
func GetSteamAPIKey() string {
	if k := os.Getenv("STEAM_API_KEY"); k != "" {
		return strings.TrimSpace(k)
	}
	state, err := LoadState()
	if err == nil && state.SteamAPIKey != "" {
		return strings.TrimSpace(state.SteamAPIKey)
	}
	configDir := paths.ConfigHome()
	if data, err := os.ReadFile(filepath.Join(configDir, "SLSsteam", ".env")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "STEAM_API_KEY=") {
				return strings.Trim(strings.TrimPrefix(line, "STEAM_API_KEY="), "\"' ")
			}
		}
	}
	return ""
}

// SetSteamAPIKey persists the Steam Web API key to state.json.
func SetSteamAPIKey(apiKey string) error {
	apiKey = strings.TrimSpace(apiKey)
	return UpdateState(func(state *State) {
		state.SteamAPIKey = apiKey
	})
}

// GetHubcapKey resolves the Hubcap API key from environment or state.json.
func GetHubcapKey() string {
	if k := os.Getenv("HUBCAP_API_KEY"); k != "" {
		return strings.TrimSpace(k)
	}
	state, err := LoadState()
	if err == nil && state.HubcapAPIKey != "" {
		return strings.TrimSpace(state.HubcapAPIKey)
	}
	return ""
}

// RedactSecrets removes configured API keys from user-facing error text.
func RedactSecrets(value string) string {
	for _, secret := range []string{GetSteamAPIKey(), GetHubcapKey(), GetRyuuKey()} {
		secret = strings.TrimSpace(secret)
		if len(secret) < 8 {
			continue
		}
		value = strings.ReplaceAll(value, secret, "<redacted>")
	}
	return value
}

// SetHubcapKey persists the Hubcap API key to state.json.
func SetHubcapKey(apiKey string) error {
	apiKey = strings.TrimSpace(apiKey)
	return UpdateState(func(state *State) {
		state.HubcapAPIKey = apiKey
	})
}

// GetRyuuKey resolves the Ryuu auth key from environment or state.json.
func GetRyuuKey() string {
	if k := os.Getenv("RYUU_AUTH_KEY"); k != "" {
		return strings.TrimSpace(k)
	}
	if k := os.Getenv("STM_RYUU_AUTH_KEY"); k != "" {
		return strings.TrimSpace(k)
	}
	state, err := LoadState()
	if err == nil && state.RyuuAuthKey != "" {
		return strings.TrimSpace(state.RyuuAuthKey)
	}
	return ""
}

// SetRyuuKey persists the Ryuu auth key to state.json.
func SetRyuuKey(authKey string) error {
	authKey = strings.TrimSpace(authKey)
	return UpdateState(func(state *State) {
		state.RyuuAuthKey = authKey
	})
}

// GetLuaToolsSession returns the stored lua.tools access token and refresh session.
func GetLuaToolsSession() (string, string, int64) {
	state, err := LoadState()
	if err != nil {
		return "", "", 0
	}
	return strings.TrimSpace(state.LuaToolsToken),
		strings.TrimSpace(state.LuaToolsRefreshToken),
		state.LuaToolsExpiresAt
}

// SetLuaToolsSession persists a refreshed lua.tools session to state.json.
func SetLuaToolsSession(token, refresh string, expiresAt int64) error {
	return UpdateState(func(state *State) {
		state.LuaToolsToken = strings.TrimSpace(token)
		state.LuaToolsRefreshToken = strings.TrimSpace(refresh)
		state.LuaToolsExpiresAt = expiresAt
	})
}

const (
	MetadataPriorityHubcap   = "hubcap"
	MetadataPriorityLuaTools = "luatools"
	MetadataPriorityRyuu     = "ryuu"
)

const (
	HubcapBudgetLocal  = "local"
	HubcapBudgetServer = "server"
	HubcapBudgetHybrid = "hybrid"
)

// NormalizeHubcapBudgetMode maps accepted budget modes to a canonical value.
func NormalizeHubcapBudgetMode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case HubcapBudgetLocal:
		return HubcapBudgetLocal
	case HubcapBudgetServer:
		return HubcapBudgetServer
	case HubcapBudgetHybrid, "auto":
		return HubcapBudgetHybrid
	default:
		return ""
	}
}

// GetHubcapBudgetMode resolves the Hubcap budget policy.
func GetHubcapBudgetMode() string {
	if mode := NormalizeHubcapBudgetMode(os.Getenv("STM_HUBCAP_BUDGET_MODE")); mode != "" {
		return mode
	}
	state, err := LoadState()
	if err == nil {
		if mode := NormalizeHubcapBudgetMode(state.HubcapBudgetMode); mode != "" {
			return mode
		}
	}
	return HubcapBudgetHybrid
}

// SetHubcapBudgetMode persists the Hubcap budget policy.
func SetHubcapBudgetMode(value string) error {
	mode := NormalizeHubcapBudgetMode(value)
	if strings.TrimSpace(value) != "" && mode == "" {
		return fmt.Errorf("invalid Hubcap budget mode %q (use local, server, or hybrid)", value)
	}
	if strings.TrimSpace(value) == "" {
		mode = ""
	}
	return UpdateState(func(state *State) {
		state.HubcapBudgetMode = mode
	})
}

// NormalizeMetadataPriority maps accepted provider names to the canonical value.
// An empty result means the value is not a known provider.
func NormalizeMetadataPriority(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case MetadataPriorityHubcap, "hubcapmanifest":
		return MetadataPriorityHubcap
	case MetadataPriorityLuaTools, "lua", "lua.tools", "lua_tools":
		return MetadataPriorityLuaTools
	case MetadataPriorityRyuu, "ryuu-manifests", "ryuu_manifests", "ryuu.lol", "ryuu manifest", "ryuu manifests", "ryuus":
		return MetadataPriorityRyuu
	default:
		return ""
	}
}

// GetMetadataPriority resolves the provider order from environment or state.json.
// Hubcap remains the default when neither is configured.
func GetMetadataPriority() string {
	if value := NormalizeMetadataPriority(os.Getenv("STM_METADATA_PRIORITY")); value != "" {
		return value
	}
	state, err := LoadState()
	if err == nil {
		if value := NormalizeMetadataPriority(state.MetadataPriority); value != "" {
			return value
		}
	}
	return MetadataPriorityHubcap
}

// ResolveMetadataPriority applies a one-shot override ahead of environment and
// stored configuration.
func ResolveMetadataPriority(override string) string {
	if value := NormalizeMetadataPriority(override); value != "" {
		return value
	}
	return GetMetadataPriority()
}

// MetadataProviderOrder returns the preferred provider first, followed by the
// remaining providers in the stable canonical order.
func MetadataProviderOrder(priority string) []string {
	canonical := []string{MetadataPriorityHubcap, MetadataPriorityLuaTools, MetadataPriorityRyuu}
	preferred := NormalizeMetadataPriority(priority)
	if preferred == "" {
		preferred = MetadataPriorityHubcap
	}
	order := make([]string, 0, len(canonical))
	order = append(order, preferred)
	for _, provider := range canonical {
		if provider != preferred {
			order = append(order, provider)
		}
	}
	return order
}

// NextMetadataPriority cycles through the supported providers for the TUI.
func NextMetadataPriority(current string) string {
	normalized := NormalizeMetadataPriority(current)
	if normalized == "" {
		normalized = MetadataPriorityHubcap
	}
	order := []string{MetadataPriorityHubcap, MetadataPriorityLuaTools, MetadataPriorityRyuu}
	for i, provider := range order {
		if provider == normalized {
			return order[(i+1)%len(order)]
		}
	}
	return MetadataPriorityHubcap
}

// SetMetadataPriority persists the default provider order to state.json.
func SetMetadataPriority(value string) error {
	normalized := ""
	if strings.TrimSpace(value) != "" {
		normalized = NormalizeMetadataPriority(value)
		if normalized == "" {
			return fmt.Errorf("invalid metadata priority %q (use hubcap, luatools, or ryuu)", value)
		}
	}
	return UpdateState(func(state *State) {
		state.MetadataPriority = normalized
	})
}

// RecordMetadataResolution persists the last used priority and fallback reason
// so doctor, plan, and the TUI can report it in later runs.
func RecordMetadataResolution(priority, fallback string) {
	_ = UpdateState(func(state *State) {
		state.LastMetadataPriority = NormalizeMetadataPriority(priority)
		state.LastMetadataFallback = strings.TrimSpace(fallback)
	})
}

// FamilyOwnedAppIDs returns the cached AppIDs owned by the account or its Steam
// Family members. The cache is refreshed by 'stm cloud exclude-owned'.
func FamilyOwnedAppIDs() map[int]string {
	state, err := LoadState()
	if err != nil || state.FamilyOwnedApps == nil {
		return nil
	}
	return state.FamilyOwnedApps
}

// SetFamilyOwnedAppIDs persists the ownership cache used to keep owned and
// family-shared games out of SLSsteam's AdditionalApps list.
func SetFamilyOwnedAppIDs(apps map[int]string) error {
	return UpdateState(func(state *State) {
		state.FamilyOwnedApps = apps
	})
}

func LoadEmbeddedManifest() (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(DefaultManifestBytes, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func loadManifestOverride() (*Manifest, bool) {
	data, err := os.ReadFile(manifestOverridePath())
	if err != nil {
		return nil, false
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, false
	}
	return &m, true
}

func LoadManifest() (*Manifest, error) {
	if m, ok := loadManifestOverride(); ok {
		return m, nil
	}
	return LoadEmbeddedManifest()
}

// CompatibleSteamClientVersion returns the Steam client build identified as
// compatible with the pinned SLSsteam component. An empty value means no check
// is configured.
func CompatibleSteamClientVersion() string {
	manifest, err := LoadManifest()
	if err != nil || manifest == nil || manifest.SteamClient == nil {
		return ""
	}
	return strings.TrimSpace(manifest.SteamClient.CompatibleVersion)
}

func isAceSLSComponent(c Component) bool {
	blob := strings.ToLower(c.Upstream + " " + c.PrimaryURL + " " + c.FallbackURL)
	if strings.Contains(blob, "moon") || strings.Contains(blob, "lumen") || strings.Contains(blob, "luatools") {
		return false
	}
	return strings.Contains(blob, "acesls")
}

func enforceCloudRedirectComponent(remote, embedded *Manifest) {
	if remote == nil || embedded == nil || remote.Components == nil {
		return
	}
	embeddedCR, ok := embedded.Components["cloudredirect_64"]
	if !ok {
		return
	}
	remote.Components["cloudredirect_64"] = embeddedCR
}

func parseVersionParts(version string) []int {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	parts := strings.Split(version, ".")
	values := make([]int, len(parts))
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			n = 0
		}
		values[i] = n
	}
	return values
}

func versionLess(a, b string) bool {
	left, right := parseVersionParts(a), parseVersionParts(b)
	count := len(left)
	if len(right) > count {
		count = len(right)
	}
	for i := 0; i < count; i++ {
		var av, bv int
		if i < len(left) {
			av = left[i]
		}
		if i < len(right) {
			bv = right[i]
		}
		if av != bv {
			return av < bv
		}
	}
	return false
}

func enforceAceSLSComponent(remote, embedded *Manifest) {
	if remote == nil || embedded == nil || remote.Components == nil {
		return
	}
	embeddedSLS, ok := embedded.Components["slsteam_64"]
	if !ok {
		return
	}
	remoteSLS, ok := remote.Components["slsteam_64"]
	if !ok || !isAceSLSComponent(remoteSLS) || versionLess(remoteSLS.Version, embeddedSLS.Version) {
		remote.Components["slsteam_64"] = embeddedSLS
	}
}

// FetchLatestManifest fetches the manifest from the configured host, falling
// back to the embedded manifest when offline, malformed, or when a remote
// component would replace AceSLS with an obsolete hook.
func FetchLatestManifest() *Manifest {
	embedded, _ := LoadEmbeddedManifest()
	override, hasOverride := loadManifestOverride()
	base := embedded
	if hasOverride {
		base = override
		enforceAceSLSComponent(base, embedded)
		enforceCloudRedirectComponent(base, embedded)
	}

	applyEmbeddedVersion := func() {
		if base != nil && embedded != nil {
			base.LatestSTMVersion = embedded.LatestSTMVersion
		}
	}

	url := GetRemoteManifestURL()
	if url == "" {
		if hasOverride {
			applyEmbeddedVersion()
		}
		return base
	}

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		if hasOverride {
			applyEmbeddedVersion()
		}
		return base
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if hasOverride {
			applyEmbeddedVersion()
		}
		return base
	}

	var remote Manifest
	if err := json.NewDecoder(resp.Body).Decode(&remote); err != nil || len(remote.Components) == 0 {
		if hasOverride {
			applyEmbeddedVersion()
		}
		return base
	}
	enforceAceSLSComponent(&remote, embedded)
	enforceCloudRedirectComponent(&remote, embedded)
	if !hasOverride {
		return &remote
	}
	if remote.LatestSTMVersion != "" {
		base.LatestSTMVersion = remote.LatestSTMVersion
	} else {
		applyEmbeddedVersion()
	}
	return base
}

func GetSTMDir() string {
	return filepath.Join(paths.DataHome(), "stm")
}

func GetSnapshotDir() string {
	return filepath.Join(GetSTMDir(), "snapshots")
}

func GetStateFilePath() string {
	return filepath.Join(GetSTMDir(), "state.json")
}

func LoadState() (*State, error) {
	path := GetStateFilePath()
	data, err := os.ReadFile(path)
	if err != nil {
		return &State{ActiveArch: "unmanaged"}, nil
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return &State{ActiveArch: "unmanaged"}, nil
	}
	return &s, nil
}

// UpdateState atomically reads, mutates, and persists state.json under an exclusive lock.
func UpdateState(mutate func(*State)) error {
	statePath := GetStateFilePath()
	return filelock.WithLock(statePath, func() error {
		state, err := LoadState()
		if err != nil || state == nil {
			state = &State{ActiveArch: "unmanaged"}
		}
		if mutate != nil {
			mutate(state)
		}
		return saveStateUnlocked(statePath, state)
	})
}

func SaveState(s *State) error {
	statePath := GetStateFilePath()
	return filelock.WithLock(statePath, func() error {
		return saveStateUnlocked(statePath, s)
	})
}

func saveStateUnlocked(statePath string, s *State) error {
	dir := filepath.Dir(statePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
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
	return os.Rename(tmpPath, statePath)
}

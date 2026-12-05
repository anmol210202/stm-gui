package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"stm/internal/config"
)

// HubcapAccountStats is the free /user/stats response.
type HubcapAccountStats struct {
	UserID          string `json:"user_id"`
	Username        string `json:"username"`
	DailyUsage      int    `json:"daily_usage"`
	DailyLimit      int    `json:"daily_limit"`
	RoleDailyLimit  int    `json:"role_daily_limit"`
	CustomAPILimit  int    `json:"custom_api_limit"`
	UsingCustom     bool   `json:"using_custom_api_limit"`
	KeyExpiresAt    string `json:"api_key_expires_at"`
	CanMakeRequests bool   `json:"can_make_requests"`
}

// HubcapHealth is the free /health response.
type HubcapHealth struct {
	Status     string         `json:"status"`
	APIVersion string         `json:"api_version"`
	Components map[string]any `json:"components"`
}

// HubcapAppStatus is the free /status/{appid} response.
type HubcapAppStatus struct {
	AppID              string  `json:"app_id"`
	GameName           string  `json:"game_name"`
	Status             string  `json:"status"`
	ManifestFileExists bool    `json:"manifest_file_exists"`
	FileSize           int64   `json:"file_size"`
	FileModified       string  `json:"file_modified"`
	FileAgeDays        float64 `json:"file_age_days"`
	NeedsUpdate        bool    `json:"needs_update"`
	UpdateReason       string  `json:"update_reason"`
}

// HubcapDepotManifest describes one manifest inside a Hubcap ZIP.
type HubcapDepotManifest struct {
	DepotID    string `json:"depot_id"`
	ManifestID string `json:"manifest_id"`
	Filename   string `json:"filename"`
}

// HubcapManifestContents is the free /manifest/{appid}/contents response.
type HubcapManifestContents struct {
	AppID         string                `json:"app_id"`
	ZipExists     bool                  `json:"zip_exists"`
	ManifestCount int                   `json:"manifest_count"`
	Manifests     []HubcapDepotManifest `json:"manifests"`
	FileSize      int64                 `json:"file_size"`
	LastModified  string                `json:"last_modified"`
}

// HubcapQuota reports one generation quota bucket.
type HubcapQuota struct {
	Usage     int `json:"usage"`
	Limit     int `json:"limit"`
	Remaining int `json:"remaining"`
}

// HubcapGenerationUsage is the free /generate/usage response.
type HubcapGenerationUsage struct {
	Single            HubcapQuota `json:"single"`
	Bundle            HubcapQuota `json:"bundle"`
	Workshop          HubcapQuota `json:"workshop"`
	SteamServiceReady bool        `json:"steam_service_ready"`
}

// HubcapLibraryGame is one result from /library or /search.
type HubcapLibraryGame struct {
	GameID            string `json:"game_id"`
	GameName          string `json:"game_name"`
	ManifestAvailable bool   `json:"manifest_available"`
	ManifestUpdated   string `json:"manifest_updated"`
	ManifestSize      int64  `json:"manifest_size"`
	AppType           string `json:"app_type"`
}

type hubcapAPIResponse struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Status  string `json:"status"`
}

type hubcapAPICacheEntry struct {
	expires time.Time
	data    []byte
}

var (
	hubcapAPICacheMu sync.Mutex
	hubcapAPICache   = map[string]hubcapAPICacheEntry{}
)

// HubcapHealth checks the free API health endpoint.
func FetchHubcapHealth() (*HubcapHealth, error) {
	var out HubcapHealth
	if err := hubcapAPIGetJSON("/health", 60*time.Second, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// HubcapAccountStats reads the free account quota/key-expiry endpoint.
func FetchHubcapAccountStats() (*HubcapAccountStats, error) {
	var out HubcapAccountStats
	if err := hubcapAPIGetJSON("/user/stats", 60*time.Second, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// HubcapAppStatus checks manifest availability without downloading it.
func FetchHubcapAppStatus(appID int) (*HubcapAppStatus, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	var out HubcapAppStatus
	if err := hubcapAPIGetJSON(fmt.Sprintf("/status/%d", appID), 10*time.Minute, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// HubcapManifestContents lists a ZIP's depots without downloading it.
func FetchHubcapManifestContents(appID int) (*HubcapManifestContents, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	var out HubcapManifestContents
	if err := hubcapAPIGetJSON(fmt.Sprintf("/manifest/%d/contents", appID), 10*time.Minute, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// HubcapDepotKeyIDs lists depot IDs that have keys on Hubcap. The endpoint
// returns IDs only; it never returns key values.
func FetchHubcapDepotKeyIDs() (map[int]bool, error) {
	var out struct {
		DepotIDs []string `json:"depot_ids"`
	}
	if err := hubcapAPIGetJSON("/depot-keys", 24*time.Hour, &out); err != nil {
		return nil, err
	}
	ids := make(map[int]bool, len(out.DepotIDs))
	for _, text := range out.DepotIDs {
		id, err := strconv.Atoi(text)
		if err == nil && id > 0 {
			ids[id] = true
		}
	}
	return ids, nil
}

// HubcapGenerationUsage reports the separate single/bundle/workshop quotas.
func FetchHubcapGenerationUsage() (*HubcapGenerationUsage, error) {
	var out HubcapGenerationUsage
	if err := hubcapAPIGetJSON("/generate/usage", 60*time.Second, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// HubcapLibrarySearch searches the free Hubcap library.
func SearchHubcapLibrary(query string, limit int) ([]HubcapLibraryGame, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out struct {
		Games []HubcapLibraryGame `json:"games"`
	}
	endpoint := fmt.Sprintf("/library?limit=%d&search=%s", limit, url.QueryEscape(query))
	if err := hubcapAPIGetJSON(endpoint, 15*time.Minute, &out); err != nil {
		return nil, err
	}
	return out.Games, nil
}

// HubcapLibraryApps returns Hubcap library rows for up to 5000 AppIDs.
func FetchHubcapLibraryApps(appIDs []int) ([]HubcapLibraryGame, error) {
	if len(appIDs) == 0 {
		return nil, nil
	}
	if len(appIDs) > 5000 {
		appIDs = appIDs[:5000]
	}
	var games []HubcapLibraryGame
	for start := 0; start < len(appIDs); start += 100 {
		end := start + 100
		if end > len(appIDs) {
			end = len(appIDs)
		}
		chunk := appIDs[start:end]
		payload, err := json.Marshal(map[string]any{"app_ids": chunk, "limit": len(chunk)})
		if err != nil {
			return nil, err
		}
		var out struct {
			Games []HubcapLibraryGame `json:"games"`
		}
		if err := hubcapAPIPostJSON("/library", payload, 15*time.Minute, &out); err != nil {
			return nil, err
		}
		games = append(games, out.Games...)
	}
	return games, nil
}

func hubcapAPIGetJSON(endpoint string, ttl time.Duration, out any) error {
	key := config.GetHubcapKey()
	if key == "" {
		return fmt.Errorf("Hubcap API key is not configured")
	}
	cacheKey := hubcapKeyHash(key) + ":" + endpoint
	if data, ok := hubcapAPICacheGet(cacheKey); ok {
		return json.Unmarshal(data, out)
	}
	resp, err := hubcapGet(HubcapBaseURL+endpoint, key)
	if err != nil {
		return err
	}
	body, err := readHubcapBody(resp, 4<<20)
	if err != nil {
		return err
	}
	if err := hubcapAPIStatusError(resp.StatusCode, body); err != nil {
		return err
	}
	if len(body) == 0 {
		return fmt.Errorf("Hubcap returned an empty response")
	}
	hubcapAPICachePut(cacheKey, ttl, body)
	return json.Unmarshal(body, out)
}

func hubcapAPIPostJSON(endpoint string, payload []byte, ttl time.Duration, out any) error {
	key := config.GetHubcapKey()
	if key == "" {
		return fmt.Errorf("Hubcap API key is not configured")
	}
	cacheKey := hubcapKeyHash(key) + ":POST:" + endpoint + ":" + string(payload)
	if data, ok := hubcapAPICacheGet(cacheKey); ok {
		return json.Unmarshal(data, out)
	}
	req, err := http.NewRequest(http.MethodPost, HubcapBaseURL+endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "stm/3.7 (Linux; x86_64)")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	body, err := readHubcapBody(resp, 8<<20)
	if err != nil {
		return err
	}
	if err := hubcapAPIStatusError(resp.StatusCode, body); err != nil {
		return err
	}
	hubcapAPICachePut(cacheKey, ttl, body)
	return json.Unmarshal(body, out)
}

func hubcapAPIStatusError(status int, body []byte) error {
	var payload hubcapAPIResponse
	_ = json.Unmarshal(body, &payload)
	message := payload.Error
	if message == "" {
		message = fmt.Sprintf("Hubcap returned HTTP %d", status)
	}
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("invalid or unauthorized Hubcap API key")
	case http.StatusNotFound:
		return fmt.Errorf("not found")
	case http.StatusTooManyRequests:
		return fmt.Errorf("Hubcap API rate limit reached")
	default:
		return fmt.Errorf("%s", message)
	}
}

func hubcapAPICacheGet(key string) ([]byte, bool) {
	hubcapAPICacheMu.Lock()
	defer hubcapAPICacheMu.Unlock()
	entry, ok := hubcapAPICache[key]
	if !ok || time.Now().After(entry.expires) {
		delete(hubcapAPICache, key)
		return nil, false
	}
	return entry.data, true
}

// InvalidateHubcapAccountStatsCache forces the next quota check to use fresh
// server-side usage after a counted download.
func InvalidateHubcapAccountStatsCache() {
	key := config.GetHubcapKey()
	if key == "" {
		return
	}
	cacheKey := hubcapKeyHash(key) + ":/user/stats"
	hubcapAPICacheMu.Lock()
	delete(hubcapAPICache, cacheKey)
	hubcapAPICacheMu.Unlock()
}

func hubcapAPICachePut(key string, ttl time.Duration, data []byte) {
	copied := append([]byte(nil), data...)
	hubcapAPICacheMu.Lock()
	hubcapAPICache[key] = hubcapAPICacheEntry{expires: time.Now().Add(ttl), data: copied}
	hubcapAPICacheMu.Unlock()
}

// FetchHubcapLua downloads only Hubcap's Lua metadata. baseOnly uses the
// base-game variant and excludes DLC sections. Both count toward daily usage.
func FetchHubcapLua(appID int, baseOnly bool, ignoreBudget bool) (*LuaToolsManifest, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	key := config.GetHubcapKey()
	if key == "" {
		return nil, fmt.Errorf("Hubcap API key is not configured")
	}
	if !ignoreBudget && !allowRefresh(providerHubcap) {
		return nil, fmt.Errorf("Hubcap refresh budget exhausted for today")
	}
	path := fmt.Sprintf("/lua/%d", appID)
	if baseOnly {
		path = fmt.Sprintf("/lua/basegame/%d", appID)
	}
	resp, err := hubcapGet(HubcapBaseURL+path, key)
	if err != nil {
		return nil, err
	}
	body, err := readHubcapBody(resp, 4<<20)
	if err != nil {
		return nil, err
	}
	if err := hubcapAPIStatusError(resp.StatusCode, body); err != nil {
		return nil, err
	}
	manifest := parseLuaToolsManifest(appID, string(body))
	if len(manifest.DepotKeys) == 0 && len(manifest.ManifestIDs) == 0 && len(manifest.ExtraAppIDs) == 0 {
		return nil, fmt.Errorf("Hubcap returned no depot metadata")
	}
	InvalidateHubcapAccountStatsCache()
	return manifest, nil
}

// FetchHubcapGeneratedManifest generates a single depot manifest through
// Hubcap's separate generation quota.
func FetchHubcapGeneratedManifest(depotID int, manifestID string) ([]byte, error) {
	if depotID <= 0 || strings.TrimSpace(manifestID) == "" {
		return nil, fmt.Errorf("depot ID and manifest ID are required")
	}
	key := config.GetHubcapKey()
	if key == "" {
		return nil, fmt.Errorf("Hubcap API key is not configured")
	}
	endpoint := fmt.Sprintf("%s/generate/manifest?depot_id=%d&manifest_id=%s", HubcapBaseURL, depotID, url.QueryEscape(strings.TrimSpace(manifestID)))
	resp, err := hubcapGet(endpoint, key)
	if err != nil {
		return nil, err
	}
	body, err := readHubcapBody(resp, 64<<20)
	if err != nil {
		return nil, err
	}
	if err := hubcapAPIStatusError(resp.StatusCode, body); err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("Hubcap returned an empty manifest")
	}
	return body, nil
}

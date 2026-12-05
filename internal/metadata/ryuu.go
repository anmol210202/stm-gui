package metadata

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"stm/internal/config"
)

const ryuuCacheTTL = 24 * time.Hour

var ryuuBaseURL = "https://generator.ryuu.lol"

// FetchRyuuManifest downloads and parses Ryuu's Lua metadata for an AppID.
func FetchRyuuManifest(appID int) (*LuaToolsManifest, error) {
	return fetchRyuuManifest(appID, false)
}

// FetchRyuuManifestIgnoringBudget refreshes Ryuu metadata without consuming the
// local daily budget.
func FetchRyuuManifestIgnoringBudget(appID int) (*LuaToolsManifest, error) {
	return fetchRyuuManifest(appID, true)
}

func fetchRyuuManifest(appID int, ignoreBudget bool) (*LuaToolsManifest, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid app ID: %d", appID)
	}
	if data, ok := cachedRyuuManifest(appID); ok {
		return parseLuaToolsManifest(appID, string(data)), nil
	}

	staleData, staleAt, hasStale := readRyuuManifestCache(appID)
	useStale := func(reason string) (*LuaToolsManifest, error) {
		if !hasStale {
			return nil, fmt.Errorf("%s", reason)
		}
		manifest := parseLuaToolsManifest(appID, string(staleData))
		manifest.Stale = true
		manifest.Warning = fmt.Sprintf("%s; using stale Ryuu cache from %s", reason, formatCacheAge(staleAt))
		return manifest, nil
	}

	key := strings.TrimSpace(config.GetRyuuKey())
	if key == "" {
		return useStale("Ryuu auth key is not configured")
	}
	if !ignoreBudget && !allowRefresh(providerRyuu) {
		return useStale("Ryuu refresh budget exhausted for today")
	}

	endpoint := fmt.Sprintf("%s/api/download/%d?file_type=lua", ryuuBaseURL, appID)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return useStale(err.Error())
	}
	req.Header.Set("X-Auth-Key", key)
	req.Header.Set("User-Agent", "stm/3.7 (Linux; x86_64)")

	resp, err := httpClient.Do(req)
	if err != nil {
		reason := strings.ReplaceAll(err.Error(), key, "<redacted>")
		return useStale(fmt.Sprintf("Ryuu request failed: %s", reason))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return useStale(fmt.Sprintf("failed reading Ryuu response: %v", err))
	}

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return useStale("invalid or unauthorized Ryuu auth key")
	case http.StatusNotFound:
		return useStale(fmt.Sprintf("game %d not found on Ryuu", appID))
	case http.StatusTooManyRequests:
		return useStale("Ryuu daily download limit reached")
	default:
		return useStale(fmt.Sprintf("Ryuu download returned HTTP %d", resp.StatusCode))
	}
	if len(body) == 0 {
		return useStale("Ryuu returned an empty response")
	}

	manifest := parseLuaToolsManifest(appID, string(body))
	if len(manifest.DepotKeys) == 0 && len(manifest.ManifestIDs) == 0 && len(manifest.ExtraAppIDs) == 0 {
		return useStale("Ryuu returned no depot metadata")
	}
	saveRyuuManifestCache(appID, body)
	return manifest, nil
}

func ryuuManifestCachePath(appID int) string {
	return filepath.Join(cacheRoot(), "ryuu", strconv.Itoa(appID)+".lua")
}

func saveRyuuManifestCache(appID int, data []byte) {
	path := ryuuManifestCachePath(appID)
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	_ = os.WriteFile(path, data, 0644)
}

func readRyuuManifestCache(appID int) ([]byte, time.Time, bool) {
	if os.Getenv("STM_RYUU_NO_CACHE") != "" {
		return nil, time.Time{}, false
	}
	path := ryuuManifestCachePath(appID)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return nil, time.Time{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, time.Time{}, false
	}
	return data, info.ModTime(), true
}

func cachedRyuuManifest(appID int) ([]byte, bool) {
	data, fetchedAt, ok := readRyuuManifestCache(appID)
	if !ok {
		return nil, false
	}
	age := time.Since(fetchedAt)
	if age < 0 || age >= ryuuCacheTTL {
		return nil, false
	}
	return data, true
}

package metadata

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"stm/internal/paths"
)

func cacheRoot() string {
	return filepath.Join(paths.StateHome(), "stm", "cache")
}

func hubcapManifestCacheDir() string {
	return filepath.Join(cacheRoot(), "hubcap")
}

func luaToolsManifestCacheDir() string {
	return filepath.Join(cacheRoot(), "luatools")
}

func ryuuManifestCacheDir() string {
	return filepath.Join(cacheRoot(), "ryuu")
}

type CacheStatus struct {
	Fresh int
	Stale int
}

type MetadataStatus struct {
	Hubcap           CacheStatus
	LuaTools         CacheStatus
	Ryuu             CacheStatus
	HubcapRequests   int
	LuaToolsRequests int
	RyuuRequests     int
}

// MetadataStatusSnapshot reports cache freshness and today's revalidation counts without fetching anything.
func MetadataStatusSnapshot() MetadataStatus {
	counts := RefreshBudgetCounts()
	return MetadataStatus{
		Hubcap:           cacheStatusForDir(hubcapManifestCacheDir(), true),
		LuaTools:         cacheStatusForDir(luaToolsManifestCacheDir(), false),
		Ryuu:             cacheStatusForDir(ryuuManifestCacheDir(), false),
		HubcapRequests:   counts[providerHubcap],
		LuaToolsRequests: counts[providerLuaTools],
		RyuuRequests:     counts[providerRyuu],
	}
}

func cacheStatusForDir(dir string, hubcap bool) CacheStatus {
	status := CacheStatus{}
	ttl := luaToolsCacheTTL
	if hubcap {
		ttl = hubcapCacheTTL
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return status
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fetchedAt, ok := cacheEntryTime(filepath.Join(dir, entry.Name()), hubcap)
		if !ok {
			status.Stale++
			continue
		}
		age := time.Since(fetchedAt)
		if age >= 0 && age <= ttl {
			status.Fresh++
		} else {
			status.Stale++
		}
	}
	return status
}

func cacheEntryTime(path string, hubcap bool) (time.Time, bool) {
	if !hubcap {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Size() == 0 {
			return time.Time{}, false
		}
		return info.ModTime(), true
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}, false
	}
	var entry hubcapCacheEntry
	if err := json.Unmarshal(data, &entry); err != nil || entry.FetchedAt <= 0 {
		return time.Time{}, false
	}
	return time.Unix(entry.FetchedAt, 0), true
}

func formatCacheAge(fetchedAt time.Time) string {
	if fetchedAt.IsZero() {
		return "an unknown time"
	}
	age := time.Since(fetchedAt)
	if age < 0 {
		return "a future timestamp"
	}
	if age < 2*time.Minute {
		return "just now"
	}
	if age < time.Hour {
		return fmt.Sprintf("%d minute(s) ago", int(age.Minutes()))
	}
	if age < 48*time.Hour {
		return fmt.Sprintf("%.1f hours ago", age.Hours())
	}
	return fmt.Sprintf("%d days ago", int(age.Hours()/24))
}

package metadata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"stm/internal/paths"
)

const depotCacheTTL = 24 * time.Hour

// DepotMetadata describes where an app's depot table came from.
type DepotMetadata struct {
	AppID     int
	Depots    []AppDepot
	Source    string
	FetchedAt time.Time
}

type depotCacheFile struct {
	AppID     int        `json:"app_id"`
	Source    string     `json:"source"`
	FetchedAt string     `json:"fetched_at"`
	Depots    []AppDepot `json:"depots"`
}

// DepotMetadataEnabled reports whether remote depot metadata refreshes are allowed.
func DepotMetadataEnabled() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv("STM_DEPOT_METADATA")))
	return value != "off" && value != "0" && value != "false"
}

func depotCachePath(appID int) string {
	return filepath.Join(paths.StateHome(), "stm", "appinfo", strconv.Itoa(appID)+".json")
}

func loadDepotCache(appID int) *depotCacheFile {
	data, err := os.ReadFile(depotCachePath(appID))
	if err != nil {
		return nil
	}
	var cache depotCacheFile
	if err := json.Unmarshal(data, &cache); err != nil || cache.AppID != appID || len(cache.Depots) == 0 {
		return nil
	}
	return &cache
}

func saveDepotCache(appID int, source string, depots []AppDepot) error {
	if appID <= 0 || len(depots) == 0 {
		return nil
	}
	path := depotCachePath(appID)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	cache := depotCacheFile{
		AppID:     appID,
		Source:    source,
		FetchedAt: time.Now().Format(time.RFC3339),
		Depots:    depots,
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "appinfo-*.tmp")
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

func cacheFetchedAt(cache *depotCacheFile) time.Time {
	if cache == nil {
		return time.Time{}
	}
	fetched, err := time.Parse(time.RFC3339, cache.FetchedAt)
	if err != nil {
		return time.Time{}
	}
	return fetched
}

// DepotMetadataStale reports whether a cached depot table is older than its TTL.
func DepotMetadataStale(meta DepotMetadata) bool {
	if meta.Source != "cache" {
		return false
	}
	return meta.FetchedAt.IsZero() || time.Since(meta.FetchedAt) > depotCacheTTL
}

// ResolveAppDepotsMeta returns local appinfo data, then a cached remote copy.
// It never performs network I/O.
func ResolveAppDepotsMeta(appID int) DepotMetadata {
	if appID <= 0 {
		return DepotMetadata{Source: "missing"}
	}
	if depots := resolveLocalAppDepots(appID); len(depots) > 0 {
		return DepotMetadata{AppID: appID, Depots: depots, Source: "local"}
	}
	if cache := loadDepotCache(appID); cache != nil {
		return DepotMetadata{
			AppID:     appID,
			Depots:    cache.Depots,
			Source:    "cache",
			FetchedAt: cacheFetchedAt(cache),
		}
	}
	return DepotMetadata{AppID: appID, Source: "missing"}
}

// ResolveAppDepots returns the best available depot table without network I/O.
func ResolveAppDepots(appID int) []AppDepot {
	return ResolveAppDepotsMeta(appID).Depots
}

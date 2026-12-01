package metadata

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"stm/internal/luafile"
	"stm/internal/paths"
)

type luaDepotCache struct {
	AppID  int        `json:"app_id"`
	Source string     `json:"source"`
	Depots []AppDepot `json:"depots"`
}

func luaDepotCachePath(appID int) string {
	return filepath.Join(paths.StateHome(), "stm", "depots", strconv.Itoa(appID)+".json")
}

func loadLuaDepotCache(appID int) []AppDepot {
	data, err := os.ReadFile(luaDepotCachePath(appID))
	if err != nil {
		return nil
	}
	var cache luaDepotCache
	if err := json.Unmarshal(data, &cache); err != nil || cache.AppID != appID || len(cache.Depots) == 0 {
		return nil
	}
	return cache.Depots
}

func saveLuaDepotCache(appID int, source string, depots []AppDepot) error {
	if appID <= 0 || len(depots) == 0 {
		return nil
	}
	path := luaDepotCachePath(appID)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(luaDepotCache{AppID: appID, Source: source, Depots: depots}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "depots-*.tmp")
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

func luaDepots(file *luafile.File) []AppDepot {
	if file == nil || file.AppID <= 0 || len(file.Depots) == 0 {
		return nil
	}
	depots := make([]AppDepot, 0, len(file.Depots))
	for _, depot := range file.Depots {
		if depot.ID <= 0 || depot.ID == file.AppID {
			continue
		}
		depots = append(depots, AppDepot{
			ID:       depot.ID,
			Role:     depot.Role,
			Size:     depot.Size,
			OSList:   depot.OSList,
			DLCAppID: depot.DLCAppID,
		})
	}
	return depots
}

// SaveLuaDepotCatalog persists depot metadata parsed from an imported Lua file.
func SaveLuaDepotCatalog(file *luafile.File) error {
	depots := luaDepots(file)
	if len(depots) == 0 {
		return nil
	}
	return saveLuaDepotCache(file.AppID, "lua-import", depots)
}

// ResolveLuaDepots returns a cached Lua-derived depot catalog, falling back to
// the cached lua.tools script for the app.
func ResolveLuaDepots(appID int) []AppDepot {
	if appID <= 0 {
		return nil
	}
	if depots := loadLuaDepotCache(appID); len(depots) > 0 {
		return depots
	}
	path := filepath.Join(cacheRoot(), "luatools", strconv.Itoa(appID)+".lua")
	if data, err := os.ReadFile(path); err == nil {
		if file, err := luafile.ParseBytes(path, data); err == nil {
			if depots := luaDepots(file); len(depots) > 0 {
				if err := saveLuaDepotCache(appID, "luatools-cache", depots); err == nil {
					return depots
				}
				return depots
			}
		}
	}
	if file := cachedHubcapLua(appID); file != nil {
		depots := luaDepots(file)
		if len(depots) > 0 {
			_ = saveLuaDepotCache(appID, "hubcap-cache", depots)
			return depots
		}
	}
	return nil
}

func cachedHubcapLua(appID int) *luafile.File {
	pattern := filepath.Join(cacheRoot(), "hubcap", strconv.Itoa(appID)+"-*.json")
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var entry hubcapCacheEntry
		if err := json.Unmarshal(data, &entry); err != nil || len(entry.Archive) == 0 {
			continue
		}
		reader, err := zip.NewReader(bytes.NewReader(entry.Archive), int64(len(entry.Archive)))
		if err != nil {
			continue
		}
		for _, file := range reader.File {
			if !strings.HasSuffix(strings.ToLower(file.Name), ".lua") {
				continue
			}
			rc, err := file.Open()
			if err != nil {
				continue
			}
			content, readErr := io.ReadAll(io.LimitReader(rc, 8<<20))
			_ = rc.Close()
			if readErr != nil {
				continue
			}
			parsed, err := luafile.ParseBytes(file.Name, content)
			if err == nil {
				return parsed
			}
		}
	}
	return nil
}

// ResolveDepotCatalog prefers local appinfo and falls back to Lua-derived data.
func ResolveDepotCatalog(appID int) []AppDepot {
	if depots := ResolveAppDepots(appID); len(depots) > 0 {
		return depots
	}
	return ResolveLuaDepots(appID)
}

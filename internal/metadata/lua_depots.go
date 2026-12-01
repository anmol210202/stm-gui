package metadata

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"stm/internal/luafile"
	"stm/internal/paths"
)

const luaDepotCacheVersion = 2

type luaDepotCache struct {
	Version       int        `json:"version"`
	AppID         int        `json:"app_id"`
	Source        string     `json:"source"`
	SourcePath    string     `json:"source_path,omitempty"`
	SourceSize    int64      `json:"source_size,omitempty"`
	SourceModTime int64      `json:"source_mod_time,omitempty"`
	Depots        []AppDepot `json:"depots"`
}

func luaDepotCachePath(appID int) string {
	return filepath.Join(paths.StateHome(), "stm", "depots", strconv.Itoa(appID)+".json")
}

func loadLuaDepotCache(appID int) *luaDepotCache {
	data, err := os.ReadFile(luaDepotCachePath(appID))
	if err != nil {
		return nil
	}
	var cache luaDepotCache
	if err := json.Unmarshal(data, &cache); err != nil ||
		cache.AppID != appID ||
		len(cache.Depots) == 0 {
		return nil
	}
	if cache.Source != "lua-import" && cache.Version != luaDepotCacheVersion {
		return nil
	}
	return &cache
}

func (c *luaDepotCache) matches(source luaDepotSource, info os.FileInfo) bool {
	return c.Source == source.kind &&
		c.SourcePath == source.path &&
		c.SourceSize == info.Size() &&
		c.SourceModTime == info.ModTime().UnixNano()
}

func saveLuaDepotCache(appID int, source, sourcePath string, depots []AppDepot) error {
	if appID <= 0 || len(depots) == 0 {
		return nil
	}
	path := luaDepotCachePath(appID)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	cache := luaDepotCache{Version: luaDepotCacheVersion, AppID: appID, Source: source, SourcePath: sourcePath, Depots: depots}
	if sourcePath != "" {
		if info, err := os.Stat(sourcePath); err == nil && !info.IsDir() {
			cache.SourceSize = info.Size()
			cache.SourceModTime = info.ModTime().UnixNano()
		}
	}
	data, err := json.MarshalIndent(cache, "", "  ")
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
	blacklisted := make(map[int]bool, len(file.BlacklistedDepots))
	for _, id := range file.BlacklistedDepots {
		blacklisted[id] = true
	}
	depots := make([]AppDepot, 0, len(file.Depots))
	for _, depot := range file.Depots {
		if depot.ID <= 0 || depot.ID == file.AppID {
			continue
		}
		depots = append(depots, AppDepot{
			ID:          depot.ID,
			Role:        depot.Role,
			Size:        depot.Size,
			OSList:      depot.OSList,
			DLCAppID:    depot.DLCAppID,
			Shared:      depot.Role == "shared",
			Blacklisted: blacklisted[depot.ID],
		})
	}
	seen := make(map[int]bool, len(depots))
	for _, depot := range depots {
		seen[depot.ID] = true
	}
	for id := range blacklisted {
		if id <= 0 || id == file.AppID || seen[id] {
			continue
		}
		depots = append(depots, AppDepot{ID: id, Role: "unknown", Blacklisted: true})
	}
	sort.Slice(depots, func(i, j int) bool { return depots[i].ID < depots[j].ID })
	return depots
}

// RemoveLuaDepotCatalog deletes the cached depot catalog for an app.
func RemoveLuaDepotCatalog(appID int) error {
	if appID <= 0 {
		return nil
	}
	err := os.Remove(luaDepotCachePath(appID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// SaveLuaDepotCatalog persists depot metadata parsed from an imported Lua file.
func SaveLuaDepotCatalog(file *luafile.File) error {
	depots := luaDepots(file)
	if len(depots) == 0 {
		return nil
	}
	return saveLuaDepotCache(file.AppID, "lua-import", file.SourcePath, depots)
}

type luaDepotSource struct {
	kind string
	path string
}

func luaDepotSources(appID int) []luaDepotSource {
	sources := make([]luaDepotSource, 0, 2)
	if path := filepath.Join(cacheRoot(), "luatools", strconv.Itoa(appID)+".lua"); regularFile(path) {
		sources = append(sources, luaDepotSource{kind: "luatools-cache", path: path})
	}
	if paths := hubcapCachePaths(appID); len(paths) > 0 {
		sources = append(sources, luaDepotSource{kind: "hubcap-cache", path: paths[0]})
	}
	return sources
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// ResolveLuaDepots returns a cached Lua-derived depot catalog, refreshing it
// when the underlying local Lua or Hubcap source changes.
func ResolveLuaDepots(appID int) []AppDepot {
	if appID <= 0 {
		return nil
	}
	cache := loadLuaDepotCache(appID)
	if cache != nil && cache.Source == "lua-import" {
		return cache.Depots
	}
	sources := luaDepotSources(appID)
	if cache != nil && len(sources) > 0 {
		if info, err := os.Stat(sources[0].path); err == nil && cache.matches(sources[0], info) {
			return cache.Depots
		}
	}
	for _, source := range sources {
		file := luaFileForSource(source)
		if file == nil {
			continue
		}
		depots := luaDepots(file)
		if len(depots) == 0 {
			continue
		}
		_ = saveLuaDepotCache(appID, source.kind, source.path, depots)
		return depots
	}
	return nil
}

func luaFileForSource(source luaDepotSource) *luafile.File {
	switch source.kind {
	case "luatools-cache":
		data, err := os.ReadFile(source.path)
		if err != nil {
			return nil
		}
		file, err := luafile.ParseBytes(source.path, data)
		if err != nil {
			return nil
		}
		return file
	case "hubcap-cache":
		return hubcapLuaFromPath(source.path)
	default:
		return nil
	}
}

func hubcapCachePaths(appID int) []string {
	pattern := filepath.Join(cacheRoot(), "hubcap", strconv.Itoa(appID)+"-*.json")
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	type candidate struct {
		path    string
		modTime int64
	}
	candidates := make([]candidate, 0, len(paths))
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			continue
		}
		candidates = append(candidates, candidate{path: path, modTime: info.ModTime().UnixNano()})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].modTime == candidates[j].modTime {
			return candidates[i].path < candidates[j].path
		}
		return candidates[i].modTime > candidates[j].modTime
	})
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		result = append(result, candidate.path)
	}
	return result
}

func hubcapLuaFromPath(path string) *luafile.File {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var entry hubcapCacheEntry
	if err := json.Unmarshal(data, &entry); err != nil || len(entry.Archive) == 0 {
		return nil
	}
	reader, err := zip.NewReader(bytes.NewReader(entry.Archive), int64(len(entry.Archive)))
	if err != nil {
		return nil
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
	return nil
}

// ResolveDepotCatalog merges local appinfo with Lua-derived data. Appinfo
// supplies branch and language details; Lua supplies the pinned size and any
// DLC or shared-depot roles missing from appinfo.
func ResolveDepotCatalog(appID int) []AppDepot {
	return mergeDepotCatalogs(ResolveAppDepots(appID), ResolveLuaDepots(appID))
}

func mergeDepotCatalogs(appinfo, lua []AppDepot) []AppDepot {
	if len(appinfo) == 0 {
		return lua
	}
	if len(lua) == 0 {
		return appinfo
	}
	luaByID := make(map[int]AppDepot, len(lua))
	for _, depot := range lua {
		luaByID[depot.ID] = depot
	}
	merged := make([]AppDepot, 0, len(appinfo)+len(lua))
	seen := make(map[int]bool, len(appinfo)+len(lua))
	for _, depot := range appinfo {
		seen[depot.ID] = true
		if luaDepot, ok := luaByID[depot.ID]; ok {
			depot = mergeDepot(depot, luaDepot)
		}
		merged = append(merged, depot)
	}
	for _, depot := range lua {
		if seen[depot.ID] {
			continue
		}
		seen[depot.ID] = true
		merged = append(merged, depot)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].ID < merged[j].ID })
	return merged
}

func mergeDepot(appinfo, lua AppDepot) AppDepot {
	merged := appinfo
	if merged.Role == "" || merged.Role == "base" || merged.Role == "unknown" {
		if lua.Role != "" && lua.Role != "unknown" {
			merged.Role = lua.Role
		}
	}
	if merged.DLCAppID <= 0 {
		merged.DLCAppID = lua.DLCAppID
	}
	if merged.DLCAppID > 0 && merged.Role == "base" {
		merged.Role = "dlc"
	}
	if merged.Shared || lua.Shared {
		merged.Shared = true
		if merged.Role == "base" {
			merged.Role = "shared"
		}
	}
	if lua.Blacklisted {
		merged.Blacklisted = true
	}
	merged.OSList = mergeStringLists(merged.OSList, lua.OSList)
	if lua.Size > 0 {
		merged.Size = lua.Size
	}
	return merged
}

func mergeStringLists(primary, secondary []string) []string {
	if len(secondary) == 0 {
		return primary
	}
	seen := make(map[string]bool, len(primary)+len(secondary))
	merged := make([]string, 0, len(primary)+len(secondary))
	for _, list := range [][]string{primary, secondary} {
		for _, value := range list {
			if value == "" || seen[value] {
				continue
			}
			seen[value] = true
			merged = append(merged, value)
		}
	}
	return merged
}

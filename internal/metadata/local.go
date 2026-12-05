package metadata

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"stm/internal/config"
)

// LocalProviderMetadata is the metadata already present in local provider
// caches. It never performs network requests.
type LocalProviderMetadata struct {
	Keys            map[int]string
	Manifests       map[int]string
	KeySources      map[int]string
	ManifestSources map[int]string
	KeyStale        map[int]bool
	ManifestStale   map[int]bool
	Warnings        []string
}

// LoadLocalProviderMetadata reads cached lua.tools and Hubcap metadata in the
// configured provider priority order. Config and keystore values are handled
// separately by callers so configured data always wins.
func LoadLocalProviderMetadata(appID int) LocalProviderMetadata {
	out := LocalProviderMetadata{
		Keys:            make(map[int]string),
		Manifests:       make(map[int]string),
		KeySources:      make(map[int]string),
		ManifestSources: make(map[int]string),
		KeyStale:        make(map[int]bool),
		ManifestStale:   make(map[int]bool),
	}
	if appID <= 0 {
		return out
	}

	add := func(keys, manifests map[int]string, source string, stale bool) {
		for id, value := range keys {
			if value == "" {
				continue
			}
			if _, exists := out.Keys[id]; !exists {
				out.Keys[id] = value
				out.KeySources[id] = source
				out.KeyStale[id] = stale
			}
		}
		for id, value := range manifests {
			if value == "" {
				continue
			}
			if _, exists := out.Manifests[id]; !exists {
				out.Manifests[id] = value
				out.ManifestSources[id] = source
				out.ManifestStale[id] = stale
			}
		}
	}

	providers := config.MetadataProviderOrder(config.GetMetadataPriority())
	seen := make(map[string]bool, len(providers))
	for _, provider := range providers {
		if provider == "" || seen[provider] {
			continue
		}
		seen[provider] = true
		switch provider {
		case config.MetadataPriorityHubcap:
			if pkg, ok := cachedHubcapPackage(appID); ok {
				add(pkg.DepotKeys, pkg.ManifestIDs, "hubcap cache", pkg.Stale)
				if pkg.Warning != "" {
					out.Warnings = append(out.Warnings, pkg.Warning)
				}
			}
		case config.MetadataPriorityLuaTools:
			data, fetchedAt, ok := readLuaToolsManifestCache(appID)
			if !ok {
				continue
			}
			manifest := parseLuaToolsManifest(appID, string(data))
			stale := time.Since(fetchedAt) >= luaToolsCacheTTL
			add(manifest.DepotKeys, manifest.ManifestIDs, "lua.tools cache", stale)
			if stale {
				out.Warnings = append(out.Warnings,
					fmt.Sprintf("using stale lua.tools cache from %s", formatCacheAge(fetchedAt)))
			}
		case config.MetadataPriorityRyuu:
			data, fetchedAt, ok := readRyuuManifestCache(appID)
			if !ok {
				continue
			}
			manifest := parseLuaToolsManifest(appID, string(data))
			stale := time.Since(fetchedAt) >= ryuuCacheTTL
			add(manifest.DepotKeys, manifest.ManifestIDs, "Ryuu cache", stale)
			if stale {
				out.Warnings = append(out.Warnings,
					fmt.Sprintf("using stale Ryuu cache from %s", formatCacheAge(fetchedAt)))
			}
		}
	}

	out.Warnings = dedupeStrings(out.Warnings)
	return out
}

func cachedHubcapPackage(appID int) (*HubcapPackage, bool) {
	for _, cachePath := range hubcapCachePaths(appID) {
		data, err := os.ReadFile(cachePath)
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
		pkg := newHubcapPackage(appID)
		found := false
		for _, file := range reader.File {
			if !strings.HasSuffix(strings.ToLower(path.Base(file.Name)), ".lua") {
				continue
			}
			luaData, err := readZipEntry(file, 4<<20)
			if err != nil {
				continue
			}
			parsed := parseLuaToolsManifest(appID, string(luaData))
			pkg.DepotKeys = parsed.DepotKeys
			pkg.ManifestIDs = parsed.ManifestIDs
			found = true
			break
		}
		if !found {
			continue
		}
		if entry.FetchedAt > 0 {
			age := time.Since(time.Unix(entry.FetchedAt, 0))
			if age > hubcapCacheTTL {
				pkg.Stale = true
				pkg.Warning = fmt.Sprintf("using stale Hubcap cache from %s", formatCacheAge(time.Unix(entry.FetchedAt, 0)))
			}
		}
		return pkg, true
	}
	return nil, false
}

func dedupeStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

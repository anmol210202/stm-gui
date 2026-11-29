package metadata

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func cacheRoot() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".local", "state", "stm", "cache")
}

func manifestCacheDirs() []string {
	root := cacheRoot()
	return []string{
		filepath.Join(root, "hubcap"),
		filepath.Join(root, "luatools"),
	}
}

func CachedManifestAppIDs() []int {
	seen := make(map[int]bool)
	for _, dir := range manifestCacheDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			base := strings.TrimSuffix(name, filepath.Ext(name))
			if idx := strings.IndexByte(base, '-'); idx > 0 {
				base = base[:idx]
			}
			appID, err := strconv.Atoi(base)
			if err == nil && appID > 0 {
				seen[appID] = true
			}
		}
	}

	ids := make([]int, 0, len(seen))
	for appID := range seen {
		ids = append(ids, appID)
	}
	sort.Ints(ids)
	return ids
}

func ClearManifestCaches() error {
	var failures []string
	for _, dir := range manifestCacheDirs() {
		if err := os.RemoveAll(dir); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("clearing metadata cache: %s", strings.Join(failures, "; "))
	}
	return nil
}

package metadata

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCachedManifestAppIDsAndClearManifestCaches(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dirs := manifestCacheDirs()
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}

	files := map[string]string{
		filepath.Join(dirs[0], "620-0123456789abcdef.json"): "{}",
		filepath.Join(dirs[0], "740-fedcba9876543210.json"): "{}",
		filepath.Join(dirs[1], "620.lua"):                   "addappid(620)",
		filepath.Join(dirs[1], "notes.txt"):                 "not a cache",
	}
	for path, data := range files {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}

	keysPath := filepath.Join(cacheRoot(), "keys.json")
	if err := os.WriteFile(keysPath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}

	ids := CachedManifestAppIDs()
	if len(ids) != 2 || ids[0] != 620 || ids[1] != 740 {
		t.Fatalf("unexpected cached AppIDs: %v", ids)
	}

	if err := ClearManifestCaches(); err != nil {
		t.Fatalf("ClearManifestCaches failed: %v", err)
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("expected cache dir %s to be removed, got %v", dir, err)
		}
	}
	if _, err := os.Stat(keysPath); err != nil {
		t.Fatalf("keys.json must be preserved: %v", err)
	}
}

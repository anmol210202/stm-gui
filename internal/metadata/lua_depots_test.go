package metadata

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveLuaDepotsFromToolsCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))

	key := strings.Repeat("a", 64)
	content := `-- 2050650 - Resident Evil 4
-- MAIN APP DEPOTS
addappid(2050651, 1, "` + key + `") -- (windows)
setManifestid(2050651, "1", 61570727500)
-- DLC's (with depot keys)
-- Resident Evil 4 - Separate Ways (AppID: 2109300)
addappid(2109300)
addappid(2050655, 1, "` + key + `")
setManifestid(2050655, "2", 10733473822)
-- SHARED DEPOTS
addappid(228989, 1, "` + key + `")
`
	cacheDir := filepath.Join(home, "state", "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "2050650.lua"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	depots := ResolveDepotCatalog(2050650)
	if len(depots) != 3 {
		t.Fatalf("expected 3 depots, got %+v", depots)
	}
	byID := make(map[int]AppDepot)
	for _, depot := range depots {
		byID[depot.ID] = depot
	}
	if got := byID[2050651]; got.Role != "base" || got.Size != 61570727500 {
		t.Fatalf("unexpected base depot: %+v", got)
	}
	if got := byID[2050655]; got.Role != "dlc" || got.DLCAppID != 2109300 {
		t.Fatalf("unexpected DLC depot: %+v", got)
	}
	if got := byID[228989]; got.Role != "shared" {
		t.Fatalf("unexpected shared depot: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(home, "state", "stm", "depots", "2050650.json")); err != nil {
		t.Fatalf("expected Lua depot cache: %v", err)
	}
}

func TestResolveLuaDepotsFromHubcapCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))

	key := strings.Repeat("b", 64)
	lua := `-- 2050650 - Resident Evil 4
-- MAIN APP DEPOTS
addappid(2050651, 1, "` + key + `") -- (windows)
setManifestid(2050651, "1", 61570727500)
`
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	entry, err := writer.Create("2050650.lua")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(lua)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(hubcapCacheEntry{Archive: archive.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(home, "state", "stm", "cache", "hubcap")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "2050650-deadbeef.json"), data, 0644); err != nil {
		t.Fatal(err)
	}

	depots := ResolveLuaDepots(2050650)
	if len(depots) != 1 || depots[0].ID != 2050651 || depots[0].Size != 61570727500 {
		t.Fatalf("unexpected hubcap depots: %+v", depots)
	}
}

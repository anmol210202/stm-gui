package metadata

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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

func TestMergeDepotCatalogsUsesLuaRolesAndAppInfoDetails(t *testing.T) {
	appinfo := []AppDepot{
		{ID: 100, Role: "base", Size: 1000, Download: 900, Branch: "public", Language: "english"},
		{ID: 150, Role: "dlc", DLCAppID: 901, Size: 1500},
		{ID: 200, Role: "unknown"},
	}
	lua := []AppDepot{
		{ID: 100, Role: "dlc", Size: 2000, OSList: []string{"windows"}, DLCAppID: 900},
		{ID: 150, Role: "base"},
		{ID: 300, Role: "shared", Size: 3000, Shared: true},
	}

	merged := mergeDepotCatalogs(appinfo, lua)
	if len(merged) != 4 {
		t.Fatalf("expected 4 depots, got %+v", merged)
	}
	if merged[0].ID != 100 || merged[1].ID != 150 || merged[2].ID != 200 || merged[3].ID != 300 {
		t.Fatalf("expected depots ordered by ID, got %+v", merged)
	}

	base := merged[0]
	if base.Role != "dlc" || base.DLCAppID != 900 || base.Size != 2000 {
		t.Fatalf("expected Lua role and size to win: %+v", base)
	}
	if base.Branch != "public" || base.Language != "english" || base.Download != 900 {
		t.Fatalf("expected appinfo details preserved: %+v", base)
	}
	if len(base.OSList) != 1 || base.OSList[0] != "windows" {
		t.Fatalf("expected Lua OS list: %+v", base)
	}
	if merged[1].Role != "dlc" || merged[1].DLCAppID != 901 {
		t.Fatalf("expected appinfo DLC role preserved: %+v", merged[1])
	}
	if merged[2].Role != "unknown" {
		t.Fatalf("expected appinfo-only depot preserved: %+v", merged[2])
	}
	if !merged[3].Shared || merged[3].Size != 3000 {
		t.Fatalf("expected Lua-only shared depot preserved: %+v", merged[3])
	}
}

func TestResolveDepotCatalogMergesAppInfoAndLua(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("STEAM_DIR", home)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))

	writeTestDepotAppInfo(t, home, 2050650, []AppDepot{
		{ID: 2050651, Size: 1000, Download: 900},
	})

	key := strings.Repeat("c", 64)
	content := `-- 2050650 - Resident Evil 4
-- MAIN APP DEPOTS
addappid(2050651, 1, "` + key + `") -- (windows)
setManifestid(2050651, "1", 61570727500)
-- DLC's
-- Separate Ways (AppID: 2109300)
addappid(2050655, 1, "` + key + `")
setManifestid(2050655, "2", 10733473822)
-- SHARED DEPOTS
addappid(228989, 1, "` + key + `")
`
	cacheDir := filepath.Join(state, "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "2050650.lua"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	depots := ResolveDepotCatalog(2050650)
	if len(depots) != 3 {
		t.Fatalf("expected merged 3 depots, got %+v", depots)
	}
	byID := make(map[int]AppDepot)
	for _, depot := range depots {
		byID[depot.ID] = depot
	}

	base := byID[2050651]
	if base.Role != "base" || base.Size != 61570727500 || base.Branch != "public" || base.Download != 900 {
		t.Fatalf("expected merged base depot, got %+v", base)
	}
	if dlc := byID[2050655]; dlc.Role != "dlc" || dlc.DLCAppID != 2109300 {
		t.Fatalf("expected Lua-only DLC depot, got %+v", dlc)
	}
	if shared := byID[228989]; shared.Role != "shared" || !shared.Shared {
		t.Fatalf("expected Lua-only shared depot, got %+v", shared)
	}
}

func writeTestDepotAppInfo(t *testing.T, steamDir string, appID int, depots []AppDepot) {
	t.Helper()

	keys := []string{"appinfo", "appid", "depots", "manifests", "public", "size", "download"}
	for _, depot := range depots {
		keys = append(keys, strconv.Itoa(depot.ID))
	}
	index := make(map[string]uint32, len(keys))
	for i, key := range keys {
		index[key] = uint32(i)
	}

	var payload []byte
	putKey := func(key string) {
		payload = append(payload, 0, 0, 0, 0)
		binary.LittleEndian.PutUint32(payload[len(payload)-4:], index[key])
	}
	putObject := func(key string) {
		payload = append(payload, 0x00)
		putKey(key)
	}
	putEnd := func() { payload = append(payload, 0x08) }

	putObject("appinfo")
	payload = append(payload, 0x02)
	putKey("appid")
	payload = append(payload, 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(payload[len(payload)-4:], uint32(appID))
	putObject("depots")
	for _, depot := range depots {
		putObject(strconv.Itoa(depot.ID))
		putObject("manifests")
		putObject("public")
		payload = append(payload, 0x07)
		putKey("size")
		payload = append(payload, 0, 0, 0, 0, 0, 0, 0, 0)
		binary.LittleEndian.PutUint64(payload[len(payload)-8:], uint64(depot.Size))
		payload = append(payload, 0x07)
		putKey("download")
		payload = append(payload, 0, 0, 0, 0, 0, 0, 0, 0)
		binary.LittleEndian.PutUint64(payload[len(payload)-8:], uint64(depot.Download))
		putEnd()
		putEnd()
		putEnd()
	}
	putEnd()
	putEnd()
	putEnd()

	file := make([]byte, 16)
	binary.LittleEndian.PutUint32(file, appInfoMagicV41)
	binary.LittleEndian.PutUint32(file[4:], 1)

	record := make([]byte, 8+60+len(payload))
	binary.LittleEndian.PutUint32(record, uint32(appID))
	binary.LittleEndian.PutUint32(record[4:], uint32(60+len(payload)))
	copy(record[8+60:], payload)
	file = append(file, record...)

	binary.LittleEndian.PutUint64(file[8:16], uint64(len(file)))
	table := make([]byte, 4)
	binary.LittleEndian.PutUint32(table, uint32(len(keys)))
	for _, key := range keys {
		table = append(table, []byte(key)...)
		table = append(table, 0)
	}
	file = append(file, table...)

	appCache := filepath.Join(steamDir, "appcache")
	if err := os.MkdirAll(appCache, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appCache, "appinfo.vdf"), file, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestResolveLuaDepotsRefreshesWhenLuaToolsSourceChanges(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))

	path := filepath.Join(state, "stm", "cache", "luatools", "2050650.lua")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	t0 := time.Unix(1700000000, 0)
	writeLua := func(size int64, mod time.Time) {
		content := "-- MAIN APP DEPOTS\naddappid(2050651, 1, \"" + strings.Repeat("e", 64) + "\")\nsetManifestid(2050651, \"1\", " + strconv.FormatInt(size, 10) + ")\n"
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	writeLua(100, t0)
	if got := ResolveLuaDepots(2050650); len(got) != 1 || got[0].Size != 100 {
		t.Fatalf("expected initial Lua depot size 100, got %+v", got)
	}

	writeLua(200, t0.Add(time.Second))
	if got := ResolveLuaDepots(2050650); len(got) != 1 || got[0].Size != 200 {
		t.Fatalf("expected refreshed Lua depot size 200, got %+v", got)
	}
}

func TestResolveLuaDepotsRefreshesWhenHubcapSourceChanges(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))

	hubDir := filepath.Join(state, "stm", "cache", "hubcap")
	t0 := time.Unix(1700000000, 0)
	lua := func(size int64) string {
		return "-- MAIN APP DEPOTS\naddappid(2050651, 1, \"" + strings.Repeat("f", 64) + "\")\nsetManifestid(2050651, \"1\", " + strconv.FormatInt(size, 10) + ")\n"
	}

	writeHubcapLua(t, filepath.Join(hubDir, "2050650-aaaa.json"), lua(100), t0)
	if got := ResolveLuaDepots(2050650); len(got) != 1 || got[0].Size != 100 {
		t.Fatalf("expected initial Hubcap depot size 100, got %+v", got)
	}

	writeHubcapLua(t, filepath.Join(hubDir, "2050650-bbbb.json"), lua(200), t0.Add(time.Second))
	if got := ResolveLuaDepots(2050650); len(got) != 1 || got[0].Size != 200 {
		t.Fatalf("expected refreshed Hubcap depot size 200, got %+v", got)
	}
}

func writeHubcapLua(t *testing.T, path, content string, mod time.Time) {
	t.Helper()

	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	entry, err := writer.Create("2050650.lua")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(hubcapCacheEntry{Archive: archive.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestResolveLuaDepotsIncludesBlacklistedIDs(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))

	key := strings.Repeat("a", 64)
	content := `-- 2050650's Lua and Manifest Created by Hubcap Manifest
-- Blacklisted Depots: 1
--   Depot 2050652: Blacklisted
-- MAIN APP DEPOTS
addappid(2050651, 1, "` + key + `")
setManifestid(2050651, "1", 100)
`
	cacheDir := filepath.Join(state, "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "2050650.lua"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	depots := ResolveLuaDepots(2050650)
	if len(depots) != 2 {
		t.Fatalf("expected normal and blacklisted depots, got %+v", depots)
	}
	byID := make(map[int]AppDepot)
	for _, depot := range depots {
		byID[depot.ID] = depot
	}
	if byID[2050651].Blacklisted {
		t.Fatalf("normal depot marked blacklisted: %+v", byID[2050651])
	}
	if got := byID[2050652]; !got.Blacklisted {
		t.Fatalf("expected blacklisted depot entry, got %+v", got)
	}
}

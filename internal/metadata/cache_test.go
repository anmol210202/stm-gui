package metadata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMetadataStatusSnapshot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	hubcapDir := hubcapManifestCacheDir()
	luaDir := luaToolsManifestCacheDir()
	for _, dir := range []string{hubcapDir, luaDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}

	freshHubcap, err := json.Marshal(hubcapCacheEntry{
		FetchedAt:   time.Now().Add(-time.Hour).Unix(),
		KeyHash:     hubcapKeyHash("test_key"),
		HasManifest: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	staleHubcap, err := json.Marshal(hubcapCacheEntry{
		FetchedAt:   time.Now().Add(-48 * time.Hour).Unix(),
		KeyHash:     hubcapKeyHash("test_key"),
		HasManifest: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hubcapDir, "620-0123456789abcdef.json"), freshHubcap, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hubcapDir, "621-0123456789abcdef.json"), staleHubcap, 0600); err != nil {
		t.Fatal(err)
	}

	luaFile := filepath.Join(luaDir, "620.lua")
	if err := os.WriteFile(luaFile, []byte("addappid(620)"), 0600); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(luaFile, stale, stale); err != nil {
		t.Fatal(err)
	}

	budgetPath := refreshBudgetPath()
	if err := os.MkdirAll(filepath.Dir(budgetPath), 0755); err != nil {
		t.Fatal(err)
	}
	budget := refreshBudget{
		Date:   time.Now().Format("2006-01-02"),
		Counts: map[string]int{providerHubcap: 3, providerLuaTools: 7},
	}
	data, err := json.Marshal(budget)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(budgetPath, data, 0600); err != nil {
		t.Fatal(err)
	}

	status := MetadataStatusSnapshot()
	if status.Hubcap.Fresh != 1 || status.Hubcap.Stale != 1 {
		t.Fatalf("unexpected Hubcap status: %+v", status.Hubcap)
	}
	if status.LuaTools.Fresh != 0 || status.LuaTools.Stale != 1 {
		t.Fatalf("unexpected lua.tools status: %+v", status.LuaTools)
	}
	if status.HubcapRequests != 3 || status.LuaToolsRequests != 7 {
		t.Fatalf("unexpected budget counts: %+v", status)
	}
}

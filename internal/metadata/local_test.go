package metadata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadLocalProviderMetadataReadsLuaToolsCache(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("STM_METADATA_PRIORITY", "luatools")

	cacheDir := filepath.Join(state, "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	lua := `addappid(4329262, 1, "` + key + `")
setManifestid(4329262, "4898220326903704656")
-- Missing Depots: 4329263, 4329264
`
	if err := os.WriteFile(filepath.Join(cacheDir, "4329260.lua"), []byte(lua), 0644); err != nil {
		t.Fatal(err)
	}

	local := LoadLocalProviderMetadata(4329260)
	if local.Keys[4329262] != key {
		t.Fatalf("expected lua.tools key for 4329262, got %q", local.Keys[4329262])
	}
	if local.Manifests[4329262] != "4898220326903704656" {
		t.Fatalf("expected lua.tools manifest for 4329262, got %q", local.Manifests[4329262])
	}
	if local.KeySources[4329262] != "lua.tools cache" {
		t.Fatalf("expected lua.tools source, got %q", local.KeySources[4329262])
	}
	if local.Keys[4329264] != "" {
		t.Fatal("missing linux key should not be invented")
	}
}

func TestLoadLocalProviderMetadataReadsRyuuCache(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("STM_METADATA_PRIORITY", "ryuu")

	cacheDir := filepath.Join(state, "stm", "cache", "ryuu")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("b", 64)
	lua := `addappid(4329264, 1, "` + key + `")
setManifestid(4329264, "1234567890")
`
	if err := os.WriteFile(filepath.Join(cacheDir, "4329260.lua"), []byte(lua), 0644); err != nil {
		t.Fatal(err)
	}

	local := LoadLocalProviderMetadata(4329260)
	if local.Keys[4329264] != key {
		t.Fatalf("expected Ryuu key for 4329264, got %q", local.Keys[4329264])
	}
	if local.KeySources[4329264] != "Ryuu cache" {
		t.Fatalf("expected Ryuu source, got %q", local.KeySources[4329264])
	}
}

package config

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestFilesAgreeOnSTMVersion(t *testing.T) {
	var embedded Manifest
	data, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &embedded); err != nil {
		t.Fatalf("invalid embedded manifest: %v", err)
	}

	var served Manifest
	data, err = os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &served); err != nil {
		t.Fatalf("invalid served manifest: %v", err)
	}

	if embedded.LatestSTMVersion != served.LatestSTMVersion {
		t.Fatalf("manifest versions differ: embedded=%q served=%q", embedded.LatestSTMVersion, served.LatestSTMVersion)
	}
	if embedded.SteamClient == nil || served.SteamClient == nil {
		t.Fatal("manifest is missing steam_client compatibility metadata")
	}
	if embedded.SteamClient.CompatibleVersion != served.SteamClient.CompatibleVersion {
		t.Fatalf("manifest Steam client versions differ: embedded=%q served=%q",
			embedded.SteamClient.CompatibleVersion, served.SteamClient.CompatibleVersion)
	}
}

func TestLoadManifest(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_CONFIG_HOME", "")

	m, err := LoadManifest()
	if err != nil {
		t.Fatalf("failed to load manifest: %v", err)
	}

	if m.SchemaVersion != "2.0" {
		t.Errorf("expected SchemaVersion '2.0', got '%s'", m.SchemaVersion)
	}

	for _, comp := range []string{"slsteam_64", "cloudredirect_64"} {
		if _, ok := m.Components[comp]; !ok {
			t.Errorf("missing component '%s' in manifest", comp)
		}
	}
	for _, comp := range []string{"lumen", "luatools"} {
		if _, ok := m.Components[comp]; ok {
			t.Errorf("obsolete component '%s' still present in manifest", comp)
		}
	}
	if !isAceSLSComponent(m.Components["slsteam_64"]) {
		t.Errorf("slsteam_64 is not an AceSLS component: %+v", m.Components["slsteam_64"])
	}

	overrideDir := filepath.Join(tempHome, ".config", "stm")
	if err := os.MkdirAll(overrideDir, 0755); err != nil {
		t.Fatal(err)
	}
	customJSON := `{"schema_version":"3.0","name":"custom-manifest","updated_at":"2026-11-28","components":{"slsteam_64":{"version":"20261112130346","upstream":"AceSLS/SLSsteam"}}}`
	if err := os.WriteFile(filepath.Join(overrideDir, "manifest.json"), []byte(customJSON), 0644); err != nil {
		t.Fatal(err)
	}

	customM, err := LoadManifest()
	if err != nil {
		t.Fatalf("failed to load custom manifest: %v", err)
	}
	if customM.Name != "custom-manifest" || customM.SchemaVersion != "3.0" {
		t.Errorf("custom manifest override failed: got %+v", customM)
	}
}

func TestLoadEmbeddedManifestIgnoresOverride(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_CONFIG_HOME", "")

	overrideDir := filepath.Join(tempHome, ".config", "stm")
	if err := os.MkdirAll(overrideDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overrideDir, "manifest.json"), []byte(`{"schema_version":"3.0","name":"custom-manifest","updated_at":"2026-11-28","components":{}}`), 0644); err != nil {
		t.Fatal(err)
	}

	m, err := LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "stm-curated-manifest" {
		t.Errorf("LoadEmbeddedManifest() = %q, want embedded curated manifest", m.Name)
	}
}

func TestFetchLatestManifest(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	const aceManifest = `{
		"schema_version": "2.0",
		"name": "remote-manifest",
		"updated_at": "2026-11-28",
		"components": {
			"slsteam_64": {
				"version": "20261112130346",
				"upstream": "AceSLS/SLSsteam (official 64-bit)",
				"primary_url": "https://github.com/AceSLS/SLSsteam/releases/download/20261112130346/SLSsteam-Any-release.7z"
			},
			"cloudredirect_64": {
				"version": "old",
				"upstream": "stmproject/cloudredirect (old fork)",
				"so_url": "https://example.invalid/old.so"
			}
		}
	}`
	const moonManifest = `{
		"schema_version": "2.0",
		"name": "remote-manifest",
		"updated_at": "2026-11-28",
		"components": {
			"slsteam_64": {
				"version": "v3.0",
				"upstream": "stmproject/stm (mirrored v3.0)",
				"primary_url": "https://gitlab.com/stmproject/stm/-/raw/components/slsteam-moon-linux-3.0-lumen.zip"
			}
		}
	}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fail":
			http.Error(w, "not found", http.StatusNotFound)
		case "/moon":
			_, _ = w.Write([]byte(moonManifest))
		default:
			_, _ = w.Write([]byte(aceManifest))
		}
	}))
	defer server.Close()

	t.Setenv("STM_MANIFEST_URL", server.URL+"/manifest.json")
	m := FetchLatestManifest()
	if m == nil || m.Name != "remote-manifest" {
		t.Fatalf("expected remote-manifest, got %+v", m)
	}
	if !isAceSLSComponent(m.Components["slsteam_64"]) {
		t.Errorf("remote AceSLS component was not preserved")
	}
	embedded, err := LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if m.Components["cloudredirect_64"].SoSHA256 != embedded.Components["cloudredirect_64"].SoSHA256 {
		t.Errorf("remote CloudRedirect component was not replaced with embedded build")
	}

	t.Setenv("STM_MANIFEST_URL", server.URL+"/moon")
	mMoon := FetchLatestManifest()
	if mMoon == nil || !isAceSLSComponent(mMoon.Components["slsteam_64"]) {
		t.Fatalf("moon component was not replaced with embedded AceSLS: %+v", mMoon)
	}

	t.Setenv("STM_MANIFEST_URL", server.URL+"/fail")
	mFallback := FetchLatestManifest()
	if mFallback == nil || mFallback.Name != "stm-curated-manifest" {
		t.Errorf("expected fallback to stm-curated-manifest, got %+v", mFallback)
	}
}

func TestFetchLatestManifestOverrideUsesRemoteReleaseVersion(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	overrideDir := filepath.Join(tempHome, ".config", "stm")
	if err := os.MkdirAll(overrideDir, 0755); err != nil {
		t.Fatal(err)
	}
	overrideJSON := `{"schema_version":"2.0","name":"override-manifest","updated_at":"2026-11-27","latest_stm_version":"v2.3.4","components":{"slsteam_64":{"version":"20261112130346","upstream":"AceSLS/SLSsteam"}}}`
	if err := os.WriteFile(filepath.Join(overrideDir, "manifest.json"), []byte(overrideJSON), 0644); err != nil {
		t.Fatal(err)
	}

	const remoteJSON = `{"schema_version":"2.0","name":"remote-manifest","updated_at":"2026-11-29","latest_stm_version":"v4.0.2","components":{"slsteam_64":{"version":"20261112130346","upstream":"AceSLS/SLSsteam"}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(remoteJSON))
	}))
	defer server.Close()

	t.Setenv("STM_MANIFEST_URL", server.URL+"/manifest.json")
	m := FetchLatestManifest()
	if m == nil || m.Name != "override-manifest" {
		t.Fatalf("expected component override to remain active, got %+v", m)
	}
	if m.LatestSTMVersion != "v4.0.2" {
		t.Fatalf("expected remote release version, got %q", m.LatestSTMVersion)
	}

	t.Setenv("STM_MANIFEST_URL", server.URL+"/fail")
	mFallback := FetchLatestManifest()
	if mFallback == nil || mFallback.LatestSTMVersion != "v4.0.2" {
		t.Fatalf("expected embedded release version on remote failure, got %+v", mFallback)
	}
}

func TestVersionLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"20261112130345", "20261112130346", true},
		{"20261112130346", "20261112130345", false},
		{"v2.9", "v3.0", true},
		{"v3.0", "v3.0", false},
		{"v3.0.1", "v3.0", false},
	}
	for _, tc := range cases {
		if got := versionLess(tc.a, tc.b); got != tc.want {
			t.Errorf("versionLess(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestConfigPaths(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	expectedSTM := filepath.Join(tempHome, ".local/share/stm")
	if GetSTMDir() != expectedSTM {
		t.Errorf("GetSTMDir mismatch: expected %s, got %s", expectedSTM, GetSTMDir())
	}
	if expectedSnap := filepath.Join(expectedSTM, "snapshots"); GetSnapshotDir() != expectedSnap {
		t.Errorf("GetSnapshotDir mismatch: expected %s, got %s", expectedSnap, GetSnapshotDir())
	}
	if expectedState := filepath.Join(expectedSTM, "state.json"); GetStateFilePath() != expectedState {
		t.Errorf("GetStateFilePath mismatch: expected %s, got %s", expectedState, GetStateFilePath())
	}
}

func TestStateSaveAndLoad(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	state, err := LoadState()
	if err != nil {
		t.Fatalf("unexpected error loading missing state: %v", err)
	}
	if state.ActiveArch != "unmanaged" {
		t.Errorf("expected default ActiveArch 'unmanaged', got '%s'", state.ActiveArch)
	}

	toSave := &State{
		ActiveArch:  "x86_64",
		InstalledAt: "2026-11-21 21:00:00",
		LastBackup:  "snapshot_20261121_210000",
	}
	if err := SaveState(toSave); err != nil {
		t.Fatalf("failed to save state: %v", err)
	}
	loaded, err := LoadState()
	if err != nil {
		t.Fatalf("failed to load saved state: %v", err)
	}
	if loaded.ActiveArch != toSave.ActiveArch || loaded.InstalledAt != toSave.InstalledAt || loaded.LastBackup != toSave.LastBackup {
		t.Errorf("state round-trip mismatch: got %+v, want %+v", loaded, toSave)
	}
}

func TestConfigPathsRespectXDG(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	dataHome := filepath.Join(tempHome, "xdg-data")
	t.Setenv("XDG_DATA_HOME", dataHome)

	if expected := filepath.Join(dataHome, "stm"); GetSTMDir() != expected {
		t.Errorf("expected %s, got %s", expected, GetSTMDir())
	}
}

func TestConfigPathsIgnoreRelativeXDGDataHome(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", "relative-data")

	expected := filepath.Join(tempHome, ".local/share/stm")
	if got := GetSTMDir(); got != expected {
		t.Errorf("expected %s, got %s", expected, got)
	}
}

func TestMetadataPriorityPrecedence(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tempHome, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tempHome, "config"))
	t.Setenv("STM_METADATA_PRIORITY", "")

	if got := GetMetadataPriority(); got != MetadataPriorityHubcap {
		t.Fatalf("expected default priority %q, got %q", MetadataPriorityHubcap, got)
	}

	if err := SetMetadataPriority("lua.tools"); err != nil {
		t.Fatalf("failed storing priority: %v", err)
	}
	if got := GetMetadataPriority(); got != MetadataPriorityLuaTools {
		t.Fatalf("expected stored priority %q, got %q", MetadataPriorityLuaTools, got)
	}

	t.Setenv("STM_METADATA_PRIORITY", "hubcap")
	if got := GetMetadataPriority(); got != MetadataPriorityHubcap {
		t.Fatalf("expected environment priority %q, got %q", MetadataPriorityHubcap, got)
	}

	if got := ResolveMetadataPriority("luatools"); got != MetadataPriorityLuaTools {
		t.Fatalf("expected one-shot override %q, got %q", MetadataPriorityLuaTools, got)
	}

	t.Setenv("STM_METADATA_PRIORITY", "")
	if err := SetMetadataPriority("ryuu"); err != nil {
		t.Fatalf("failed storing Ryuu priority: %v", err)
	}
	if got := GetMetadataPriority(); got != MetadataPriorityRyuu {
		t.Fatalf("expected stored priority %q, got %q", MetadataPriorityRyuu, got)
	}

	if err := SetMetadataPriority("invalid"); err == nil {
		t.Fatal("expected invalid priority to be rejected")
	}
}

func TestMetadataProviderOrderAndCycle(t *testing.T) {
	cases := []struct {
		priority string
		order    []string
		next     string
	}{
		{MetadataPriorityHubcap, []string{MetadataPriorityHubcap, MetadataPriorityLuaTools, MetadataPriorityRyuu}, MetadataPriorityLuaTools},
		{MetadataPriorityLuaTools, []string{MetadataPriorityLuaTools, MetadataPriorityHubcap, MetadataPriorityRyuu}, MetadataPriorityRyuu},
		{MetadataPriorityRyuu, []string{MetadataPriorityRyuu, MetadataPriorityHubcap, MetadataPriorityLuaTools}, MetadataPriorityHubcap},
	}
	for _, tc := range cases {
		if got := MetadataProviderOrder(tc.priority); !equalStrings(got, tc.order) {
			t.Fatalf("MetadataProviderOrder(%q) = %v, want %v", tc.priority, got, tc.order)
		}
		if got := NextMetadataPriority(tc.priority); got != tc.next {
			t.Fatalf("NextMetadataPriority(%q) = %q, want %q", tc.priority, got, tc.next)
		}
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func TestRecordMetadataResolution(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tempHome, "data"))

	RecordMetadataResolution(MetadataPriorityLuaTools, "Hubcap: unavailable")

	state, err := LoadState()
	if err != nil {
		t.Fatalf("failed loading state: %v", err)
	}
	if state.LastMetadataPriority != MetadataPriorityLuaTools {
		t.Fatalf("unexpected last priority %q", state.LastMetadataPriority)
	}
	if state.LastMetadataFallback != "Hubcap: unavailable" {
		t.Fatalf("unexpected last fallback %q", state.LastMetadataFallback)
	}
}

func TestRedactSecrets(t *testing.T) {
	t.Setenv("STEAM_API_KEY", "ABCDEF1234567890")
	t.Setenv("HUBCAP_API_KEY", "HUBCAPSECRET123")

	got := RedactSecrets("failed: key=ABCDEF1234567890 token=HUBCAPSECRET123")
	if strings.Contains(got, "ABCDEF1234567890") || strings.Contains(got, "HUBCAPSECRET123") {
		t.Fatalf("secrets were not redacted: %q", got)
	}
	if !strings.Contains(got, "<redacted>") {
		t.Fatalf("expected redaction marker, got %q", got)
	}
}

func TestFetchLatestManifestReplacesStaleOverrideComponent(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("STM_MANIFEST_URL", "")

	overrideDir := filepath.Join(tempHome, ".config", "stm")
	if err := os.MkdirAll(overrideDir, 0755); err != nil {
		t.Fatal(err)
	}
	overrideJSON := `{"schema_version":"2.0","name":"override-manifest","updated_at":"2026-11-27","components":{"slsteam_64":{"version":"1","upstream":"AceSLS/SLSsteam"}}}`
	if err := os.WriteFile(filepath.Join(overrideDir, "manifest.json"), []byte(overrideJSON), 0644); err != nil {
		t.Fatal(err)
	}

	m := FetchLatestManifest()
	embedded, err := LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if m == nil || m.Name != "override-manifest" {
		t.Fatalf("expected override manifest, got %+v", m)
	}
	if got, want := m.Components["slsteam_64"].Version, embedded.Components["slsteam_64"].Version; got != want {
		t.Fatalf("stale override SLSsteam version = %q, want embedded %q", got, want)
	}
}

func TestHubcapBudgetMode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("STM_HUBCAP_BUDGET_MODE", "")

	if got := GetHubcapBudgetMode(); got != HubcapBudgetHybrid {
		t.Fatalf("default mode = %q, want %q", got, HubcapBudgetHybrid)
	}
	if err := SetHubcapBudgetMode("server"); err != nil {
		t.Fatal(err)
	}
	if got := GetHubcapBudgetMode(); got != HubcapBudgetServer {
		t.Fatalf("stored mode = %q, want %q", got, HubcapBudgetServer)
	}
	t.Setenv("STM_HUBCAP_BUDGET_MODE", "local")
	if got := GetHubcapBudgetMode(); got != HubcapBudgetLocal {
		t.Fatalf("env mode = %q, want %q", got, HubcapBudgetLocal)
	}
	if err := SetHubcapBudgetMode("invalid"); err == nil {
		t.Fatal("expected invalid mode to fail")
	}
}

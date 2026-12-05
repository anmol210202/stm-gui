package handoff

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"stm/internal/appstate"
	"stm/internal/assurance"
	"stm/internal/config"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/slsapi"
)

func stubNativeInstallDeps(t *testing.T) {
	t.Helper()
	oldDeploy := deployNativePlugins
	oldHubcapStatus := fetchHubcapAppStatus
	oldHubcapContents := fetchHubcapContents
	oldHubcapSnapshot := checkHubcapSnapshot
	oldLuaTools := fetchLuaToolsManifest
	oldRyuu := fetchRyuuManifest
	oldMRC := fetchMRC
	t.Setenv("RYUU_AUTH_KEY", "")
	t.Cleanup(func() {
		deployNativePlugins = oldDeploy
		fetchHubcapAppStatus = oldHubcapStatus
		fetchHubcapContents = oldHubcapContents
		checkHubcapSnapshot = oldHubcapSnapshot
		fetchLuaToolsManifest = oldLuaTools
		fetchRyuuManifest = oldRyuu
		fetchMRC = oldMRC
	})
	deployNativePlugins = func() ([]string, []string, error) {
		return []string{"spacebunny.lua", "styx.lua", "lobster.lua", "lettuce.lua"}, nil, nil
	}
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return nil, fmt.Errorf("lua.tools disabled in test")
	}
	fetchRyuuManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return nil, fmt.Errorf("Ryuu disabled in test")
	}
	fetchHubcapAppStatus = func(appID int) (*metadata.HubcapAppStatus, error) {
		return nil, fmt.Errorf("hubcap status disabled in test")
	}
	fetchHubcapContents = func(appID int) (*metadata.HubcapManifestContents, error) {
		return nil, fmt.Errorf("hubcap contents disabled in test")
	}
	checkHubcapSnapshot = func(appID int) metadata.HubcapUpdate {
		return metadata.HubcapUpdate{AppID: appID, Status: "same"}
	}
	fetchMRC = func(manifestID string) (string, error) {
		return "", fmt.Errorf("MRC lookup disabled in test")
	}
}

func disableDepotSources(t *testing.T) {
	t.Helper()
	oldHubcap := fetchHubcapPackage
	oldHubcapStatus := fetchHubcapAppStatus
	oldHubcapContents := fetchHubcapContents
	oldHubcapSnapshot := checkHubcapSnapshot
	t.Cleanup(func() {
		fetchHubcapPackage = oldHubcap
		fetchHubcapAppStatus = oldHubcapStatus
		fetchHubcapContents = oldHubcapContents
		checkHubcapSnapshot = oldHubcapSnapshot
	})

	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		return nil, fmt.Errorf("hubcap disabled in test")
	}
	fetchHubcapAppStatus = func(appID int) (*metadata.HubcapAppStatus, error) {
		return nil, fmt.Errorf("hubcap status disabled in test")
	}
	fetchHubcapContents = func(appID int) (*metadata.HubcapManifestContents, error) {
		return nil, fmt.Errorf("hubcap contents disabled in test")
	}
	checkHubcapSnapshot = func(appID int) metadata.HubcapUpdate {
		return metadata.HubcapUpdate{AppID: appID, Status: "same"}
	}
}

func stubSteamRunning(t *testing.T, running bool) {
	t.Helper()
	old := steamRunning
	t.Cleanup(func() { steamRunning = old })
	steamRunning = func() bool { return running }
}

func stubHealthyAssurance(t *testing.T) {
	t.Helper()
	oldSaves := checkSaves
	oldAchievements := ensureAchievements
	t.Cleanup(func() {
		checkSaves = oldSaves
		ensureAchievements = oldAchievements
	})
	checkSaves = func() assurance.SaveStatus {
		return assurance.SaveStatus{Status: assurance.Status{Ready: true}}
	}
	ensureAchievements = func(int, []int) assurance.AchievementStatus {
		return assurance.AchievementStatus{Status: assurance.Status{Ready: true}}
	}
}

func newTestPipe(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "SLSsteam.API")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	slsapi.SetCustomPipePath(path)
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })
	return path
}

func TestExcludeFromCloudKeepsDLCsAndMetadata(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.yaml")
	mgr := install.ParseSLSConfig("")
	mgr.EnsureStandardSchema()
	mgr.AddAppID("AdditionalApps", 205100)
	mgr.AddAppID("AdditionalApps", 205101)
	mgr.AddAppID("AdditionalDepots", 205102)
	mgr.SetMapEntry("DecryptionKeys", "205102", strings.Repeat("a", 64))
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		t.Fatal(err)
	}
	luaPath := filepath.Join(tmpDir, "luaappids.yaml")
	if err := os.WriteFile(luaPath, []byte("AdditionalApps:\n- 205100\n- 205101\n"), 0644); err != nil {
		t.Fatal(err)
	}

	changed, err := ExcludeFromCloud(205100, cfgPath)
	if err != nil {
		t.Fatalf("ExcludeFromCloud failed: %v", err)
	}
	if !changed {
		t.Fatal("expected app 205100 to be removed")
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	after := install.ParseSLSConfig(string(content))
	apps := after.GetAppIDs("AdditionalApps")
	if containsAppID(apps, 205100) {
		t.Fatalf("base app still in AdditionalApps: %v", apps)
	}
	if !containsAppID(apps, 205101) {
		t.Fatalf("DLC app was removed: %v", apps)
	}
	if !containsAppID(after.GetAppIDs("AdditionalDepots"), 205102) {
		t.Fatal("depot entries should be preserved")
	}
	if key, ok := after.GetMapEntry("DecryptionKeys", "205102"); !ok || key == "" {
		t.Fatal("depot key should be preserved")
	}

	luaContent, err := os.ReadFile(luaPath)
	if err != nil {
		t.Fatal(err)
	}
	luaApps := install.ParseSLSConfig(string(luaContent)).GetAppIDs("AdditionalApps")
	if containsAppID(luaApps, 205100) {
		t.Fatalf("base app still in luaappids.yaml: %v", luaApps)
	}
	if !containsAppID(luaApps, 205101) {
		t.Fatalf("DLC app was removed from luaappids.yaml: %v", luaApps)
	}

	changed, err = ExcludeFromCloud(205100, cfgPath)
	if err != nil {
		t.Fatalf("second ExcludeFromCloud failed: %v", err)
	}
	if changed {
		t.Fatal("already excluded app should report no change")
	}
}

func TestPerformHandoffAndRemove(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmpHome, "state"))
	t.Setenv("HUBCAP_API_KEY", "")

	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.yaml")

	fetchMRC = func(manifestID string) (string, error) {
		if manifestID != "9876543210987654321" {
			t.Errorf("unexpected manifest ID %q", manifestID)
		}
		return "1234567890123456789", nil
	}

	opts := HandoffOptions{
		AppID:        620,
		AppName:      "Portal 2",
		DLCAppIDs:    []int{621, 622},
		DLCDetails:   map[int]string{621: "Portal 2 DLC One", 622: "Portal 2 DLC Two"},
		DepotKeys:    map[int]string{621: strings.Repeat("a", 64)},
		ManifestIDs:  map[int]string{621: "9876543210987654321"},
		LibraryIndex: 0,
		AutoInstall:  false,
		ConfigPath:   cfgPath,
	}

	res, err := PerformHandoff(opts)
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if res.AppID != 620 || !res.ConfigSaved || res.DLCsAdded != 2 || res.KeysAdded != 1 || res.ManifestsAdded != 1 || res.MRCsResolved != 1 {
		t.Fatalf("unexpected handoff result: %+v", res)
	}
	if res.PipeSent {
		t.Fatalf("PipeSent must be false when no pipe command was sent")
	}

	apps, err := ListUnlockedApps(cfgPath)
	if err != nil {
		t.Fatalf("ListUnlockedApps failed: %v", err)
	}
	if !containsAppID(apps, 620) || !containsAppID(apps, 621) || !containsAppID(apps, 622) {
		t.Fatalf("expected apps 620, 621 and 622 in unlocked list: %v", apps)
	}
	unlocked, err := appstate.UnlockedApps()
	if err != nil {
		t.Fatalf("UnlockedApps failed: %v", err)
	}
	if !containsAppID(unlocked, 620) || !containsAppID(unlocked, 621) || !containsAppID(unlocked, 622) {
		t.Fatalf("expected apps 620, 621 and 622 in STM unlocked list: %v", unlocked)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig(string(content))
	appIDs := mgr.GetAppIDs("AppIds")
	for _, id := range []int{620, 621, 622} {
		if containsAppID(appIDs, id) {
			t.Fatalf("handoff must not add %d to blacklist AppIds, got %v", id, appIDs)
		}
	}
	dlcData := mgr.GetDLCData(620)
	if len(dlcData) != 2 || dlcData[621] != "Portal 2 DLC One" || dlcData[622] != "Portal 2 DLC Two" {
		t.Fatalf("unexpected DlcData after handoff: %+v:\n%s", dlcData, string(content))
	}
	if got, ok := mgr.GetMapEntry("DecryptionKeys", "621"); !ok || got != strings.Repeat("a", 64) {
		t.Fatalf("expected DecryptionKeys[621] in config, got %q (ok=%v):\n%s", got, ok, string(content))
	}
	if !containsAppID(mgr.GetAppIDs("AdditionalDepots"), 621) {
		t.Fatalf("expected depot 621 in AdditionalDepots:\n%s", string(content))
	}
	if got, ok := mgr.GetMapEntry("ManifestIds", "621"); !ok || got != "9876543210987654321" {
		t.Fatalf("expected ManifestIds[621] in config, got %q (ok=%v):\n%s", got, ok, string(content))
	}
	if got, ok := mgr.GetMapEntry("MRCIds", "9876543210987654321"); !ok || got != "1234567890123456789" {
		t.Fatalf("expected MRCIds entry in config, got %q (ok=%v):\n%s", got, ok, string(content))
	}
	if value, ok := mgr.GetScalar("Plugins"); !ok || !strings.EqualFold(value, "yes") {
		t.Fatalf("expected Plugins: yes in config:\n%s", string(content))
	}
	if !strings.Contains(string(content), "- 620") {
		t.Fatalf("expected list-style AdditionalApps entry for 620:\n%s", string(content))
	}

	ks, err := metadata.LoadKeyStore()
	if err != nil {
		t.Fatalf("LoadKeyStore failed: %v", err)
	}
	if got, ok := ks.GetDepotKey(621); !ok || got != strings.Repeat("a", 64) {
		t.Fatalf("depot key was not stored in key store: %q (ok=%v)", got, ok)
	}
	if got, ok := ks.GetManifestID(621); !ok || got != "9876543210987654321" {
		t.Fatalf("manifest ID was not stored in key store: %q (ok=%v)", got, ok)
	}
	if name, ok := ks.GetAppName(620); !ok || name != "Portal 2" {
		t.Fatalf("app name was not cached: %q (ok=%v)", name, ok)
	}

	mgrBefore := install.ParseSLSConfig(string(content))
	mgrBefore.AddAppID("DepotBlacklist", 621)
	mgrBefore.AddAppID("DepotBlacklist", 622)
	if err := mgrBefore.SaveWithBackup(cfgPath); err != nil {
		t.Fatal(err)
	}
	cachePath := filepath.Join(tmpHome, "state", "stm", "depots", "620.json")
	if err := os.MkdirAll(filepath.Dir(cachePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, []byte(`{"app_id":620,"source":"lua-import"}`), 0644); err != nil {
		t.Fatal(err)
	}

	if err := RemoveApp(620, cfgPath); err != nil {
		t.Fatalf("RemoveApp failed: %v", err)
	}
	appsAfter, err := ListUnlockedApps(cfgPath)
	if err != nil {
		t.Fatalf("ListUnlockedApps failed after remove: %v", err)
	}
	if containsAppID(appsAfter, 620) {
		t.Fatalf("expected app 620 to be removed, but still found in %v", appsAfter)
	}
	unlockedAfter, err := appstate.UnlockedApps()
	if err != nil {
		t.Fatalf("UnlockedApps failed after remove: %v", err)
	}
	if containsAppID(unlockedAfter, 620) {
		t.Fatalf("expected app 620 to be removed from STM unlocked list, got %v", unlockedAfter)
	}
	contentAfter, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgrAfter := install.ParseSLSConfig(string(contentAfter))
	if ids := mgrAfter.GetAppIDs("AppIds"); containsAppID(ids, 620) {
		t.Fatalf("expected app 620 to be removed from AppIds, got %v", ids)
	}
	for _, id := range []int{620, 621, 622} {
		if containsAppID(mgrAfter.GetAppIDs("AdditionalApps"), id) {
			t.Fatalf("expected %d to be removed from AdditionalApps", id)
		}
		if containsAppID(mgrAfter.GetAppIDs("AdditionalDepots"), id) {
			t.Fatalf("expected %d to be removed from AdditionalDepots", id)
		}
		if containsAppID(mgrAfter.GetAppIDs("DepotBlacklist"), id) {
			t.Fatalf("expected %d to be removed from DepotBlacklist", id)
		}
		if _, ok := mgrAfter.GetMapEntry("ManifestIds", strconv.Itoa(id)); ok {
			t.Fatalf("expected manifest for %d to be removed", id)
		}
		if _, ok := mgrAfter.GetMapEntry("DecryptionKeys", strconv.Itoa(id)); ok {
			t.Fatalf("expected key for %d to be removed", id)
		}
	}
	if _, ok := mgrAfter.GetMapEntry("MRCIds", "9876543210987654321"); ok {
		t.Fatal("expected MRC for removed manifest to be removed")
	}
	if dlcData := mgrAfter.GetDLCData(620); len(dlcData) != 0 {
		t.Fatalf("expected DlcData to be removed, got %+v", dlcData)
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("expected cached depot catalog to be removed, stat err=%v", err)
	}
}

func TestResolveConfigFileUsesXDGConfigHome(t *testing.T) {
	home := t.TempDir()
	xdgConfig := filepath.Join(home, "xdg-config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)
	t.Setenv("XDG_DATA_HOME", "")

	want := filepath.Join(xdgConfig, "SLSsteam", "config.yaml")
	got, err := ResolveConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("expected config path %s, got %s", want, got)
	}
	data, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "API: yes") {
		t.Fatalf("initial config was not created in XDG config dir: %s", data)
	}
}

func TestCopyLocalManifestsUsesXDGManifestDirs(t *testing.T) {
	home := t.TempDir()
	xdgConfig := filepath.Join(home, "xdg-config")
	xdgData := filepath.Join(home, "xdg-data")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)
	t.Setenv("XDG_DATA_HOME", xdgData)
	t.Setenv("STEAM_DIR", "")

	sourceDir := filepath.Join(xdgData, "SLSsteam", "manifests")
	targetDir := filepath.Join(xdgConfig, "SLSsteam", "manifests")
	if err := os.MkdirAll(sourceDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifestName := "620_123.manifest"
	if err := os.WriteFile(filepath.Join(sourceDir, manifestName), []byte("manifest"), 0644); err != nil {
		t.Fatal(err)
	}

	if copied := copyLocalManifests(map[int]string{620: "123"}); copied < 1 {
		t.Fatalf("expected manifest to be seeded, got %d", copied)
	}
	if _, err := os.Stat(filepath.Join(targetDir, manifestName)); err != nil {
		t.Fatalf("manifest was not copied into XDG config dir: %v", err)
	}
	found := false
	for _, dir := range depotCacheDirs() {
		if dir == targetDir {
			found = true
		}
	}
	if !found {
		t.Fatalf("depot cache dirs omit %s: %v", targetDir, depotCacheDirs())
	}
}

func TestPerformHandoffResolvesHubcapMetadataAndSeedsManifests(t *testing.T) {
	stubNativeInstallDeps(t)
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "hubcap-token")

	steamRoot := filepath.Join(tmpHome, ".local/share/Steam")
	cacheDir := filepath.Join(steamRoot, "depotcache")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STEAM_DIR", steamRoot)

	oldHubcap := fetchHubcapPackage
	t.Cleanup(func() { fetchHubcapPackage = oldHubcap })

	keyA := strings.Repeat("a", 64)
	keyB := strings.Repeat("b", 64)
	hubcapCalls := 0

	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		if apiKey != "hubcap-token" {
			t.Errorf("unexpected Hubcap key %q", apiKey)
		}
		hubcapCalls++
		if appID != 620 {
			t.Fatalf("unexpected Hubcap AppID %d", appID)
		}
		pkg := &metadata.HubcapPackage{
			AppID:         620,
			DepotKeys:     map[int]string{621: keyA, 622: keyB},
			ManifestIDs:   map[int]string{621: "111", 622: "222"},
			ManifestFiles: map[int][]byte{621: []byte("manifest-111"), 622: []byte("manifest-222")},
		}
		return pkg, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{
		AppID:      620,
		AppName:    "Portal 2",
		DLCAppIDs:  []int{621, 622},
		ConfigPath: cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if res.KeysAdded != 2 || res.ManifestsAdded != 2 || res.ManifestsSeeded != 2 {
		t.Fatalf("unexpected depot metadata counts: %+v", res)
	}
	if hubcapCalls != 1 {
		t.Fatalf("expected one Hubcap query, got %d", hubcapCalls)
	}
	if !strings.Contains(res.HubcapStatus, "applied 2 depot key(s)") {
		t.Fatalf("unexpected Hubcap status %q", res.HubcapStatus)
	}

	ks, err := metadata.LoadKeyStore()
	if err != nil {
		t.Fatal(err)
	}
	for depotID, want := range map[int]string{621: keyA, 622: keyB} {
		got, ok := ks.GetDepotKey(depotID)
		if !ok || got != want {
			t.Fatalf("unexpected key for depot %d: %q (ok=%v)", depotID, got, ok)
		}
	}
	for depotID, want := range map[int]string{621: "111", 622: "222"} {
		got, ok := ks.GetManifestID(depotID)
		if !ok || got != want {
			t.Fatalf("unexpected manifest for depot %d: %q (ok=%v)", depotID, got, ok)
		}
	}
	for _, name := range []string{"621_111.manifest", "622_222.manifest"} {
		if _, err := os.Stat(filepath.Join(cacheDir, name)); err != nil {
			t.Fatalf("expected pre-seeded manifest %s: %v", name, err)
		}
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig(string(content))
	registered := mgr.GetAppIDs("AdditionalApps")
	if len(registered) != 3 || !containsAppID(registered, 620) || !containsAppID(registered, 621) || !containsAppID(registered, 622) {
		t.Fatalf("unexpected AdditionalApps entries %v:\n%s", registered, string(content))
	}
	if len(mgr.GetMapEntries("AppTokens")) != 0 {
		t.Fatalf("handoff must not write app tokens to config:\n%s", string(content))
	}
}

func TestPerformHandoffReportsLuaToolsFailure(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "test-token")

	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return nil, fmt.Errorf("lua.tools returned status 429")
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{AppID: 620, AppName: "Test Game", ConfigPath: cfgPath})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if !strings.Contains(res.MetadataWarning, "status 429") {
		t.Fatalf("expected lua.tools warning, got %q", res.MetadataWarning)
	}
}

func TestPerformHandoffAppliesLuaToolsMetadata(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "test-token")

	oldLuaTools := fetchLuaToolsManifest
	t.Cleanup(func() { fetchLuaToolsManifest = oldLuaTools })
	key := strings.Repeat("c", 64)
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return &metadata.LuaToolsManifest{
			AppID:       appID,
			AppKey:      key,
			DepotKeys:   map[int]string{appID: key, 621: key},
			ManifestIDs: map[int]string{621: "333"},
			AppTokens:   map[int]string{appID: "123456789"},
			ExtraAppIDs: []int{999},
		}, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{AppID: 620, AppName: "Test Game", ConfigPath: cfgPath})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if res.KeysAdded != 2 || res.ManifestsAdded != 1 {
		t.Fatalf("unexpected metadata counts: %+v", res)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig(string(content))
	if got, ok := mgr.GetMapEntry("DecryptionKeys", "620"); !ok || got != key {
		t.Fatalf("missing root app key in config: %q (ok=%v)", got, ok)
	}
	if !containsAppID(mgr.GetAppIDs("AdditionalDepots"), 621) {
		t.Fatalf("missing depot 621 in AdditionalDepots:\n%s", string(content))
	}
	if got, ok := mgr.GetMapEntry("ManifestIds", "621"); !ok || got != "333" {
		t.Fatalf("missing manifest 333 in config: %q (ok=%v)", got, ok)
	}
	if got, ok := mgr.GetMapEntry("AppTokens", "620"); !ok || got != "123456789" {
		t.Fatalf("missing app token in config: %q (ok=%v)", got, ok)
	}
	if !containsAppID(mgr.GetAppIDs("AdditionalApps"), 999) {
		t.Fatalf("missing LuaTools extra app 999 in AdditionalApps:\n%s", string(content))
	}
}

func TestWaitForNativeInstall(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("STEAM_DIR", tmpHome)
	steamApps := filepath.Join(tmpHome, "steamapps")
	if err := os.MkdirAll(filepath.Join(tmpHome, "logs"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(steamApps, 0755); err != nil {
		t.Fatal(err)
	}
	acfPath := filepath.Join(steamApps, "appmanifest_620.acf")

	writeACF := func(stateFlags, sizeOnDisk, bytesToDownload string) {
		t.Helper()
		content := fmt.Sprintf(`"AppState"
{
	"appid"		"620"
	"StateFlags"		"%s"
	"SizeOnDisk"		"%s"
	"BytesToDownload"		"%s"
}`, stateFlags, sizeOnDisk, bytesToDownload)
		if err := os.WriteFile(acfPath, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	writeACF("4", "0", "0")
	status, err := WaitForNativeInstall(620, time.Second)
	if err == nil || !strings.Contains(err.Error(), "zero-depot") {
		t.Fatalf("expected zero-depot failure, got status=%+v err=%v", status, err)
	}

	writeACF("6", "0", "1048576")
	status, err = WaitForNativeInstall(620, time.Second)
	if err != nil || !status.Started || status.Complete {
		t.Fatalf("expected started download, got status=%+v err=%v", status, err)
	}

	writeACF("4", "1048576", "1048576")
	status, err = WaitForNativeInstall(620, time.Second)
	if err != nil || !status.Started || !status.Complete {
		t.Fatalf("expected completed install, got status=%+v err=%v", status, err)
	}

	_ = os.Remove(acfPath)
	logPath := filepath.Join(tmpHome, "logs", "content_log.txt")
	result := make(chan error, 1)
	go func() {
		_, err := WaitForNativeInstall(620, 4*time.Second)
		result <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if err := os.WriteFile(logPath, []byte("AppID 620 update canceled : No subscription\n"), 0644); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "No subscription") {
			t.Fatalf("expected subscription failure, got err=%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WaitForNativeInstall did not return")
	}
}

func TestScanInstallFailureLogsDetectsManifestFailures(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("STEAM_DIR", tmpHome)
	logsDir := filepath.Join(tmpHome, "logs")
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		t.Fatal(err)
	}
	content := "AppID 620 update canceled : Failed downloading 1 manifests (Connection timeout)\n"
	if err := os.WriteFile(filepath.Join(logsDir, "content_log.txt"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	offsets := map[string]int64{slsLogPath(): 0, contentLogPath(): 0}
	err := scanInstallFailureLogs(620, offsets, true)
	if err == nil || !strings.Contains(err.Error(), "Failed downloading") {
		t.Fatalf("expected manifest failure, got %v", err)
	}
}

func containsAppID(ids []int, want int) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestCleanZeroDepotACF(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	steamApps := filepath.Join(tmpHome, ".local", "share", "Steam", "steamapps")
	if err := os.MkdirAll(steamApps, 0755); err != nil {
		t.Fatal(err)
	}

	corruptACF := `"AppState"
{
	"appid"		"1091500"
	"name"		"Cyberpunk 2077"
	"StateFlags"		"4"
	"SizeOnDisk"		"0"
	"InstalledDepots"
	{
	}
}`
	acfPath := filepath.Join(steamApps, "appmanifest_1091500.acf")
	if err := os.WriteFile(acfPath, []byte(corruptACF), 0644); err != nil {
		t.Fatal(err)
	}

	dlDir := filepath.Join(steamApps, "downloading", strconv.Itoa(1091500))
	_ = os.MkdirAll(dlDir, 0755)

	cleaned := CleanZeroDepotACF(1091500)
	if !cleaned {
		t.Errorf("expected CleanZeroDepotACF to report cleaned")
	}
	if _, err := os.Stat(acfPath); !os.IsNotExist(err) {
		t.Errorf("expected corrupt ACF to be deleted")
	}
	if _, err := os.Stat(dlDir); !os.IsNotExist(err) {
		t.Errorf("expected empty downloading dir to be removed")
	}

	legitACF := `"AppState"
{
	"appid"		"570940"
	"name"		"Dark Souls"
	"StateFlags"		"4"
	"SizeOnDisk"		"7366427395"
	"InstalledDepots"
	{
		"570941"
		{
			"manifest"	"2900566705832487094"
			"size"		"7316141051"
		}
	}
}`
	legitPath := filepath.Join(steamApps, "appmanifest_570940.acf")
	if err := os.WriteFile(legitPath, []byte(legitACF), 0644); err != nil {
		t.Fatal(err)
	}

	cleaned = CleanZeroDepotACF(570940)
	if cleaned {
		t.Errorf("expected CleanZeroDepotACF to NOT clean legitimate installed ACF")
	}
	if _, err := os.Stat(legitPath); err != nil {
		t.Errorf("legitimate ACF should NOT be deleted: %v", err)
	}
}

func TestPerformHandoffBlocksInstallWhenAssuranceFails(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))

	pipePath := filepath.Join(tmpHome, "SLSsteam.API")
	if err := syscall.Mkfifo(pipePath, 0600); err != nil {
		t.Fatal(err)
	}
	slsapi.SetCustomPipePath(pipePath)
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })

	origCheckSaves := checkSaves
	origEnsureAchievements := ensureAchievements
	t.Cleanup(func() {
		checkSaves = origCheckSaves
		ensureAchievements = origEnsureAchievements
	})
	checkSaves = func() assurance.SaveStatus {
		return assurance.SaveStatus{Status: assurance.Status{Ready: false, Issues: []string{"cloud saves unavailable"}}}
	}
	ensureAchievements = func(int, []int) assurance.AchievementStatus {
		return assurance.AchievementStatus{
			Status:  assurance.Status{Ready: true},
			Skipped: map[int]string{621: "no Steam achievement schema"},
		}
	}

	cfgPath := filepath.Join(tmpHome, "config.yaml")
	res, err := PerformHandoff(HandoffOptions{
		AppID:       620,
		AppName:     "Portal 2",
		AutoInstall: true,
		ConfigPath:  cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if res.SavesReady || res.PipeSent {
		t.Fatalf("install must be blocked when saves are unhealthy: %+v", res)
	}
	if len(res.AssuranceIssues) == 0 {
		t.Fatal("expected assurance issues in handoff result")
	}
	if res.AchievementSkips[621] != "no Steam achievement schema" {
		t.Fatalf("expected achievement skips in handoff result, got %+v", res.AchievementSkips)
	}
}

func TestPerformHandoffBlocksInstallWithoutDownloadPrerequisites(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)
	stubHealthyAssurance(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("HUBCAP_API_KEY", "")
	pipePath := newTestPipe(t)

	res, err := PerformHandoff(HandoffOptions{
		AppID:       620,
		AppName:     "Portal 2",
		AutoInstall: true,
		ConfigPath:  filepath.Join(tmpHome, "config.yaml"),
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if res.PipeSent {
		t.Fatal("install must be blocked without download prerequisites")
	}
	issues := strings.Join(res.AssuranceIssues, "\n")
	if !strings.Contains(issues, "download-ready depot") || !strings.Contains(issues, "manifest request code") {
		t.Fatalf("expected prerequisite issues, got %q", issues)
	}
	data, err := os.ReadFile(pipePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("no command should be written to the pipe, got %q", data)
	}
}

func TestPerformHandoffRequiresRestartAfterPluginChange(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)
	stubHealthyAssurance(t)
	stubSteamRunning(t, true)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("HUBCAP_API_KEY", "")
	pipePath := newTestPipe(t)

	oldDeploy := deployNativePlugins
	t.Cleanup(func() { deployNativePlugins = oldDeploy })
	deployNativePlugins = func() ([]string, []string, error) {
		return []string{"spacebunny.lua"}, []string{"spacebunny.lua"}, nil
	}
	fetchMRC = func(manifestID string) (string, error) { return "mrc-1", nil }

	res, err := PerformHandoff(HandoffOptions{
		AppID:       620,
		AppName:     "Portal 2",
		DepotKeys:   map[int]string{621: strings.Repeat("a", 64)},
		ManifestIDs: map[int]string{621: "999"},
		AutoInstall: true,
		ConfigPath:  filepath.Join(tmpHome, "config.yaml"),
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if res.PipeSent {
		t.Fatal("install must be blocked until Steam reloads changed plugins")
	}
	issues := strings.Join(res.AssuranceIssues, "\n")
	if !strings.Contains(issues, "restart Steam") {
		t.Fatalf("expected restart issue, got %q", issues)
	}
	data, err := os.ReadFile(pipePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("no command should be written to the pipe, got %q", data)
	}
}

func TestPerformHandoffSendsInstallOnceWithoutRetry(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)
	stubHealthyAssurance(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("HUBCAP_API_KEY", "")
	pipePath := newTestPipe(t)

	fetchMRC = func(manifestID string) (string, error) { return "mrc-1", nil }
	oldRetry := retryInstall
	t.Cleanup(func() { retryInstall = oldRetry })
	retries := 0
	retryInstall = func(string, int, time.Duration, ...string) { retries++ }

	res, err := PerformHandoff(HandoffOptions{
		AppID:       620,
		AppName:     "Portal 2",
		DepotKeys:   map[int]string{621: strings.Repeat("a", 64)},
		ManifestIDs: map[int]string{621: "999"},
		AutoInstall: true,
		ConfigPath:  filepath.Join(tmpHome, "config.yaml"),
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if !res.PipeSent || len(res.AssuranceIssues) > 0 {
		t.Fatalf("expected install to be sent with no issues, got %+v", res)
	}
	if retries != 0 {
		t.Fatalf("successful install must not schedule a retry, got %d", retries)
	}
	data, err := os.ReadFile(pipePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != "install|620|0\n" {
		t.Fatalf("expected one install command, got %q", got)
	}
}

func TestPerformHandoffRetriesFailedInstall(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)
	stubHealthyAssurance(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("HUBCAP_API_KEY", "")
	_ = newTestPipe(t)

	fetchMRC = func(manifestID string) (string, error) { return "mrc-1", nil }
	oldInstall := installApp
	oldRetry := retryInstall
	t.Cleanup(func() {
		installApp = oldInstall
		retryInstall = oldRetry
	})
	installApp = func(int, int, ...string) error { return fmt.Errorf("write failed") }
	retries := 0
	retryInstall = func(string, int, time.Duration, ...string) { retries++ }

	res, err := PerformHandoff(HandoffOptions{
		AppID:       620,
		AppName:     "Portal 2",
		DepotKeys:   map[int]string{621: strings.Repeat("a", 64)},
		ManifestIDs: map[int]string{621: "999"},
		AutoInstall: true,
		ConfigPath:  filepath.Join(tmpHome, "config.yaml"),
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if res.PipeSent {
		t.Fatal("PipeSent must be false when the install command failed")
	}
	if retries != 1 {
		t.Fatalf("expected one retry after a failed install, got %d", retries)
	}
}

func TestPerformHandoffPreservesDLCData(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("HUBCAP_API_KEY", "")

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	mgr := install.ParseSLSConfig("")
	mgr.EnsureStandardSchema()
	mgr.SetDLCData(620, map[int]string{621: "Cached DLC", 622: "Cached DLC 2"})
	for _, id := range []int{620, 621, 622} {
		mgr.AddAppID("AppIds", id)
	}
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := appstate.Upsert(appstate.Record{
		AppID: 620,
		Achievements: appstate.AchievementState{
			CheckedAppIDs: []int{620, 623},
		},
	}); err != nil {
		t.Fatal(err)
	}

	res, err := PerformHandoff(HandoffOptions{AppID: 620, AppName: "Portal 2", ConfigPath: cfgPath})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	wantIDs := []int{621, 622, 623}
	if len(res.DLCAppIDs) != len(wantIDs) {
		t.Fatalf("expected merged DLC IDs %v, got %v", wantIDs, res.DLCAppIDs)
	}
	for _, id := range wantIDs {
		if !containsAppID(res.DLCAppIDs, id) {
			t.Fatalf("expected DLC %d in result, got %v", id, res.DLCAppIDs)
		}
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr = install.ParseSLSConfig(string(content))
	if ids := mgr.GetAppIDs("AppIds"); len(ids) != 0 {
		t.Fatalf("blacklist AppIds must not contain unlocked apps after handoff: %v", ids)
	}
	dlcData := mgr.GetDLCData(620)
	if len(dlcData) != len(wantIDs) || dlcData[621] != "Cached DLC" || dlcData[622] != "Cached DLC 2" {
		t.Fatalf("unexpected DlcData after handoff: %+v:\n%s", dlcData, content)
	}
}

func TestMergeDLCSourcesPrefersSpecificNames(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))

	opts := HandoffOptions{
		AppID:      620,
		DLCAppIDs:  []int{621},
		DLCDetails: map[int]string{621: "App 621"},
	}
	mgr := install.ParseSLSConfig("")
	mgr.SetDLCData(620, map[int]string{621: "Cached DLC"})

	mergeDLCSources(&opts, mgr, []int{621}, nil)
	if got := opts.DLCDetails[621]; got != "Cached DLC" {
		t.Fatalf("specific DLC name did not replace placeholder: %q", got)
	}
}

func TestResolveLuaToolsMetadataAddsDLCNames(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("LUATOOLS_TOKEN", "token")

	old := fetchLuaToolsManifest
	t.Cleanup(func() { fetchLuaToolsManifest = old })
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return &metadata.LuaToolsManifest{
			AppID:         appID,
			ExtraAppIDs:   []int{621},
			ExtraAppNames: map[int]string{621: "Lua DLC"},
		}, nil
	}

	opts := HandoffOptions{AppID: 620, DLCDetails: map[int]string{621: "App 621"}}
	resolveLuaToolsMetadata(&opts)
	if got := opts.DLCDetails[621]; got != "Lua DLC" {
		t.Fatalf("lua.tools DLC name was not applied: %q", got)
	}
}

func TestMergeHandoffOptionsReplacesPlaceholderDLCName(t *testing.T) {
	dst := &HandoffOptions{
		AppTokens:  map[int]string{},
		DLCDetails: map[int]string{621: "App 621"},
	}
	src := &HandoffOptions{
		AppTokens:  map[int]string{},
		DLCDetails: map[int]string{621: "Lua DLC"},
	}

	mergeHandoffOptions(dst, src)
	if got := dst.DLCDetails[621]; got != "Lua DLC" {
		t.Fatalf("specific DLC name did not replace placeholder: %q", got)
	}
}

func TestCleanZeroDepotACFWhitespaceVariants(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	steamRoot := filepath.Join(tmpHome, "steam")
	t.Setenv("STEAM_DIR", steamRoot)
	steamApps := filepath.Join(steamRoot, "steamapps")
	if err := os.MkdirAll(steamApps, 0755); err != nil {
		t.Fatal(err)
	}

	zeroACF := `"AppState"
{
  "appid" "620"
  "StateFlags" "4"
  "SizeOnDisk" "0"
  "BytesToDownload" "0"
  "InstalledDepots"
  {
  }
}`
	zeroPath := filepath.Join(steamApps, "appmanifest_620.acf")
	if err := os.WriteFile(zeroPath, []byte(zeroACF), 0644); err != nil {
		t.Fatal(err)
	}
	if !CleanZeroDepotACF(620) {
		t.Fatal("expected whitespace-variant zero-depot ACF to be cleaned")
	}
	if _, err := os.Stat(zeroPath); !os.IsNotExist(err) {
		t.Fatalf("zero-depot ACF was not removed: %v", err)
	}

	activeACF := `"AppState"
{
  "appid" "621"
  "StateFlags" "4"
  "SizeOnDisk" "0"
  "BytesToDownload" "1048576"
  "InstalledDepots"
  {
  }
}`
	activePath := filepath.Join(steamApps, "appmanifest_621.acf")
	if err := os.WriteFile(activePath, []byte(activeACF), 0644); err != nil {
		t.Fatal(err)
	}
	if CleanZeroDepotACF(621) {
		t.Fatal("active download must not be cleaned as a zero-depot install")
	}
	if _, err := os.Stat(activePath); err != nil {
		t.Fatalf("active ACF should not be deleted: %v", err)
	}
}

func TestResolveMRCIDsRunsLookupsConcurrently(t *testing.T) {
	oldFetchMRC := fetchMRC
	t.Cleanup(func() { fetchMRC = oldFetchMRC })

	var calls atomic.Int64
	release := make(chan struct{})
	fetchMRC = func(manifestID string) (string, error) {
		if calls.Add(1) == 2 {
			close(release)
		}
		select {
		case <-release:
		case <-time.After(2 * time.Second):
			t.Error("MRC lookups did not overlap")
		}
		return "1234567890" + manifestID[len(manifestID)-1:], nil
	}

	resolved := resolveMRCIDs(map[int]string{1: "manifest-a", 2: "manifest-b"}, nil)
	if len(resolved) != 2 {
		t.Fatalf("expected both MRCs to resolve, got %+v", resolved)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected two MRC lookups, got %d", calls.Load())
	}
}

func TestResolveMRCIDsReusesKnownCodes(t *testing.T) {
	oldFetchMRC := fetchMRC
	t.Cleanup(func() { fetchMRC = oldFetchMRC })

	var calls atomic.Int64
	fetchMRC = func(manifestID string) (string, error) {
		calls.Add(1)
		return "fresh-" + manifestID, nil
	}

	known := map[string]string{
		"manifest-a": "cached-a",
		"manifest-b": "cached-b",
	}
	resolved := resolveMRCIDs(map[int]string{
		1: "manifest-a",
		2: "manifest-b",
		3: "manifest-c",
	}, known)

	if calls.Load() != 1 {
		t.Fatalf("expected one MRC lookup, got %d", calls.Load())
	}
	if resolved["manifest-a"] != "cached-a" || resolved["manifest-b"] != "cached-b" {
		t.Fatalf("expected cached MRCs to be reused, got %+v", resolved)
	}
	if resolved["manifest-c"] != "fresh-manifest-c" {
		t.Fatalf("expected fresh MRC for unknown manifest, got %q", resolved["manifest-c"])
	}
}

func TestPerformHandoffSkipsLuaToolsWhenHubcapCoversSelection(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "test-key")
	t.Setenv("LUATOOLS_TOKEN", "test-token")

	oldHubcap := fetchHubcapPackage
	oldLuaTools := fetchLuaToolsManifest
	t.Cleanup(func() {
		fetchHubcapPackage = oldHubcap
		fetchLuaToolsManifest = oldLuaTools
	})

	key := strings.Repeat("a", 64)
	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		return &metadata.HubcapPackage{
			AppID:       appID,
			DepotKeys:   map[int]string{appID: key, 621: key},
			ManifestIDs: map[int]string{621: "111"},
		}, nil
	}
	luaCalls := 0
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		luaCalls++
		return &metadata.LuaToolsManifest{AppID: appID}, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	_, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Test",
		SelectedDepots:         map[int]bool{621: true},
		SelectionAuthoritative: true,
		ConfigPath:             cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if luaCalls != 0 {
		t.Fatalf("lua.tools should not be called when Hubcap covers the selection, got %d call(s)", luaCalls)
	}
}

func TestPerformHandoffFallsBackToLuaToolsWhenHubcapMissesSelectedDepot(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "test-key")
	t.Setenv("LUATOOLS_TOKEN", "test-token")

	oldHubcap := fetchHubcapPackage
	oldLuaTools := fetchLuaToolsManifest
	t.Cleanup(func() {
		fetchHubcapPackage = oldHubcap
		fetchLuaToolsManifest = oldLuaTools
	})

	key := strings.Repeat("a", 64)
	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		return &metadata.HubcapPackage{
			AppID:       appID,
			DepotKeys:   map[int]string{621: key},
			ManifestIDs: map[int]string{621: "111"},
		}, nil
	}
	luaCalls := 0
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		luaCalls++
		return &metadata.LuaToolsManifest{
			AppID:       appID,
			DepotKeys:   map[int]string{622: key},
			ManifestIDs: map[int]string{622: "222"},
		}, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	_, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Test",
		SelectedDepots:         map[int]bool{621: true, 622: true},
		SelectionAuthoritative: true,
		ConfigPath:             cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if luaCalls != 1 {
		t.Fatalf("expected one lua.tools fallback, got %d", luaCalls)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig(string(content))
	if got, ok := mgr.GetMapEntry("ManifestIds", "622"); !ok || got != "222" {
		t.Fatalf("missing fallback manifest for depot 622: %q (ok=%v)", got, ok)
	}
}

func TestPerformHandoffFallsBackToRyuu(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "test-key")
	t.Setenv("LUATOOLS_TOKEN", "test-token")
	t.Setenv("RYUU_AUTH_KEY", "ryuu-key")

	oldHubcap := fetchHubcapPackage
	oldLuaTools := fetchLuaToolsManifest
	oldRyuu := fetchRyuuManifest
	t.Cleanup(func() {
		fetchHubcapPackage = oldHubcap
		fetchLuaToolsManifest = oldLuaTools
		fetchRyuuManifest = oldRyuu
	})

	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		return &metadata.HubcapPackage{AppID: appID}, nil
	}
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return &metadata.LuaToolsManifest{AppID: appID}, nil
	}
	key := strings.Repeat("c", 64)
	fetchRyuuManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return &metadata.LuaToolsManifest{
			AppID:       appID,
			DepotKeys:   map[int]string{622: key},
			ManifestIDs: map[int]string{622: "333"},
		}, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Test",
		SelectedDepots:         map[int]bool{622: true},
		SelectionAuthoritative: true,
		ConfigPath:             cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if !strings.Contains(res.RyuuStatus, "applied 1 depot key(s)") {
		t.Fatalf("unexpected Ryuu status %q", res.RyuuStatus)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig(string(content))
	if got, ok := mgr.GetMapEntry("ManifestIds", "622"); !ok || got != "333" {
		t.Fatalf("missing Ryuu manifest for depot 622: %q (ok=%v)", got, ok)
	}
}

func TestPerformHandoffPrefersLuaToolsAndSkipsHubcap(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "test-key")
	t.Setenv("LUATOOLS_TOKEN", "test-token")
	t.Setenv("STM_METADATA_PRIORITY", "")

	oldHubcap := fetchHubcapPackage
	oldLuaTools := fetchLuaToolsManifest
	t.Cleanup(func() {
		fetchHubcapPackage = oldHubcap
		fetchLuaToolsManifest = oldLuaTools
	})

	key := strings.Repeat("a", 64)
	luaCalls := 0
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		luaCalls++
		return &metadata.LuaToolsManifest{
			AppID:       appID,
			DepotKeys:   map[int]string{621: key},
			ManifestIDs: map[int]string{621: "111"},
		}, nil
	}
	hubcapCalls := 0
	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		hubcapCalls++
		return &metadata.HubcapPackage{AppID: appID}, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Test",
		SelectedDepots:         map[int]bool{621: true},
		SelectionAuthoritative: true,
		ConfigPath:             cfgPath,
		MetadataPriority:       config.MetadataPriorityLuaTools,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if luaCalls != 1 {
		t.Fatalf("expected one lua.tools query, got %d", luaCalls)
	}
	if hubcapCalls != 0 {
		t.Fatalf("Hubcap should not be queried when lua.tools covers the selection, got %d call(s)", hubcapCalls)
	}
	if res.MetadataPriority != config.MetadataPriorityLuaTools {
		t.Fatalf("unexpected metadata priority %q", res.MetadataPriority)
	}
	if res.MetadataFallback != "" {
		t.Fatalf("unexpected fallback reason %q", res.MetadataFallback)
	}
}

func TestPerformHandoffLuaToolsFallsBackToHubcap(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "test-key")
	t.Setenv("LUATOOLS_TOKEN", "test-token")
	t.Setenv("STM_METADATA_PRIORITY", "")

	oldHubcap := fetchHubcapPackage
	oldLuaTools := fetchLuaToolsManifest
	t.Cleanup(func() {
		fetchHubcapPackage = oldHubcap
		fetchLuaToolsManifest = oldLuaTools
	})

	key := strings.Repeat("a", 64)
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return &metadata.LuaToolsManifest{
			AppID:       appID,
			DepotKeys:   map[int]string{622: key},
			ManifestIDs: map[int]string{622: "222"},
		}, nil
	}
	hubcapCalls := 0
	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		hubcapCalls++
		return &metadata.HubcapPackage{
			AppID:       appID,
			DepotKeys:   map[int]string{621: key},
			ManifestIDs: map[int]string{621: "111"},
		}, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Test",
		SelectedDepots:         map[int]bool{621: true, 622: true},
		SelectionAuthoritative: true,
		ConfigPath:             cfgPath,
		MetadataPriority:       config.MetadataPriorityLuaTools,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if hubcapCalls != 1 {
		t.Fatalf("expected one Hubcap fallback, got %d", hubcapCalls)
	}
	if !strings.Contains(res.MetadataFallback, "lua.tools") {
		t.Fatalf("expected lua.tools fallback reason, got %q", res.MetadataFallback)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig(string(content))
	if got, ok := mgr.GetMapEntry("ManifestIds", "621"); !ok || got != "111" {
		t.Fatalf("missing fallback manifest for depot 621: %q (ok=%v)", got, ok)
	}
}

func TestPerformHandoffLuaToolsPriorityFromEnvironment(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "test-key")
	t.Setenv("LUATOOLS_TOKEN", "test-token")
	t.Setenv("STM_METADATA_PRIORITY", "luatools")

	oldHubcap := fetchHubcapPackage
	oldLuaTools := fetchLuaToolsManifest
	t.Cleanup(func() {
		fetchHubcapPackage = oldHubcap
		fetchLuaToolsManifest = oldLuaTools
	})

	key := strings.Repeat("a", 64)
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		return &metadata.LuaToolsManifest{
			AppID:       appID,
			DepotKeys:   map[int]string{621: key},
			ManifestIDs: map[int]string{621: "111"},
		}, nil
	}
	hubcapCalls := 0
	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		hubcapCalls++
		return &metadata.HubcapPackage{AppID: appID}, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if _, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Test",
		SelectedDepots:         map[int]bool{621: true},
		SelectionAuthoritative: true,
		ConfigPath:             cfgPath,
	}); err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if hubcapCalls != 0 {
		t.Fatalf("expected environment priority to skip Hubcap, got %d call(s)", hubcapCalls)
	}
}

func TestPerformHandoffSkipsOwnedAdditionalApps(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "")
	t.Setenv("LUATOOLS_TOKEN", "")

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{
		AppID:       620,
		AppName:     "Test",
		DLCAppIDs:   []int{621, 622},
		OwnedAppIDs: map[int]bool{620: true, 621: true},
		ConfigPath:  cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if len(res.DLCAppIDs) != 2 {
		t.Fatalf("unexpected DLC result: %v", res.DLCAppIDs)
	}
	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig(string(content))
	apps := mgr.GetAppIDs("AdditionalApps")
	if containsAppID(apps, 620) || containsAppID(apps, 621) {
		t.Fatalf("owned AppIDs were injected into AdditionalApps: %v", apps)
	}
	if !containsAppID(apps, 622) {
		t.Fatalf("unowned DLC was not injected: %v", apps)
	}
}

func TestPerformHandoffReportsMissingSelectedDepots(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "")
	t.Setenv("LUATOOLS_TOKEN", "")

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Test",
		SelectedDepots:         map[int]bool{621: true},
		SelectionAuthoritative: true,
		ConfigPath:             cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if len(res.MissingDepots) != 1 || res.MissingDepots[0] != 621 {
		t.Fatalf("expected depot 621 to be reported missing, got %v", res.MissingDepots)
	}
}

func TestInstallStatus(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("STEAM_DIR", tmpHome)

	steamApps := filepath.Join(tmpHome, "steamapps")
	if err := os.MkdirAll(steamApps, 0755); err != nil {
		t.Fatal(err)
	}
	acf := `"AppState"
{
	"appid"		"620"
	"StateFlags"		"6"
	"SizeOnDisk"		"0"
	"BytesToDownload"		"1048576"
}`
	if err := os.WriteFile(filepath.Join(steamApps, "appmanifest_620.acf"), []byte(acf), 0644); err != nil {
		t.Fatal(err)
	}

	status, err := InstallStatus(620)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Started || status.Complete || status.Detail != "downloading" || status.BytesToDownload != 1048576 {
		t.Fatalf("unexpected install status: %+v", status)
	}
}

func TestScanInstallFailureLogsCorrelatesDepots(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("STEAM_DIR", tmpHome)

	steamApps := filepath.Join(tmpHome, "steamapps")
	if err := os.MkdirAll(steamApps, 0755); err != nil {
		t.Fatal(err)
	}
	acf := `"AppState"
{
	"appid"		"620"
	"InstalledDepots"
	{
		"621"
		{
			"manifest"	"333"
		}
	}
}`
	if err := os.WriteFile(filepath.Join(steamApps, "appmanifest_620.acf"), []byte(acf), 0644); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(tmpHome, "logs", "content_log.txt")
	if err := os.MkdirAll(filepath.Dir(logPath), 0755); err != nil {
		t.Fatal(err)
	}
	logLine := "depot/621/manifest/333/5 - manifest request received 401 (Unauthorized) HTTP response\n"
	if err := os.WriteFile(logPath, []byte(logLine), 0644); err != nil {
		t.Fatal(err)
	}

	if err := scanInstallFailureLogs(620, map[string]int64{logPath: 0}, true); err == nil {
		t.Fatal("expected correlated 401 to fail install")
	}
	if err := scanInstallFailureLogs(620, map[string]int64{logPath: 0}, false); err != nil {
		t.Fatalf("one-shot status must not treat stale correlated 401 as failure: %v", err)
	}

	unrelated := "depot/999/manifest/888/5 - manifest request received 401 (Unauthorized) HTTP response\n"
	if err := os.WriteFile(logPath, []byte(unrelated), 0644); err != nil {
		t.Fatal(err)
	}
	if err := scanInstallFailureLogs(620, map[string]int64{logPath: 0}, true); err != nil {
		t.Fatalf("unrelated 401 must not fail install: %v", err)
	}
}

func TestPerformHandoffAppliesImportedPins(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("STEAM_DIR", filepath.Join(tmpHome, ".local/share/Steam"))
	t.Setenv("HUBCAP_API_KEY", "")

	cacheDir := filepath.Join(tmpHome, ".local/share/Steam", "depotcache")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}

	keyA := strings.Repeat("a", 64)
	keyB := strings.Repeat("b", 64)
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	res, err := PerformHandoff(HandoffOptions{
		AppID:              620,
		AppName:            "Portal 2",
		DepotKeys:          map[int]string{620: keyA, 621: keyB},
		ManifestIDs:        map[int]string{621: "999"},
		ConfigPath:         cfgPath,
		ImportSource:       "Portal.lua",
		PinnedManifests:    map[int]string{621: "111"},
		PreservePins:       true,
		LocalManifestFiles: map[int][]byte{621: []byte("manifest-111")},
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if !strings.Contains(res.MetadataWarning, "overrides existing manifest 999") {
		t.Fatalf("unexpected metadata warning %q", res.MetadataWarning)
	}
	if res.ManifestsSeeded < 1 {
		t.Fatalf("expected imported manifest to be seeded: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "621_111.manifest")); err != nil {
		t.Fatalf("expected imported manifest file: %v", err)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig(string(content))
	if got, ok := mgr.GetMapEntry("ManifestIds", "621"); !ok || got != "111" {
		t.Fatalf("config ManifestIds[621] = %q (ok=%v):\n%s", got, ok, string(content))
	}

	ks, err := metadata.LoadKeyStore()
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := ks.GetManifestID(621); !ok || got != "111" {
		t.Fatalf("key store ManifestIds[621] = %q (ok=%v)", got, ok)
	}
}

func TestPerformHandoffPassesIgnoreMetadataBudget(t *testing.T) {
	stubNativeInstallDeps(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("HUBCAP_API_KEY", "test_key")
	t.Setenv("LUATOOLS_TOKEN", "token")

	oldHubcap := fetchHubcapPackage
	oldLuaTools := fetchLuaToolsManifest
	t.Cleanup(func() {
		fetchHubcapPackage = oldHubcap
		fetchLuaToolsManifest = oldLuaTools
	})

	hubcapIgnore := false
	luaIgnore := false
	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		hubcapIgnore = ignoreBudget
		return &metadata.HubcapPackage{AppID: appID}, nil
	}
	fetchLuaToolsManifest = func(appID int, ignoreBudget bool) (*metadata.LuaToolsManifest, error) {
		luaIgnore = ignoreBudget
		return &metadata.LuaToolsManifest{AppID: appID}, nil
	}

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	_, err := PerformHandoff(HandoffOptions{
		AppID:                620,
		AppName:              "Test Game",
		ConfigPath:           cfgPath,
		IgnoreMetadataBudget: true,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}
	if !hubcapIgnore || !luaIgnore {
		t.Fatalf("ignore-budget flag not propagated: hubcap=%t lua.tools=%t", hubcapIgnore, luaIgnore)
	}
}

func TestIgnoreMetadataBudgetFromEnv(t *testing.T) {
	t.Setenv("STM_METADATA_IGNORE_BUDGET", "")
	if IgnoreMetadataBudgetFromEnv() {
		t.Fatal("empty env must not ignore the budget")
	}
	t.Setenv("STM_METADATA_IGNORE_BUDGET", "1")
	if !IgnoreMetadataBudgetFromEnv() {
		t.Fatal("non-empty env must ignore the budget")
	}
}

func TestPerformHandoffAuthoritativeSelectionPrunesDLCs(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("HUBCAP_API_KEY", "")

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	mgr := install.ParseSLSConfig("")
	mgr.EnsureStandardSchema()
	mgr.SetDLCData(620, map[int]string{621: "DLC One", 622: "DLC Two"})
	for _, id := range []int{620, 621, 622} {
		mgr.AddAppID("AdditionalApps", id)
	}
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		t.Fatal(err)
	}

	_, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Portal 2",
		DLCAppIDs:              []int{621},
		DLCDetails:             map[int]string{621: "DLC One"},
		DepotKeys:              map[int]string{621: strings.Repeat("a", 64)},
		ManifestIDs:            map[int]string{621: "9876543210987654321"},
		SelectedDepots:         map[int]bool{621: true},
		SelectionAuthoritative: true,
		ConfigPath:             cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr = install.ParseSLSConfig(string(content))
	if dlcData := mgr.GetDLCData(620); len(dlcData) != 1 || dlcData[621] != "DLC One" {
		t.Fatalf("unexpected DlcData: %+v", dlcData)
	}
	if ids := mgr.GetAppIDs("AdditionalApps"); containsAppID(ids, 622) {
		t.Fatalf("deselected DLC 622 remained in AdditionalApps: %v", ids)
	}
}

func TestFilterSelectedDepotMaps(t *testing.T) {
	opts := HandoffOptions{
		SelectedDepots:     map[int]bool{621: true},
		DepotKeys:          map[int]string{621: "a", 622: "b"},
		ManifestIDs:        map[int]string{621: "1", 622: "2"},
		PinnedManifests:    map[int]string{621: "1", 622: "2"},
		LocalManifestFiles: map[int][]byte{621: []byte("a"), 622: []byte("b")},
	}
	filterSelectedDepotMaps(&opts)
	if len(opts.DepotKeys) != 1 || opts.DepotKeys[621] == "" {
		t.Fatalf("unexpected depot keys: %+v", opts.DepotKeys)
	}
	if len(opts.ManifestIDs) != 1 || opts.ManifestIDs[621] == "" {
		t.Fatalf("unexpected manifests: %+v", opts.ManifestIDs)
	}
	if len(opts.PinnedManifests) != 1 || opts.PinnedManifests[621] == "" {
		t.Fatalf("unexpected pinned manifests: %+v", opts.PinnedManifests)
	}
	if len(opts.LocalManifestFiles) != 1 || len(opts.LocalManifestFiles[621]) == 0 {
		t.Fatalf("unexpected local manifests: %+v", opts.LocalManifestFiles)
	}
}

func TestFilterSelectedDepotMapsEmptyDoesNotDropMaps(t *testing.T) {
	opts := HandoffOptions{
		SelectedDepots: map[int]bool{},
		DepotKeys:      map[int]string{621: "a"},
		ManifestIDs:    map[int]string{621: "1"},
	}
	filterSelectedDepotMaps(&opts)
	if len(opts.DepotKeys) != 1 || len(opts.ManifestIDs) != 1 {
		t.Fatalf("empty selection must not drop depot maps: %+v", opts)
	}
}

func TestPerformHandoffPreservesUnlistedDLCsWhenDLCListIncomplete(t *testing.T) {
	stubNativeInstallDeps(t)
	disableDepotSources(t)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("HUBCAP_API_KEY", "")

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	mgr := install.ParseSLSConfig("")
	mgr.EnsureStandardSchema()
	mgr.SetDLCData(620, map[int]string{621: "DLC One", 622: "DLC Two"})
	for _, id := range []int{620, 621, 622} {
		mgr.AddAppID("AdditionalApps", id)
	}
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		t.Fatal(err)
	}

	_, err := PerformHandoff(HandoffOptions{
		AppID:                  620,
		AppName:                "Portal 2",
		SelectionAuthoritative: true,
		PreserveUnlistedDLCs:   true,
		ConfigPath:             cfgPath,
	})
	if err != nil {
		t.Fatalf("PerformHandoff failed: %v", err)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr = install.ParseSLSConfig(string(content))
	if dlcData := mgr.GetDLCData(620); len(dlcData) != 2 {
		t.Fatalf("expected existing DLCs preserved, got %+v", dlcData)
	}
	if ids := mgr.GetAppIDs("AdditionalApps"); !containsAppID(ids, 622) {
		t.Fatalf("expected existing DLC 622 preserved, got %v", ids)
	}
}

func TestSyncDepotBlacklistTracksSelection(t *testing.T) {
	mgr := install.ParseSLSConfig("")
	opts := HandoffOptions{
		SelectedDepots: map[int]bool{
			100: true,
			200: false,
			300: false,
		},
	}
	catalog := []metadata.AppDepot{
		{ID: 100},
		{ID: 200},
		{ID: 300, Shared: true},
	}

	syncDepotBlacklist(&opts, mgr, catalog)
	ids := mgr.GetAppIDs("DepotBlacklist")
	if containsAppID(ids, 100) {
		t.Fatalf("selected depot was blacklisted: %v", ids)
	}
	if !containsAppID(ids, 200) {
		t.Fatalf("deselected depot was not blacklisted: %v", ids)
	}
	if containsAppID(ids, 300) {
		t.Fatalf("shared depot was blacklisted: %v", ids)
	}

	opts.SelectedDepots[100] = false
	opts.SelectedDepots[200] = true
	syncDepotBlacklist(&opts, mgr, catalog)
	ids = mgr.GetAppIDs("DepotBlacklist")
	if !containsAppID(ids, 100) || containsAppID(ids, 200) {
		t.Fatalf("blacklist did not follow selection changes: %v", ids)
	}
}

func TestBlacklistedDepotsAreFilteredAndApplied(t *testing.T) {
	key := strings.Repeat("a", 64)
	opts := HandoffOptions{
		BlacklistedDepots: []int{2050652},
		DepotKeys:         map[int]string{2050652: key, 2050651: key},
		ManifestIDs:       map[int]string{2050652: "1", 2050651: "2"},
		PinnedManifests:   map[int]string{2050652: "1", 2050651: "2"},
		LocalManifestFiles: map[int][]byte{
			2050652: []byte("blacklisted"),
			2050651: []byte("kept"),
		},
		SelectedDepots: map[int]bool{2050652: true, 2050651: true},
	}

	filterBlacklistedDepots(&opts)
	if _, ok := opts.DepotKeys[2050652]; ok {
		t.Fatal("blacklisted depot key was not removed")
	}
	if _, ok := opts.ManifestIDs[2050652]; ok {
		t.Fatal("blacklisted depot manifest was not removed")
	}
	if _, ok := opts.PinnedManifests[2050652]; ok {
		t.Fatal("blacklisted depot pin was not removed")
	}
	if _, ok := opts.LocalManifestFiles[2050652]; ok {
		t.Fatal("blacklisted depot manifest file was not removed")
	}
	if opts.SelectedDepots[2050652] {
		t.Fatal("blacklisted depot remained selected")
	}
	if _, ok := opts.DepotKeys[2050651]; !ok {
		t.Fatal("non-blacklisted depot key was removed")
	}

	mgr := install.ParseSLSConfig("")
	mgr.AddAppID("AdditionalDepots", 2050652)
	mgr.SetMapEntry("ManifestIds", "2050652", "1")
	mgr.SetMapEntry("DecryptionKeys", "2050652", key)
	applyBlacklistedDepots(&opts, mgr)

	if !containsAppID(mgr.GetAppIDs("DepotBlacklist"), 2050652) {
		t.Fatalf("blacklisted depot missing from DepotBlacklist: %v", mgr.GetAppIDs("DepotBlacklist"))
	}
	if containsAppID(mgr.GetAppIDs("AdditionalDepots"), 2050652) {
		t.Fatalf("blacklisted depot remained in AdditionalDepots: %v", mgr.GetAppIDs("AdditionalDepots"))
	}
	if _, ok := mgr.GetMapEntry("ManifestIds", "2050652"); ok {
		t.Fatal("blacklisted depot manifest remained in config")
	}
	if _, ok := mgr.GetMapEntry("DecryptionKeys", "2050652"); ok {
		t.Fatal("blacklisted depot key remained in config")
	}
}

func TestResetSourceDepotBlacklistClearsCatalogEntries(t *testing.T) {
	mgr := install.ParseSLSConfig("")
	mgr.AddAppID("DepotBlacklist", 2050652)
	mgr.AddAppID("DepotBlacklist", 999999)
	catalog := []metadata.AppDepot{{ID: 2050652}, {ID: 2050651}}

	opts := HandoffOptions{ImportSource: "game.lua"}
	resetSourceDepotBlacklist(&opts, mgr, catalog)

	ids := mgr.GetAppIDs("DepotBlacklist")
	if containsAppID(ids, 2050652) {
		t.Fatalf("stale source blacklist entry was not cleared: %v", ids)
	}
	if !containsAppID(ids, 999999) {
		t.Fatalf("unrelated blacklist entry was removed: %v", ids)
	}

	mgr.AddAppID("DepotBlacklist", 2050652)
	opts.ImportSource = ""
	resetSourceDepotBlacklist(&opts, mgr, catalog)
	if !containsAppID(mgr.GetAppIDs("DepotBlacklist"), 2050652) {
		t.Fatal("blacklist was cleared without an import source")
	}
}

func TestListUnlockedAppsDoesNotCreateConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	apps, err := ListUnlockedApps()
	if err != nil {
		t.Fatalf("ListUnlockedApps failed: %v", err)
	}
	if len(apps) != 0 {
		t.Fatalf("expected no apps without a config, got %v", apps)
	}

	cfgPath := filepath.Join(home, ".config", "SLSsteam", "config.yaml")
	if _, statErr := os.Stat(cfgPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected no config to be created, stat error: %v", statErr)
	}
}

func TestApplyHubcapMetadataSkipsUncoveredDownload(t *testing.T) {
	t.Setenv("HUBCAP_API_KEY", "test-key")
	oldStatus := fetchHubcapAppStatus
	oldContents := fetchHubcapContents
	oldPackage := fetchHubcapPackage
	t.Cleanup(func() {
		fetchHubcapAppStatus = oldStatus
		fetchHubcapContents = oldContents
		fetchHubcapPackage = oldPackage
	})

	fetchHubcapAppStatus = func(appID int) (*metadata.HubcapAppStatus, error) {
		return &metadata.HubcapAppStatus{ManifestFileExists: true}, nil
	}
	fetchHubcapContents = func(appID int) (*metadata.HubcapManifestContents, error) {
		return &metadata.HubcapManifestContents{Manifests: []metadata.HubcapDepotManifest{{DepotID: "621"}}}, nil
	}
	downloads := 0
	fetchHubcapPackage = func(appID int, apiKey string, ignoreBudget bool) (*metadata.HubcapPackage, error) {
		downloads++
		return &metadata.HubcapPackage{AppID: appID}, nil
	}

	opts := &HandoffOptions{
		AppID:          620,
		SelectedDepots: map[int]bool{622: true},
		DepotKeys:      map[int]string{},
		ManifestIDs:    map[int]string{},
		AppTokens:      map[int]string{},
	}
	status, ready, reason, pkg := applyHubcapMetadata(opts)
	if ready || pkg != nil || downloads != 0 {
		t.Fatalf("expected uncovered preflight to skip download, status=%q ready=%t reason=%q downloads=%d", status, ready, reason, downloads)
	}
	if !strings.Contains(reason, "does not cover") {
		t.Fatalf("unexpected reason: %q", reason)
	}
}

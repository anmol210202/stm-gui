package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSLSConfigManagerAceSLSDefaults(t *testing.T) {
	initial := `# User comment
API: no
DisableUpdates: no
UseWhitelist: yes
AppIds:
- 440
AppTokens:
  7: first
LaunchOptions:
  440: "old_option"
`
	mgr := ParseSLSConfig(initial)

	added := mgr.EnsureStandardSchema()
	if len(added) == 0 {
		t.Fatal("expected missing keys to be reported")
	}

	api, ok := mgr.GetScalar("API")
	if !ok || api != "yes" {
		t.Errorf("expected API: yes, got %q (ok=%v)", api, ok)
	}
	updates, ok := mgr.GetScalar("DisableUpdates")
	if !ok || updates != "yes" {
		t.Errorf("expected DisableUpdates: yes, got %q (ok=%v)", updates, ok)
	}
	whitelist, ok := mgr.GetScalar("UseWhitelist")
	if !ok || whitelist != "yes" {
		t.Errorf("expected user value UseWhitelist: yes to be preserved, got %q", whitelist)
	}

	serialized := mgr.Serialize()
	if !strings.Contains(serialized, "- 440") {
		t.Errorf("expected AppIds entry to be preserved: %s", serialized)
	}
	if !strings.Contains(serialized, "  7: first") {
		t.Errorf("expected AppTokens entry to be preserved: %s", serialized)
	}

	if !mgr.SetLaunchOption(440, `WINEDLLOVERRIDES="voices38=n,b" %command%`) {
		t.Error("expected launch option update to report a change")
	}
	launchOption, ok := mgr.GetLaunchOption(440)
	if !ok || launchOption != `WINEDLLOVERRIDES="voices38=n,b" %command%` {
		t.Errorf("unexpected launch option: %q", launchOption)
	}

	if !mgr.RemoveLaunchOption(440) {
		t.Error("expected launch option removal to report a change")
	}
	if _, ok := mgr.GetLaunchOption(440); ok {
		t.Error("expected launch option to be removed")
	}
	if !strings.Contains(mgr.Serialize(), "- 440") {
		t.Error("removing a launch option changed AppIds")
	}
}

func TestSLSConfigManagerAdditionalAppsList(t *testing.T) {
	initial := `AdditionalApps:
  440: "Owned Elsewhere"
AppIds:
- 440
`
	mgr := ParseSLSConfig(initial)
	mgr.EnsureStandardSchema()

	serialized := mgr.Serialize()
	if !strings.Contains(serialized, "- 440") {
		t.Fatalf("expected list-style AdditionalApps entry: %s", serialized)
	}
	if strings.Contains(serialized, `440: ""`) {
		t.Fatalf("map-style AdditionalApps entry survived normalization: %s", serialized)
	}

	ids := mgr.GetAppIDs("AdditionalApps")
	if len(ids) != 1 || ids[0] != 440 {
		t.Fatalf("unexpected AdditionalApps IDs: %v", ids)
	}

	if !mgr.AddAppID("AdditionalApps", 620) {
		t.Fatal("expected AdditionalApps ID to be added")
	}
	serialized = mgr.Serialize()
	if strings.Count(serialized, "- 620") != 1 {
		t.Fatalf("expected one list-style AdditionalApps entry for 620: %s", serialized)
	}

	ids = mgr.GetAppIDs("AdditionalApps")
	if len(ids) != 2 || ids[0] != 440 || ids[1] != 620 {
		t.Fatalf("unexpected AdditionalApps IDs after add: %v", ids)
	}

	if !mgr.RemoveAppID("AdditionalApps", 620) {
		t.Fatal("expected AdditionalApps ID to be removed")
	}
	if ids = mgr.GetAppIDs("AdditionalApps"); len(ids) != 1 || ids[0] != 440 {
		t.Fatalf("unexpected AdditionalApps IDs after remove: %v", ids)
	}
}

func TestSLSConfigManagerSyncUnlockedAppIDsBlacklist(t *testing.T) {
	mgr := ParseSLSConfig(`UseWhitelist: no
AdditionalApps:
- 620
AppIds:
- 440
- 620
`)

	if changed := mgr.SyncUnlockedAppIDs(); changed != 1 {
		t.Fatalf("expected 1 AppID to be removed from AppIds, got %d", changed)
	}

	if ids := mgr.GetAppIDs("AppIds"); len(ids) != 1 || !containsInstallAppID(ids, 440) {
		t.Fatalf("unexpected AppIds after sync: %v", ids)
	}
	if ids := mgr.GetAppIDs("AdditionalApps"); len(ids) != 1 || !containsInstallAppID(ids, 620) {
		t.Fatalf("unexpected AdditionalApps after sync: %v", ids)
	}
}

func TestSLSConfigManagerSyncUnlockedAppIDsWhitelistTrue(t *testing.T) {
	mgr := ParseSLSConfig(`UseWhitelist: true
AdditionalApps:
- 620
AppIds:
- 440
`)

	if changed := mgr.SyncUnlockedAppIDs(); changed != 2 {
		t.Fatalf("expected 2 AppIDs to be added, got %d", changed)
	}
	if ids := mgr.GetAppIDs("AppIds"); len(ids) != 2 || !containsInstallAppID(ids, 620) {
		t.Fatalf("unexpected AppIds after whitelist sync: %v", ids)
	}
}

func TestSLSConfigManagerDLCDataNonstandardIndent(t *testing.T) {
	mgr := ParseSLSConfig(`DlcData:
    620:
        621: "DLC One"
`)

	got := mgr.GetDLCData(620)
	if len(got) != 1 || got[621] != "DLC One" {
		t.Fatalf("unexpected DLC data: %+v", got)
	}
}

func TestSLSConfigManagerSyncUnlockedAppIDsWhitelist(t *testing.T) {
	mgr := ParseSLSConfig(`UseWhitelist: yes
AdditionalApps:
- 620
AppIds:
- 440
`)

	if changed := mgr.SyncUnlockedAppIDs(); changed != 2 {
		t.Fatalf("expected 2 AppIDs to be added, got %d", changed)
	}

	for _, section := range []string{"AppIds", "AdditionalApps"} {
		ids := mgr.GetAppIDs(section)
		if len(ids) != 2 || !containsInstallAppID(ids, 440) || !containsInstallAppID(ids, 620) {
			t.Fatalf("unexpected %s IDs after sync: %v", section, ids)
		}
	}
}

func containsInstallAppID(ids []int, want int) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestSLSConfigManagerDLCData(t *testing.T) {
	mgr := ParseSLSConfig(`DlcData:
  620:
    621: "Old name"
AppIds:
- 620
`)
	mgr.EnsureStandardSchema()

	got := mgr.GetDLCData(620)
	if len(got) != 1 || got[621] != "Old name" {
		t.Fatalf("unexpected initial DLC data: %+v", got)
	}

	if !mgr.SetDLCData(620, map[int]string{621: "DLC One", 622: "DLC Two"}) {
		t.Fatal("expected DLC data update to report a change")
	}
	if !mgr.SetDLCData(440, map[int]string{441: "Other DLC"}) {
		t.Fatal("expected second parent to be added")
	}

	serialized := mgr.Serialize()
	for _, want := range []string{
		"  620:",
		`    621: "DLC One"`,
		`    622: "DLC Two"`,
		"  440:",
		`    441: "Other DLC"`,
	} {
		if !strings.Contains(serialized, want) {
			t.Fatalf("expected %q in config:\n%s", want, serialized)
		}
	}

	got = mgr.GetDLCData(620)
	if len(got) != 2 || got[621] != "DLC One" || got[622] != "DLC Two" {
		t.Fatalf("unexpected updated DLC data: %+v", got)
	}
	if got = mgr.GetDLCData(440); len(got) != 1 || got[441] != "Other DLC" {
		t.Fatalf("second parent was not preserved: %+v", got)
	}

	if !mgr.SetDLCData(620, nil) {
		t.Fatal("expected DLC data removal to report a change")
	}
	if got = mgr.GetDLCData(620); len(got) != 0 {
		t.Fatalf("expected DLC data to be removed, got %+v", got)
	}
	if got = mgr.GetDLCData(440); len(got) != 1 || got[441] != "Other DLC" {
		t.Fatalf("removing one parent changed another: %+v", got)
	}
}

func TestSLSConfigManagerDuplicateHandling(t *testing.T) {
	mgr := ParseSLSConfig(`API: no
API: yes
AppIds:
- 440
- 440
AppTokens:
  7: first
  7: second
LaunchOptions:
  440: "old"
  440: "old"
`)

	mgr.EnsureStandardSchema()
	serialized := mgr.Serialize()
	if count := strings.Count(serialized, "API: "); count != 1 {
		t.Errorf("expected one API entry, got %d: %s", count, serialized)
	}

	if !mgr.AddAppID("AppIds", 440) {
		t.Error("expected duplicate AppID cleanup to report a change")
	}
	if count := strings.Count(mgr.Serialize(), "- 440"); count != 1 {
		t.Errorf("expected one AppIds entry, got %d", count)
	}

	if !mgr.SetMapEntry("AppTokens", "7", "final") {
		t.Error("expected duplicate map entry cleanup to report a change")
	}
	value, ok := mgr.GetMapEntry("AppTokens", "7")
	if !ok || value != "final" {
		t.Errorf("unexpected map value: %q (ok=%v)", value, ok)
	}
	if count := strings.Count(mgr.Serialize(), "  7: "); count != 1 {
		t.Errorf("expected one map entry, got %d", count)
	}

	if !mgr.SetLaunchOption(440, "old") {
		t.Error("expected duplicate launch option cleanup to report a change")
	}
	if count := strings.Count(mgr.Serialize(), "  440: "); count != 1 {
		t.Errorf("expected one launch option entry, got %d", count)
	}
}

func TestSLSConfigManagerEnsureStandardSchemaKeys(t *testing.T) {
	mgr := ParseSLSConfig("")
	mgr.EnsureStandardSchema()

	wantKeys := []string{
		"DisableFamilyShareLock", "UseWhitelist", "DisableCloud", "DisableUpdates",
		"MaxSchemaTries", "WarnHashMissmatch", "NotifyInit", "API", "Plugins",
		"SafeMode", "FakeName", "FakeEmail", "FakeWalletBalance", "LogLevels",
		"DumpClientInterfaces", "ExtendedLogging", "AppIds", "AdditionalApps",
		"DlcData", "DenuvoGames", "LaunchOptions", "FakeOffline", "DepotBlacklist",
		"FakeAppIds", "ManifestIds", "AppTokens", "CDKeys", "IdleStatus",
		"GameTitles", "SubscriptionTimestamps", "SteamIdOverride",
	}
	gotKeys := topLevelYAMLKeys(mgr.Serialize())
	if len(gotKeys) != len(wantKeys) {
		t.Fatalf("unexpected keys: %v", gotKeys)
	}
	for i := range wantKeys {
		if gotKeys[i] != wantKeys[i] {
			t.Fatalf("unexpected keys: %v", gotKeys)
		}
	}
}

func TestSLSConfigManagerBackfillsOfficialLoaderFields(t *testing.T) {
	initial := "UseWhitelist: yes\nAppIds:\n- 440\n"
	mgr := ParseSLSConfig(initial)
	mgr.EnsureStandardSchema()
	serialized := mgr.Serialize()

	for _, section := range []string{
		"FakeOffline", "DepotBlacklist", "FakeAppIds", "ManifestIds",
		"AppTokens", "CDKeys", "IdleStatus", "GameTitles",
		"SubscriptionTimestamps", "SteamIdOverride",
	} {
		if !strings.Contains(serialized, section+":") {
			t.Errorf("expected %s to be backfilled: %s", section, serialized)
		}
	}
	if value, ok := mgr.GetMapEntry("IdleStatus", "AppId"); !ok || value != "0" {
		t.Errorf("unexpected IdleStatus AppId: %q (ok=%v)", value, ok)
	}
	if value, ok := mgr.GetMapEntry("IdleStatus", "Title"); !ok || value != `""` {
		t.Errorf("unexpected IdleStatus Title: %q (ok=%v)", value, ok)
	}
}

func TestSLSConfigManagerPreservesNativePluginSections(t *testing.T) {
	content := `AdditionalDepots:
- 4348911
DecryptionKeys:
  4348911: abcdef
AppTokens:
  4348910: 12345
`
	mgr := ParseSLSConfig(content)
	mgr.EnsureStandardSchema()
	serialized := mgr.Serialize()

	if !containsInstallAppID(mgr.GetAppIDs("AdditionalDepots"), 4348911) {
		t.Fatalf("AdditionalDepots was dropped: %s", serialized)
	}
	if value, ok := mgr.GetMapEntry("DecryptionKeys", "4348911"); !ok || value != "abcdef" {
		t.Fatalf("DecryptionKeys was dropped: %q (ok=%v)\n%s", value, ok, serialized)
	}
	if value, ok := mgr.GetMapEntry("AppTokens", "4348910"); !ok || value != "12345" {
		t.Fatalf("AppTokens was dropped: %q (ok=%v)\n%s", value, ok, serialized)
	}
}

func TestSLSConfigManagerNormalizesLegacyMoonConfig(t *testing.T) {
	legacy := `AdditionalApps:
  440: ""
  620: ""
DecryptionKeys:
  570: legacy-key
ManifestIds:
  570: 12345
LogLevels: 0x90
SafeMode: yes
PlayNotOwnedGames: yes
Achievements: true
LogLevel: 2
`
	mgr := ParseSLSConfig(legacy)
	mgr.EnsureStandardSchema()
	serialized := mgr.Serialize()

	for _, key := range []string{"PlayNotOwnedGames", "Achievements", "LogLevel:"} {
		if strings.Contains(serialized, key) {
			t.Errorf("obsolete key %s survived normalization: %s", key, serialized)
		}
	}
	for _, want := range []string{"DecryptionKeys:", "ManifestIds:", "LogLevels: 0x90", "SafeMode: yes"} {
		if !strings.Contains(serialized, want) {
			t.Errorf("valid AceSLS setting %q was dropped: %s", want, serialized)
		}
	}
	for _, id := range []string{"440", "620"} {
		if !strings.Contains(serialized, fmt.Sprintf("- %s", id)) {
			t.Errorf("AdditionalApps %s was not converted to list style: %s", id, serialized)
		}
	}
	if strings.Contains(serialized, `440: ""`) {
		t.Errorf("AdditionalApps still contains map-style entries: %s", serialized)
	}

	ids := mgr.GetAppIDs("AdditionalApps")
	if len(ids) != 2 || ids[0] != 440 || ids[1] != 620 {
		t.Fatalf("unexpected normalized AdditionalApps IDs: %v", ids)
	}
}

func TestSLSConfigSaveWithBackup(t *testing.T) {
	tempDir := t.TempDir()
	cfgPath := filepath.Join(tempDir, "config.yaml")

	initial := "UseWhitelist: no\n"
	if err := os.WriteFile(cfgPath, []byte(initial), 0644); err != nil {
		t.Fatal(err)
	}

	mgr := ParseSLSConfig(initial)
	mgr.SetScalar("UseWhitelist", "yes")
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		t.Fatalf("SaveWithBackup failed: %v", err)
	}

	current, err := os.ReadFile(cfgPath)
	if err != nil || !strings.Contains(string(current), "UseWhitelist: yes") {
		t.Errorf("expected updated content in primary file: %s", string(current))
	}
	backup, err := os.ReadFile(cfgPath + ".stm.bak")
	if err != nil || !strings.Contains(string(backup), "UseWhitelist: no") {
		t.Errorf("expected backup file to have initial content: %s", string(backup))
	}
}

func TestSLSConfigSaveWithBackupIsAtomic(t *testing.T) {
	tempDir := t.TempDir()
	cfgPath := filepath.Join(tempDir, "config.yaml")

	mgr := ParseSLSConfig("UseWhitelist: no\n")
	for i := 0; i < 10; i++ {
		mgr.SetScalar("UseWhitelist", "yes")
		if err := mgr.SaveWithBackup(cfgPath); err != nil {
			t.Fatalf("SaveWithBackup failed: %v", err)
		}
	}

	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".stm-config-") {
			t.Fatalf("temporary config file was left behind: %s", entry.Name())
		}
	}

	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("unexpected config permissions: %o", info.Mode().Perm())
	}
}

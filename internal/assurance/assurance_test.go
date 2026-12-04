package assurance

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"stm/internal/cheevo"
	"stm/internal/cloud"
	"stm/internal/steam"
)

func stubAssurance(t *testing.T) {
	t.Helper()

	origCloudStatus := getCloudStatus
	origCloudConfig := getCloudConfig
	origSteamRunning := steam.IsSteamRunning
	origSLSInjected := steam.IsSLSsteamInjectedInRunningSteam
	origCloudInjected := steam.IsCloudRedirectInjectedInRunningSteam
	origFindSteamDir := findSteamDir
	origDetectArch := detectSteamArch
	origDetectClass := detectElfClass
	origFindAccounts := findSteamAccountIDs
	origGenerate := generateForApp
	origAPIKey := getSteamAPIKey
	origFindInstalled := findInstalledAppIDs
	origLoadSkips := loadAchievementSkips
	origSchemaFetch := schemaFetchEnabled

	t.Cleanup(func() {
		getCloudStatus = origCloudStatus
		getCloudConfig = origCloudConfig
		steam.IsSteamRunning = origSteamRunning
		steam.IsSLSsteamInjectedInRunningSteam = origSLSInjected
		steam.IsCloudRedirectInjectedInRunningSteam = origCloudInjected
		findSteamDir = origFindSteamDir
		detectSteamArch = origDetectArch
		detectElfClass = origDetectClass
		findSteamAccountIDs = origFindAccounts
		generateForApp = origGenerate
		getSteamAPIKey = origAPIKey
		findInstalledAppIDs = origFindInstalled
		loadAchievementSkips = origLoadSkips
		schemaFetchEnabled = origSchemaFetch
	})

	schemaFetchEnabled = func() bool { return false }
}

func TestCheckSavesReady(t *testing.T) {
	stubAssurance(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	cfgDir := filepath.Join(home, ".config/SLSsteam")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte("API: yes\nDisableCloud: no\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cloudCfgDir := filepath.Join(home, ".config/CloudRedirect")
	if err := os.MkdirAll(cloudCfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	cloudCfg := `{"provider":"gdrive","stats_sync_enabled":true,"sync_achievements":true,"sync_playtime":true}`
	if err := os.WriteFile(filepath.Join(cloudCfgDir, "config.json"), []byte(cloudCfg), 0644); err != nil {
		t.Fatal(err)
	}
	hookDir := filepath.Join(home, ".local/share/CloudRedirect")
	if err := os.MkdirAll(hookDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "cloud_redirect.so"), []byte("hook"), 0755); err != nil {
		t.Fatal(err)
	}

	getCloudConfig = cloud.GetCloudConfig
	getCloudStatus = func() (*cloud.CloudStatus, error) {
		return &cloud.CloudStatus{
			Provider:      "gdrive",
			Authenticated: true,
			AccountID:     "123",
			CLIInstalled:  true,
			Apps:          []cloud.CloudApp{{AppID: 620, AccountID: "123"}},
		}, nil
	}
	findSteamDir = func() (string, error) { return filepath.Join(home, ".local/share/Steam"), nil }
	detectSteamArch = func(string) string { return "x86_64" }
	detectElfClass = func(string) (int, error) { return 64, nil }
	steam.IsSteamRunning = func() bool { return false }

	status := CheckSaves()
	if !status.Ready {
		t.Fatalf("expected saves ready, got issues: %v", status.Issues)
	}
	if status.AccountID != "123" {
		t.Fatalf("unexpected account ID %q", status.AccountID)
	}
}

func TestCheckSavesUsesCustomXDGHome(t *testing.T) {
	stubAssurance(t)
	home := t.TempDir()
	dataHome := filepath.Join(home, "xdg-data")
	configHome := filepath.Join(home, "xdg-config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("XDG_CONFIG_HOME", configHome)

	slsCfgDir := filepath.Join(configHome, "SLSsteam")
	if err := os.MkdirAll(slsCfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slsCfgDir, "config.yaml"), []byte("API: yes\nDisableCloud: no\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cloudCfgDir := filepath.Join(configHome, "CloudRedirect")
	if err := os.MkdirAll(cloudCfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cloudCfgDir, "config.json"), []byte(`{"provider":"gdrive"}`), 0644); err != nil {
		t.Fatal(err)
	}
	hookDir := filepath.Join(dataHome, "CloudRedirect")
	if err := os.MkdirAll(hookDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "cloud_redirect.so"), []byte("hook"), 0755); err != nil {
		t.Fatal(err)
	}

	getCloudConfig = cloud.GetCloudConfig
	getCloudStatus = func() (*cloud.CloudStatus, error) {
		return &cloud.CloudStatus{Authenticated: true, CLIInstalled: true, AccountID: "123"}, nil
	}
	findSteamDir = func() (string, error) { return filepath.Join(dataHome, "Steam"), nil }
	detectSteamArch = func(string) string { return "x86_64" }
	detectElfClass = func(string) (int, error) { return 64, nil }
	steam.IsSteamRunning = func() bool { return false }

	status := CheckSaves()
	if !status.Ready {
		t.Fatalf("expected saves ready with custom XDG roots, got issues: %v", status.Issues)
	}
}

func TestCheckSavesReportsCriticalIssues(t *testing.T) {
	stubAssurance(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	cfgDir := filepath.Join(home, ".config/SLSsteam")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte("DisableCloud: yes\n"), 0644); err != nil {
		t.Fatal(err)
	}

	getCloudConfig = func() (*cloud.CloudConfig, error) {
		return &cloud.CloudConfig{
			Provider:         "gdrive",
			StatsSyncEnabled: false,
			SyncAchievements: false,
			SyncPlaytime:     false,
		}, nil
	}
	getCloudStatus = func() (*cloud.CloudStatus, error) {
		return &cloud.CloudStatus{Authenticated: false, CLIInstalled: false}, nil
	}
	findSteamDir = func() (string, error) { return "", errors.New("no steam") }
	steam.IsSteamRunning = func() bool { return false }

	status := CheckSaves()
	if status.Ready {
		t.Fatal("expected saves to be unavailable")
	}
	joined := strings.Join(status.Issues, "\n")
	for _, want := range []string{"DisableCloud: yes", "hook is not installed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected issue containing %q, got: %s", want, joined)
		}
	}
	warnings := strings.Join(status.Warnings, "\n")
	for _, want := range []string{"not authenticated", "not installed"} {
		if !strings.Contains(warnings, want) {
			t.Fatalf("expected warning containing %q, got: %s", want, warnings)
		}
	}
}

func TestEnsureAchievementsGeneratesMissingSchemas(t *testing.T) {
	stubAssurance(t)
	steamDir := t.TempDir()
	t.Setenv("STEAM_API_KEY", "")

	findSteamDir = func() (string, error) { return steamDir, nil }
	findSteamAccountIDs = func(string) ([]uint32, error) { return []uint32{42}, nil }
	getSteamAPIKey = func() string { return "test-key" }

	generateForApp = func(_ *http.Client, sdir, apiKey string, appID int, language string, force bool) (*cheevo.GenerationResult, error) {
		statsDir := filepath.Join(sdir, "appcache", "stats")
		if err := os.MkdirAll(statsDir, 0755); err != nil {
			return nil, err
		}
		schema := filepath.Join(statsDir, "UserGameStatsSchema_"+strconv.Itoa(appID)+".bin")
		stub := filepath.Join(statsDir, "UserGameStats_42_"+strconv.Itoa(appID)+".bin")
		if err := os.WriteFile(schema, []byte("schema"), 0644); err != nil {
			return nil, err
		}
		if err := os.WriteFile(stub, []byte("stub"), 0644); err != nil {
			return nil, err
		}
		return &cheevo.GenerationResult{AppID: appID, AchievementCount: 3, SchemaWritten: true}, nil
	}

	before := CheckAchievements(620, []int{621})
	if before.Ready {
		t.Fatal("expected missing schemas before generation")
	}

	after := EnsureAchievements(620, []int{621})
	if !after.Ready {
		t.Fatalf("expected achievements ready after generation, got issues: %v", after.Issues)
	}
	if !after.SchemaPresent[620] || !after.SchemaPresent[621] {
		t.Fatalf("unexpected schema status: %+v", after.SchemaPresent)
	}
}

func TestEnsureAchievementsRequiresAPIKeyWhenSchemaFetchDisabled(t *testing.T) {
	stubAssurance(t)
	steamDir := t.TempDir()
	findSteamDir = func() (string, error) { return steamDir, nil }
	findSteamAccountIDs = func(string) ([]uint32, error) { return []uint32{0}, nil }
	getSteamAPIKey = func() string { return "" }
	schemaFetchEnabled = func() bool { return false }

	status := EnsureAchievements(620, nil)
	if status.Ready {
		t.Fatal("expected achievements not ready without API key")
	}
	joined := strings.Join(status.Issues, "\n")
	if !strings.Contains(joined, "Steam Web API key") {
		t.Fatalf("expected API key issue, got: %s", joined)
	}
}

func TestEnsureAchievementsDefersToSLSsteamSchemaFetch(t *testing.T) {
	stubAssurance(t)
	steamDir := t.TempDir()
	findSteamDir = func() (string, error) { return steamDir, nil }
	findSteamAccountIDs = func(string) ([]uint32, error) { return []uint32{0}, nil }
	getSteamAPIKey = func() string { return "" }
	schemaFetchEnabled = func() bool { return true }

	status := EnsureAchievements(620, nil)
	if !status.Ready {
		t.Fatalf("expected achievements to be deferred, got issues: %v", status.Issues)
	}
	joined := strings.Join(status.Warnings, "\n")
	if !strings.Contains(joined, "SLSsteam") {
		t.Fatalf("expected SLSsteam warning, got: %s", joined)
	}
}

func TestSLSsteamSchemaFetchEnabledReadsConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	cfgDir := filepath.Join(home, ".config/SLSsteam")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.yaml")

	if !SLSsteamSchemaFetchEnabled() {
		t.Fatal("missing config should default to enabled")
	}
	if err := os.WriteFile(cfgPath, []byte("MaxSchemaTries: 0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if SLSsteamSchemaFetchEnabled() {
		t.Fatal("MaxSchemaTries: 0 should disable schema fetch")
	}
	if err := os.WriteFile(cfgPath, []byte("MaxSchemaTries: 10\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !SLSsteamSchemaFetchEnabled() {
		t.Fatal("MaxSchemaTries: 10 should enable schema fetch")
	}
}

func TestCheckAchievementsHonorsPersistedSkips(t *testing.T) {
	stubAssurance(t)
	steamDir := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	findSteamDir = func() (string, error) { return steamDir, nil }
	findSteamAccountIDs = func(string) ([]uint32, error) { return []uint32{42}, nil }
	getSteamAPIKey = func() string { return "test-key" }
	loadAchievementSkips = func(appID int) map[int]string {
		if appID == 620 {
			return map[int]string{621: "no Steam achievement schema"}
		}
		return nil
	}

	statsDir := filepath.Join(steamDir, "appcache", "stats")
	if err := os.MkdirAll(statsDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"UserGameStatsSchema_620.bin",
		"UserGameStats_42_620.bin",
	} {
		if err := os.WriteFile(filepath.Join(statsDir, name), []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	status := CheckAchievements(620, []int{621})
	if !status.Ready {
		t.Fatalf("expected skipped DLC to satisfy achievement gate, got issues: %v", status.Issues)
	}
	if !status.SchemaPresent[620] {
		t.Fatalf("expected base schema to be present: %+v", status.SchemaPresent)
	}
	joined := strings.Join(status.Warnings, "\n")
	if !strings.Contains(joined, "app 621 skipped") {
		t.Fatalf("expected skip warning, got %q", joined)
	}
}

func TestEnsureAchievementsKeepsReadyAppsOutOfSkipList(t *testing.T) {
	stubAssurance(t)
	steamDir := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	findSteamDir = func() (string, error) { return steamDir, nil }
	findSteamAccountIDs = func(string) ([]uint32, error) { return []uint32{42}, nil }
	getSteamAPIKey = func() string { return "test-key" }
	generateForApp = func(*http.Client, string, string, int, string, bool) (*cheevo.GenerationResult, error) {
		t.Fatal("ready app should not trigger schema generation")
		return nil, nil
	}

	statsDir := filepath.Join(steamDir, "appcache", "stats")
	if err := os.MkdirAll(statsDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"UserGameStatsSchema_620.bin",
		"UserGameStats_42_620.bin",
	} {
		if err := os.WriteFile(filepath.Join(statsDir, name), []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	status := EnsureAchievements(620, nil)
	if !status.Ready {
		t.Fatalf("expected ready achievement status, got issues: %v", status.Issues)
	}
	if len(status.Skipped) != 0 {
		t.Fatalf("ready app must not be marked skipped: %+v", status.Skipped)
	}
}

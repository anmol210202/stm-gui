package cloud

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setLegacyCloudHome(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
}

// Helper for mocking execCommand in tests
func fakeExecCommand(exitCode int, output string) func(context.Context, string, ...string) *exec.Cmd {
	return func(ctx context.Context, command string, args ...string) *exec.Cmd {
		cs := []string{"-test.run=TestHelperProcess", "--", command}
		cs = append(cs, args...)
		cmd := exec.CommandContext(ctx, os.Args[0], cs...)
		cmd.Env = []string{
			"GO_WANT_HELPER_PROCESS=1",
			fmt.Sprintf("STUB_EXIT_CODE=%d", exitCode),
			fmt.Sprintf("STUB_OUTPUT=%s", output),
		}
		return cmd
	}
}

func fakeExecCommandFor(outputs map[string]string) func(context.Context, string, ...string) *exec.Cmd {
	return func(ctx context.Context, command string, args ...string) *exec.Cmd {
		key := ""
		if len(args) > 0 {
			key = args[0]
		}
		out := outputs[key]
		cs := []string{"-test.run=TestHelperProcess", "--", command}
		cs = append(cs, args...)
		cmd := exec.CommandContext(ctx, os.Args[0], cs...)
		cmd.Env = []string{
			"GO_WANT_HELPER_PROCESS=1",
			"STUB_EXIT_CODE=0",
			fmt.Sprintf("STUB_OUTPUT=%s", out),
		}
		return cmd
	}
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	defer os.Exit(0)

	out := os.Getenv("STUB_OUTPUT")
	if out != "" {
		fmt.Print(out)
	}

	code := 0
	if c := os.Getenv("STUB_EXIT_CODE"); c != "" && c != "0" {
		code = 1
	}
	os.Exit(code)
}

func TestParseLastJSON(t *testing.T) {
	raw := `[13:02:41][INFO] [HTTP] Loaded libcurl.so.4
[13:02:41][INFO] [HTTP] curl_global_init done
{"intermediate": true}
[scan] provider=gdrive storage root=/home/user/.config/CloudRedirect/storage
{"success":true,"apps":[{"account_id":"1092601791","app_id":"200900"}]}
[13:02:43][INFO] [CloudStorage] Shutdown complete`

	last := ParseLastJSON(raw)
	expected := `{"success":true,"apps":[{"account_id":"1092601791","app_id":"200900"}]}`
	if last != expected {
		t.Fatalf("expected:\n%s\ngot:\n%s", expected, last)
	}

	// Empty case
	if ParseLastJSON("No json here") != "" {
		t.Fatalf("expected empty string for non-json output")
	}
}

func TestCloudConfigLoadAndSave(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)

	cfg, err := GetCloudConfig()
	if err != nil {
		t.Fatalf("expected default config when file is missing, got error: %v", err)
	}
	if cfg.Provider != "local" || cfg.RemoteProvider != "gdrive" {
		t.Fatalf("expected local-first default config, got %+v", cfg)
	}

	cfg.Provider = "onedrive"
	cfg.StatsSyncEnabled = true
	cfg.SyncAchievements = true
	cfg.TokenPaths = map[string]string{"onedrive": "/tmp/tokens.json"}

	if err := SaveCloudConfig(cfg); err != nil {
		t.Fatalf("SaveCloudConfig failed: %v", err)
	}

	loaded, err := GetCloudConfig()
	if err != nil {
		t.Fatalf("failed reading saved config: %v", err)
	}
	if loaded.Provider != "onedrive" || loaded.TokenPaths["onedrive"] != "/tmp/tokens.json" {
		t.Fatalf("config roundtrip mismatch: %+v", loaded)
	}
}

func TestResolvePaths(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)

	expectedCloudRoot := filepath.Join(tmp, ".config/CloudRedirect")
	if ResolveCloudRoot() != expectedCloudRoot {
		t.Fatalf("expected cloud root %s, got %s", expectedCloudRoot, ResolveCloudRoot())
	}

	expectedRoot := filepath.Join(expectedCloudRoot, "storage")
	if ResolveStorageRoot() != expectedRoot {
		t.Fatalf("expected storage root %s, got %s", expectedRoot, ResolveStorageRoot())
	}

	cliPath := ResolveCLIPath()
	if !strings.Contains(cliPath, ".local/share/CloudRedirect/cloud_redirect_cli") {
		t.Fatalf("unexpected cli path: %s", cliPath)
	}
}

func TestCloudPathsRespectXDG(t *testing.T) {
	home := t.TempDir()
	xdgConfig := filepath.Join(home, "xdg-config")
	xdgData := filepath.Join(home, "xdg-data")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)
	t.Setenv("XDG_DATA_HOME", xdgData)

	wantRoot := filepath.Join(xdgConfig, "CloudRedirect")
	if got := ResolveCloudRoot(); got != wantRoot {
		t.Fatalf("expected cloud root %s, got %s", wantRoot, got)
	}
	if got, want := ResolveStorageRoot(), filepath.Join(wantRoot, "storage"); got != want {
		t.Fatalf("expected storage root %s, got %s", want, got)
	}
	wantCLI := filepath.Join(xdgData, "CloudRedirect", "cloud_redirect_cli")
	if got := ResolveCLIPath(); got != wantCLI {
		t.Fatalf("expected cli path %s, got %s", wantCLI, got)
	}

	cfg := &CloudConfig{Provider: "local", RemoteProvider: "gdrive", TokenPaths: map[string]string{"gdrive": "tokens_gdrive.json"}}
	if err := SaveCloudConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got, want := ProviderTokenPath(cfg, "gdrive"), filepath.Join(wantRoot, "tokens_gdrive.json"); got != want {
		t.Fatalf("expected token path %s, got %s", want, got)
	}
	if err := EnsureConfigDefaults(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(wantRoot, "storage")); err != nil {
		t.Fatalf("storage was not created in XDG config root: %v", err)
	}
	if err := SetStatsSync(true); err != nil {
		t.Fatal(err)
	}
	loaded, err := GetCloudConfig()
	if err != nil || !loaded.StatsSyncEnabled {
		t.Fatalf("stats sync was not written to XDG config root: %+v err=%v", loaded, err)
	}
}

func TestGetAuthStatusAndListCloudApps(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)

	// Create dummy CLI file so os.Stat passes
	cliFile := filepath.Join(tmp, ".local/share/CloudRedirect/cloud_redirect_cli")
	_ = os.MkdirAll(filepath.Dir(cliFile), 0755)
	_ = os.WriteFile(cliFile, []byte("#!/bin/sh\n"), 0755)

	origExec := execCommand
	defer func() { execCommand = origExec }()

	// 1. Auth status success
	authOutput := `[INFO] Initialized
{"authenticated":true,"token_path":"/tmp/token.json"}
[INFO] Shutdown`
	execCommand = fakeExecCommand(0, authOutput)

	auth, tokenPath, err := GetAuthStatus("gdrive")
	if err != nil || !auth || tokenPath != "/tmp/token.json" {
		t.Fatalf("GetAuthStatus failed: auth=%v, token=%s, err=%v", auth, tokenPath, err)
	}

	// 2. Scan all apps
	scanOutput := `[INFO] Initialized
{"success":true,"apps":[{"account_id":"12345","app_id":"200900"},{"account_id":"12345","app_id":"570940"}]}
[INFO] Shutdown`
	execCommand = fakeExecCommand(0, scanOutput)

	apps, acct, err := ListCloudApps("gdrive")
	if err != nil || len(apps) != 2 || acct != "12345" {
		t.Fatalf("ListCloudApps failed: count=%d, acct=%s, err=%v", len(apps), acct, err)
	}
	if apps[0].AppID != 200900 || apps[1].AppID != 570940 {
		t.Fatalf("unexpected apps: %+v", apps)
	}
}

func TestSyncRemoteApp(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)

	cliFile := filepath.Join(tmp, ".local/share/CloudRedirect/cloud_redirect_cli")
	_ = os.MkdirAll(filepath.Dir(cliFile), 0755)
	_ = os.WriteFile(cliFile, []byte("#!/bin/sh\n"), 0755)

	origExec := execCommand
	defer func() { execCommand = origExec }()

	syncOutput := `[INFO] Syncing...
{"success":true,"had_newer":true,"local_file_count":3}
[INFO] Done`
	var syncArgs []string
	base := fakeExecCommand(0, syncOutput)
	execCommand = func(ctx context.Context, command string, args ...string) *exec.Cmd {
		syncArgs = append([]string(nil), args...)
		return base(ctx, command, args...)
	}

	res, err := SyncRemoteApp(200900, "12345")
	if err != nil {
		t.Fatalf("SyncRemoteApp failed: %v", err)
	}
	if !res.Success || !res.HadNewer || res.FileCount != 3 {
		t.Fatalf("unexpected sync result: %+v", res)
	}
	if len(syncArgs) != 5 || syncArgs[0] != "sync-remote-app" || syncArgs[4] != filepath.Join(tmp, ".config/CloudRedirect") {
		t.Fatalf("unexpected sync args: %v", syncArgs)
	}
}

func TestPublishLocalAppDiscoversLocalAccount(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)

	cliFile := filepath.Join(tmp, ".local/share/CloudRedirect/cloud_redirect_cli")
	_ = os.MkdirAll(filepath.Dir(cliFile), 0755)
	_ = os.WriteFile(cliFile, []byte("#!/bin/sh\n"), 0755)

	appDir := filepath.Join(tmp, ".config/CloudRedirect/storage/storage/12345/200900")
	_ = os.MkdirAll(appDir, 0755)
	_ = os.MkdirAll(filepath.Join(tmp, ".config/CloudRedirect/storage/storage/99999"), 0755)

	origExec := execCommand
	defer func() { execCommand = origExec }()

	var publishArgs []string
	base := fakeExecCommandFor(map[string]string{
		"scan-all":              `{"success":true,"apps":[]}`,
		"publish-full-manifest": `{"success":true,"manifest_published":true,"cn_published":true,"drained":true}`,
	})
	execCommand = func(ctx context.Context, command string, args ...string) *exec.Cmd {
		if len(args) > 0 && args[0] == "publish-full-manifest" {
			publishArgs = append([]string(nil), args...)
		}
		return base(ctx, command, args...)
	}

	res, err := PublishLocalApp(200900, "")
	if err != nil {
		t.Fatalf("PublishLocalApp failed: %v", err)
	}
	if !res.Success || !res.ManifestPublished || !res.CNPublished || !res.Drained {
		t.Fatalf("unexpected publish result: %+v", res)
	}
	if len(publishArgs) != 5 || publishArgs[1] != "gdrive" || publishArgs[2] != "12345" || publishArgs[3] != "200900" {
		t.Fatalf("unexpected publish args: %v", publishArgs)
	}
	if publishArgs[4] != filepath.Join(tmp, ".config/CloudRedirect") {
		t.Fatalf("unexpected cloud root: %s", publishArgs[4])
	}
}

func TestGetCloudStatusAndSyncAll(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)

	cliFile := filepath.Join(tmp, ".local/share/CloudRedirect/cloud_redirect_cli")
	_ = os.MkdirAll(filepath.Dir(cliFile), 0755)
	_ = os.WriteFile(cliFile, []byte("#!/bin/sh\n"), 0755)

	origExec := execCommand
	defer func() { execCommand = origExec }()

	execCommand = fakeExecCommandFor(map[string]string{
		"auth-status":     `{"authenticated":true,"token_path":"/tmp/token.json"}`,
		"scan-all":        `{"success":true,"apps":[{"account_id":"999","app_id":"200900"}]}`,
		"sync-remote-app": `{"success":true,"had_newer":false,"local_file_count":1}`,
	})

	status, err := GetCloudStatus()
	if err != nil {
		t.Fatalf("GetCloudStatus failed: %v", err)
	}
	if !status.CLIInstalled || !status.Authenticated || len(status.Apps) != 0 || status.ScanState != "missing" {
		t.Fatalf("unexpected cached status before scan: %+v", status)
	}

	scan, err := ScanCloudApps()
	if err != nil {
		t.Fatalf("ScanCloudApps failed: %v", err)
	}
	if len(scan.Apps) != 1 || scan.AccountID != "999" {
		t.Fatalf("unexpected scan result: %+v", scan)
	}

	status, err = GetCloudStatus()
	if err != nil {
		t.Fatalf("GetCloudStatus after scan failed: %v", err)
	}
	if len(status.Apps) != 1 || status.ScanState != "cached" || status.ScannedAt == "" {
		t.Fatalf("unexpected cached status after scan: %+v", status)
	}

	results, err := SyncAllRemoteApps("999")
	if err != nil || len(results) != 1 || !results[0].Success {
		t.Fatalf("SyncAllRemoteApps failed: err=%v, res=%+v", err, results)
	}
}

func TestGetAuthStatusCommandTimeout(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)

	cliFile := filepath.Join(tmp, ".local/share/CloudRedirect/cloud_redirect_cli")
	if err := os.MkdirAll(filepath.Dir(cliFile), 0755); err != nil {
		t.Fatalf("failed to create CLI dir: %v", err)
	}
	if err := os.WriteFile(cliFile, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatalf("failed to create dummy CLI: %v", err)
	}

	origExec := execCommand
	origTimeout := statusCommandTimeout
	defer func() {
		execCommand = origExec
		statusCommandTimeout = origTimeout
	}()
	statusCommandTimeout = 50 * time.Millisecond
	execCommand = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sleep", "5")
	}

	_, _, err := GetAuthStatus("gdrive")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected CLI timeout error, got %v", err)
	}
}

func TestEnsureConfigDefaultsDisablesStatsAndPreservesProvider(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)
	cfgDir := filepath.Join(tmp, ".config/CloudRedirect")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(cfgDir, "config.json")
	initial := []byte(`{"provider":"onedrive","token_paths":{"onedrive":"/tmp/token.json"},"stats_sync_enabled":true,"custom":7}`)
	if err := os.WriteFile(cfgFile, initial, 0644); err != nil {
		t.Fatal(err)
	}

	if err := EnsureConfigDefaults(); err != nil {
		t.Fatalf("EnsureConfigDefaults failed: %v", err)
	}
	data, err := os.ReadFile(cfgFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{`"provider": "local"`, `"remote_provider": "onedrive"`, `"stats_sync_enabled": false`, `"custom": 7`} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in config, got %s", want, text)
		}
	}
	if _, err := os.Stat(cfgFile + ".bak"); err != nil {
		t.Fatalf("expected config backup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "storage")); err != nil {
		t.Fatalf("expected local storage root: %v", err)
	}
	if !strings.Contains(text, `"stm_stats_defaults_v1": true`) {
		t.Fatalf("expected stats migration marker, got %s", text)
	}
}

func TestEnsureConfigDefaultsPreservesExplicitStats(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)
	cfgDir := filepath.Join(tmp, ".config/CloudRedirect")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(cfgDir, "config.json")
	initial := []byte(`{"provider":"local","remote_provider":"gdrive","stats_sync_enabled":true,"sync_achievements":true,"sync_playtime":true,"stm_stats_defaults_v1":true}`)
	if err := os.WriteFile(cfgFile, initial, 0644); err != nil {
		t.Fatal(err)
	}

	if err := EnsureConfigDefaults(); err != nil {
		t.Fatalf("EnsureConfigDefaults failed: %v", err)
	}
	cfg, err := GetCloudConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.StatsSyncEnabled || !cfg.SyncAchievements || !cfg.SyncPlaytime {
		t.Fatalf("explicit stats opt-in was lost: %+v", cfg)
	}
}

func TestSetStatsSyncCreatesFreshConfig(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)

	if err := SetStatsSync(true); err != nil {
		t.Fatalf("SetStatsSync failed: %v", err)
	}
	cfg, err := GetCloudConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "local" || cfg.RemoteProvider != "gdrive" || !cfg.StatsSyncEnabled || !cfg.SyncAchievements || !cfg.SyncPlaytime {
		t.Fatalf("unexpected fresh config: %+v", cfg)
	}
	if _, err := os.Stat(filepath.Join(tmp, ".config/CloudRedirect/storage")); err != nil {
		t.Fatalf("expected local storage root: %v", err)
	}

	if err := EnsureConfigDefaults(); err != nil {
		t.Fatalf("EnsureConfigDefaults failed: %v", err)
	}
	cfg, err = GetCloudConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.StatsSyncEnabled || !cfg.SyncAchievements || !cfg.SyncPlaytime {
		t.Fatalf("stats opt-in did not survive config maintenance: %+v", cfg)
	}
}

func TestSetStatsSync(t *testing.T) {
	tmp := t.TempDir()
	setLegacyCloudHome(t, tmp)
	cfgDir := filepath.Join(tmp, ".config/CloudRedirect")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(`{"provider":"gdrive"}`), 0644); err != nil {
		t.Fatal(err)
	}

	if err := SetStatsSync(true); err != nil {
		t.Fatal(err)
	}
	cfg, err := GetCloudConfig()
	if err != nil || !cfg.StatsSyncEnabled || !cfg.SyncAchievements || !cfg.SyncPlaytime {
		t.Fatalf("expected stats enabled, got %+v err=%v", cfg, err)
	}
	if err := SetStatsSync(false); err != nil {
		t.Fatal(err)
	}
	cfg, err = GetCloudConfig()
	if err != nil || cfg.StatsSyncEnabled || cfg.SyncAchievements || cfg.SyncPlaytime {
		t.Fatalf("expected stats disabled, got %+v err=%v", cfg, err)
	}
}

func TestCloudSyncProviderUsesRemoteProvider(t *testing.T) {
	cfg := &CloudConfig{Provider: "local", RemoteProvider: "onedrive"}
	if got := CloudSyncProvider(cfg); got != "onedrive" {
		t.Fatalf("expected onedrive, got %q", got)
	}
	cfg.RemoteProvider = ""
	if got := CloudSyncProvider(cfg); got != "" {
		t.Fatalf("expected no remote provider, got %q", got)
	}
	cfg = &CloudConfig{Provider: "gdrive"}
	if got := CloudSyncProvider(cfg); got != "gdrive" {
		t.Fatalf("expected legacy gdrive provider, got %q", got)
	}
}

func TestPublishQueueDedupesAndRecordsAttempts(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	if err := QueuePublish(200900); err != nil {
		t.Fatal(err)
	}
	if err := QueuePublish(200900); err != nil {
		t.Fatal(err)
	}
	items, err := PendingPublishes()
	if err != nil || len(items) != 1 || items[0].AppID != 200900 {
		t.Fatalf("expected one queued app, got %+v err=%v", items, err)
	}

	if err := RecordPublishResult(200900, false, "timeout"); err != nil {
		t.Fatal(err)
	}
	items, err = PendingPublishes()
	if err != nil || len(items) != 1 || items[0].Attempts != 1 || items[0].LastError != "timeout" {
		t.Fatalf("expected retry state, got %+v err=%v", items, err)
	}
	if err := RecordPublishResult(200900, true, ""); err != nil {
		t.Fatal(err)
	}
	items, err = PendingPublishes()
	if err != nil || len(items) != 0 {
		t.Fatalf("expected empty queue, got %+v err=%v", items, err)
	}
}

func TestCloudScanTimeout(t *testing.T) {
	t.Setenv(scanTimeoutEnv, "2m")
	if got := CloudScanTimeout(); got != 2*time.Minute {
		t.Fatalf("CloudScanTimeout() = %s, want 2m", got)
	}
	t.Setenv(scanTimeoutEnv, "1s")
	if got := CloudScanTimeout(); got != minScanTimeout {
		t.Fatalf("CloudScanTimeout() = %s, want %s", got, minScanTimeout)
	}
	t.Setenv(scanTimeoutEnv, "not-a-duration")
	if got := CloudScanTimeout(); got != defaultScanTimeout {
		t.Fatalf("CloudScanTimeout() = %s, want %s", got, defaultScanTimeout)
	}
}

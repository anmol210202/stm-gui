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
	t.Setenv("HOME", tmp)

	cfg, err := GetCloudConfig()
	if err != nil {
		t.Fatalf("expected default config when file is missing, got error: %v", err)
	}
	if cfg.Provider != "gdrive" {
		t.Fatalf("expected default provider gdrive, got %s", cfg.Provider)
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
	t.Setenv("HOME", tmp)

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

func TestGetAuthStatusAndListCloudApps(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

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
	t.Setenv("HOME", tmp)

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
	t.Setenv("HOME", tmp)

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
	t.Setenv("HOME", tmp)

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
	if !status.CLIInstalled || !status.Authenticated || len(status.Apps) != 1 {
		t.Fatalf("unexpected status: %+v", status)
	}

	results, err := SyncAllRemoteApps("999")
	if err != nil || len(results) != 1 || !results[0].Success {
		t.Fatalf("SyncAllRemoteApps failed: err=%v, res=%+v", err, results)
	}
}

func TestGetAuthStatusCommandTimeout(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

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

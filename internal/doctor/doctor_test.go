package doctor

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"stm/internal/nativeplugins"
	"stm/internal/slsapi"
	"stm/internal/steam"
	"stm/internal/wrapper"
)

func writeTestELF(t *testing.T, path string, class byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 64)
	copy(data[:4], []byte{0x7f, 'E', 'L', 'F'})
	data[4] = class
	data[5] = 1
	data[6] = 1
	if err := os.WriteFile(path, data, 0755); err != nil {
		t.Fatal(err)
	}
}

func writeTestAceSLSHook(t *testing.T, path string) {
	t.Helper()
	writeTestELF(t, path, 2)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\nsrc/config.cpp\n"); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func setupHealthyAceSLSEnv(t *testing.T) (string, string) {
	t.Helper()

	tempHome := t.TempDir()
	dataHome := filepath.Join(tempHome, ".local/share")
	configHome := filepath.Join(tempHome, ".config")
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("XDG_CONFIG_HOME", configHome)
	return tempHome, setupHealthyAceSLSEnvAt(t, tempHome, dataHome, configHome)
}

func setupHealthyAceSLSEnvAt(t *testing.T, tempHome, dataHome, configHome string) string {
	t.Helper()

	steamRoot := filepath.Join(dataHome, "Steam")
	t.Setenv("STEAM_DIR", steamRoot)
	if err := os.MkdirAll(filepath.Join(steamRoot, "package"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTestELF(t, filepath.Join(steamRoot, "steamrt64/steamclient.so"), 2)

	slsDir := filepath.Join(dataHome, "SLSsteam")
	writeTestAceSLSHook(t, filepath.Join(slsDir, "SLSsteam.so"))
	shimPath := filepath.Join(slsDir, "path/steam")
	if err := os.MkdirAll(filepath.Dir(shimPath), 0755); err != nil {
		t.Fatal(err)
	}
	shim := "#!/bin/sh\n" + wrapper.XDGRuntimeSetup + "\nLD_AUDIT=\"$STM_DATA_HOME/SLSsteam/SLSsteam.so\" exec /usr/bin/steam \"$@\"\n"
	if err := os.WriteFile(shimPath, []byte(shim), 0755); err != nil {
		t.Fatal(err)
	}

	cloudDir := filepath.Join(dataHome, "CloudRedirect")
	writeTestELF(t, filepath.Join(cloudDir, "cloud_redirect.so"), 2)
	cliPath := filepath.Join(cloudDir, "cloud_redirect_cli")
	cliScript := "#!/bin/sh\ncase \"$1\" in\n  auth-status) echo '{\"authenticated\":true,\"token_path\":\"/tmp/token\"}' ;;\n  scan-all) echo '{\"success\":true,\"apps\":[{\"account_id\":\"1\",\"app_id\":\"620\"}]}' ;;\n  *) echo '{}' ;;\nesac\n"
	if err := os.WriteFile(cliPath, []byte(cliScript), 0755); err != nil {
		t.Fatal(err)
	}

	cloudCfgDir := filepath.Join(configHome, "CloudRedirect")
	if err := os.MkdirAll(cloudCfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	cloudCfg := `{"provider":"gdrive","stats_sync_enabled":true,"sync_achievements":true,"sync_playtime":true}`
	if err := os.WriteFile(filepath.Join(cloudCfgDir, "config.json"), []byte(cloudCfg), 0644); err != nil {
		t.Fatal(err)
	}

	cfgDir := filepath.Join(configHome, "SLSsteam")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("API: yes\nDisableUpdates: yes\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeplugins.EnsureDeployed(); err != nil {
		t.Fatalf("EnsureDeployed failed: %v", err)
	}

	pipePath := filepath.Join(tempHome, "SLSsteam.API")
	if err := syscall.Mkfifo(pipePath, 0600); err != nil {
		t.Fatal(err)
	}
	slsapi.SetCustomPipePath(pipePath)
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })

	if err := wrapper.DeployUserLauncher(); err != nil {
		t.Fatalf("DeployUserLauncher failed: %v", err)
	}
	t.Setenv("PATH", wrapper.GetLocalBinDir()+":"+os.Getenv("PATH"))

	return cfgPath
}

func withSteamNotRunning(t *testing.T) {
	t.Helper()
	orig := steam.IsSteamRunning
	steam.IsSteamRunning = func() bool { return false }
	t.Cleanup(func() { steam.IsSteamRunning = orig })
}

func captureDoctorOutput(t *testing.T, run func() int) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	issues := run()
	os.Stdout = orig
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return string(data), issues
}

func writeInstalledAppManifest(t *testing.T, appID int) {
	t.Helper()
	steamDir := os.Getenv("STEAM_DIR")
	steamapps := filepath.Join(steamDir, "steamapps")
	if err := os.MkdirAll(steamapps, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(steamapps, fmt.Sprintf("appmanifest_%d.acf", appID))
	if err := os.WriteFile(manifest, []byte("{\"AppState\":{\"appid\":\"620\"}}"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestRunDoctorEmptyEnvironment(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	slsapi.SetCustomPipePath(filepath.Join(tempHome, "missing-pipe"))
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })
	withSteamNotRunning(t)

	if issues := RunDoctor(); issues == 0 {
		t.Error("expected doctor to find issues in empty environment, got 0")
	}
}

func TestRunDoctorHealthyAceSLSSetup(t *testing.T) {
	setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)

	if issues := RunDoctor(); issues != 0 {
		t.Errorf("expected 0 issues in configured environment, got %d", issues)
	}
}

func TestRunDoctorDefersAchievementSchemasWithoutAPIKey(t *testing.T) {
	setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)
	t.Setenv("STEAM_API_KEY", "")
	writeInstalledAppManifest(t, 620)

	out, issues := captureDoctorOutput(t, RunDoctor)
	if issues != 0 {
		t.Errorf("expected 0 issues, got %d", issues)
	}
	if strings.Contains(out, "achievement and playtime sync is enabled") {
		t.Errorf("doctor should omit cloud stats warning:\n%s", out)
	}
	if !strings.Contains(out, "SLSsteam launch-time fetch") {
		t.Errorf("expected SLSsteam achievement fetch status:\n%s", out)
	}
}

func TestRunDoctorReportsAchievementSchemasWithAPIKey(t *testing.T) {
	setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)
	t.Setenv("STEAM_API_KEY", strings.Repeat("a", 32))
	writeInstalledAppManifest(t, 620)

	out, issues := captureDoctorOutput(t, RunDoctor)
	if issues != 0 {
		t.Errorf("expected 0 issues, got %d", issues)
	}
	if !strings.Contains(out, "Achievement Schemas") {
		t.Errorf("doctor should still report schemas when an API key is configured:\n%s", out)
	}
}

func TestRunDoctorUsesCustomXDGPaths(t *testing.T) {
	tempHome := t.TempDir()
	dataHome := filepath.Join(tempHome, "xdg-data")
	configHome := filepath.Join(tempHome, "xdg-config")
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("XDG_CONFIG_HOME", configHome)
	setupHealthyAceSLSEnvAt(t, tempHome, dataHome, configHome)
	withSteamNotRunning(t)

	out, issues := captureDoctorOutput(t, RunDoctor)
	if issues != 0 {
		t.Errorf("expected 0 issues with custom XDG roots, got %d:\n%s", issues, out)
	}
	if !strings.Contains(out, filepath.Join(dataHome, "SLSsteam/path/steam")) {
		t.Errorf("doctor did not report the XDG dataHome wrapper:\n%s", out)
	}
}

func TestRunDoctorSteamOSDropinUsesInjectedLauncherPath(t *testing.T) {
	tempHome, _ := setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)
	original := wrapper.SteamOSLauncherPath
	t.Cleanup(func() { wrapper.SteamOSLauncherPath = original })

	launcher := filepath.Join(tempHome, "steam-launcher")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	wrapper.SteamOSLauncherPath = launcher
	dropin := filepath.Join(tempHome, ".config/systemd/user/steam-launcher.service.d/60-stm.conf")

	out, issues := captureDoctorOutput(t, RunDoctor)
	if issues == 0 {
		t.Error("expected missing SteamOS dropin to be flagged")
	}
	if !strings.Contains(out, dropin) {
		t.Errorf("doctor did not report dropin at %s:\n%s", dropin, out)
	}
	if err := wrapper.DeploySteamOSLauncherDropin(); err != nil {
		t.Fatalf("DeploySteamOSLauncherDropin failed: %v", err)
	}
	if _, err := os.Stat(dropin); err != nil {
		t.Fatalf("expected dropin at %s: %v", dropin, err)
	}
	out, issues = captureDoctorOutput(t, RunDoctor)
	if issues != 0 {
		t.Errorf("expected 0 issues after deploying dropin, got %d:\n%s", issues, out)
	}
}

func TestRunDoctorFlagsConfigProblems(t *testing.T) {
	_, cfgPath := setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)

	if err := os.WriteFile(cfgPath, []byte("API: no\nDisableUpdates: no\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if issues := RunDoctor(); issues < 2 {
		t.Errorf("expected API and update flags to be flagged, got %d issues", issues)
	}
}

func TestRunDoctorFlagsMissingPipe(t *testing.T) {
	tempHome, _ := setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)

	slsapi.SetCustomPipePath(filepath.Join(tempHome, "missing-pipe"))

	if issues := RunDoctor(); issues == 0 {
		t.Error("expected doctor to flag unavailable API pipe")
	}
}

func TestRunDoctorFlagsMissingOfficialShim(t *testing.T) {
	tempHome, _ := setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)

	if err := os.Remove(filepath.Join(tempHome, ".local/share/SLSsteam/path/steam")); err != nil {
		t.Fatal(err)
	}

	if issues := RunDoctor(); issues == 0 {
		t.Error("expected doctor to flag missing official launcher wrapper")
	}
}

func TestDoctorArchitectureMismatch(t *testing.T) {
	tempHome, _ := setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)

	writeTestELF(t, filepath.Join(tempHome, ".local/share/CloudRedirect/cloud_redirect.so"), 1)

	if issues := RunDoctor(); issues == 0 {
		t.Error("expected doctor to flag CloudRedirect architecture mismatch")
	}
}

func TestDoctorUnhookedSteamDetection(t *testing.T) {
	setupHealthyAceSLSEnv(t)

	origIsSteamRunning := steam.IsSteamRunning
	origIsSLSHooked := steam.IsSLSsteamInjectedInRunningSteam
	steam.IsSteamRunning = func() bool { return true }
	steam.IsSLSsteamInjectedInRunningSteam = func() bool { return false }
	t.Cleanup(func() {
		steam.IsSteamRunning = origIsSteamRunning
		steam.IsSLSsteamInjectedInRunningSteam = origIsSLSHooked
	})

	if issues := RunDoctor(); issues == 0 {
		t.Error("expected doctor to flag unhooked running Steam")
	}
}

func TestDiagnoseMatchesRunDoctorCounts(t *testing.T) {
	setupHealthyAceSLSEnv(t)
	withSteamNotRunning(t)

	rep := Diagnose()
	if !rep.Healthy || rep.IssueCount != 0 {
		t.Fatalf("expected healthy report in configured env, got issue_count=%d healthy=%t", rep.IssueCount, rep.Healthy)
	}
	if len(rep.Checks) == 0 {
		t.Fatal("expected structured checks in Diagnose report")
	}

	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	slsapi.SetCustomPipePath(filepath.Join(tempHome, "missing-pipe"))
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })

	badRep := Diagnose()
	_, cliIssues := captureDoctorOutput(t, RunDoctor)
	if badRep.Healthy || badRep.IssueCount == 0 {
		t.Fatalf("expected non-healthy report in empty env, got %+v", badRep)
	}
	if badRep.IssueCount != cliIssues {
		t.Fatalf("Diagnose issue count (%d) != RunDoctor issue count (%d)", badRep.IssueCount, cliIssues)
	}
}

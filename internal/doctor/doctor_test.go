package doctor

import (
	"os"
	"path/filepath"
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
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tempHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tempHome, ".config"))

	steamRoot := filepath.Join(tempHome, ".local/share/Steam")
	t.Setenv("STEAM_DIR", steamRoot)
	if err := os.MkdirAll(filepath.Join(steamRoot, "package"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTestELF(t, filepath.Join(steamRoot, "steamrt64/steamclient.so"), 2)

	slsDir := filepath.Join(tempHome, ".local/share/SLSsteam")
	writeTestAceSLSHook(t, filepath.Join(slsDir, "SLSsteam.so"))
	shimPath := filepath.Join(slsDir, "path/steam")
	if err := os.MkdirAll(filepath.Dir(shimPath), 0755); err != nil {
		t.Fatal(err)
	}
	shim := "#!/bin/sh\nLD_AUDIT=\"$HOME/.local/share/SLSsteam/SLSsteam.so\" exec /usr/bin/steam \"$@\"\n"
	if err := os.WriteFile(shimPath, []byte(shim), 0755); err != nil {
		t.Fatal(err)
	}

	cloudDir := filepath.Join(tempHome, ".local/share/CloudRedirect")
	writeTestELF(t, filepath.Join(cloudDir, "cloud_redirect.so"), 2)
	cliPath := filepath.Join(cloudDir, "cloud_redirect_cli")
	cliScript := "#!/bin/sh\ncase \"$1\" in\n  auth-status) echo '{\"authenticated\":true,\"token_path\":\"/tmp/token\"}' ;;\n  scan-all) echo '{\"success\":true,\"apps\":[{\"account_id\":\"1\",\"app_id\":\"620\"}]}' ;;\n  *) echo '{}' ;;\nesac\n"
	if err := os.WriteFile(cliPath, []byte(cliScript), 0755); err != nil {
		t.Fatal(err)
	}

	cloudCfgDir := filepath.Join(tempHome, ".config/CloudRedirect")
	if err := os.MkdirAll(cloudCfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	cloudCfg := `{"provider":"gdrive","stats_sync_enabled":true,"sync_achievements":true,"sync_playtime":true}`
	if err := os.WriteFile(filepath.Join(cloudCfgDir, "config.json"), []byte(cloudCfg), 0644); err != nil {
		t.Fatal(err)
	}

	cfgDir := filepath.Join(tempHome, ".config/SLSsteam")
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

	pipePath := filepath.Join(t.TempDir(), "SLSsteam.API")
	if err := syscall.Mkfifo(pipePath, 0600); err != nil {
		t.Fatal(err)
	}
	slsapi.SetCustomPipePath(pipePath)
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })

	if err := wrapper.DeployUserLauncher(); err != nil {
		t.Fatalf("DeployUserLauncher failed: %v", err)
	}
	t.Setenv("PATH", wrapper.GetLocalBinDir()+":"+os.Getenv("PATH"))

	return tempHome, cfgPath
}

func withSteamNotRunning(t *testing.T) {
	t.Helper()
	orig := steam.IsSteamRunning
	steam.IsSteamRunning = func() bool { return false }
	t.Cleanup(func() { steam.IsSteamRunning = orig })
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

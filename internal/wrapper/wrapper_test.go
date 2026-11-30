package wrapper

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeployUserLauncher(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	if err := DeployUserLauncher(); err != nil {
		t.Fatalf("DeployUserLauncher failed: %v", err)
	}

	wPath := GetWrapperPath()
	fi, err := os.Stat(wPath)
	if err != nil {
		t.Fatalf("wrapper not found at %s: %v", wPath, err)
	}
	if fi.Mode()&0111 == 0 {
		t.Errorf("wrapper binary %s is not executable, mode: %v", wPath, fi.Mode())
	}

	content, err := os.ReadFile(wPath)
	if err != nil {
		t.Fatalf("could not read wrapper: %v", err)
	}
	sContent := string(content)
	if !strings.Contains(sContent, "AceSLS SLSsteam launcher") {
		t.Error("launcher does not identify as an AceSLS wrapper delegate")
	}
	if !strings.Contains(sContent, "cloud_redirect.so") {
		t.Error("launcher missing cloud_redirect.so wiring")
	}
	if !strings.Contains(sContent, "SLSsteam.so") {
		t.Error("launcher does not reference the installed AceSLS hook")
	}
	if !strings.Contains(sContent, "exec \"$candidate\" \"$@\"") {
		t.Error("launcher does not forward all Steam arguments")
	}

	desktopPath := filepath.Join(tempHome, ".local/share/applications/steam.desktop")
	dContent, err := os.ReadFile(desktopPath)
	if err != nil {
		t.Fatalf("desktop file not created at %s: %v", desktopPath, err)
	}
	if !strings.Contains(string(dContent), wPath) {
		t.Errorf("desktop file does not reference wrapper path %s", wPath)
	}
	if !strings.Contains(string(dContent), "[Desktop Action Library]") {
		t.Error("desktop file does not contain Desktop Action Library")
	}

	for _, dup := range []string{"steam-native.desktop", "com.valvesoftware.Steam.desktop"} {
		dupPath := filepath.Join(tempHome, ".local/share/applications", dup)
		if _, err := os.Stat(dupPath); !os.IsNotExist(err) {
			t.Errorf("duplicate desktop entry %s should not exist", dup)
		}
	}

	binDir := filepath.Join(tempHome, ".local/bin")
	for _, alias := range []string{"steam-jupiter", "bazzite-steam"} {
		aliasPath := filepath.Join(binDir, alias)
		target, err := os.Readlink(aliasPath)
		if err != nil {
			t.Fatalf("expected symlink at %s: %v", aliasPath, err)
		}
		if target != "steam" {
			t.Errorf("expected %s to point to 'steam', got %s", aliasPath, target)
		}
	}

	dropinFile := filepath.Join(tempHome, ".config/environment.d/60-stm.conf")
	dropinData, err := os.ReadFile(dropinFile)
	if err != nil {
		t.Fatalf("expected 60-stm.conf at %s: %v", dropinFile, err)
	}
	if !strings.Contains(string(dropinData), "PATH=${HOME}/.local/bin:${PATH}") {
		t.Errorf("expected 60-stm.conf to set PATH, got: %s", string(dropinData))
	}

	// The official wrappers belong to AceSLS; the launcher must not replace them.
	officialPath := filepath.Join(tempHome, ".local/share/SLSsteam/path/steam")
	if _, err := os.Lstat(officialPath); !os.IsNotExist(err) {
		t.Errorf("launcher deployment must not write %s, got err=%v", officialPath, err)
	}
}

func TestLauncherScriptDelegatesToOfficialWrappers(t *testing.T) {
	for _, want := range []string{
		"SLS_ROOT=\"$HOME/.local/share/SLSsteam\"",
		"SLS_PATH_DIR=\"$SLS_ROOT/path\"",
		"od -An -tu1 -j4 -N1 \"$SLS_HOOK\"",
		"case \"$SLS_CLASS\" in",
		"try_wrapper \"$SLS_PATH_DIR/steam\" \"$@\"",
		"try_wrapper \"$SLS_PATH_DIR/steam-native\" \"$@\"",
		"try_wrapper \"$SLS_PATH_DIR/steam-runtime\" \"$@\"",
		"_STM_LAUNCHER_ACTIVE",
		"purge|uninstall|doctor|fix|install|update|rollback|snapshot|status|cheevo|launch-hook",
		"stm launch-hook",
	} {
		if !strings.Contains(LauncherScript, want) {
			t.Errorf("expected launcher script to contain %q", want)
		}
	}
	if strings.Contains(LauncherScript, "export LD_AUDIT=") {
		t.Error("launcher must not set LD_AUDIT itself; the official wrapper owns it")
	}
	if strings.Contains(LauncherScript, "_STM_WRAPPER_ACTIVE") {
		t.Error("launcher must not share the legacy wrapper guard variable")
	}
	if strings.Contains(LauncherScript, "eval \"exec") {
		t.Error("launcher script must not rebuild arguments with eval")
	}
}

func TestLauncherScriptCloudRedirectInjection(t *testing.T) {
	if !strings.Contains(LauncherScript, `"$HOME/.local/share/CloudRedirect/x86_64/cloud_redirect.so"`) {
		t.Error("launcher is missing the architecture-specific cloud hook path")
	}
	if !strings.Contains(LauncherScript, `"$HOME/.local/share/CloudRedirect/cloud_redirect.so"`) {
		t.Error("launcher is missing the default cloud hook path")
	}
	if !strings.Contains(LauncherScript, `export LD_PRELOAD="$cand${LD_PRELOAD:+:$LD_PRELOAD}"`) {
		t.Error("launcher must inject cloud_redirect.so via LD_PRELOAD")
	}
	if n := strings.Count(LauncherScript, "env -u LD_PRELOAD -u LD_AUDIT"); n != 2 {
		t.Errorf("both launch-hook branches must clear LD_PRELOAD/LD_AUDIT, got %d occurrences", n)
	}
	for _, preload := range []string{"extest", "libextest.so"} {
		if strings.Contains(LauncherScript, preload) {
			t.Errorf("launcher must not add unrelated %s preloads", preload)
		}
	}
}

func TestDeployEnvironmentDropin(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	if err := DeployEnvironmentDropin(); err != nil {
		t.Fatalf("DeployEnvironmentDropin failed: %v", err)
	}

	dropinFile := filepath.Join(tempHome, ".config/environment.d/60-stm.conf")
	dropinData, err := os.ReadFile(dropinFile)
	if err != nil {
		t.Fatalf("expected 60-stm.conf at %s: %v", dropinFile, err)
	}
	if !strings.Contains(string(dropinData), "PATH=${HOME}/.local/bin:${PATH}") {
		t.Errorf("expected 60-stm.conf to set PATH, got: %s", string(dropinData))
	}
}

func TestEnsureShellPathProfiles(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	bashrc := filepath.Join(tempHome, ".bashrc")
	_ = os.WriteFile(bashrc, []byte("# existing bashrc\n"), 0644)

	if err := EnsureShellPathProfiles(); err != nil {
		t.Fatalf("EnsureShellPathProfiles failed: %v", err)
	}

	data, err := os.ReadFile(bashrc)
	if err != nil {
		t.Fatalf("failed to read .bashrc: %v", err)
	}
	if !strings.Contains(string(data), `export PATH="$HOME/.local/bin:$PATH"`) {
		t.Errorf("expected PATH export in .bashrc, got: %s", string(data))
	}

	_ = EnsureShellPathProfiles()
	data2, _ := os.ReadFile(bashrc)
	if string(data) != string(data2) {
		t.Error("EnsureShellPathProfiles is not idempotent")
	}
}

func TestDeploySteamOSLauncherDropinNoOpOnNonSteamOS(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	if _, err := os.Stat("/usr/lib/steamos/steam-launcher"); err != nil {
		if err := DeploySteamOSLauncherDropin(); err != nil {
			t.Fatalf("unexpected error on non-SteamOS: %v", err)
		}
		dropinFile := filepath.Join(tempHome, ".config/systemd/user/steam-launcher.service.d/60-stm.conf")
		if _, err := os.Stat(dropinFile); err == nil {
			t.Error("expected dropin NOT to be created when /usr/lib/steamos/steam-launcher does not exist")
		}
	}
}

func TestIsLocalBinInPath(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	binDir := filepath.Join(tempHome, ".local/bin")

	t.Setenv("PATH", "/usr/bin:/bin")
	if IsLocalBinInPath() {
		t.Error("expected IsLocalBinInPath to be false when not in PATH")
	}

	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	if !IsLocalBinInPath() {
		t.Error("expected IsLocalBinInPath to be true when in PATH")
	}
}

func TestIsSystemdRunning(t *testing.T) {
	_ = IsSystemdRunning()
}

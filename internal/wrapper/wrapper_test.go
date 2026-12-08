package wrapper

import (
	"fmt"
	"os"
	"os/exec"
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
		XDGRuntimeSetup,
		"SLS_ROOT=\"$STM_DATA_HOME/SLSsteam\"",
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
	if strings.Contains(LauncherScript, "$HOME/.local/share/SLSsteam") {
		t.Error("launcher script must not hardcode the SLSsteam data home")
	}
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(LauncherScript)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("launcher script is not POSIX sh: %v (%s)", err, out)
	}
}

func TestLauncherScriptCloudRedirectInjection(t *testing.T) {
	if !strings.Contains(LauncherScript, `"$STM_DATA_HOME/CloudRedirect/x86_64/cloud_redirect.so"`) {
		t.Error("launcher is missing the architecture-specific cloud hook path")
	}
	if !strings.Contains(LauncherScript, `"$STM_DATA_HOME/CloudRedirect/cloud_redirect.so"`) {
		t.Error("launcher is missing the default cloud hook path")
	}
	if !strings.Contains(LauncherScript, `"$STM_BIN" cloud ready`) || !strings.Contains(LauncherScript, "STM_CLOUD_MODE") {
		t.Error("launcher must ask stm for the offline CloudRedirect hook mode")
	}
	if !strings.Contains(LauncherScript, `"$CLOUD_MODE" != "unavailable"`) {
		t.Error("launcher must skip CloudRedirect preload when the hook is unavailable")
	}
	if !strings.Contains(LauncherScript, `-j4 -N1 "$cand"`) {
		t.Error("launcher must verify the CloudRedirect hook ELF class before preload")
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
	original := lookPath
	t.Cleanup(func() { lookPath = original })
	lookPath = func(string) (string, error) { return "", fmt.Errorf("zsh not found") }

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

func TestDeploySteamOSLauncherDropinGuardedBranches(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	original := SteamOSLauncherPath
	t.Cleanup(func() { SteamOSLauncherPath = original })

	launcher := filepath.Join(tempHome, "steam-launcher")
	dropinFile := filepath.Join(tempHome, ".config/systemd/user/steam-launcher.service.d/60-stm.conf")

	SteamOSLauncherPath = filepath.Join(tempHome, "missing-launcher")
	if err := DeploySteamOSLauncherDropin(); err != nil {
		t.Fatalf("unexpected error when launcher is missing: %v", err)
	}
	if _, err := os.Stat(dropinFile); !os.IsNotExist(err) {
		t.Errorf("dropin must not be created when launcher is missing, got %v", err)
	}

	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	SteamOSLauncherPath = launcher
	if err := DeploySteamOSLauncherDropin(); err != nil {
		t.Fatalf("DeploySteamOSLauncherDropin failed: %v", err)
	}
	data, err := os.ReadFile(dropinFile)
	if err != nil {
		t.Fatalf("expected dropin at %s: %v", dropinFile, err)
	}
	if !strings.Contains(string(data), "ExecStart=/usr/bin/env PATH=") || !strings.Contains(string(data), " "+launcher) {
		t.Errorf("unexpected dropin content: %s", data)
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

func TestDeployUserLauncherUsesXDGDataAndConfigHome(t *testing.T) {
	home := t.TempDir()
	dataHome := filepath.Join(home, "xdg-data")
	configHome := filepath.Join(home, "xdg-config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("XDG_CONFIG_HOME", configHome)

	if err := DeployUserLauncher(); err != nil {
		t.Fatalf("DeployUserLauncher failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataHome, "applications/steam.desktop")); err != nil {
		t.Errorf("desktop entry missing from XDG data home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(configHome, "environment.d/60-stm.conf")); err != nil {
		t.Errorf("environment dropin missing from XDG config home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".local/share/applications/steam.desktop")); !os.IsNotExist(err) {
		t.Errorf("desktop entry written to legacy home path: %v", err)
	}
}

func TestXDGRuntimeSetupIgnoresRelativeValues(t *testing.T) {
	home := t.TempDir()
	script := "#!/bin/sh\n" + XDGRuntimeSetup + "\nprintf '%s|%s\\n' \"$STM_DATA_HOME\" \"$STM_CONFIG_HOME\"\n"

	for _, tc := range []struct {
		name     string
		dataHome string
		config   string
		want     string
	}{
		{name: "absolute", dataHome: "/custom/data", config: "/custom/config", want: "/custom/data|/custom/config"},
		{name: "relative", dataHome: "relative/data", config: "relative/config", want: filepath.Join(home, ".local/share") + "|" + filepath.Join(home, ".config")},
		{name: "unset", dataHome: "", config: "", want: filepath.Join(home, ".local/share") + "|" + filepath.Join(home, ".config")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("sh", "-c", script)
			cmd.Env = append(os.Environ(), "HOME="+home, "XDG_DATA_HOME="+tc.dataHome, "XDG_CONFIG_HOME="+tc.config)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("sh failed: %v (%s)", err, out)
			}
			if got := strings.TrimSpace(string(out)); got != tc.want {
				t.Errorf("runtime XDG roots = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEnsureShellPathProfilesWithZDotDir(t *testing.T) {
	home := t.TempDir()
	zdotDir := filepath.Join(home, "zdot")
	if err := os.MkdirAll(zdotDir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", zdotDir)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	original := lookPath
	t.Cleanup(func() { lookPath = original })
	lookPath = func(string) (string, error) { return "/usr/bin/zsh", nil }

	if err := EnsureShellPathProfiles(); err != nil {
		t.Fatalf("EnsureShellPathProfiles failed: %v", err)
	}
	for _, zshrc := range []string{filepath.Join(home, ".zshrc"), filepath.Join(zdotDir, ".zshrc")} {
		data, err := os.ReadFile(zshrc)
		if err != nil {
			t.Fatalf("expected PATH export in %s: %v", zshrc, err)
		}
		if !strings.Contains(string(data), `export PATH="$HOME/.local/bin:$PATH"`) {
			t.Errorf("missing PATH export in %s: %s", zshrc, data)
		}
	}
}

func TestEnsureShellPathProfilesSkipsAbsentZshProfiles(t *testing.T) {
	home := t.TempDir()
	zdotDir := filepath.Join(home, "zdot")
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", zdotDir)
	original := lookPath
	t.Cleanup(func() { lookPath = original })
	lookPath = func(string) (string, error) { return "", fmt.Errorf("zsh not found") }

	if err := EnsureShellPathProfiles(); err != nil {
		t.Fatalf("EnsureShellPathProfiles failed: %v", err)
	}
	for _, zshrc := range []string{filepath.Join(home, ".zshrc"), filepath.Join(zdotDir, ".zshrc")} {
		if _, err := os.Stat(zshrc); !os.IsNotExist(err) {
			t.Errorf("should not create %s without zsh or an existing file, got %v", zshrc, err)
		}
	}
}

func TestDeployGUIDesktopEntry(t *testing.T) {
	home := t.TempDir()
	dataHome := filepath.Join(home, "xdg-data")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", dataHome)

	guiBin := GetGUIPath()
	if err := os.MkdirAll(filepath.Dir(guiBin), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(guiBin, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}

	if err := DeployDesktopEntry(GetWrapperPath()); err != nil {
		t.Fatalf("DeployDesktopEntry failed: %v", err)
	}

	guiDesktop := filepath.Join(dataHome, "applications/stm-gui.desktop")
	data, err := os.ReadFile(guiDesktop)
	if err != nil {
		t.Fatalf("expected stm-gui.desktop at %s: %v", guiDesktop, err)
	}
	content := string(data)
	if !strings.Contains(content, "Exec=env -u LD_PRELOAD -u LD_AUDIT "+guiBin) {
		t.Errorf("expected LD_PRELOAD/LD_AUDIT-stripped Exec line, got:\n%s", content)
	}
}

package purge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"stm/internal/progress"
	"stm/internal/wrapper"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func disablePurgeProcesses(t *testing.T) {
	t.Helper()
	old := purgeProcessesFn
	purgeProcessesFn = func() {}
	t.Cleanup(func() { purgeProcessesFn = old })
}

func TestDoPurge(t *testing.T) {
	disablePurgeProcesses(t)
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", filepath.Join(tempHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tempHome, ".config"))

	steamRoot := filepath.Join(tempHome, ".local/share/Steam")
	writeTestFile(t, filepath.Join(steamRoot, "package/steamclient.so"), "steam")
	steamCfg := filepath.Join(steamRoot, "Steam.cfg")
	writeTestFile(t, steamCfg, "BootStrapperInhibitAll=enable\n")

	steamosDropinDir := filepath.Join(tempHome, ".config/systemd/user/steam-launcher.service.d")
	steamosDropin := filepath.Join(steamosDropinDir, "60-stm.conf")
	writeTestFile(t, steamosDropin, "# dropin\n")

	desktopDir := filepath.Join(tempHome, "Desktop")
	deskShortcut := filepath.Join(desktopDir, "steam.desktop")
	writeTestFile(t, deskShortcut, "[Desktop Entry]\nName=Steam\nExec=/home/test/.local/bin/steam %U\n# stm managed\n")
	mimeCache := filepath.Join(desktopDir, "mimeinfo.cache")
	writeTestFile(t, mimeCache, "[MIME Cache]\n")

	if err := wrapper.DeployUserLauncher(); err != nil {
		t.Fatalf("DeployUserLauncher failed: %v", err)
	}
	wPath := wrapper.GetWrapperPath()
	if _, err := os.Stat(wPath); err != nil {
		t.Fatalf("wrapper not found before purge: %v", err)
	}

	slsInstallDir := filepath.Join(tempHome, ".local/share/SLSsteam")
	writeTestFile(t, filepath.Join(slsInstallDir, "SLSsteam.so"), "hook")
	writeTestFile(t, filepath.Join(slsInstallDir, "path/steam"), "#!/bin/sh\n")
	writeTestFile(t, filepath.Join(slsInstallDir, "plugins/game.lua"), "addappid(620)\n")

	slsConfigDir := filepath.Join(tempHome, ".config/SLSsteam")
	writeTestFile(t, filepath.Join(slsConfigDir, "config.yaml"), "API: yes\nDisableUpdates: yes\n")
	writeTestFile(t, filepath.Join(slsConfigDir, "plugins/game.lua"), "plugin\n")

	cloudInstallDir := filepath.Join(tempHome, ".local/share/CloudRedirect")
	cloudConfigDir := filepath.Join(tempHome, ".config/CloudRedirect")
	writeTestFile(t, filepath.Join(cloudInstallDir, "cloud_redirect.so"), "hook")
	writeTestFile(t, filepath.Join(cloudConfigDir, "config.json"), "{}\n")

	stmStateDir := configStateDir(tempHome)
	writeTestFile(t, filepath.Join(stmStateDir, "state.json"), `{"active_arch":"x86_64"}`)
	stmCacheDir := filepath.Join(tempHome, ".local/state/stm/cache")
	writeTestFile(t, filepath.Join(stmCacheDir, "keys.json"), "{}\n")

	unrelatedSteamCfg := filepath.Join(tempHome, ".config/Steam/userdata")
	unrelatedDoc := filepath.Join(tempHome, "Documents/notes.txt")
	writeTestFile(t, filepath.Join(unrelatedSteamCfg, "localconfig.vdf"), "keep")
	writeTestFile(t, unrelatedDoc, "keep")

	if err := DoPurge(); err != nil {
		t.Fatalf("DoPurge failed: %v", err)
	}

	for _, dir := range []string{slsInstallDir, slsConfigDir, cloudInstallDir, cloudConfigDir, stmStateDir, stmCacheDir} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed during purge", dir)
		}
	}

	if _, err := os.Stat(wPath); !os.IsNotExist(err) {
		t.Error("wrapper was not removed during purge")
	}
	binDir := wrapper.GetLocalBinDir()
	for _, alias := range []string{"steam-jupiter", "bazzite-steam"} {
		if _, err := os.Lstat(filepath.Join(binDir, alias)); !os.IsNotExist(err) {
			t.Errorf("handheld alias %s was not removed during purge", alias)
		}
	}

	envConf := filepath.Join(tempHome, ".config/environment.d/60-stm.conf")
	if _, err := os.Stat(envConf); err == nil {
		t.Error("environment drop-in was not removed during purge")
	}
	if _, err := os.Stat(steamosDropin); err == nil {
		t.Error("SteamOS launcher drop-in was not removed during purge")
	}
	if _, err := os.Stat(steamCfg); !os.IsNotExist(err) {
		t.Error("Steam.cfg was not removed during purge")
	}

	if _, err := os.Stat(filepath.Join(unrelatedSteamCfg, "localconfig.vdf")); err != nil {
		t.Errorf("unrelated Steam user config was removed during purge: %v", err)
	}
	if _, err := os.Stat(unrelatedDoc); err != nil {
		t.Errorf("unrelated document was removed during purge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(steamRoot, "package/steamclient.so")); err != nil {
		t.Errorf("Steam install directory was removed during purge: %v", err)
	}

	if deskData, err := os.ReadFile(deskShortcut); err != nil {
		t.Errorf("desktop shortcut was deleted: %v", err)
	} else if strings.Contains(string(deskData), "stm managed") {
		t.Errorf("desktop shortcut was not restored to stock Steam: %s", string(deskData))
	}
	if _, err := os.Stat(mimeCache); !os.IsNotExist(err) {
		t.Errorf("Desktop/mimeinfo.cache was not removed during purge")
	}
}

func TestDoPurgeUsesXDGPathsAndPreservesUnrelatedConfig(t *testing.T) {
	disablePurgeProcesses(t)
	home := t.TempDir()
	xdgConfig := filepath.Join(home, "xdg-config")
	xdgData := filepath.Join(home, "xdg-data")
	xdgState := filepath.Join(home, "xdg-state")
	t.Setenv("HOME", home)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)
	t.Setenv("XDG_DATA_HOME", xdgData)
	t.Setenv("XDG_STATE_HOME", xdgState)
	t.Setenv("TMPDIR", xdgState)

	dirs := []string{
		filepath.Join(xdgConfig, "SLSsteam"),
		filepath.Join(xdgData, "SLSsteam"),
		filepath.Join(xdgConfig, "CloudRedirect"),
		filepath.Join(home, ".config/CloudRedirect"),
		filepath.Join(xdgData, "CloudRedirect"),
		filepath.Join(xdgConfig, "stm"),
		filepath.Join(xdgData, "stm"),
		filepath.Join(xdgState, "stm"),
		filepath.Join(xdgState, "slsteam-moon"),
	}
	for _, dir := range dirs {
		writeTestFile(t, filepath.Join(dir, "artifact"), "remove me")
	}

	files := []string{
		filepath.Join(xdgState, "SLSsteam.API"),
		filepath.Join(xdgData, "bash-completion/completions/stm"),
		filepath.Join(xdgConfig, "fish/completions/stm.fish"),
		filepath.Join(home, ".zfunc/_stm"),
		filepath.Join(home, ".zsh/completions/_stm"),
	}
	for _, file := range files {
		writeTestFile(t, file, "remove me")
	}

	profile := filepath.Join(home, ".bashrc")
	writeTestFile(t, profile, "# keep me\n# Added by Steam Tool Manager (stm)\nexport PATH=\"$HOME/.local/bin:$PATH\"\n# Added by Steam Tool Manager (stm)\nfpath=(\"$HOME/.zfunc\" $fpath)\n")

	steamCfg := filepath.Join(xdgData, "Steam/Steam.cfg")
	writeTestFile(t, steamCfg, "BootStrapperInhibitAll=enable\nUnrelatedSetting=preserve\n")

	managedEntry := filepath.Join(xdgData, "applications/steam.desktop")
	writeTestFile(t, managedEntry, "[Desktop Entry]\nExec=/home/test/.local/bin/steam %U\n# stm managed\n")
	managedGUIEntry := filepath.Join(xdgData, "applications/stm-gui.desktop")
	writeTestFile(t, managedGUIEntry, "[Desktop Entry]\nExec=env -u LD_PRELOAD -u LD_AUDIT /home/test/.local/bin/stm-gui\nComment=stm managed\n")

	target := filepath.Join(home, "Desktop/keep.txt")
	writeTestFile(t, target, "do not touch")
	shortcut := filepath.Join(home, "Desktop/steam.desktop")
	if err := os.Symlink(target, shortcut); err != nil {
		t.Fatal(err)
	}

	if err := DoPurge(); err != nil {
		t.Fatalf("DoPurge failed: %v", err)
	}

	for _, dir := range dirs {
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed during purge", dir)
		}
	}
	for _, file := range files {
		if _, err := os.Lstat(file); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed during purge", file)
		}
	}
	if _, err := os.Lstat(managedEntry); !os.IsNotExist(err) {
		t.Error("managed desktop entry was not removed")
	}
	if _, err := os.Lstat(managedGUIEntry); !os.IsNotExist(err) {
		t.Error("managed GUI desktop entry was not removed")
	}

	cfgData, err := os.ReadFile(steamCfg)
	if err != nil {
		t.Fatalf("Steam.cfg was removed: %v", err)
	}
	if strings.Contains(string(cfgData), "BootStrapperInhibitAll") {
		t.Errorf("blocking directive survived purge: %q", cfgData)
	}
	if !strings.Contains(string(cfgData), "UnrelatedSetting=preserve") {
		t.Errorf("unrelated Steam.cfg setting was removed: %q", cfgData)
	}

	profileData, err := os.ReadFile(profile)
	if err != nil {
		t.Fatalf("profile was removed: %v", err)
	}
	if !strings.Contains(string(profileData), "# keep me") {
		t.Errorf("unrelated profile content was removed: %q", profileData)
	}
	if strings.Contains(string(profileData), "Added by Steam Tool Manager") || strings.Contains(string(profileData), ".local/bin") || strings.Contains(string(profileData), ".zfunc") {
		t.Errorf("stm profile entries survived purge: %q", profileData)
	}

	targetData, err := os.ReadFile(target)
	if err != nil || string(targetData) != "do not touch" {
		t.Errorf("symlink target was modified: %q, %v", targetData, err)
	}
	info, err := os.Lstat(shortcut)
	if err != nil {
		t.Fatalf("desktop shortcut was not restored: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Error("desktop shortcut symlink was not replaced")
	}
	shortcutData, err := os.ReadFile(shortcut)
	if err != nil || !strings.Contains(string(shortcutData), "[Desktop Entry]") {
		t.Errorf("desktop shortcut was not restored: %q, %v", shortcutData, err)
	}
}

func TestResolvePurgePathsIgnoresRelativeXDG(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "relative-config")
	t.Setenv("XDG_DATA_HOME", "relative-data")
	t.Setenv("XDG_STATE_HOME", "relative-state")

	got, err := resolvePurgePaths()
	if err != nil {
		t.Fatal(err)
	}
	if got.configHome != filepath.Join(home, ".config") ||
		got.dataHome != filepath.Join(home, ".local/share") ||
		got.stateHome != filepath.Join(home, ".local/state") {
		t.Fatalf("unexpected purge paths: %+v", got)
	}
}

func configStateDir(home string) string {
	return filepath.Join(home, ".local/share/stm")
}

func TestDoPurgeWithProgressEmitsEventsWithoutStdout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local/state"))
	disablePurgeProcesses(t)

	var events []progress.Event
	err := DoPurgeWithProgress(progress.SinkFunc(func(ev progress.Event) {
		events = append(events, ev)
	}))
	if err != nil {
		t.Fatalf("DoPurgeWithProgress failed: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("expected progress events from DoPurgeWithProgress")
	}
}

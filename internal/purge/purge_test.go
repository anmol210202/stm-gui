package purge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func TestDoPurge(t *testing.T) {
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

func configStateDir(home string) string {
	return filepath.Join(home, ".local/share/stm")
}

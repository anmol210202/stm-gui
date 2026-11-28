package purge

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"stm/internal/config"
	"stm/internal/steam"
	"stm/internal/ui"
	"stm/internal/wrapper"
)

// DoPurge removes SLSsteam, CloudRedirect, and stm-managed state,
// restoring Steam to its stock configuration.
func DoPurge() error {
	ui.Header("Stock Steam Restoration (Purge)")

	ui.Info("Terminating running Steam instances...")
	steam.KillSteam()

	home := os.Getenv("HOME")

	ui.Info("Removing launcher wrapper and handheld aliases...")
	wPath := wrapper.GetWrapperPath()
	binDir := wrapper.GetLocalBinDir()
	for _, f := range []string{wPath, filepath.Join(binDir, "steam-jupiter"), filepath.Join(binDir, "bazzite-steam")} {
		if _, err := os.Lstat(f); err == nil {
			ui.Info(fmt.Sprintf("Removing launcher/alias: %s", f))
			_ = os.Remove(f)
		}
	}

	envConf := filepath.Join(home, ".config/environment.d/60-stm.conf")
	if _, err := os.Stat(envConf); err == nil {
		ui.Info(fmt.Sprintf("Removing environment drop-in: %s", envConf))
		_ = os.Remove(envConf)
	}

	steamosDropin := filepath.Join(home, ".config/systemd/user/steam-launcher.service.d/60-stm.conf")
	if _, err := os.Stat(steamosDropin); err == nil {
		ui.Info(fmt.Sprintf("Removing SteamOS launcher drop-in: %s", steamosDropin))
		_ = os.Remove(steamosDropin)
		_ = os.Remove(filepath.Dir(steamosDropin))
	}

	for _, df := range []string{
		filepath.Join(home, ".local/share/applications/steam.desktop"),
		filepath.Join(home, ".local/share/applications/steam-native.desktop"),
		filepath.Join(home, ".local/share/applications/com.valvesoftware.Steam.desktop"),
		filepath.Join(home, ".config/autostart/steam.desktop"),
	} {
		if data, err := os.ReadFile(df); err == nil {
			if strings.Contains(string(data), "stm managed") || strings.Contains(string(data), ".local/bin/steam") || strings.Contains(string(data), "SLSsteam") {
				ui.Info(fmt.Sprintf("Removing desktop entry: %s", df))
				_ = os.Remove(df)
			}
		}
	}
	_ = exec.Command("update-desktop-database", filepath.Join(home, ".local/share/applications")).Run()

	deskShortcut := filepath.Join(home, "Desktop/steam.desktop")
	if data, err := os.ReadFile(deskShortcut); err == nil {
		if strings.Contains(string(data), "stm managed") || strings.Contains(string(data), ".local/bin/steam") || strings.Contains(string(data), "SLSsteam") {
			ui.Info("Restoring Desktop shortcut to stock Steam...")
			restored := false
			for _, sysDesk := range []string{"/usr/share/applications/steam.desktop", "/usr/share/applications/com.valvesoftware.Steam.desktop"} {
				if sysData, err := os.ReadFile(sysDesk); err == nil {
					_ = os.WriteFile(deskShortcut, sysData, 0755)
					restored = true
					break
				}
			}
			if !restored {
				stockDesk := "[Desktop Entry]\nName=Steam\nComment=Application for managing and playing games on Steam\nExec=/usr/bin/steam %U\nIcon=steam\nTerminal=false\nType=Application\nCategories=Network;FileTransfer;Game;\n"
				_ = os.WriteFile(deskShortcut, []byte(stockDesk), 0755)
			}
		}
	}
	_ = os.Remove(filepath.Join(home, "Desktop/mimeinfo.cache"))

	dirsToRemove := []string{
		filepath.Join(home, ".local/share/SLSsteam"),
		filepath.Join(home, ".config/SLSsteam"),
		filepath.Join(home, ".local/share/CloudRedirect"),
		filepath.Join(home, ".config/CloudRedirect"),
		config.GetSTMDir(),
		filepath.Join(home, ".local/state/stm"),
	}
	for _, d := range dirsToRemove {
		if _, err := os.Stat(d); err == nil {
			ui.Info(fmt.Sprintf("Deleting %s", d))
			_ = os.RemoveAll(d)
		}
	}

	if sdir, err := steam.FindSteamDir(); err == nil && sdir != "" {
		for _, cfg := range []string{"Steam.cfg", "steam.cfg"} {
			cfgPath := filepath.Join(sdir, cfg)
			if _, err := os.Stat(cfgPath); err == nil {
				ui.Info(fmt.Sprintf("Removing update-blocker %s", cfgPath))
				_ = os.Remove(cfgPath)
			}
		}

		for _, root := range []string{
			sdir,
			filepath.Join(home, ".steam/steam"),
			filepath.Join(home, ".steam/root"),
			filepath.Join(home, ".steam/debian-installation"),
			filepath.Join(home, ".local/share/Steam"),
		} {
			_ = os.Remove(filepath.Join(root, "Steam.cfg"))
			_ = os.Remove(filepath.Join(root, "steam.cfg"))
		}
	}

	if _, err := os.Stat("/usr/local/bin/steam"); err == nil {
		ui.Warn("Found manual launcher at /usr/local/bin/steam! Delete it with: sudo rm /usr/local/bin/steam")
	}
	if realSteam, err := steam.FindRealSteamBinary(""); err == nil {
		ui.Info(fmt.Sprintf("Distro Steam binary found: %s", realSteam))
	}

	ui.Footer()

	fmt.Printf(" %s✔%s  %s%sStock Steam successfully restored!%s\n", ui.Green, ui.Reset, ui.Bold, ui.Green, ui.Reset)
	fmt.Printf("    %sAll hooks, configs, sidecars, and environment modifications have been removed.%s\n\n", ui.Subtext, ui.Reset)
	return nil
}

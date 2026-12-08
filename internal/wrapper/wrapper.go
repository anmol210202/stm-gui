package wrapper

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"stm/internal/paths"
)

var lookPath = exec.LookPath

// SteamOSLauncherPath is the guarded SteamOS launcher discovered by the drop-in check.
var SteamOSLauncherPath = "/usr/lib/steamos/steam-launcher"

const XDGRuntimeSetup = `case "${XDG_DATA_HOME:-}" in
    /*) STM_DATA_HOME="$XDG_DATA_HOME" ;;
    *) STM_DATA_HOME="$HOME/.local/share" ;;
esac
case "${XDG_CONFIG_HOME:-}" in
    /*) STM_CONFIG_HOME="$XDG_CONFIG_HOME" ;;
    *) STM_CONFIG_HOME="$HOME/.config" ;;
esac
`

const LauncherScript = `#!/bin/sh
# AceSLS SLSsteam launcher (managed by stm).
# Delegates to the official AceSLS wrapper under the XDG data home;
# that wrapper supplies the LD_AUDIT hook exactly as shipped upstream.

` + XDGRuntimeSetup + `
SELF="$(readlink -f "$0" 2>/dev/null || echo "$0")"

# 1. Forward stm subcommands when the launcher is invoked by mistake.
case "${1:-}" in
    launch)
        shift
        ;;
    purge|uninstall|doctor|fix|install|update|rollback|snapshot|status|cheevo|launch-hook)
        CMD="$1"
        shift
        if command -v stm >/dev/null 2>&1; then
            exec stm "$CMD" "$@"
        elif [ -x "$HOME/.local/bin/stm" ]; then
            exec "$HOME/.local/bin/stm" "$CMD" "$@"
        fi
        ;;
esac

# 2. Anti-recursion guard: system Steam scripts may call "steam" from PATH again.
if [ "${_STM_LAUNCHER_ACTIVE:-0}" = "1" ]; then
    for direct in /usr/lib/steam/steam "$STM_DATA_HOME/Steam/steam.sh" "$HOME/.steam/steam/steam.sh"; do
        if [ -x "$direct" ] && [ "$(readlink -f "$direct" 2>/dev/null || echo "$direct")" != "$SELF" ]; then
            exec "$direct" "$@"
        fi
    done
    echo "stm: recursive launcher invocation detected, exiting." >&2
    exit 127
fi
export _STM_LAUNCHER_ACTIVE=1

# 3. Detect the installed hook class (ELF EI_CLASS: 1=32-bit, 2=64-bit) so the
# matching official wrapper is used. The wrapper itself owns LD_AUDIT.
SLS_ROOT="$STM_DATA_HOME/SLSsteam"
SLS_PATH_DIR="$SLS_ROOT/path"
SLS_HOOK="$SLS_ROOT/SLSsteam.so"
SLS_CLASS=""
if [ -f "$SLS_HOOK" ] && command -v od >/dev/null 2>&1; then
    SLS_CLASS="$(od -An -tu1 -j4 -N1 "$SLS_HOOK" 2>/dev/null | tr -d ' \n')"
fi

try_wrapper() {
    candidate="$1"
    shift
    candidate_real="$(readlink -f "$candidate" 2>/dev/null || echo "$candidate")"
    if [ -x "$candidate" ] && [ "$candidate_real" != "$SELF" ]; then
        exec "$candidate" "$@"
    fi
}

# 4. Ask stm whether CloudRedirect is unavailable, local-only, or fully
# configured. This check is offline: it never calls the cloud CLI or network.
STM_BIN=""
if command -v stm >/dev/null 2>&1; then
    STM_BIN="$(command -v stm)"
elif [ -x "$HOME/.local/bin/stm" ]; then
    STM_BIN="$HOME/.local/bin/stm"
fi

CLOUD_MODE="unavailable"
if [ -n "$STM_BIN" ]; then
    CLOUD_MODE="$("$STM_BIN" cloud ready 2>/dev/null || true)"
fi
case "$CLOUD_MODE" in
    configured|local-only|unavailable) ;;
    *) CLOUD_MODE="unavailable" ;;
esac
export STM_CLOUD_MODE="$CLOUD_MODE"

# 5. Inject CloudRedirect only when it is usable. A local-only setup still
# serves saves immediately; only provider work is skipped. The official wrapper
# preserves this LD_PRELOAD when it execs Steam.
if [ "$CLOUD_MODE" != "unavailable" ]; then
    for cand in "$STM_DATA_HOME/CloudRedirect/x86_64/cloud_redirect.so" \
                "$STM_DATA_HOME/CloudRedirect/cloud_redirect.so"; do
        if [ -f "$cand" ] && [ "$(od -An -tu1 -j4 -N1 "$cand" 2>/dev/null | tr -d ' \n')" = "2" ]; then
            export LD_PRELOAD="$cand${LD_PRELOAD:+:$LD_PRELOAD}"
            break
        fi
    done
fi

# 6. Background notification hook; errors must not block Steam startup.
# It execs cloud_redirect_cli, which dlopens the hook itself; inheriting
# LD_PRELOAD here would load the library twice and corrupt the heap.
if command -v stm >/dev/null 2>&1; then
    env -u LD_PRELOAD -u LD_AUDIT stm launch-hook >/dev/null 2>&1 &
elif [ -x "$HOME/.local/bin/stm" ]; then
    env -u LD_PRELOAD -u LD_AUDIT "$HOME/.local/bin/stm" launch-hook >/dev/null 2>&1 &
fi

# 7. Hand off to the official AceSLS wrapper, preserving all Steam arguments.
case "$SLS_CLASS" in
    1)
        try_wrapper "$SLS_PATH_DIR/steam-native" "$@"
        try_wrapper "$SLS_PATH_DIR/steam" "$@"
        try_wrapper "$SLS_PATH_DIR/steam-runtime" "$@"
        ;;
    *)
        try_wrapper "$SLS_PATH_DIR/steam" "$@"
        try_wrapper "$SLS_PATH_DIR/steam-runtime" "$@"
        try_wrapper "$SLS_PATH_DIR/steam-native" "$@"
        ;;
esac

echo "stm: no AceSLS SLSsteam wrapper found in $SLS_PATH_DIR" >&2
exit 127
`

const DesktopEntry = `[Desktop Entry]
Name=Steam
Comment=Application for managing and playing games on Steam (stm managed)
Exec=%s %U
Icon=steam
Terminal=false
Type=Application
Categories=Network;FileTransfer;Game;
MimeType=x-scheme-handler/steam;x-scheme-handler/steamlink;
Actions=Store;Community;Library;Servers;Screenshots;News;Settings;BigPicture;Friends;

[Desktop Action Store]
Name=Store
Exec=%s steam://store

[Desktop Action Community]
Name=Community
Exec=%s steam://url/SteamIDControlPage

[Desktop Action Library]
Name=Library
Exec=%s steam://open/games

[Desktop Action Servers]
Name=Servers
Exec=%s steam://open/servers

[Desktop Action Screenshots]
Name=Screenshots
Exec=%s steam://open/screenshots

[Desktop Action News]
Name=News
Exec=%s steam://open/news

[Desktop Action Settings]
Name=Settings
Exec=%s steam://open/settings

[Desktop Action BigPicture]
Name=Big Picture
Exec=%s steam://open/bigpicture

[Desktop Action Friends]
Name=Friends
Exec=%s steam://open/friends
`

const GUIDesktopEntry = `[Desktop Entry]
Name=Steam Tool Manager
Comment=Manage AceSLS SLSsteam games, depots, metadata, and CloudRedirect saves (stm managed)
Exec=env -u LD_PRELOAD -u LD_AUDIT %s
Icon=stm-gui
Terminal=false
Type=Application
Categories=Utility;Game;
StartupWMClass=stm-gui
StartupNotify=true
`

func GetLocalBinDir() string {
	return filepath.Join(paths.Home(), ".local/bin")
}

func GetWrapperPath() string {
	return filepath.Join(GetLocalBinDir(), "steam")
}

func GetGUIPath() string {
	return filepath.Join(GetLocalBinDir(), "stm-gui")
}

// EnsureShellPathProfiles ensures ~/.local/bin is present in shell startup profiles (~/.bashrc, ~/.profile, ~/.zshrc)
func EnsureShellPathProfiles() error {
	home := os.Getenv("HOME")
	if home == "" {
		return nil
	}

	exportLine := `export PATH="$HOME/.local/bin:$PATH"`
	profiles := make([]string, 0, 5)
	seen := make(map[string]bool)
	addProfile := func(profile string) {
		if !seen[profile] {
			seen[profile] = true
			profiles = append(profiles, profile)
		}
	}

	addProfile(filepath.Join(home, ".bashrc"))
	addProfile(filepath.Join(home, ".profile"))

	for _, cand := range []string{
		filepath.Join(home, ".bash_profile"),
		filepath.Join(home, ".xprofile"),
	} {
		if _, err := os.Stat(cand); err == nil {
			addProfile(cand)
		}
	}

	zshCandidates := []string{filepath.Join(home, ".zshrc")}
	if zdotDir := strings.TrimSpace(os.Getenv("ZDOTDIR")); zdotDir != "" && filepath.IsAbs(zdotDir) {
		zshCandidates = append(zshCandidates, filepath.Join(zdotDir, ".zshrc"))
	}
	_, err := lookPath("zsh")
	zshInstalled := err == nil
	for _, cand := range zshCandidates {
		if zshInstalled {
			addProfile(cand)
			continue
		}
		if _, err := os.Stat(cand); err == nil {
			addProfile(cand)
		}
	}

	for _, prof := range profiles {
		data, err := os.ReadFile(prof)
		if err != nil && !os.IsNotExist(err) {
			continue
		}
		content := string(data)
		if strings.Contains(content, `.local/bin:$PATH`) || strings.Contains(content, `.local/bin:"$PATH`) {
			continue
		}

		entry := fmt.Sprintf("\n# Added by Steam Tool Manager (stm)\n%s\n", exportLine)
		f, err := os.OpenFile(prof, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err == nil {
			_, _ = f.WriteString(entry)
			_ = f.Close()
		}
	}
	return nil
}

// IsSystemdRunning checks if systemd is active as init (PID 1).
func IsSystemdRunning() bool {
	_, err := os.Stat("/run/systemd/system")
	return err == nil
}

// DeploySteamOSLauncherDropin creates systemd user override for SteamOS steam-launcher.service
func DeploySteamOSLauncherDropin() error {
	if _, err := os.Stat(SteamOSLauncherPath); err != nil {
		return nil
	}

	if os.Getenv("HOME") == "" {
		return nil
	}

	dropinDir := filepath.Join(paths.ConfigHome(), "systemd/user/steam-launcher.service.d")
	if err := os.MkdirAll(dropinDir, 0755); err != nil {
		return err
	}

	binDir := GetLocalBinDir()
	content := fmt.Sprintf("# Managed by Steam Tool Manager (stm)\n[Service]\nExecStart=\nExecStart=/usr/bin/env PATH=%s:/usr/local/bin:/usr/bin %s\n", binDir, SteamOSLauncherPath)
	dropinFile := filepath.Join(dropinDir, "60-stm.conf")
	if err := os.WriteFile(dropinFile, []byte(content), 0644); err != nil {
		return err
	}

	if IsSystemdRunning() {
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	}
	return nil
}

func DeployEnvironmentDropin() error {
	envDir := filepath.Join(paths.ConfigHome(), "environment.d")
	if err := os.MkdirAll(envDir, 0755); err != nil {
		return err
	}

	dropin := filepath.Join(envDir, "60-stm.conf")
	content := "# Managed by stm (Steam Tool Manager)\n# Ensures ~/.local/bin precedes system PATH in systemd user sessions and gamescope/gaming mode.\nPATH=${HOME}/.local/bin:${PATH}\n"
	if err := os.WriteFile(dropin, []byte(content), 0644); err != nil {
		return err
	}

	_ = EnsureShellPathProfiles()
	_ = DeploySteamOSLauncherDropin()
	if IsSystemdRunning() {
		_ = exec.Command("systemctl", "--user", "import-environment", "PATH").Run()
	}
	return nil
}

func DeployUserLauncher() error {
	binDir := GetLocalBinDir()
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return err
	}

	target := GetWrapperPath()
	if err := os.WriteFile(target, []byte(LauncherScript), 0755); err != nil {
		return err
	}

	// Deploy handheld / gaming mode aliases
	for _, alias := range []string{"steam-jupiter", "bazzite-steam"} {
		aliasPath := filepath.Join(binDir, alias)
		_ = os.Remove(aliasPath)
		_ = os.Symlink("steam", aliasPath)
	}

	// The SLSsteam path directory belongs to the official AceSLS installer; stm
	// only deploys the ~/.local/bin/steam launcher that delegates into it.

	if err := DeployDesktopEntry(target); err != nil {
		return err
	}

	return DeployEnvironmentDropin()
}

func DeployDesktopEntry(wrapperPath string) error {
	desktopDir := filepath.Join(paths.DataHome(), "applications")
	if err := os.MkdirAll(desktopDir, 0755); err != nil {
		return err
	}

	content := strings.ReplaceAll(DesktopEntry, "%s", wrapperPath)

	// Deploy single canonical steam.desktop
	targetFile := filepath.Join(desktopDir, "steam.desktop")
	if err := os.WriteFile(targetFile, []byte(content), 0644); err != nil {
		return err
	}

	// Clean up duplicate/redundant desktop entries created by prior versions
	for _, dup := range []string{"steam-native.desktop", "com.valvesoftware.Steam.desktop"} {
		dupPath := filepath.Join(desktopDir, dup)
		if data, err := os.ReadFile(dupPath); err == nil {
			if strings.Contains(string(data), "stm managed") || strings.Contains(string(data), wrapperPath) || strings.Contains(string(data), "SLSsteam") {
				_ = os.Remove(dupPath)
			}
		}
	}

	// Update ~/Desktop/steam.desktop if Desktop folder exists
	desktopFolder := filepath.Join(paths.Home(), "Desktop")
	if fi, err := os.Stat(desktopFolder); err == nil && fi.IsDir() {
		deskShortcut := filepath.Join(desktopFolder, "steam.desktop")
		if _, err := os.Stat(deskShortcut); err == nil {
			_ = os.WriteFile(deskShortcut, []byte(content), 0755)
		}
	}

	// Update the XDG autostart entry if it exists
	autostartFile := filepath.Join(paths.ConfigHome(), "autostart/steam.desktop")
	if _, err := os.Stat(autostartFile); err == nil {
		autostartContent := fmt.Sprintf("[Desktop Entry]\nName=Steam\nExec=%s -silent %%U\nIcon=steam\nTerminal=false\nType=Application\nCategories=Network;FileTransfer;Game;\n", wrapperPath)
		_ = os.WriteFile(autostartFile, []byte(autostartContent), 0644)
	}

	guiPath := GetGUIPath()
	if fi, err := os.Stat(guiPath); err == nil && !fi.IsDir() && fi.Mode()&0111 != 0 {
		_ = deployGUIDesktopEntry(desktopDir, guiPath)
	}

	_ = exec.Command("update-desktop-database", desktopDir).Run()
	return nil
}

// DeployGUIDesktopEntry installs ~/.local/share/applications/stm-gui.desktop
// pointing at guiPath with LD_PRELOAD/LD_AUDIT stripped.
func DeployGUIDesktopEntry(guiPath string) error {
	desktopDir := filepath.Join(paths.DataHome(), "applications")
	if err := os.MkdirAll(desktopDir, 0755); err != nil {
		return err
	}
	if err := deployGUIDesktopEntry(desktopDir, guiPath); err != nil {
		return err
	}
	_ = exec.Command("update-desktop-database", desktopDir).Run()
	return nil
}

func deployGUIDesktopEntry(desktopDir, guiPath string) error {
	execTarget := guiPath
	if strings.ContainsAny(execTarget, " \t") {
		execTarget = `"` + execTarget + `"`
	}
	content := fmt.Sprintf(GUIDesktopEntry, execTarget)
	return os.WriteFile(filepath.Join(desktopDir, "stm-gui.desktop"), []byte(content), 0644)
}

func IsLocalBinInPath() bool {
	binDir := GetLocalBinDir()
	paths := filepath.SplitList(os.Getenv("PATH"))
	for _, p := range paths {
		if filepath.Clean(p) == filepath.Clean(binDir) {
			return true
		}
	}
	return false
}

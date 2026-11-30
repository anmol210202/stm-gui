package wrapper

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const LauncherScript = `#!/bin/sh
# AceSLS SLSsteam launcher (managed by stm).
# Delegates to the official AceSLS wrapper in ~/.local/share/SLSsteam/path;
# that wrapper supplies the LD_AUDIT hook exactly as shipped upstream.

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
    for direct in /usr/lib/steam/steam "$HOME/.local/share/Steam/steam.sh" "$HOME/.steam/steam/steam.sh"; do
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
SLS_ROOT="$HOME/.local/share/SLSsteam"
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

# 4. Inject CloudRedirect only (stm installs the library; the official wrapper
# preserves this LD_PRELOAD when it execs Steam).
for cand in "$HOME/.local/share/CloudRedirect/x86_64/cloud_redirect.so" \
            "$HOME/.local/share/CloudRedirect/cloud_redirect.so"; do
    if [ -f "$cand" ]; then
        export LD_PRELOAD="$cand${LD_PRELOAD:+:$LD_PRELOAD}"
        break
    fi
done

# 5. Background notification hook; errors must not block Steam startup.
# It execs cloud_redirect_cli, which dlopens the hook itself; inheriting
# LD_PRELOAD here would load the library twice and corrupt the heap.
if command -v stm >/dev/null 2>&1; then
    env -u LD_PRELOAD -u LD_AUDIT stm launch-hook >/dev/null 2>&1 &
elif [ -x "$HOME/.local/bin/stm" ]; then
    env -u LD_PRELOAD -u LD_AUDIT "$HOME/.local/bin/stm" launch-hook >/dev/null 2>&1 &
fi

# 6. Hand off to the official AceSLS wrapper, preserving all Steam arguments.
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

func GetLocalBinDir() string {
	home := os.Getenv("HOME")
	return filepath.Join(home, ".local/bin")
}

func GetWrapperPath() string {
	return filepath.Join(GetLocalBinDir(), "steam")
}

// EnsureShellPathProfiles ensures ~/.local/bin is present in shell startup profiles (~/.bashrc, ~/.profile, ~/.zshrc)
func EnsureShellPathProfiles() error {
	home := os.Getenv("HOME")
	if home == "" {
		return nil
	}

	exportLine := `export PATH="$HOME/.local/bin:$PATH"`
	profiles := []string{
		filepath.Join(home, ".bashrc"),
		filepath.Join(home, ".profile"),
	}

	for _, cand := range []string{
		filepath.Join(home, ".bash_profile"),
		filepath.Join(home, ".xprofile"),
	} {
		if _, err := os.Stat(cand); err == nil {
			profiles = append(profiles, cand)
		}
	}

	zshrc := filepath.Join(home, ".zshrc")
	if _, err := os.Stat(zshrc); err == nil || exec.Command("command", "-v", "zsh").Run() == nil {
		profiles = append(profiles, zshrc)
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
	// Only deploy on SteamOS environments where /usr/lib/steamos/steam-launcher exists
	if _, err := os.Stat("/usr/lib/steamos/steam-launcher"); err != nil {
		return nil
	}

	home := os.Getenv("HOME")
	if home == "" {
		return nil
	}

	dropinDir := filepath.Join(home, ".config/systemd/user/steam-launcher.service.d")
	if err := os.MkdirAll(dropinDir, 0755); err != nil {
		return err
	}

	binDir := GetLocalBinDir()
	content := fmt.Sprintf("# Managed by Steam Tool Manager (stm)\n[Service]\nExecStart=\nExecStart=/usr/bin/env PATH=%s:/usr/local/bin:/usr/bin /usr/lib/steamos/steam-launcher\n", binDir)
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
	home := os.Getenv("HOME")
	envDir := filepath.Join(home, ".config/environment.d")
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

	// ~/.local/share/SLSsteam/path belongs to the official AceSLS installer; stm
	// only deploys the ~/.local/bin/steam launcher that delegates into it.

	if err := DeployDesktopEntry(target); err != nil {
		return err
	}

	return DeployEnvironmentDropin()
}

func DeployDesktopEntry(wrapperPath string) error {
	home := os.Getenv("HOME")
	desktopDir := filepath.Join(home, ".local/share/applications")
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
	desktopFolder := filepath.Join(home, "Desktop")
	if fi, err := os.Stat(desktopFolder); err == nil && fi.IsDir() {
		deskShortcut := filepath.Join(desktopFolder, "steam.desktop")
		if _, err := os.Stat(deskShortcut); err == nil {
			_ = os.WriteFile(deskShortcut, []byte(content), 0755)
		}
	}

	// Update ~/.config/autostart/steam.desktop if it exists
	autostartFile := filepath.Join(home, ".config/autostart/steam.desktop")
	if _, err := os.Stat(autostartFile); err == nil {
		autostartContent := fmt.Sprintf("[Desktop Entry]\nName=Steam\nExec=%s -silent %%U\nIcon=steam\nTerminal=false\nType=Application\nCategories=Network;FileTransfer;Game;\n", wrapperPath)
		_ = os.WriteFile(autostartFile, []byte(autostartContent), 0644)
	}

	_ = exec.Command("update-desktop-database", desktopDir).Run()
	return nil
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

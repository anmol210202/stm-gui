package purge

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"stm/internal/paths"
	"stm/internal/progress"
	"stm/internal/slsapi"
	"stm/internal/steam"
	"stm/internal/ui"
	"stm/internal/wrapper"
)

type purgePaths struct {
	home       string
	configHome string
	dataHome   string
	stateHome  string
	binDir     string
}

var purgeProcessesFn = purgeProcesses

// DoPurge removes SLSsteam, CloudRedirect, and stm-managed state,
// restoring Steam to its stock configuration.
func DoPurge() error {
	ui.Header("Stock Steam Restoration (Purge)")
	err := DoPurgeWithProgress(ui.NewProgressSink())
	ui.Footer()
	if err != nil {
		ui.Warn("Purge finished with errors; some artifacts may remain")
		return err
	}

	fmt.Printf(" %s✔%s  %s%sStock Steam successfully restored!%s\n", ui.Green, ui.Reset, ui.Bold, ui.Green, ui.Reset)
	fmt.Printf("    %sAll hooks, configs, sidecars, and environment modifications have been removed.%s\n\n", ui.Subtext, ui.Reset)
	return nil
}

// DoPurgeWithProgress removes stm-managed artifacts while emitting progress events to sink.
func DoPurgeWithProgress(sink progress.Sink) error {
	p, err := resolvePurgePaths()
	if err != nil {
		progress.Fail(sink, err.Error())
		return err
	}

	var errs []error

	progress.Info(sink, "Terminating running Steam instances...")
	purgeProcessesFn()

	removeLaunchers(p, sink, &errs)
	removeDropins(p, sink, &errs)
	removeDesktopEntries(p, sink, &errs)
	removeManagedDirectories(p, sink, &errs)
	cleanSteamConfigs(p, sink, &errs)
	removeLeftovers(p, sink, &errs)
	stripShellPathEntries(p, sink, &errs)
	refreshDesktopDatabase(p, sink)
	reloadSystemd(sink)

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func resolvePurgePaths() (purgePaths, error) {
	home := paths.Home()
	if !filepath.IsAbs(home) {
		return purgePaths{}, fmt.Errorf("cannot purge without an absolute home directory")
	}

	configHome := paths.ConfigHome()
	dataHome := paths.DataHome()
	stateHome := paths.StateHome()
	for _, dir := range []string{configHome, dataHome, stateHome} {
		if !filepath.IsAbs(dir) || filepath.Clean(dir) == string(os.PathSeparator) {
			return purgePaths{}, fmt.Errorf("XDG base directories must be absolute non-root paths")
		}
	}

	return purgePaths{
		home:       filepath.Clean(home),
		configHome: configHome,
		dataHome:   dataHome,
		stateHome:  stateHome,
		binDir:     filepath.Join(home, ".local/bin"),
	}, nil
}

func safePurgePath(path, home string) error {
	if path == "" {
		return fmt.Errorf("refusing to remove an empty path")
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || clean == string(os.PathSeparator) || clean == home {
		return fmt.Errorf("refusing to remove unsafe path %q", path)
	}
	if rel, err := filepath.Rel(clean, home); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("refusing to remove parent of home directory: %s", path)
	}
	return nil
}

func recordError(errs *[]error, err error) {
	if err != nil {
		*errs = append(*errs, err)
	}
}

func removeManagedFile(path, home string, sink progress.Sink, errs *[]error) {
	if err := safePurgePath(path, home); err != nil {
		recordError(errs, err)
		return
	}
	if _, err := os.Lstat(path); err != nil {
		if !os.IsNotExist(err) {
			recordError(errs, fmt.Errorf("inspect %s: %w", path, err))
		}
		return
	}
	progress.Info(sink, fmt.Sprintf("Removing %s", path))
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		recordError(errs, fmt.Errorf("remove %s: %w", path, err))
	}
}

func removeManagedDir(path, home string, sink progress.Sink, errs *[]error) {
	if err := safePurgePath(path, home); err != nil {
		recordError(errs, err)
		return
	}
	if _, err := os.Lstat(path); err != nil {
		if !os.IsNotExist(err) {
			recordError(errs, fmt.Errorf("inspect %s: %w", path, err))
		}
		return
	}
	progress.Info(sink, fmt.Sprintf("Deleting %s", path))
	if err := os.RemoveAll(path); err != nil {
		recordError(errs, fmt.Errorf("delete %s: %w", path, err))
	}
}

func purgeProcesses() {
	uid := strconv.Itoa(os.Getuid())
	commands := [][]string{
		{"pkill", "-9", "-u", uid, "-x", "steam"},
		{"pkill", "-9", "-u", uid, "-f", "stm launch-hook"},
		{"pkill", "-9", "-u", uid, "-f", "cloud_redirect_cli"},
	}
	for _, cmd := range commands {
		_ = exec.Command(cmd[0], cmd[1:]...).Run()
	}
	time.Sleep(time.Second)
}

func removeLaunchers(paths purgePaths, sink progress.Sink, errs *[]error) {
	progress.Info(sink, "Removing launcher wrapper and handheld aliases...")
	for _, f := range []string{
		wrapper.GetWrapperPath(),
		filepath.Join(paths.binDir, "steam-jupiter"),
		filepath.Join(paths.binDir, "bazzite-steam"),
	} {
		removeManagedFile(f, paths.home, sink, errs)
	}
}

func removeDropins(paths purgePaths, sink progress.Sink, errs *[]error) {
	removeManagedFile(filepath.Join(paths.configHome, "environment.d/60-stm.conf"), paths.home, sink, errs)

	dropin := filepath.Join(paths.configHome, "systemd/user/steam-launcher.service.d/60-stm.conf")
	removeManagedFile(dropin, paths.home, sink, errs)

	dropinDir := filepath.Dir(dropin)
	entries, err := os.ReadDir(dropinDir)
	if err == nil && len(entries) == 0 {
		if err := os.Remove(dropinDir); err != nil && !os.IsNotExist(err) {
			recordError(errs, fmt.Errorf("remove %s: %w", dropinDir, err))
		}
	}
}

func removeDesktopEntries(paths purgePaths, sink progress.Sink, errs *[]error) {
	for _, entry := range []string{
		filepath.Join(paths.dataHome, "applications/steam.desktop"),
		filepath.Join(paths.dataHome, "applications/stm-gui.desktop"),
		filepath.Join(paths.dataHome, "applications/steam-native.desktop"),
		filepath.Join(paths.dataHome, "applications/com.valvesoftware.Steam.desktop"),
		filepath.Join(paths.configHome, "autostart/steam.desktop"),
	} {
		info, err := os.Lstat(entry)
		if err != nil {
			if !os.IsNotExist(err) {
				recordError(errs, fmt.Errorf("inspect %s: %w", entry, err))
			}
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			removeManagedFile(entry, paths.home, sink, errs)
			continue
		}
		data, err := os.ReadFile(entry)
		if err != nil {
			recordError(errs, fmt.Errorf("read %s: %w", entry, err))
			continue
		}
		if isManagedDesktopEntry(string(data)) {
			removeManagedFile(entry, paths.home, sink, errs)
		}
	}

	restoreDesktopShortcut(paths, sink, errs)
	removeManagedFile(filepath.Join(paths.home, "Desktop/mimeinfo.cache"), paths.home, sink, errs)
}

func isManagedDesktopEntry(content string) bool {
	return strings.Contains(content, "stm managed") ||
		strings.Contains(content, ".local/bin/steam") ||
		strings.Contains(content, "SLSsteam")
}

func restoreDesktopShortcut(paths purgePaths, sink progress.Sink, errs *[]error) {
	shortcut := filepath.Join(paths.home, "Desktop/steam.desktop")
	info, err := os.Lstat(shortcut)
	if err != nil {
		if !os.IsNotExist(err) {
			recordError(errs, fmt.Errorf("inspect %s: %w", shortcut, err))
		}
		return
	}

	managed := info.Mode()&os.ModeSymlink != 0
	if !managed {
		data, err := os.ReadFile(shortcut)
		if err != nil {
			recordError(errs, fmt.Errorf("read %s: %w", shortcut, err))
			return
		}
		managed = isManagedDesktopEntry(string(data))
	}
	if !managed {
		return
	}

	progress.Info(sink, "Restoring Desktop shortcut to stock Steam...")
	content, ok := systemDesktopEntry()
	if !ok {
		content = stockDesktopEntry()
	}
	if err := writeAtomicFile(shortcut, []byte(content), 0644); err != nil {
		recordError(errs, fmt.Errorf("restore %s: %w", shortcut, err))
	}
}

func systemDesktopEntry() (string, bool) {
	for _, path := range []string{
		"/usr/share/applications/steam.desktop",
		"/usr/share/applications/com.valvesoftware.Steam.desktop",
	} {
		data, err := os.ReadFile(path)
		if err == nil {
			return string(data), true
		}
	}
	return "", false
}

func stockDesktopEntry() string {
	steamBin, err := steam.FindRealSteamBinary("")
	if err != nil || steamBin == "" {
		steamBin = "/usr/bin/steam"
	}
	if strings.ContainsAny(steamBin, " \t") {
		steamBin = `"` + steamBin + `"`
	}
	return fmt.Sprintf("[Desktop Entry]\nName=Steam\nComment=Application for managing and playing games on Steam\nExec=%s %%U\nIcon=steam\nTerminal=false\nType=Application\nCategories=Network;FileTransfer;Game;\n", steamBin)
}

func removeManagedDirectories(paths purgePaths, sink progress.Sink, errs *[]error) {
	dirs := []string{
		filepath.Join(paths.dataHome, "SLSsteam"),
		slsapi.ResolveSLSConfigDir(),
		filepath.Join(paths.dataHome, "CloudRedirect"),
		filepath.Join(paths.home, ".config/CloudRedirect"),
		filepath.Join(paths.configHome, "CloudRedirect"),
		filepath.Join(paths.configHome, "stm"),
		filepath.Join(paths.dataHome, "stm"),
		filepath.Join(paths.stateHome, "stm"),
		filepath.Join(paths.stateHome, "slsteam-moon"),
	}

	seen := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		removeManagedDir(dir, paths.home, sink, errs)
	}
}

func cleanSteamConfigs(paths purgePaths, sink progress.Sink, errs *[]error) {
	roots := []string{}
	if steamDir, err := steam.FindSteamDir(); err == nil && steamDir != "" {
		roots = append(roots, steamDir)
	}
	roots = append(roots,
		filepath.Join(paths.home, ".steam/steam"),
		filepath.Join(paths.home, ".steam/root"),
		filepath.Join(paths.home, ".steam/debian-installation"),
		filepath.Join(paths.dataHome, "Steam"),
	)

	seen := make(map[string]bool, len(roots))
	for _, root := range roots {
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		cleaned, err := steam.CleanBlockingSteamCfg(root)
		if err != nil {
			recordError(errs, fmt.Errorf("clean %s: %w", root, err))
			continue
		}
		if cleaned {
			progress.Info(sink, fmt.Sprintf("Removed update blockers from %s", root))
		}
	}
}

func removeLeftovers(paths purgePaths, sink progress.Sink, errs *[]error) {
	for _, file := range []string{
		filepath.Join(os.TempDir(), "SLSsteam.API"),
		filepath.Join(paths.dataHome, "bash-completion/completions/stm"),
		filepath.Join(paths.configHome, "fish/completions/stm.fish"),
		filepath.Join(paths.home, ".zfunc/_stm"),
		filepath.Join(paths.home, ".zsh/completions/_stm"),
	} {
		removeManagedFile(file, paths.home, sink, errs)
	}
}

func stripShellPathEntries(paths purgePaths, sink progress.Sink, errs *[]error) {
	managedLines := map[string]bool{
		`export PATH="$HOME/.local/bin:$PATH"`: true,
		`fpath=("$HOME/.zfunc" $fpath)`:        true,
	}
	for _, profile := range []string{
		filepath.Join(paths.home, ".bashrc"),
		filepath.Join(paths.home, ".profile"),
		filepath.Join(paths.home, ".bash_profile"),
		filepath.Join(paths.home, ".xprofile"),
		filepath.Join(paths.home, ".zshrc"),
	} {
		if err := safePurgePath(profile, paths.home); err != nil {
			recordError(errs, err)
			continue
		}
		info, err := os.Lstat(profile)
		if err != nil {
			if !os.IsNotExist(err) {
				recordError(errs, fmt.Errorf("inspect %s: %w", profile, err))
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(profile)
		if err != nil {
			recordError(errs, fmt.Errorf("read %s: %w", profile, err))
			continue
		}

		lines := strings.Split(string(data), "\n")
		kept := make([]string, 0, len(lines))
		changed := false
		for i := 0; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "# Added by Steam Tool Manager (stm)" {
				if i+1 >= len(lines) {
					changed = true
					continue
				}
				if managedLines[strings.TrimSpace(lines[i+1])] {
					i++
					changed = true
					continue
				}
			}
			kept = append(kept, lines[i])
		}
		if !changed {
			continue
		}

		if err := writeAtomicFile(profile, []byte(strings.Join(kept, "\n")), info.Mode().Perm()); err != nil {
			recordError(errs, fmt.Errorf("clean %s: %w", profile, err))
			continue
		}
		progress.Info(sink, fmt.Sprintf("Removed stm PATH entry from %s", profile))
	}
}

func writeAtomicFile(path string, data []byte, mode os.FileMode) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".stm-purge-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func refreshDesktopDatabase(paths purgePaths, sink progress.Sink) {
	appDir := filepath.Join(paths.dataHome, "applications")
	if _, err := os.Stat(appDir); err != nil {
		return
	}
	if _, err := exec.LookPath("update-desktop-database"); err != nil {
		return
	}
	if err := exec.Command("update-desktop-database", appDir).Run(); err != nil {
		progress.Warn(sink, "Could not refresh the desktop entry database")
	}
}

func reloadSystemd(sink progress.Sink) {
	if !wrapper.IsSystemdRunning() {
		return
	}
	if err := exec.Command("systemctl", "--user", "daemon-reload").Run(); err != nil {
		progress.Warn(sink, "Could not reload the systemd user manager")
	}
}

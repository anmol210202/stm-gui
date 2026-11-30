package steam

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"stm/internal/paths"
)

func steamDirCandidates() []string {
	candidates := []string{}
	seen := map[string]bool{}
	add := func(dir string) {
		if dir == "" {
			return
		}
		dir = filepath.Clean(dir)
		if seen[dir] {
			return
		}
		seen[dir] = true
		candidates = append(candidates, dir)
	}

	add(os.Getenv("STEAM_DIR"))
	if dataHome := paths.DataHome(); filepath.IsAbs(dataHome) {
		add(filepath.Join(dataHome, "Steam"))
	}
	if home := os.Getenv("HOME"); home != "" {
		add(filepath.Join(home, ".local/share/Steam"))
		add(filepath.Join(home, ".steam/steam"))
		add(filepath.Join(home, ".steam/root"))
		add(filepath.Join(home, ".steam/debian-installation"))
	}
	return candidates
}

func steamDirScore(dir string) int {
	markers := []string{
		"steamapps",
		"appcache",
		"steam.sh",
		"steamrt64/steam",
		"steamrt64/steamclient.so",
		"ubuntu12_32/steam",
		"ubuntu12_32/steamclient.so",
	}
	score := 0
	for _, marker := range markers {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			score++
		}
	}
	return score
}

// FindSteamDir locates the active Steam data root
func FindSteamDir() (string, error) {
	bestDir := ""
	bestScore := -1
	for _, cand := range steamDirCandidates() {
		fi, err := os.Stat(cand)
		if err != nil || !fi.IsDir() {
			continue
		}
		realPath := cand
		if resolved, err := filepath.EvalSymlinks(cand); err == nil {
			realPath = resolved
		}
		score := steamDirScore(realPath)
		if score > bestScore {
			bestDir = realPath
			bestScore = score
		}
	}
	if bestDir != "" {
		return bestDir, nil
	}
	return "", fmt.Errorf("could not locate Steam directory")
}

func isWithinDir(path string, dir string) bool {
	if dir == "" {
		return false
	}
	path = filepath.Clean(path)
	dir = filepath.Clean(dir)
	return path == dir || strings.HasPrefix(path, dir+string(os.PathSeparator))
}

func isAceSLSWrapperPath(home string, path string) bool {
	if home == "" {
		return false
	}
	if isWithinDir(path, filepath.Join(paths.SLSsteamInstallDir(), "path")) {
		return true
	}
	return filepath.Clean(path) == filepath.Join(paths.Home(), ".local/bin/steam")
}

// FindRealSteamBinary finds the original distro/system Steam executable
func FindRealSteamBinary(skipSelf string) (string, error) {
	home := os.Getenv("HOME")

	candidates := []string{
		"/usr/lib/steam/steam",
		"/usr/games/steam",
		"/usr/bin/steam",
	}
	for _, dir := range steamDirCandidates() {
		candidates = append(candidates, filepath.Join(dir, "steam.sh"))
	}

	resolvedSkip := ""
	if skipSelf != "" {
		if real, err := filepath.EvalSymlinks(skipSelf); err == nil {
			resolvedSkip = real
		} else {
			resolvedSkip = filepath.Clean(skipSelf)
		}
	}

	for _, cand := range candidates {
		if isAceSLSWrapperPath(home, cand) {
			continue
		}
		fi, err := os.Stat(cand)
		if err != nil || fi.IsDir() || fi.Mode()&0111 == 0 {
			continue
		}
		real, err := filepath.EvalSymlinks(cand)
		if err != nil {
			continue
		}
		if isAceSLSWrapperPath(home, real) {
			continue
		}
		if resolvedSkip != "" && (real == resolvedSkip || filepath.Clean(cand) == resolvedSkip) {
			continue
		}
		return real, nil
	}

	return "", fmt.Errorf("no real steam binary found")
}

// DetectElfClass checks if a file is 32-bit or 64-bit ELF (inspects EI_CLASS byte)
func DetectElfClass(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	hdr := make([]byte, 5)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return 0, err
	}
	if string(hdr[:4]) != "\x7fELF" {
		return 0, fmt.Errorf("not an ELF binary")
	}

	switch hdr[4] {
	case 1:
		return 32, nil
	case 2:
		return 64, nil
	default:
		return 0, fmt.Errorf("unknown ELF class: %d", hdr[4])
	}
}

func detectArchFromSteamDir(steamDir string) string {
	if steamDir == "" {
		return ""
	}
	for _, cand := range []string{
		filepath.Join(steamDir, "steamrt64/steamclient.so"),
		filepath.Join(steamDir, "steamrt64/steam"),
	} {
		if class, err := DetectElfClass(cand); err == nil && class == 64 {
			return "x86_64"
		}
	}
	for _, cand := range []string{
		filepath.Join(steamDir, "ubuntu12_32/steam"),
		filepath.Join(steamDir, "ubuntu12_32/steamclient.so"),
	} {
		if class, err := DetectElfClass(cand); err == nil && class == 32 {
			return "i686"
		}
	}
	return ""
}

// DetectSteamArch identifies if the given or active Steam root is 64-bit or 32-bit
func DetectSteamArch(steamDir string) string {
	if arch := detectArchFromSteamDir(steamDir); arch != "" {
		return arch
	}
	return DetectActiveSteamArch()
}

var aceSLSWrapperAudit = regexp.MustCompile(`(?m)LD_AUDIT\s*=\s*["']([^"']*SLSsteam\.so)["']`)

func archFromAceSLSWrapper(home string) string {
	if home == "" {
		home = paths.Home()
	}
	wrapperDir := filepath.Join(paths.SLSsteamInstallDir(), "path")
	for _, name := range []string{"steam", "steam-runtime", "steam-native"} {
		data, err := os.ReadFile(filepath.Join(wrapperDir, name))
		if err != nil {
			continue
		}
		match := aceSLSWrapperAudit.FindSubmatch(data)
		if len(match) < 2 {
			continue
		}
		hook := os.Expand(string(match[1]), func(key string) string {
			switch key {
			case "HOME":
				return home
			case "XDG_DATA_HOME", "STM_DATA_HOME":
				return paths.DataHome()
			default:
				return os.Getenv(key)
			}
		})
		if strings.HasPrefix(hook, "~/") {
			hook = filepath.Join(home, strings.TrimPrefix(hook, "~/"))
		}
		if class, err := DetectElfClass(hook); err == nil {
			return archLabel(class)
		}
	}
	return ""
}

func archLabel(class int) string {
	if class == 64 {
		return "x86_64"
	}
	return "i686"
}

// DetectActiveSteamArch reports the installed hook class, or the class referenced
// by the official AceSLS wrapper currently in use, as "x86_64" or "i686".
func DetectActiveSteamArch() string {
	for _, hook := range []string{
		filepath.Join(paths.SLSsteamInstallDir(), "SLSsteam.so"),
		filepath.Join(paths.SLSsteamInstallDir(), "bin/SLSsteam.so"),
	} {
		if class, err := DetectElfClass(hook); err == nil {
			return archLabel(class)
		}
	}
	if arch := archFromAceSLSWrapper(os.Getenv("HOME")); arch != "" {
		return arch
	}
	return "unknown"
}

// IsSteamRunning checks if a Steam client process is active
var IsSteamRunning = func() bool {
	out, err := exec.Command("pgrep", "-x", "steam").Output()
	return err == nil && len(strings.TrimSpace(string(out))) > 0
}

// RunningSteamPIDs returns PIDs for running steam client processes
var RunningSteamPIDs = func() []int {
	out, err := exec.Command("pgrep", "-x", "steam").Output()
	if err != nil {
		return nil
	}
	var pids []int
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if pid, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && pid > 0 {
			pids = append(pids, pid)
		}
	}
	return pids
}

// ReadProcMaps reads /proc/<pid>/maps for a given process PID
var ReadProcMaps = func(pid int) (string, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
	return string(data), err
}

// IsSLSsteamInjectedInRunningSteam checks /proc/<pid>/maps of active steam processes
// to verify whether SLSsteam.so is actively hooked in memory via LD_AUDIT.
var IsSLSsteamInjectedInRunningSteam = func() bool {
	pids := RunningSteamPIDs()
	if len(pids) == 0 {
		return false
	}
	for _, pid := range pids {
		data, err := ReadProcMaps(pid)
		if err != nil {
			continue
		}
		if strings.Contains(data, "SLSsteam.so") {
			return true
		}
	}
	return false
}

// IsCloudRedirectInjectedInRunningSteam checks /proc/<pid>/maps of active steam processes
// to verify whether cloud_redirect.so is actively hooked in memory via LD_PRELOAD.
var IsCloudRedirectInjectedInRunningSteam = func() bool {
	pids := RunningSteamPIDs()
	if len(pids) == 0 {
		return false
	}
	for _, pid := range pids {
		data, err := ReadProcMaps(pid)
		if err != nil {
			continue
		}
		if strings.Contains(data, "cloud_redirect.so") {
			return true
		}
	}
	return false
}

// KillSteam terminates Steam client processes before configuration changes.
func KillSteam() {
	_ = exec.Command("pkill", "-9", "-x", "steam").Run()
	time.Sleep(1 * time.Second)
}

func isBlockingCfgLine(line string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(line))
	return strings.HasPrefix(trimmed, "bootstrapperinhibitall") || strings.HasPrefix(trimmed, "bootstrapperforceselfupdate")
}

// CleanBlockingSteamCfg removes legacy update-inhibiting directives
// (BootStrapperInhibitAll=enable / BootStrapperForceSelfUpdate=disable)
// from steam.cfg / Steam.cfg which cause SteamOS Gaming Mode updater check error 40.
func CleanBlockingSteamCfg(steamDir string) (bool, error) {
	if steamDir == "" {
		return false, nil
	}
	cleanedAny := false
	for _, name := range []string{"steam.cfg", "Steam.cfg"} {
		cfgPath := filepath.Join(steamDir, name)
		data, err := os.ReadFile(cfgPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return cleanedAny, err
		}

		hadTrailingNewline := strings.HasSuffix(string(data), "\n")
		lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		retained := make([]string, 0, len(lines))
		modified := false
		hasContent := false
		for _, line := range lines {
			if isBlockingCfgLine(line) {
				modified = true
				continue
			}
			retained = append(retained, line)
			if strings.TrimSpace(line) != "" {
				hasContent = true
			}
		}
		if !modified {
			continue
		}

		cleanedAny = true
		if !hasContent {
			if err := os.Remove(cfgPath); err != nil && !os.IsNotExist(err) {
				return cleanedAny, err
			}
			continue
		}

		content := strings.Join(retained, "\n")
		if hadTrailingNewline {
			content += "\n"
		}
		if err := os.WriteFile(cfgPath, []byte(content), 0644); err != nil {
			return cleanedAny, err
		}
	}
	return cleanedAny, nil
}

// HasBlockingSteamCfg checks if steam.cfg contains update-inhibiting directives
func HasBlockingSteamCfg(steamDir string) bool {
	if steamDir == "" {
		return false
	}
	for _, name := range []string{"steam.cfg", "Steam.cfg"} {
		data, err := os.ReadFile(filepath.Join(steamDir, name))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if isBlockingCfgLine(line) {
				return true
			}
		}
	}
	return false
}

// ClearAppCache is kept for callers that prepare a Steam environment. Steam cache
// files are owned by the client and upstream hook, so none are removed here.
func ClearAppCache(steamDir string) {}

func CleanEmptyAppManifests(steamDir string) int {
	if steamDir == "" {
		return 0
	}
	appsDir := filepath.Join(steamDir, "steamapps")
	matches, err := filepath.Glob(filepath.Join(appsDir, "appmanifest_*.acf"))
	if err != nil {
		return 0
	}

	removed := 0
	for _, path := range matches {
		base := strings.TrimSuffix(filepath.Base(path), ".acf")
		appID := strings.TrimPrefix(base, "appmanifest_")
		if appID == "" || appID == base {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if acfScalar(string(data), "appid") != appID {
			continue
		}
		if !isEmptyInstalledManifest(string(data), appsDir) {
			continue
		}
		if err := os.Remove(path); err == nil {
			removed++
		}
	}
	return removed
}

func isEmptyInstalledManifest(data string, appsDir string) bool {
	if acfScalar(data, "StateFlags") != "4" {
		return false
	}
	if acfScalar(data, "SizeOnDisk") != "0" {
		return false
	}

	installDir := acfScalar(data, "installdir")
	if installDir == "" || filepath.Base(installDir) != installDir {
		return false
	}

	depots, ok := acfBlock(data, "InstalledDepots")
	if !ok || strings.TrimSpace(depots) != "" {
		return false
	}
	if mounted, ok := acfBlock(data, "MountedDepots"); ok && strings.TrimSpace(mounted) != "" {
		return false
	}

	entries, err := os.ReadDir(filepath.Join(appsDir, "common", installDir))
	if err == nil && len(entries) > 0 {
		return false
	}
	if err != nil && !os.IsNotExist(err) {
		return false
	}
	return true
}

func acfScalar(data string, key string) string {
	re := regexp.MustCompile(`(?im)^\s*"` + regexp.QuoteMeta(key) + `"\s+"([^"]*)"`)
	match := re.FindStringSubmatch(data)
	if match == nil {
		return ""
	}
	return strings.TrimSpace(match[1])
}

func acfBlock(data string, key string) (string, bool) {
	re := regexp.MustCompile(`(?im)^\s*"` + regexp.QuoteMeta(key) + `"\s*\{`)
	loc := re.FindStringIndex(data)
	if loc == nil {
		return "", false
	}

	open := strings.IndexByte(data[loc[0]:loc[1]], '{')
	if open < 0 {
		return "", false
	}
	start := loc[0] + open
	depth := 0
	for i := start; i < len(data); i++ {
		switch data[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return data[start+1 : i], true
			}
		}
	}
	return "", false
}

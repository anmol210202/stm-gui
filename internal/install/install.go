package install

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"stm/internal/assets"
	"stm/internal/cloud"
	"stm/internal/config"
	"stm/internal/nativeplugins"
	"stm/internal/paths"
	"stm/internal/progress"
	"stm/internal/steam"
	"stm/internal/steamcmd"
	"stm/internal/ui"
	"stm/internal/updater"
	"stm/internal/wrapper"
)

func DownloadAndVerify(url, dest, expectedSHA string) error {
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("download failed from %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server returned status: %s", resp.Status)
	}

	out, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("could not create file %s: %w", dest, err)
	}
	defer out.Close()

	hasher := sha256.New()
	writer := io.MultiWriter(out, hasher)

	if _, err := io.Copy(writer, resp.Body); err != nil {
		return fmt.Errorf("error writing data: %w", err)
	}

	if expectedSHA != "" {
		computed := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(computed, expectedSHA) {
			_ = os.Remove(dest)
			return fmt.Errorf("checksum mismatch! Expected %s, got %s", expectedSHA, computed)
		}
	}

	return nil
}

var sevenZipLookPath = exec.LookPath

var sevenZipExecutables = []string{"7z", "7za", "7zz"}

func find7zBinary() (string, error) {
	for _, name := range sevenZipExecutables {
		if bin, err := sevenZipLookPath(name); err == nil {
			return bin, nil
		}
	}
	return "", fmt.Errorf("7z archive requires a 7z executable; tried %s", strings.Join(sevenZipExecutables, ", "))
}

// ExtractArchive extracts either a .zip or .7z archive safely into destDir.
func ExtractArchive(archivePath, destDir string) error {
	if f, err := os.Open(archivePath); err == nil {
		magic := make([]byte, 6)
		_, readErr := io.ReadFull(f, magic)
		_ = f.Close()
		if readErr == nil && string(magic) == "7z\xbc\xaf\x27\x1c" {
			bin, err := find7zBinary()
			if err != nil {
				return err
			}
			if err := validate7zEntries(bin, archivePath); err != nil {
				return err
			}
			if err := os.MkdirAll(destDir, 0755); err != nil {
				return err
			}
			cmd := exec.Command(bin, "x", "-y", "-o"+destDir, archivePath)
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("7z extraction failed: %w (output: %s)", err, string(out))
			}
			return nil
		}
	}

	return ExtractZip(archivePath, destDir)
}

func validate7zEntries(bin, archivePath string) error {
	out, err := exec.Command(bin, "l", "-slt", archivePath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("unable to inspect archive: %w", err)
	}

	for _, name := range archiveEntryPaths(string(out)) {
		if err := validateArchiveEntry(name); err != nil {
			return fmt.Errorf("unsafe archive entry %q: %w", name, err)
		}
	}

	return nil
}

func archiveEntryPaths(listing string) []string {
	paths := make([]string, 0)
	inEntries := false
	for _, line := range strings.Split(listing, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "----------") {
			inEntries = true
			continue
		}
		if !inEntries || !strings.HasPrefix(line, "Path = ") {
			continue
		}
		name := strings.TrimSpace(strings.TrimPrefix(line, "Path = "))
		if name != "" && name != "." {
			paths = append(paths, name)
		}
	}
	return paths
}

func validateArchiveEntry(name string) error {
	if strings.Contains(name, "\\") || strings.ContainsRune(name, 0) {
		return fmt.Errorf("unsupported path separators")
	}
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") {
		return fmt.Errorf("absolute paths are not allowed")
	}
	cleaned := filepath.Clean(name)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("path traversal is not allowed")
	}
	return nil
}

func ExtractZip(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}

	for _, f := range r.File {
		if err := validateArchiveEntry(f.Name); err != nil {
			return fmt.Errorf("unsafe archive entry %q: %w", f.Name, err)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive contains a symlink entry %q", f.Name)
		}

		fpath := filepath.Join(destDir, filepath.FromSlash(f.Name))
		rel, err := filepath.Rel(destDir, fpath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("unsafe archive entry %q resolves outside destination", f.Name)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(fpath, 0755); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(fpath), 0755); err != nil {
			return err
		}

		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		if mode&0111 != 0 || strings.HasSuffix(f.Name, ".sh") || strings.HasSuffix(f.Name, ".so") {
			mode |= 0111
		}

		outFile, err := os.OpenFile(fpath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
		if err != nil {
			return err
		}

		rc, err := f.Open()
		if err != nil {
			_ = outFile.Close()
			return err
		}

		_, copyErr := io.Copy(outFile, rc)
		closeOutErr := outFile.Close()
		closeRcErr := rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeOutErr != nil {
			return closeOutErr
		}
		if closeRcErr != nil {
			return closeRcErr
		}
		if err := os.Chmod(fpath, mode); err != nil {
			return err
		}
	}

	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}

func copyTree(srcRoot, dstRoot string) error {
	info, err := os.Stat(srcRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return copyFile(srcRoot, dstRoot, info.Mode().Perm())
	}

	return filepath.WalkDir(srcRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstRoot, rel)

		if entry.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return nil
		}

		fi, err := entry.Info()
		if err != nil {
			return err
		}
		mode := fi.Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		if strings.HasSuffix(entry.Name(), ".sh") || strings.HasSuffix(entry.Name(), ".so") || mode&0111 != 0 {
			mode |= 0111
		}
		return copyFile(path, target, mode)
	})
}

func slsInstallDir() string {
	return paths.SLSsteamInstallDir()
}

func slsConfigDir() string {
	return filepath.Join(paths.ConfigHome(), "SLSsteam")
}

func slsPluginsDir() string {
	return filepath.Join(slsConfigDir(), "plugins")
}

func chmodIfPossible(path string, mode os.FileMode) error {
	if err := os.Chmod(path, mode); err != nil && !os.IsPermission(err) {
		return err
	}
	return nil
}

func repairSLSsteamPermissions(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return chmodIfPossible(dir, 0755)
	}

	return filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return chmodIfPossible(path, 0755)
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return nil
		}
		fi, err := entry.Info()
		if err != nil {
			return err
		}
		mode := fi.Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		if strings.HasSuffix(entry.Name(), ".sh") || strings.HasSuffix(entry.Name(), ".so") || mode&0111 != 0 {
			mode |= 0111
		}
		return chmodIfPossible(path, mode)
	})
}

func CreateSnapshot() (string, error) {
	snapDir := config.GetSnapshotDir()
	snapID := fmt.Sprintf("snapshot_%s", time.Now().Format("20060102_150405"))
	target := filepath.Join(snapDir, snapID)

	if err := os.MkdirAll(target, 0755); err != nil {
		return "", err
	}

	sources := []struct {
		src      string
		destName string
	}{
		{src: slsInstallDir(), destName: "SLSsteam"},
		{src: slsConfigDir(), destName: "config"},
	}

	for _, source := range sources {
		if _, err := os.Stat(source.src); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		if err := copyTree(source.src, filepath.Join(target, source.destName)); err != nil {
			return "", err
		}
	}

	latestLink := filepath.Join(snapDir, "latest")
	_ = os.Remove(latestLink)
	if err := os.Symlink(target, latestLink); err != nil {
		return "", err
	}

	state, _ := config.LoadState()
	state.LastBackup = snapID
	_ = config.SaveState(state)

	return snapID, nil
}

func Rollback() error {
	latest := filepath.Join(config.GetSnapshotDir(), "latest")
	info, err := os.Stat(latest)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("no previous snapshot found")
	}

	slsDir := slsInstallDir()
	if err := os.RemoveAll(slsDir); err != nil {
		return err
	}
	if err := copyTree(filepath.Join(latest, "SLSsteam"), slsDir); err != nil {
		return err
	}

	if err := os.RemoveAll(slsConfigDir()); err != nil {
		return err
	}
	if err := copyTree(filepath.Join(latest, "config"), slsConfigDir()); err != nil {
		return err
	}

	return wrapper.DeployUserLauncher()
}

// DetectActiveSteamArch identifies if the active Steam binary is 64-bit or 32-bit ELF
func DetectActiveSteamArch() string {
	return steam.DetectActiveSteamArch()
}

func normalizeInstallArch(targetArch string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(targetArch)) {
	case "", "auto", "64", "x86_64", "amd64":
		return "x86_64", nil
	default:
		return "", fmt.Errorf("32-bit installs are no longer supported")
	}
}

func downloadAceSLSArchive(comp config.Component, tmpDir string) (string, error) {
	archivePath := filepath.Join(tmpDir, "SLSsteam-Any-release.7z")

	var primaryErr error
	if comp.PrimaryURL != "" {
		primaryErr = DownloadAndVerify(comp.PrimaryURL, archivePath, comp.SHA256)
		if primaryErr == nil {
			return archivePath, nil
		}
	}

	if comp.FallbackURL != "" {
		if fallbackErr := DownloadAndVerify(comp.FallbackURL, archivePath, comp.SHA256); fallbackErr == nil {
			return archivePath, nil
		}
	}

	if primaryErr != nil {
		return "", fmt.Errorf("failed to download SLSsteam: %w", primaryErr)
	}
	return "", fmt.Errorf("manifest has no usable SLSsteam URL")
}

func installAceSLSArchive(archivePath, slsDir string) error {
	extractDir, err := os.MkdirTemp("", "stm_sls_extract_*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(extractDir)

	if err := ExtractArchive(archivePath, extractDir); err != nil {
		return err
	}
	if err := os.MkdirAll(slsDir, 0755); err != nil {
		return err
	}

	archiveRoot := extractDir
	if entries, err := os.ReadDir(extractDir); err == nil && len(entries) == 1 {
		entry := entries[0]
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "SLSsteam") {
			archiveRoot = filepath.Join(extractDir, entry.Name())
		}
	}

	if err := copyTree(archiveRoot, slsDir); err != nil {
		return err
	}

	if err := EnsureOfficialHook(slsDir); err != nil {
		return err
	}

	for _, dir := range []string{"path", "plugins"} {
		if err := os.MkdirAll(filepath.Join(slsDir, dir), 0755); err != nil {
			return err
		}
	}

	return repairSLSsteamPermissions(slsDir)
}

func needsCloudRedirectExtraction(dir string) bool {
	for _, name := range []string{"cloud_redirect.so", "cloud_redirect_cli"} {
		for _, path := range []string{
			filepath.Join(dir, name),
			filepath.Join(dir, "x86_64", name),
		} {
			info, err := os.Stat(path)
			if err != nil || info.Size() == 0 {
				return true
			}
			class, err := steam.DetectElfClass(path)
			if err != nil || class != 64 {
				return true
			}
		}
	}
	return false
}

func installCloudRedirect(comp config.Component, targetArch string) error {
	crDir := paths.CloudRedirectInstallDir()
	if err := os.MkdirAll(crDir, 0755); err != nil {
		return err
	}

	soPath := filepath.Join(crDir, "cloud_redirect.so")
	cliPath := filepath.Join(crDir, "cloud_redirect_cli")

	soOK := false
	if comp.SoURL != "" {
		if err := DownloadAndVerify(comp.SoURL, soPath, comp.SoSHA256); err == nil {
			if class, err := steam.DetectElfClass(soPath); err == nil && class == 64 {
				soOK = true
			}
		}
	}

	cliOK := false
	if comp.CliURL != "" {
		if err := DownloadAndVerify(comp.CliURL, cliPath, comp.CliSHA256); err == nil {
			if class, err := steam.DetectElfClass(cliPath); err == nil && class == 64 {
				cliOK = true
			}
		}
	}

	if !soOK || !cliOK {
		if err := assets.ExtractCloudRedirect(targetArch, crDir); err != nil {
			return err
		}
	}

	for _, path := range []string{soPath, cliPath} {
		if err := os.Chmod(path, 0755); err != nil {
			return err
		}
	}
	if targetArch == "x86_64" {
		archDir := filepath.Join(crDir, "x86_64")
		if err := os.MkdirAll(archDir, 0755); err != nil {
			return err
		}
		for _, name := range []string{"cloud_redirect.so", "cloud_redirect_cli"} {
			if err := copyFile(filepath.Join(crDir, name), filepath.Join(archDir, name), 0755); err != nil {
				return err
			}
		}
	}
	return nil
}

// Install deploys the official AceSLS SLSsteam release and its user-space launcher.
func Install(targetArch string, currentVersion ...string) error {
	normalizedArch, err := normalizeInstallArch(targetArch)
	if err != nil {
		return err
	}
	ui.Header(fmt.Sprintf("Steam Auto-Configuration [%s]", normalizedArch))
	if err := InstallWithProgress(targetArch, ui.NewProgressSink(), currentVersion...); err != nil {
		return err
	}
	ui.Footer()
	return nil
}

// InstallWithProgress deploys the official AceSLS SLSsteam release while streaming progress to sink.
func InstallWithProgress(targetArch string, sink progress.Sink, currentVersion ...string) error {
	normalizedArch, err := normalizeInstallArch(targetArch)
	if err != nil {
		return err
	}

	activeArch := steam.DetectActiveSteamArch()
	if activeArch == "32" || activeArch == "i686" || activeArch == "i386" {
		return fmt.Errorf("AceSLS requires a 64-bit Steam client; detected %s", activeArch)
	}

	manifest := config.FetchLatestManifest()
	if manifest == nil {
		return fmt.Errorf("unable to resolve installation manifest")
	}
	if len(currentVersion) > 0 && currentVersion[0] != "" {
		_, _ = updater.AutoUpdateWithProgress(currentVersion[0], manifest, sink)
	}

	home := os.Getenv("HOME")
	if home == "" {
		return fmt.Errorf("HOME is not set")
	}

	progress.Step(sink, 1, 5, "Creating safety snapshot...")
	if _, err := CreateSnapshot(); err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "stm_install_*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	progress.Step(sink, 2, 5, "Installing official SLSsteam release...")
	slsComp, ok := manifest.Components["slsteam_64"]
	if !ok || (slsComp.PrimaryURL == "" && slsComp.FallbackURL == "") {
		return fmt.Errorf("manifest has no SLSsteam download")
	}
	archivePath, err := downloadAceSLSArchive(slsComp, tmpDir)
	if err != nil {
		return err
	}
	if err := installAceSLSArchive(archivePath, slsInstallDir()); err != nil {
		return err
	}
	if err := EnsureOfficialSLSWrappers(home); err != nil {
		return err
	}

	progress.Step(sink, 3, 5, "Configuring CloudRedirect saves sync...")
	if err := installCloudRedirect(manifest.Components["cloudredirect_64"], normalizedArch); err != nil {
		return err
	}

	progress.Step(sink, 4, 5, "Installing SteamCMD metadata helper...")
	if err := steamcmd.EnsureInstalled(); err != nil {
		progress.Warn(sink, fmt.Sprintf("SteamCMD metadata helper unavailable: %v", err))
	}

	progress.Step(sink, 5, 5, "Deploying universal launcher (~/.local/bin/steam)...")
	if _, err := nativeplugins.EnsureDeployed(); err != nil {
		return err
	}
	if err := EnsureCloudRedirectConfig(); err != nil {
		return err
	}
	if err := ConfigureAllSLSsteamConfigs(); err != nil {
		return err
	}
	if err := wrapper.DeployUserLauncher(); err != nil {
		return err
	}

	state, _ := config.LoadState()
	state.ActiveArch = normalizedArch
	state.InstalledAt = time.Now().Format("2006-01-02 15:04:05")
	_ = config.SaveState(state)

	return nil
}

// FixEnvironment repairs local SLSsteam, CloudRedirect, plugins, config, and launchers.
func FixEnvironment() error {
	return FixEnvironmentWithProgress(progress.NopSink)
}

// FixEnvironmentWithProgress repairs the local environment while reporting steps to sink.
func FixEnvironmentWithProgress(sink progress.Sink) error {
	home := os.Getenv("HOME")
	if home == "" {
		return fmt.Errorf("HOME is not set")
	}

	progress.Step(sink, 1, 5, "Repairing SLSsteam hook and wrapper...")
	slsDir := slsInstallDir()
	if err := repairSLSsteamPermissions(slsDir); err != nil {
		return err
	}
	if err := EnsureOfficialHook(slsDir); err != nil {
		return err
	}
	if err := EnsureOfficialSLSWrappers(home); err != nil {
		return err
	}
	for _, dir := range []string{filepath.Join(slsDir, "path"), filepath.Join(slsDir, "plugins"), slsPluginsDir()} {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}

	progress.Step(sink, 2, 5, "Deploying native download plugins...")
	if _, err := nativeplugins.EnsureDeployed(); err != nil {
		return err
	}

	progress.Step(sink, 3, 5, "Checking CloudRedirect hook and CLI...")
	crDir := paths.CloudRedirectInstallDir()
	if needsCloudRedirectExtraction(crDir) {
		if err := assets.ExtractCloudRedirect("x86_64", crDir); err != nil {
			return err
		}
	} else {
		for _, name := range []string{"cloud_redirect.so", "cloud_redirect_cli"} {
			if err := os.Chmod(filepath.Join(crDir, name), 0755); err != nil {
				return err
			}
		}
	}

	progress.Step(sink, 4, 5, "Reconciling CloudRedirect and SLSsteam configs...")
	if err := EnsureCloudRedirectConfig(); err != nil {
		return err
	}
	if err := ConfigureAllSLSsteamConfigs(); err != nil {
		return err
	}

	progress.Step(sink, 5, 5, "Refreshing universal Steam launcher...")
	return wrapper.DeployUserLauncher()
}

// DefaultSLSsteamConfig is the managed default configuration for AceSLS SLSsteam.
const DefaultSLSsteamConfig = `# SLSsteam configuration (managed by stm)
# Upstream: https://github.com/AceSLS/SLSsteam

# Core behavior
DisableFamilyShareLock: yes
UseWhitelist: no
DisableCloud: no
DisableUpdates: yes

# Achievement schema retrieval
MaxSchemaTries: 10

# Notifications and safety
WarnHashMissmatch: no
NotifyInit: yes

# API pipe (/tmp/SLSsteam.API)
API: yes

# Lua plugin support
Plugins: yes
SafeMode: no

# Identity overrides
FakeName: ""
FakeEmail: ""
FakeWalletBalance: 0

# Logging
LogLevels: 0xff
DumpClientInterfaces: no
ExtendedLogging: no

# App, DLC and ownership mappings
AppIds:
AdditionalApps:
DlcData:
DenuvoGames:
LaunchOptions:

# Fields required by the official SLSsteam config loader
FakeOffline:
DepotBlacklist:
FakeAppIds:
ManifestIds:
AppTokens:
CDKeys:
IdleStatus:
  AppId: 0
  Title: ""
GameTitles:
SubscriptionTimestamps:
SteamIdOverride:
`

func ConfigureSLSsteamConfig(cfgFile string) error {
	if cfgFile == "" {
		return fmt.Errorf("config path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(cfgFile), 0755); err != nil {
		return err
	}

	data, err := os.ReadFile(cfgFile)
	if os.IsNotExist(err) || len(data) == 0 {
		return os.WriteFile(cfgFile, []byte(DefaultSLSsteamConfig), 0644)
	}
	if err != nil {
		return err
	}

	mgr := ParseSLSConfig(string(data))
	mgr.EnsureStandardSchema()
	mgr.SetScalar("API", "yes")
	mgr.SetScalar("Plugins", "yes")
	mgr.SetScalar("DisableUpdates", "yes")
	mgr.SyncUnlockedAppIDs()

	content := mgr.Serialize()
	if string(data) == content {
		return nil
	}
	return mgr.SaveWithBackup(cfgFile)
}

// EnsureCloudRedirectConfig keeps the local save cache ready. Cloud saves stay
// separate from achievement and playtime sync, which are opt-in.
func EnsureCloudRedirectConfig() error {
	return cloud.EnsureConfigDefaults()
}

// GetSLSsteamConfigPaths returns the single active SLSsteam config.yaml path.
func GetSLSsteamConfigPaths() []string {
	return []string{filepath.Join(slsConfigDir(), "config.yaml")}
}

func ConfigureAllSLSsteamConfigs() error {
	_ = EnsureCloudRedirectConfig()

	paths := GetSLSsteamConfigPaths()
	if len(paths) == 0 {
		return fmt.Errorf("unable to resolve SLSsteam config directory")
	}

	var firstErr error
	for _, path := range paths {
		if err := ConfigureSLSsteamConfig(path); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

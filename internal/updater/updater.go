package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"stm/internal/config"
	"stm/internal/progress"
	"stm/internal/ui"
)

const (
	elfHeaderSize          = 16
	defaultMaxUpdateSize   = int64(512 << 20)
	releaseCheckTimeout    = 5 * time.Second
	manifestFetchTimeout   = 10 * time.Second
	checksumFetchTimeout   = 15 * time.Second
	downloadRequestTimeout = 60 * time.Second
	maxRedirects           = 10
)

var (
	latestReleaseURL       = "https://gitlab.com/stmproject/stm/-/releases/permalink/latest"
	maxUpdateSize          = defaultMaxUpdateSize
	fetchLatestReleaseTag  = FetchLatestGitHubReleaseTag
	fetchLatestManifest    = config.FetchLatestManifest
	downloadAndApplyUpdate = DownloadAndApplyUpdate
	currentExecutable      = os.Executable
	execBinary             = syscall.Exec
)

// SetReleaseTagFetcherForTest replaces the release-tag fetcher and returns a restore function.
func SetReleaseTagFetcherForTest(fetch func(*http.Client) (string, error)) func() {
	old := fetchLatestReleaseTag
	fetchLatestReleaseTag = fetch
	return func() { fetchLatestReleaseTag = old }
}

func updateURLForArch(arch string) (string, error) {
	if arch != "amd64" {
		return "", fmt.Errorf("stm binary updates require an amd64 build, got %s", arch)
	}
	return "https://gitlab.com/stmproject/stm/-/raw/binaries/stm-linux-amd64", nil
}

func checksumLocation(binaryURL string) (string, string, error) {
	u, err := url.Parse(binaryURL)
	if err != nil {
		return "", "", fmt.Errorf("invalid update URL: %w", err)
	}
	filename := path.Base(u.Path)
	if filename == "" || filename == "." || filename == "/" {
		return "", "", fmt.Errorf("update URL has no binary filename: %s", binaryURL)
	}

	sumsURL := *u
	sumsURL.Path = path.Join(path.Dir(u.Path), "SHA256SUMS")
	sumsURL.RawQuery = ""
	sumsURL.Fragment = ""
	return sumsURL.String(), filename, nil
}

func parseSHA256Sums(data []byte, filename string) (string, error) {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		if path.Base(name) != filename {
			continue
		}

		sum := strings.ToLower(fields[0])
		if len(sum) != sha256.Size*2 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		return sum, nil
	}
	return "", fmt.Errorf("no SHA256 checksum found for %s", filename)
}

func fetchExpectedChecksum(binaryURL string) (string, error) {
	sumsURL, filename, err := checksumLocation(binaryURL)
	if err != nil {
		return "", err
	}

	client := &http.Client{Timeout: checksumFetchTimeout}
	resp, err := client.Get(sumsURL)
	if err != nil {
		return "", fmt.Errorf("failed to download %s: %w", sumsURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum download returned HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("failed to read checksum manifest: %w", err)
	}
	return parseSHA256Sums(data, filename)
}

type versionIdentifier struct {
	numeric bool
	number  *big.Int
	text    string
}

type parsedVersion struct {
	core []versionIdentifier
	pre  []versionIdentifier
}

func leadingDigits(s string) (string, string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i], s[i:]
}

func newIdentifier(s string) versionIdentifier {
	digits, rest := leadingDigits(s)
	if digits == "" || rest != "" {
		return versionIdentifier{text: s}
	}
	n, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return versionIdentifier{text: s}
	}
	return versionIdentifier{numeric: true, number: n, text: digits}
}

func parseVersion(raw string) parsedVersion {
	v := strings.TrimSpace(raw)
	if len(v) > 0 && (v[0] == 'v' || v[0] == 'V') {
		v = v[1:]
	}
	if idx := strings.IndexByte(v, '+'); idx >= 0 {
		v = v[:idx]
	}

	var preStrings []string
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		preStrings = strings.Split(v[idx+1:], ".")
		v = v[:idx]
	}

	coreStrings := strings.Split(v, ".")
	parsed := parsedVersion{
		core: make([]versionIdentifier, 0, len(coreStrings)),
		pre:  make([]versionIdentifier, 0, len(preStrings)),
	}

	for _, part := range coreStrings {
		digits, suffix := leadingDigits(part)
		if digits == "" {
			parsed.core = append(parsed.core, versionIdentifier{text: part})
			continue
		}
		parsed.core = append(parsed.core, newIdentifier(digits))
		if suffix != "" {
			parsed.pre = append(parsed.pre, versionIdentifier{text: suffix})
		}
	}

	for _, part := range preStrings {
		parsed.pre = append(parsed.pre, newIdentifier(part))
	}

	return parsed
}

func validVersion(v parsedVersion) bool {
	return len(v.core) > 0 && v.core[0].numeric
}

func compareIdentifier(a, b versionIdentifier) int {
	if a.numeric && b.numeric {
		return a.number.Cmp(b.number)
	}
	if a.numeric {
		return -1
	}
	if b.numeric {
		return 1
	}
	return strings.Compare(a.text, b.text)
}

func coreIdentifier(v parsedVersion, i int) versionIdentifier {
	if i < len(v.core) {
		return v.core[i]
	}
	return newIdentifier("0")
}

// CompareVersions compares two semantic version strings (e.g. "v1.1.0", "1.0.0").
// Returns 1 if v1 > v2, -1 if v1 < v2, and 0 if v1 == v2.
func CompareVersions(v1, v2 string) int {
	a := parseVersion(v1)
	b := parseVersion(v2)

	if !validVersion(a) {
		if !validVersion(b) {
			return 0
		}
		return -1
	}
	if !validVersion(b) {
		return 1
	}

	coreLen := len(a.core)
	if len(b.core) > coreLen {
		coreLen = len(b.core)
	}
	for i := 0; i < coreLen; i++ {
		if c := compareIdentifier(coreIdentifier(a, i), coreIdentifier(b, i)); c != 0 {
			return c
		}
	}

	if len(a.pre) == 0 && len(b.pre) == 0 {
		return 0
	}
	if len(a.pre) == 0 {
		return 1
	}
	if len(b.pre) == 0 {
		return -1
	}

	preLen := len(a.pre)
	if len(b.pre) > preLen {
		preLen = len(b.pre)
	}
	for i := 0; i < preLen; i++ {
		if i >= len(a.pre) {
			return -1
		}
		if i >= len(b.pre) {
			return 1
		}
		if c := compareIdentifier(a.pre[i], b.pre[i]); c != 0 {
			return c
		}
	}
	return 0
}

func isRedirectStatus(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func releaseTagFromURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	tag := path.Base(strings.TrimRight(u.EscapedPath(), "/"))
	if len(tag) < 2 || tag[0] != 'v' || tag[1] < '0' || tag[1] > '9' {
		return "", false
	}
	return tag, true
}

func cleanedRedirectURL(base *url.URL, location string) (string, error) {
	ref, err := url.Parse(location)
	if err != nil {
		return "", fmt.Errorf("invalid redirect Location %q: %w", location, err)
	}
	ref.RawQuery = ""
	ref.Fragment = ""

	next := base.ResolveReference(ref)
	next.RawQuery = ""
	next.Fragment = ""
	return next.String(), nil
}

// FetchLatestGitHubReleaseTag checks the latest stm release tag without hitting API rate limits.
func FetchLatestGitHubReleaseTag(client *http.Client) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: releaseCheckTimeout}
	}

	current := latestReleaseURL
	for redirects := 0; redirects <= maxRedirects; redirects++ {
		req, err := http.NewRequest(http.MethodGet, current, nil)
		if err != nil {
			return "", fmt.Errorf("invalid release URL: %w", err)
		}

		resp, err := client.Do(req)
		if err != nil {
			return "", fmt.Errorf("failed to fetch release tag: %w", err)
		}

		if tag, ok := releaseTagFromURL(resp.Request.URL.String()); ok && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			_ = resp.Body.Close()
			return tag, nil
		}

		status := resp.StatusCode
		location := resp.Header.Get("Location")
		base := resp.Request.URL
		_ = resp.Body.Close()

		if !isRedirectStatus(status) {
			return "", fmt.Errorf("could not resolve release tag (status %d at %s)", status, current)
		}
		if location == "" {
			return "", fmt.Errorf("redirect from %s returned no Location header", current)
		}

		next, err := cleanedRedirectURL(base, location)
		if err != nil {
			return "", err
		}
		current = next
	}

	return "", fmt.Errorf("too many redirects while resolving release tag")
}

func clientForUpdateCheck(ctx context.Context) *http.Client {
	timeout := releaseCheckTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 && remaining < timeout {
			timeout = remaining
		}
	}
	return &http.Client{Timeout: timeout}
}

func checkForUpdate(ctx context.Context, currentVersion string, manifest *config.Manifest) (bool, string, error) {
	if err := ctx.Err(); err != nil {
		return false, "", err
	}

	var manifestVersion string
	if manifest != nil {
		manifestVersion = strings.TrimSpace(manifest.LatestSTMVersion)
	}

	tag, tagErr := fetchLatestReleaseTag(clientForUpdateCheck(ctx))
	if tagErr != nil && manifestVersion == "" {
		return false, "", tagErr
	}
	if tag == "" && manifestVersion == "" {
		return false, "", errors.New("release check returned an empty tag")
	}

	latest := manifestVersion
	if tag != "" && CompareVersions(tag, latest) > 0 {
		latest = tag
	}
	if CompareVersions(latest, currentVersion) > 0 {
		return true, latest, nil
	}
	return false, "", nil
}

func fetchManifestWithContext(ctx context.Context, sink progress.Sink) *config.Manifest {
	type result struct {
		manifest *config.Manifest
	}
	results := make(chan result, 1)
	go func() {
		results <- result{manifest: fetchLatestManifest()}
	}()

	select {
	case r := <-results:
		return r.manifest
	case <-ctx.Done():
		progress.Warn(sink, fmt.Sprintf("Manifest fetch did not finish: %v", ctx.Err()))
		return nil
	}
}

// UpdateCheckResult describes the outcome of a version check against remote manifest/release metadata.
type UpdateCheckResult struct {
	CurrentVersion  string           `json:"current_version"`
	LatestVersion   string           `json:"latest_version,omitempty"`
	UpdateAvailable bool             `json:"update_available"`
	Manifest        *config.Manifest `json:"manifest,omitempty"`
}

// CheckUpdate checks whether a newer version of stm is available without writing to stdout.
func CheckUpdate(ctx context.Context, currentVersion string) (UpdateCheckResult, error) {
	manifestCtx, cancelManifest := context.WithTimeout(ctx, manifestFetchTimeout)
	manifest := fetchManifestWithContext(manifestCtx, progress.NopSink)
	cancelManifest()

	checkCtx, cancelCheck := context.WithTimeout(ctx, releaseCheckTimeout)
	defer cancelCheck()
	hasUpdate, newVer, err := checkForUpdate(checkCtx, currentVersion, manifest)
	return UpdateCheckResult{
		CurrentVersion:  currentVersion,
		LatestVersion:   newVer,
		UpdateAvailable: hasUpdate,
		Manifest:        manifest,
	}, err
}

// CheckForUpdateDetailed determines whether a newer version of stm is available and returns check errors.
func CheckForUpdateDetailed(currentVersion string, manifest *config.Manifest) (bool, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseCheckTimeout)
	defer cancel()
	return checkForUpdate(ctx, currentVersion, manifest)
}

// CheckForUpdate determines whether a newer version of stm is available.
func CheckForUpdate(currentVersion string, manifest *config.Manifest) (bool, string) {
	hasUpdate, newVer, err := CheckForUpdateDetailed(currentVersion, manifest)
	if err != nil {
		ui.Warn(fmt.Sprintf("Update check failed: %v", err))
	}
	return hasUpdate, newVer
}

func validELFHeader(header []byte) bool {
	if len(header) < elfHeaderSize {
		return false
	}
	if string(header[:4]) != "\x7fELF" {
		return false
	}
	if header[4] != 1 && header[4] != 2 {
		return false
	}
	if header[5] != 1 && header[5] != 2 {
		return false
	}
	return header[6] == 1
}

func closeTempWithError(file *os.File, err error) error {
	if closeErr := file.Close(); closeErr != nil {
		return fmt.Errorf("%w (failed to close temporary binary: %v)", err, closeErr)
	}
	return err
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+"-*")
	if err != nil {
		return err
	}
	tmpPath := out.Name()
	defer os.Remove(tmpPath)

	if err := out.Chmod(mode); err != nil {
		_ = out.Close()
		return err
	}
	_, copyErr := io.Copy(out, in)
	if copyErr != nil {
		_ = out.Close()
		return copyErr
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, dst)
}

func backupBinary(exePath string) (string, error) {
	info, err := os.Stat(exePath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("failed to stat %s for backup: %w", exePath, err)
	}

	backupPath := exePath + ".bak"
	if current, err := os.Lstat(backupPath); err == nil {
		if current.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to overwrite symlink backup path %s", backupPath)
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("failed to inspect backup path %s: %w", backupPath, err)
	}
	if err := copyFile(exePath, backupPath, info.Mode().Perm()); err != nil {
		return "", fmt.Errorf("failed to back up %s: %w", exePath, err)
	}
	return backupPath, nil
}

func restoreBinary(backupPath, exePath string) error {
	if backupPath == "" {
		return nil
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		return err
	}
	return copyFile(backupPath, exePath, info.Mode().Perm())
}

// DownloadAndApplyUpdate downloads the appropriate binary release and atomically replaces the executable.
func DownloadAndApplyUpdate(downloadURL string, exePath string) error {
	if exePath == "" {
		var err error
		exePath, err = currentExecutable()
		if err != nil {
			return fmt.Errorf("failed to locate current executable: %w", err)
		}
		exePath, err = filepath.EvalSymlinks(exePath)
		if err != nil {
			return fmt.Errorf("failed to resolve executable symlinks: %w", err)
		}
	}

	expectedSum, err := fetchExpectedChecksum(downloadURL)
	if err != nil {
		return fmt.Errorf("checksum verification failed: %w", err)
	}

	exeDir := filepath.Dir(exePath)
	tmpFile, err := os.CreateTemp(exeDir, ".stm-update-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary binary in %s: %w", exeDir, err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	client := &http.Client{Timeout: downloadRequestTimeout}
	resp, err := client.Get(downloadURL)
	if err != nil {
		return closeTempWithError(tmpFile, fmt.Errorf("failed to download %s: %w", downloadURL, err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return closeTempWithError(tmpFile, fmt.Errorf("download returned HTTP %d", resp.StatusCode))
	}
	if resp.ContentLength > maxUpdateSize {
		return closeTempWithError(tmpFile, fmt.Errorf("download is %d bytes, exceeding the %d byte limit", resp.ContentLength, maxUpdateSize))
	}

	limit := maxUpdateSize
	if resp.ContentLength >= 0 && resp.ContentLength < limit {
		limit = resp.ContentLength
	}
	limited := io.LimitReader(resp.Body, limit+1)

	hasher := sha256.New()
	header := make([]byte, elfHeaderSize)
	n, err := io.ReadFull(limited, header)
	if err != nil || !validELFHeader(header[:n]) {
		return closeTempWithError(tmpFile, errors.New("downloaded file is not a valid ELF binary"))
	}
	if _, err := io.MultiWriter(tmpFile, hasher).Write(header[:n]); err != nil {
		return closeTempWithError(tmpFile, fmt.Errorf("failed to write ELF header: %w", err))
	}

	copied, err := io.Copy(io.MultiWriter(tmpFile, hasher), limited)
	if err != nil {
		return closeTempWithError(tmpFile, fmt.Errorf("failed to stream binary: %w", err))
	}
	total := int64(n) + copied
	if total > limit {
		return closeTempWithError(tmpFile, fmt.Errorf("download exceeds the %d byte limit", limit))
	}
	if resp.ContentLength >= 0 && total != resp.ContentLength {
		return closeTempWithError(tmpFile, fmt.Errorf("download size mismatch: got %d bytes, expected %d", total, resp.ContentLength))
	}

	actualSum := hex.EncodeToString(hasher.Sum(nil))
	if actualSum != expectedSum {
		return closeTempWithError(tmpFile, fmt.Errorf("SHA256 mismatch: got %s, expected %s", actualSum, expectedSum))
	}

	if err := tmpFile.Chmod(0755); err != nil {
		return closeTempWithError(tmpFile, fmt.Errorf("failed to set update permissions: %w", err))
	}
	if err := tmpFile.Sync(); err != nil {
		return closeTempWithError(tmpFile, fmt.Errorf("failed to sync temporary binary: %w", err))
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("failed to close temporary binary: %w", err)
	}

	backupPath, err := backupBinary(exePath)
	if err != nil {
		return err
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		if restoreErr := restoreBinary(backupPath, exePath); restoreErr != nil {
			return fmt.Errorf("failed to replace %s: %w (backup restore failed: %v)", exePath, err, restoreErr)
		}
		return fmt.Errorf("failed to replace %s: %w", exePath, err)
	}
	return nil
}

func displayVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "unknown"
	}
	if v[0] == 'v' || v[0] == 'V' {
		return v
	}
	return "v" + v
}

// DisplayVersion normalizes a version string for user-facing output.
func DisplayVersion(v string) string {
	return displayVersion(v)
}

func withEnvValue(env []string, key, value string) []string {
	prefix := key + "="
	updated := make([]string, 0, len(env)+1)
	found := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			if !found {
				updated = append(updated, prefix+value)
				found = true
			}
			continue
		}
		updated = append(updated, entry)
	}
	if !found {
		updated = append(updated, prefix+value)
	}
	return updated
}

func resolveCurrentExecutable() (string, error) {
	exePath, err := currentExecutable()
	if err != nil {
		return "", fmt.Errorf("failed to locate current executable: %w", err)
	}
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return "", fmt.Errorf("failed to resolve executable symlinks: %w", err)
	}
	return exePath, nil
}

// AutoUpdateIfAvailable checks for updates and re-execs the new binary if an update occurs.
func AutoUpdateIfAvailable(currentVersion string, manifest *config.Manifest) (bool, error) {
	return AutoUpdateWithProgress(currentVersion, manifest, ui.NewProgressSink())
}

// AutoUpdateWithProgress checks for updates, reports progress to sink, and re-execs on upgrade.
func AutoUpdateWithProgress(currentVersion string, manifest *config.Manifest, sink progress.Sink) (bool, error) {
	if os.Getenv("STM_NO_SELF_UPDATE") == "1" || os.Getenv("STM_ALREADY_UPDATED") == "1" {
		return false, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), releaseCheckTimeout)
	defer cancel()

	hasUpdate, newVer, err := checkForUpdate(ctx, currentVersion, manifest)
	if err != nil {
		progress.Warn(sink, fmt.Sprintf("Update check failed: %v", err))
		return false, err
	}
	if !hasUpdate {
		return false, nil
	}

	progress.Info(sink, fmt.Sprintf("New stm release detected (%s → %s). Auto-upgrading...", displayVersion(currentVersion), displayVersion(newVer)))

	downloadURL, err := updateURLForArch(runtime.GOARCH)
	if err != nil {
		progress.Warn(sink, fmt.Sprintf("Auto-update skipped: %v", err))
		return false, err
	}
	exePath, err := resolveCurrentExecutable()
	if err != nil {
		progress.Warn(sink, fmt.Sprintf("Auto-update skipped: %v", err))
		return false, err
	}

	if err := downloadAndApplyUpdate(downloadURL, exePath); err != nil {
		progress.Warn(sink, fmt.Sprintf("Auto-update skipped: %v. Continuing with current version.", err))
		return false, err
	}

	progress.Pass(sink, fmt.Sprintf("Updated stm binary to %s!", displayVersion(newVer)))

	env := withEnvValue(os.Environ(), "STM_ALREADY_UPDATED", "1")
	if err := execBinary(exePath, os.Args, env); err != nil {
		progress.Warn(sink, fmt.Sprintf("Update installed, but re-exec failed: %v", err))
		return true, err
	}

	return true, nil
}

// RunUpdateCommand manually checks for and applies stm updates.
func RunUpdateCommand(currentVersion string) error {
	ui.Header("Steam Tool Manager Updater")
	return RunUpdateWithProgress(currentVersion, ui.NewProgressSink())
}

// RunUpdateWithProgress checks for and applies stm updates while reporting events to sink.
func RunUpdateWithProgress(currentVersion string, sink progress.Sink) error {
	if os.Getenv("STM_NO_SELF_UPDATE") == "1" {
		progress.Info(sink, "Self-update disabled by STM_NO_SELF_UPDATE=1")
		return nil
	}

	manifestCtx, cancelManifest := context.WithTimeout(context.Background(), manifestFetchTimeout)
	manifest := fetchManifestWithContext(manifestCtx, sink)
	cancelManifest()

	checkCtx, cancelCheck := context.WithTimeout(context.Background(), releaseCheckTimeout)
	defer cancelCheck()
	hasUpdate, newVer, err := checkForUpdate(checkCtx, currentVersion, manifest)
	if err != nil {
		progress.Fail(sink, fmt.Sprintf("Update check failed: %v", err))
		return err
	}
	if !hasUpdate {
		progress.Pass(sink, fmt.Sprintf("stm is already up to date (%s)", displayVersion(currentVersion)))
		return nil
	}

	progress.Info(sink, fmt.Sprintf("New version available: %s (installed: %s)", displayVersion(newVer), displayVersion(currentVersion)))
	progress.Step(sink, 1, 1, fmt.Sprintf("Downloading %s...", displayVersion(newVer)))

	downloadURL, err := updateURLForArch(runtime.GOARCH)
	if err != nil {
		progress.Fail(sink, err.Error())
		return err
	}
	exePath, err := resolveCurrentExecutable()
	if err != nil {
		progress.Fail(sink, err.Error())
		return err
	}

	if err := downloadAndApplyUpdate(downloadURL, exePath); err != nil {
		progress.Fail(sink, fmt.Sprintf("Failed to update stm: %v", err))
		return err
	}

	progress.Pass(sink, fmt.Sprintf("Successfully upgraded stm to %s!", displayVersion(newVer)))
	return nil
}

package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"stm/internal/config"
	"stm/internal/progress"
)

func testELF(extra string) []byte {
	header := []byte("\x7fELF\x02\x01\x01\x00")
	header = append(header, make([]byte, 8)...)
	return append(header, []byte(extra)...)
}

func payloadChecksum(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func checksumTestServer(payload []byte, checksum string) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/stm-linux-amd64", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	})
	mux.HandleFunc("/SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "%s  stm-linux-amd64\n", checksum)
	})
	return httptest.NewServer(mux)
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create stdout pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()

	fn()
	if err := w.Close(); err != nil {
		t.Fatalf("failed to close stdout pipe writer: %v", err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("failed to read stdout pipe: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("failed to close stdout pipe reader: %v", err)
	}
	return string(out)
}

func stubExecutable(t *testing.T) string {
	t.Helper()

	exePath := filepath.Join(t.TempDir(), "stm")
	if err := os.WriteFile(exePath, testELF("stub"), 0755); err != nil {
		t.Fatalf("failed to create stub executable: %v", err)
	}
	orig := currentExecutable
	currentExecutable = func() (string, error) { return exePath, nil }
	t.Cleanup(func() { currentExecutable = orig })
	return exePath
}

func stubManifestFetch(t *testing.T, manifest *config.Manifest) {
	t.Helper()

	orig := fetchLatestManifest
	fetchLatestManifest = func() *config.Manifest { return manifest }
	t.Cleanup(func() { fetchLatestManifest = orig })
}

func stubReleaseTagFetch(t *testing.T, tag string, err error) {
	t.Helper()

	orig := fetchLatestReleaseTag
	fetchLatestReleaseTag = func(*http.Client) (string, error) { return tag, err }
	t.Cleanup(func() { fetchLatestReleaseTag = orig })
}

func TestParseSHA256SumsSkipsMalformedMatchingLine(t *testing.T) {
	payload := testELF("payload")
	valid := payloadChecksum(payload)
	data := fmt.Sprintf("not-a-hash  stm-linux-amd64\n%s  stm-linux-amd64\n", valid)

	got, err := parseSHA256Sums([]byte(data), "stm-linux-amd64")
	if err != nil {
		t.Fatalf("parseSHA256Sums failed: %v", err)
	}
	if got != valid {
		t.Fatalf("unexpected checksum: got %s, expected %s", got, valid)
	}
}

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		v1       string
		v2       string
		expected int
	}{
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{" V1.2.0 ", "v1.2.0", 0},
		{"1.1.0", "1.0.0", 1},
		{"v1.1.0", "v1.0.0", 1},
		{"1.0.0", "1.1.0", -1},
		{"1.0.1", "1.0.0", 1},
		{"v2.0.0", "1.9.9", 1},
		{"1.10.0", "1.9.0", 1},
		{"0.9.0", "1.0.0", -1},
		{"1.0", "1.0.0", 0},
		{"1.0.0.0", "1.0.0", 0},
		{"1.0.0.1", "1.0.0", 1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0-rc.1", "1.0.0-rc.2", -1},
		{"1.0.0-rc.10", "1.0.0-rc.2", 1},
		{"1.0.0-rc.1", "1.0.0-rc.1.1", -1},
		{"1.0.0-1", "1.0.0-alpha", -1},
		{"1.0.0-alpha", "1.0.0-alpha+build.7", 0},
		{"1.0.0rc1", "1.0.0", -1},
		{"v2.3.3-15-gcc8eb9f", "v2.3.3", -1},
		{"1.2.beta", "1.2.alpha", 1},
		{"18446744073709551616", "18446744073709551615", 1},
		{"18446744073709551616", "18446744073709551616", 0},
		{"", "3.5.1", -1},
		{"garbage", "3.5.1", -1},
		{"3.5.1", "", 1},
		{"", "", 0},
	}

	for _, tt := range tests {
		got := CompareVersions(tt.v1, tt.v2)
		if got != tt.expected {
			t.Errorf("CompareVersions(%q, %q) = %d; expected %d", tt.v1, tt.v2, got, tt.expected)
		}
	}
}

func TestCheckForUpdateWithManifest(t *testing.T) {
	stubReleaseTagFetch(t, "v1.0.0", nil)
	manifest := &config.Manifest{LatestSTMVersion: "v1.2.0"}

	if hasUpdate, newVer := CheckForUpdate("1.1.0", manifest); !hasUpdate || newVer != "v1.2.0" {
		t.Fatalf("expected update to v1.2.0, got hasUpdate=%v, newVer=%s", hasUpdate, newVer)
	}
	if hasUpdate, _ := CheckForUpdate("1.2.0", manifest); hasUpdate {
		t.Fatal("expected no update for equal version 1.2.0")
	}
	if hasUpdate, _ := CheckForUpdate("2.0.0", manifest); hasUpdate {
		t.Fatal("expected no update for newer version 2.0.0")
	}
	if hasUpdate, newVer := CheckForUpdate("v1.2.0-rc.1", manifest); !hasUpdate || newVer != "v1.2.0" {
		t.Fatalf("expected prerelease to update to final release, got hasUpdate=%v, newVer=%s", hasUpdate, newVer)
	}
}

func TestCheckForUpdateUsesLatestOfManifestAndTag(t *testing.T) {
	stubReleaseTagFetch(t, "v1.3.0", nil)
	manifest := &config.Manifest{LatestSTMVersion: "v1.2.0"}

	if hasUpdate, newVer := CheckForUpdate("1.1.0", manifest); !hasUpdate || newVer != "v1.3.0" {
		t.Fatalf("expected newer release tag to win, got hasUpdate=%v, newVer=%s", hasUpdate, newVer)
	}
}

func TestCheckForUpdateUsesManifestWhenReleaseCheckFails(t *testing.T) {
	stubReleaseTagFetch(t, "", errors.New("release endpoint unavailable"))
	manifest := &config.Manifest{LatestSTMVersion: "v1.2.0"}

	if hasUpdate, newVer := CheckForUpdate("1.1.0", manifest); !hasUpdate || newVer != "v1.2.0" {
		t.Fatalf("expected manifest fallback, got hasUpdate=%v, newVer=%s", hasUpdate, newVer)
	}
}

func TestCheckForUpdateFallback(t *testing.T) {
	origFetch := fetchLatestReleaseTag
	defer func() { fetchLatestReleaseTag = origFetch }()
	fetchLatestReleaseTag = func(*http.Client) (string, error) { return "v1.5.0", nil }

	if hasUpdate, newVer := CheckForUpdate("1.4.1", nil); !hasUpdate || newVer != "v1.5.0" {
		t.Fatalf("expected update to v1.5.0, got hasUpdate=%v, newVer=%s", hasUpdate, newVer)
	}
	if hasUpdate, _ := CheckForUpdate("1.5.0", nil); hasUpdate {
		t.Fatal("expected no update for equal version 1.5.0")
	}
}

func TestCheckForUpdateSurfacesFetchError(t *testing.T) {
	origFetch := fetchLatestReleaseTag
	defer func() { fetchLatestReleaseTag = origFetch }()
	fetchLatestReleaseTag = func(*http.Client) (string, error) {
		return "", errors.New("release endpoint unavailable")
	}

	hasUpdate, newVer, err := checkForUpdate(context.Background(), "1.0.0", nil)
	if err == nil || !strings.Contains(err.Error(), "release endpoint unavailable") {
		t.Fatalf("expected fetch error to be returned, got %v", err)
	}
	if hasUpdate || newVer != "" {
		t.Fatalf("unexpected update result: hasUpdate=%v, newVer=%s", hasUpdate, newVer)
	}
}

func TestFetchLatestGitHubReleaseTagRedirects(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		location string
		wantErr  bool
	}{
		{name: "301 moved permanently", status: http.StatusMovedPermanently, location: "/releases/tag/v1.2.0"},
		{name: "302 found", status: http.StatusFound, location: "/releases/tag/v1.2.0"},
		{name: "303 see other", status: http.StatusSeeOther, location: "/releases/tag/v1.2.0"},
		{name: "307 temporary redirect", status: http.StatusTemporaryRedirect, location: "/releases/tag/v1.2.0"},
		{name: "308 permanent redirect", status: http.StatusPermanentRedirect, location: "/releases/tag/v1.2.0"},
		{name: "tag without v prefix", status: http.StatusFound, location: "/releases/tag/1.2.0", wantErr: true},
		{name: "redirect without location", status: http.StatusFound, wantErr: true},
		{name: "redirect loop", status: http.StatusFound, location: "/start", wantErr: true},
		{name: "server error", status: http.StatusInternalServerError, wantErr: true},
	}

	origURL := latestReleaseURL
	defer func() { latestReleaseURL = origURL }()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/start" {
					if tt.location != "" {
						w.Header().Set("Location", tt.location)
					}
					w.WriteHeader(tt.status)
					return
				}
				if strings.HasPrefix(r.URL.Path, "/releases/tag/") {
					w.WriteHeader(http.StatusOK)
					return
				}
				http.NotFound(w, r)
			}))
			defer server.Close()

			latestReleaseURL = server.URL + "/start"
			client := &http.Client{
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			}

			got, err := FetchLatestGitHubReleaseTag(client)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got tag %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("FetchLatestGitHubReleaseTag failed: %v", err)
			}
			if got != "v1.2.0" {
				t.Fatalf("got tag %q, expected v1.2.0", got)
			}
		})
	}
}

func TestFetchLatestGitHubReleaseTagStripsQueryAndFragment(t *testing.T) {
	origURL := latestReleaseURL
	defer func() { latestReleaseURL = origURL }()

	var seen []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.String())
		if r.URL.Path == "/start" {
			w.Header().Set("Location", fmt.Sprintf("%s/releases/tag/v1.9.0?utm=source#frag", server.URL))
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	latestReleaseURL = server.URL + "/start"

	got, err := FetchLatestGitHubReleaseTag(&http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	})
	if err != nil {
		t.Fatalf("FetchLatestGitHubReleaseTag failed: %v", err)
	}
	if got != "v1.9.0" {
		t.Fatalf("got tag %q, expected v1.9.0", got)
	}
	if len(seen) != 2 || strings.Contains(seen[1], "utm=") || strings.Contains(seen[1], "#") {
		t.Fatalf("query or fragment leaked into redirect target: %q", seen)
	}
}

func TestFetchLatestGitHubReleaseTagWithDefaultRedirects(t *testing.T) {
	origURL := latestReleaseURL
	defer func() { latestReleaseURL = origURL }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/releases/tag/v2.1.0", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	latestReleaseURL = server.URL + "/start"

	got, err := FetchLatestGitHubReleaseTag(&http.Client{})
	if err != nil {
		t.Fatalf("FetchLatestGitHubReleaseTag failed: %v", err)
	}
	if got != "v2.1.0" {
		t.Fatalf("got tag %q, expected v2.1.0", got)
	}
}

func TestFetchLatestGitHubReleaseTagFetchError(t *testing.T) {
	origURL := latestReleaseURL
	defer func() { latestReleaseURL = origURL }()
	latestReleaseURL = "://invalid-url"

	if _, err := FetchLatestGitHubReleaseTag(nil); err == nil {
		t.Fatal("expected an error for an invalid release URL")
	}
}

func TestBackupBinaryRejectsSymlink(t *testing.T) {
	tempDir := t.TempDir()
	exePath := filepath.Join(tempDir, "stm")
	if err := os.WriteFile(exePath, testELF("binary"), 0755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(tempDir, "target")
	if err := os.WriteFile(target, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, exePath+".bak"); err != nil {
		t.Fatal(err)
	}

	if _, err := backupBinary(exePath); err == nil {
		t.Fatal("expected backupBinary to reject a symlink backup path")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "keep" {
		t.Fatalf("symlink target was modified: %q, %v", data, err)
	}
}

func TestDownloadAndApplyUpdate(t *testing.T) {
	tempDir := t.TempDir()
	exePath := filepath.Join(tempDir, "stm")
	oldContent := testELF("old-binary-content")
	if err := os.WriteFile(exePath, oldContent, 0755); err != nil {
		t.Fatalf("failed to create dummy exe: %v", err)
	}

	newContent := testELF("new-updated-binary-content")
	server := checksumTestServer(newContent, payloadChecksum(newContent))
	defer server.Close()

	if err := DownloadAndApplyUpdate(server.URL+"/stm-linux-amd64", exePath); err != nil {
		t.Fatalf("DownloadAndApplyUpdate failed: %v", err)
	}

	updated, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("failed to read updated exe: %v", err)
	}
	if !bytes.Equal(updated, newContent) {
		t.Fatalf("content mismatch: got %q, expected %q", updated, newContent)
	}

	backup, err := os.ReadFile(exePath + ".bak")
	if err != nil {
		t.Fatalf("failed to read backup: %v", err)
	}
	if !bytes.Equal(backup, oldContent) {
		t.Fatalf("backup mismatch: got %q, expected %q", backup, oldContent)
	}

	fi, err := os.Stat(exePath)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if fi.Mode()&0111 == 0 {
		t.Errorf("binary is not executable: %v", fi.Mode())
	}
}

func TestDownloadAndApplyUpdateRejectsInvalidELF(t *testing.T) {
	tempDir := t.TempDir()
	exePath := filepath.Join(tempDir, "stm")
	oldContent := testELF("unchanged")
	if err := os.WriteFile(exePath, oldContent, 0755); err != nil {
		t.Fatalf("failed to create dummy exe: %v", err)
	}

	payload := []byte("\x7fELF-not-a-valid-header")
	server := checksumTestServer(payload, payloadChecksum(payload))
	defer server.Close()

	if err := DownloadAndApplyUpdate(server.URL+"/stm-linux-amd64", exePath); err == nil {
		t.Fatal("expected invalid ELF header to be rejected")
	}
	current, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("failed to read exe: %v", err)
	}
	if !bytes.Equal(current, oldContent) {
		t.Fatal("exe was modified despite invalid ELF header")
	}
}

func TestDownloadAndApplyUpdateCapsContentLength(t *testing.T) {
	origMax := maxUpdateSize
	maxUpdateSize = 64
	defer func() { maxUpdateSize = origMax }()

	tempDir := t.TempDir()
	exePath := filepath.Join(tempDir, "stm")
	oldContent := testELF("unchanged")
	if err := os.WriteFile(exePath, oldContent, 0755); err != nil {
		t.Fatalf("failed to create dummy exe: %v", err)
	}

	payload := testELF(strings.Repeat("x", 984))
	server := checksumTestServer(payload, payloadChecksum(payload))
	defer server.Close()

	if err := DownloadAndApplyUpdate(server.URL+"/stm-linux-amd64", exePath); err == nil || !strings.Contains(err.Error(), "exceeding") {
		t.Fatalf("expected Content-Length cap error, got %v", err)
	}
}

func TestDownloadAndApplyUpdateCapsUnknownLength(t *testing.T) {
	origMax := maxUpdateSize
	maxUpdateSize = 64
	defer func() { maxUpdateSize = origMax }()

	exePath := filepath.Join(t.TempDir(), "stm")
	if err := os.WriteFile(exePath, testELF("unchanged"), 0755); err != nil {
		t.Fatalf("failed to create dummy exe: %v", err)
	}

	payload := testELF(strings.Repeat("y", 100))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/SHA256SUMS" {
			_, _ = fmt.Fprintf(w, "%s  stm-linux-amd64\n", payloadChecksum(payload))
			return
		}
		w.Header().Set("Transfer-Encoding", "chunked")
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	if err := DownloadAndApplyUpdate(server.URL+"/stm-linux-amd64", exePath); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("expected download size limit error, got %v", err)
	}
}

func TestDownloadAndApplyUpdateHTTPError(t *testing.T) {
	exePath := filepath.Join(t.TempDir(), "stm")
	if err := os.WriteFile(exePath, testELF("unchanged"), 0755); err != nil {
		t.Fatalf("failed to create dummy exe: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "missing", http.StatusNotFound)
	}))
	defer server.Close()

	if err := DownloadAndApplyUpdate(server.URL+"/stm-linux-amd64", exePath); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("expected HTTP 404 error, got %v", err)
	}
}

func TestDownloadAndApplyUpdateRejectsChecksumMismatch(t *testing.T) {
	tempDir := t.TempDir()
	exePath := filepath.Join(tempDir, "stm")
	oldContent := testELF("unchanged")
	if err := os.WriteFile(exePath, oldContent, 0755); err != nil {
		t.Fatalf("failed to create dummy exe: %v", err)
	}

	newContent := testELF("tampered-binary-content")
	server := checksumTestServer(newContent, strings.Repeat("0", 64))
	defer server.Close()

	if err := DownloadAndApplyUpdate(server.URL+"/stm-linux-amd64", exePath); err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("expected SHA256 mismatch error, got %v", err)
	}
	current, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("failed to read exe: %v", err)
	}
	if !bytes.Equal(current, oldContent) {
		t.Fatal("exe was modified despite checksum mismatch")
	}
}

func TestDownloadAndApplyUpdateRequiresChecksum(t *testing.T) {
	tempDir := t.TempDir()
	exePath := filepath.Join(tempDir, "stm")
	oldContent := testELF("unchanged")
	if err := os.WriteFile(exePath, oldContent, 0755); err != nil {
		t.Fatalf("failed to create dummy exe: %v", err)
	}

	newContent := testELF("new-updated-binary-content")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/SHA256SUMS" {
			http.Error(w, "missing", http.StatusNotFound)
			return
		}
		_, _ = w.Write(newContent)
	}))
	defer server.Close()

	if err := DownloadAndApplyUpdate(server.URL+"/stm-linux-amd64", exePath); err == nil || !strings.Contains(err.Error(), "checksum verification failed") {
		t.Fatalf("expected missing checksum error, got %v", err)
	}
	current, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("failed to read exe: %v", err)
	}
	if !bytes.Equal(current, oldContent) {
		t.Fatal("exe was modified without a checksum")
	}
}

func TestUpdateURLForArch(t *testing.T) {
	url, err := updateURLForArch("amd64")
	if err != nil {
		t.Fatalf("expected amd64 URL, got error: %v", err)
	}
	if !strings.HasSuffix(url, "stm-linux-amd64") {
		t.Errorf("unexpected update URL: %s", url)
	}
	if _, err := updateURLForArch("386"); err == nil {
		t.Error("expected error for non-amd64 update target")
	}
}

func TestWithEnvValueDeduplicates(t *testing.T) {
	env := []string{
		"PATH=/usr/bin",
		"STM_ALREADY_UPDATED=0",
		"HOME=/home/test",
		"STM_ALREADY_UPDATED=0",
	}
	got := strings.Join(withEnvValue(env, "STM_ALREADY_UPDATED", "1"), "|")
	want := "PATH=/usr/bin|STM_ALREADY_UPDATED=1|HOME=/home/test"
	if got != want {
		t.Fatalf("withEnvValue() = %q, expected %q", got, want)
	}
}

func TestAutoUpdateIfAvailableEnvGuards(t *testing.T) {
	origDownload := downloadAndApplyUpdate
	defer func() { downloadAndApplyUpdate = origDownload }()

	calls := 0
	downloadAndApplyUpdate = func(string, string) error {
		calls++
		return nil
	}
	manifest := &config.Manifest{LatestSTMVersion: "v9.0.0"}

	t.Setenv("STM_NO_SELF_UPDATE", "1")
	t.Setenv("STM_ALREADY_UPDATED", "")
	if updated, err := AutoUpdateIfAvailable("v1.0.0", manifest); updated || err != nil {
		t.Fatalf("STM_NO_SELF_UPDATE should short-circuit, got updated=%v err=%v", updated, err)
	}

	t.Setenv("STM_NO_SELF_UPDATE", "")
	t.Setenv("STM_ALREADY_UPDATED", "1")
	if updated, err := AutoUpdateIfAvailable("v1.0.0", manifest); updated || err != nil {
		t.Fatalf("STM_ALREADY_UPDATED should short-circuit, got updated=%v err=%v", updated, err)
	}

	if calls != 0 {
		t.Fatalf("download called %d times despite update guards", calls)
	}
}

func TestAutoUpdateIfAvailableDownloadFailure(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("stm self-update binary is amd64-only")
	}
	stubExecutable(t)
	t.Setenv("STM_NO_SELF_UPDATE", "")
	t.Setenv("STM_ALREADY_UPDATED", "")

	origDownload := downloadAndApplyUpdate
	defer func() { downloadAndApplyUpdate = origDownload }()
	downloadAndApplyUpdate = func(downloadURL, _ string) error {
		if !strings.HasSuffix(downloadURL, "stm-linux-amd64") {
			t.Errorf("unexpected download URL: %s", downloadURL)
		}
		return errors.New("download unavailable")
	}

	updated, err := AutoUpdateIfAvailable("v1.0.0", &config.Manifest{LatestSTMVersion: "v9.0.0"})
	if updated {
		t.Fatal("update should not be reported when download fails")
	}
	if err == nil || !strings.Contains(err.Error(), "download unavailable") {
		t.Fatalf("expected download error, got %v", err)
	}
}

func TestAutoUpdateIfAvailableExecErrorAndEnvDedupe(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("stm self-update binary is amd64-only")
	}
	stubExecutable(t)
	t.Setenv("STM_NO_SELF_UPDATE", "")
	t.Setenv("STM_ALREADY_UPDATED", "0")

	origDownload := downloadAndApplyUpdate
	origExec := execBinary
	defer func() {
		downloadAndApplyUpdate = origDownload
		execBinary = origExec
	}()
	downloadAndApplyUpdate = func(string, string) error { return nil }

	var gotEnv []string
	execBinary = func(_ string, _ []string, env []string) error {
		gotEnv = env
		return errors.New("exec denied")
	}

	updated, err := AutoUpdateIfAvailable("v1.0.0", &config.Manifest{LatestSTMVersion: "v9.0.0"})
	if !updated {
		t.Fatal("update should be reported as installed even when re-exec fails")
	}
	if err == nil || !strings.Contains(err.Error(), "exec denied") {
		t.Fatalf("expected re-exec error, got %v", err)
	}

	count := 0
	for _, entry := range gotEnv {
		if strings.HasPrefix(entry, "STM_ALREADY_UPDATED=") {
			count++
			if entry != "STM_ALREADY_UPDATED=1" {
				t.Errorf("unexpected guard env value: %s", entry)
			}
		}
	}
	if count != 1 {
		t.Fatalf("expected one STM_ALREADY_UPDATED entry, got %d", count)
	}
}

func TestRunUpdateCommandVersionMessages(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("stm self-update binary is amd64-only")
	}
	stubExecutable(t)
	stubManifestFetch(t, &config.Manifest{LatestSTMVersion: "v2.0.0"})
	stubReleaseTagFetch(t, "v1.5.0", nil)

	origDownload := downloadAndApplyUpdate
	defer func() { downloadAndApplyUpdate = origDownload }()
	downloadAndApplyUpdate = func(string, string) error { return nil }

	out := captureStdout(t, func() {
		if err := RunUpdateCommand("v1.0.0"); err != nil {
			t.Errorf("RunUpdateCommand failed: %v", err)
		}
	})
	if strings.Contains(out, "vv") {
		t.Fatalf("double-v version prefix in output: %s", out)
	}
	if !strings.Contains(out, "New version available: v2.0.0 (installed: v1.0.0)") {
		t.Fatalf("missing normalized version message: %s", out)
	}
	if !strings.Contains(out, "Successfully upgraded stm to v2.0.0!") {
		t.Fatalf("missing success message: %s", out)
	}
}

func TestRunUpdateCommandAlreadyCurrent(t *testing.T) {
	stubManifestFetch(t, &config.Manifest{LatestSTMVersion: "v1.0.0"})
	stubReleaseTagFetch(t, "v1.0.0", nil)

	out := captureStdout(t, func() {
		if err := RunUpdateCommand("v1.0.0"); err != nil {
			t.Errorf("RunUpdateCommand failed: %v", err)
		}
	})
	if strings.Contains(out, "vv") {
		t.Fatalf("double-v version prefix in output: %s", out)
	}
	if !strings.Contains(out, "stm is already up to date (v1.0.0)") {
		t.Fatalf("missing normalized up-to-date message: %s", out)
	}
}

func TestRunUpdateCommandRespectsNoSelfUpdate(t *testing.T) {
	t.Setenv("STM_NO_SELF_UPDATE", "1")
	called := false
	origDownload := downloadAndApplyUpdate
	downloadAndApplyUpdate = func(string, string) error {
		called = true
		return nil
	}
	t.Cleanup(func() { downloadAndApplyUpdate = origDownload })

	if err := RunUpdateCommand("v1.0.0"); err != nil {
		t.Fatalf("RunUpdateCommand failed: %v", err)
	}
	if called {
		t.Fatal("download was called despite STM_NO_SELF_UPDATE=1")
	}
}

func TestRunUpdateWithProgressRespectsNoSelfUpdate(t *testing.T) {
	t.Setenv("STM_NO_SELF_UPDATE", "1")
	var events []progress.Event
	err := RunUpdateWithProgress("v1.0.0", progress.SinkFunc(func(ev progress.Event) {
		events = append(events, ev)
	}))
	if err != nil {
		t.Fatalf("RunUpdateWithProgress failed: %v", err)
	}
	if len(events) == 0 || events[0].Level != progress.LevelInfo {
		t.Fatalf("expected info progress event, got %+v", events)
	}
}

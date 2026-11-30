package install

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"stm/internal/config"
	"stm/internal/paths"
	"stm/internal/steam"
	"stm/internal/wrapper"
)

type zipTestEntry struct {
	name string
	data []byte
	mode os.FileMode
}

func makeZipArchive(t *testing.T, entries []zipTestEntry) string {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		var w io.Writer
		if entry.mode != 0 {
			header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
			header.SetMode(entry.mode)
			var err error
			w, err = zw.CreateHeader(header)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			var err error
			w, err = zw.Create(entry.name)
			if err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "archive.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func topLevelYAMLKeys(content string) []string {
	var keys []string
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if idx := strings.Index(line, ":"); idx > 0 {
			keys = append(keys, strings.TrimSpace(line[:idx]))
		}
	}
	return keys
}

func TestDownloadAndVerify(t *testing.T) {
	payload := []byte("simulated binary payload")
	sum := sha256.Sum256(payload)
	expectedSHA := hex.EncodeToString(sum[:])

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	destDir := t.TempDir()

	destSuccess := filepath.Join(destDir, "success.bin")
	if err := DownloadAndVerify(server.URL+"/ok", destSuccess, expectedSHA); err != nil {
		t.Fatalf("DownloadAndVerify failed on valid request: %v", err)
	}
	readData, err := os.ReadFile(destSuccess)
	if err != nil || !bytes.Equal(readData, payload) {
		t.Fatalf("downloaded content mismatch: %v", err)
	}

	destBad := filepath.Join(destDir, "bad.bin")
	if err := DownloadAndVerify(server.URL+"/ok", destBad, strings.Repeat("0", 64)); err == nil {
		t.Error("expected checksum error, got nil")
	}
	if _, err := os.Stat(destBad); !os.IsNotExist(err) {
		t.Error("corrupted download was not cleaned up")
	}

	dest404 := filepath.Join(destDir, "404.bin")
	if err := DownloadAndVerify(server.URL+"/fail", dest404, ""); err == nil {
		t.Error("expected HTTP error on 404, got nil")
	}
}

func TestExtractZip(t *testing.T) {
	archive := makeZipArchive(t, []zipTestEntry{
		{name: "subdir/", data: nil},
		{name: "subdir/data.txt", data: []byte("hello world")},
		{name: "subdir/runner.sh", data: []byte("#!/bin/sh\necho ok\n")},
	})

	extractTarget := filepath.Join(t.TempDir(), "output")
	if err := ExtractZip(archive, extractTarget); err != nil {
		t.Fatalf("ExtractZip failed: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(extractTarget, "subdir/data.txt"))
	if err != nil || string(content) != "hello world" {
		t.Fatalf("extracted content mismatch: %v", err)
	}

	scriptInfo, err := os.Stat(filepath.Join(extractTarget, "subdir/runner.sh"))
	if err != nil || scriptInfo.Mode()&0111 == 0 {
		t.Fatalf("expected runner.sh to be executable: %v", err)
	}

	archiveTarget := filepath.Join(t.TempDir(), "archive_output")
	if err := ExtractArchive(archive, archiveTarget); err != nil {
		t.Fatalf("ExtractArchive on zip failed: %v", err)
	}
	content2, err := os.ReadFile(filepath.Join(archiveTarget, "subdir/data.txt"))
	if err != nil || string(content2) != "hello world" {
		t.Fatalf("ExtractArchive extracted content mismatch: %v", err)
	}
}

func TestExtractZipRejectsUnsafeEntries(t *testing.T) {
	slipArchive := makeZipArchive(t, []zipTestEntry{
		{name: "../escaped.txt", data: []byte("malicious")},
	})
	baseDir := t.TempDir()
	slipTarget := filepath.Join(baseDir, "target")
	if err := ExtractZip(slipArchive, slipTarget); err == nil {
		t.Error("expected error for traversal entry")
	}
	if _, err := os.Stat(filepath.Join(baseDir, "escaped.txt")); !os.IsNotExist(err) {
		t.Error("file was written outside target directory")
	}

	linkArchive := makeZipArchive(t, []zipTestEntry{
		{name: "link", data: []byte("target"), mode: os.ModeSymlink | 0777},
	})
	if err := ExtractZip(linkArchive, filepath.Join(t.TempDir(), "links")); err == nil {
		t.Error("expected error for symlink entry")
	}
}

func TestArchiveEntryPathsIgnores7zHeader(t *testing.T) {
	listing := `7-Zip 26.06 (x64) : Copyright (c) 1999-2026 Igor Pavlov

Listing archive: SLSsteam-Any-release.7z

--
Path = SLSsteam-Any-release.7z
Type = 7z
Physical Size = 5250710

----------
Path = docs/LICENSE
Size = 0

Path = SLSsteam.so
Size = 100

Path = path/steam
Size = 200
`
	got := strings.Join(archiveEntryPaths(listing), ",")
	want := "docs/LICENSE,SLSsteam.so,path/steam"
	if got != want {
		t.Fatalf("unexpected archive entries: got %q, want %q", got, want)
	}
}

func TestInstallAceSLSArchiveOfficialLayout(t *testing.T) {
	archive := makeZipArchive(t, []zipTestEntry{
		{name: "SLSsteam.so", data: makeTestHook("slsteam-moon loaded successfully."), mode: 0755},
		{name: "bin/SLSsteam.so", data: makeTestHook("src/config.cpp"), mode: 0755},
		{name: "path/steam", data: []byte("#!/bin/sh\n"), mode: 0755},
		{name: "plugins/example.lua", data: []byte("return true")},
	})

	slsDir := filepath.Join(t.TempDir(), "SLSsteam")
	if err := installAceSLSArchive(archive, slsDir); err != nil {
		t.Fatalf("installAceSLSArchive failed: %v", err)
	}

	for _, rel := range []string{"SLSsteam.so", "bin/SLSsteam.so", "path/steam", "plugins/example.lua"} {
		if _, err := os.Stat(filepath.Join(slsDir, rel)); err != nil {
			t.Errorf("expected official layout entry %s: %v", rel, err)
		}
	}
	if info, err := os.Stat(filepath.Join(slsDir, "SLSsteam.so")); err != nil || info.Mode()&0111 == 0 {
		t.Errorf("expected SLSsteam.so to be executable: %v", err)
	}
}

func TestDownloadAceSLSArchiveFallback(t *testing.T) {
	goodPayload := []byte("verified official release")
	sum := sha256.Sum256(goodPayload)
	expectedSHA := hex.EncodeToString(sum[:])

	primaryCalls := 0
	fallbackCalls := 0
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		primaryCalls++
		_, _ = w.Write([]byte("wrong payload"))
	}))
	defer primary.Close()
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fallbackCalls++
		_, _ = w.Write(goodPayload)
	}))
	defer fallback.Close()

	comp := config.Component{PrimaryURL: primary.URL, FallbackURL: fallback.URL, SHA256: expectedSHA}
	archivePath, err := downloadAceSLSArchive(comp, t.TempDir())
	if err != nil {
		t.Fatalf("downloadAceSLSArchive failed: %v", err)
	}
	if primaryCalls != 1 || fallbackCalls != 1 {
		t.Fatalf("expected fallback after primary checksum failure, got primary=%d fallback=%d", primaryCalls, fallbackCalls)
	}
	data, err := os.ReadFile(archivePath)
	if err != nil || !bytes.Equal(data, goodPayload) {
		t.Fatalf("fallback content mismatch: %v", err)
	}
}

func TestNormalizeInstallArch(t *testing.T) {
	for _, input := range []string{"", "auto", "64", "x86_64", "AMD64"} {
		arch, err := normalizeInstallArch(input)
		if err != nil || arch != "x86_64" {
			t.Errorf("normalizeInstallArch(%q) = %q, %v", input, arch, err)
		}
	}
	for _, input := range []string{"32", "i386", "armv7l"} {
		if _, err := normalizeInstallArch(input); err == nil {
			t.Errorf("expected normalizeInstallArch(%q) to fail", input)
		}
	}
}

func TestSnapshotAndRollbackAceSLS(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", filepath.Join(tempHome, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tempHome, "config"))

	slsDir := slsInstallDir()
	configDir := slsConfigDir()
	if err := os.MkdirAll(filepath.Join(slsDir, "path"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatal(err)
	}

	hookPath := filepath.Join(slsDir, "SLSsteam.so")
	launcherPath := filepath.Join(slsDir, "path", "steam")
	cfgPath := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(hookPath, []byte("original-hook"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcherPath, []byte("original-launcher"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("API: no\n"), 0644); err != nil {
		t.Fatal(err)
	}

	snapID, err := CreateSnapshot()
	if err != nil || snapID == "" {
		t.Fatalf("CreateSnapshot failed: %q, %v", snapID, err)
	}

	if err := os.WriteFile(hookPath, []byte("changed-hook"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(launcherPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("API: yes\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := Rollback(); err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}

	for path, want := range map[string]string{
		hookPath:     "original-hook",
		launcherPath: "original-launcher",
		cfgPath:      "API: no\n",
	} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Errorf("unexpected restored content in %s: %q, %v", path, string(data), err)
		}
	}
	if _, err := os.Stat(wrapper.GetWrapperPath()); err != nil {
		t.Errorf("launcher was not deployed by Rollback: %v", err)
	}
}

func TestFixEnvironment(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", filepath.Join(tempHome, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tempHome, "config"))

	slsDir := slsInstallDir()
	if err := os.MkdirAll(filepath.Join(slsDir, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	hookPath := filepath.Join(slsDir, "SLSsteam.so")
	if err := os.WriteFile(filepath.Join(slsDir, "bin", "SLSsteam.so"), makeTestHook("src/config.cpp"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hookPath, []byte("hook"), 0644); err != nil {
		t.Fatal(err)
	}

	realSteam := filepath.Join(tempHome, "steam")
	if err := os.WriteFile(realSteam, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	oldFindSteam := findRealSteamBinary
	findRealSteamBinary = func(string) (string, error) { return realSteam, nil }
	t.Cleanup(func() { findRealSteamBinary = oldFindSteam })

	if err := FixEnvironment(); err != nil {
		t.Fatalf("FixEnvironment failed: %v", err)
	}

	if info, err := os.Stat(hookPath); err != nil || info.Mode()&0111 == 0 {
		t.Errorf("expected hook to be executable: %v", err)
	}
	for _, dir := range []string{
		filepath.Join(slsDir, "path"),
		filepath.Join(slsDir, "plugins"),
		filepath.Join(slsConfigDir(), "plugins"),
	} {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Errorf("expected directory %s: %v", dir, err)
		}
	}

	cfgPath := filepath.Join(slsConfigDir(), "config.yaml")
	cfgData, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("expected managed config: %v", err)
	}
	if !strings.Contains(string(cfgData), "API: yes") || !strings.Contains(string(cfgData), "DisableUpdates: yes") {
		t.Errorf("config was not hardened: %s", string(cfgData))
	}

	if _, err := os.Stat(wrapper.GetWrapperPath()); err != nil {
		t.Errorf("launcher was not deployed: %v", err)
	}

	crSo := filepath.Join(paths.CloudRedirectInstallDir(), "cloud_redirect.so")
	class, err := steam.DetectElfClass(crSo)
	if err != nil || class != 64 {
		t.Errorf("expected 64-bit CloudRedirect payload, got class=%d err=%v", class, err)
	}
}

func TestConfigureSLSsteamConfig(t *testing.T) {
	cfgFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := ConfigureSLSsteamConfig(cfgFile); err != nil {
		t.Fatalf("ConfigureSLSsteamConfig failed on new file: %v", err)
	}

	data, err := os.ReadFile(cfgFile)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.HasPrefix(content, "# SLSsteam configuration (managed by stm)\n# Upstream: https://github.com/AceSLS/SLSsteam") {
		t.Errorf("missing expected header: %s", content)
	}
	wantKeys := []string{
		"DisableFamilyShareLock", "UseWhitelist", "DisableCloud", "DisableUpdates",
		"MaxSchemaTries", "WarnHashMissmatch", "NotifyInit", "API", "Plugins",
		"SafeMode", "FakeName", "FakeEmail", "FakeWalletBalance", "LogLevels",
		"DumpClientInterfaces", "ExtendedLogging", "AppIds", "AdditionalApps",
		"DlcData", "DenuvoGames", "LaunchOptions", "FakeOffline", "DepotBlacklist",
		"FakeAppIds", "ManifestIds", "AppTokens", "CDKeys", "IdleStatus",
		"GameTitles", "SubscriptionTimestamps", "SteamIdOverride",
	}
	gotKeys := topLevelYAMLKeys(content)
	if len(gotKeys) != len(wantKeys) {
		t.Fatalf("unexpected config keys: %v", gotKeys)
	}
	for i := range wantKeys {
		if gotKeys[i] != wantKeys[i] {
			t.Fatalf("unexpected config keys: %v", gotKeys)
		}
	}

	existing := "API: no\nDisableUpdates: no\nUseWhitelist: yes\n"
	if err := os.WriteFile(cfgFile, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureSLSsteamConfig(cfgFile); err != nil {
		t.Fatalf("ConfigureSLSsteamConfig failed on update: %v", err)
	}
	data, _ = os.ReadFile(cfgFile)
	content = string(data)
	for _, want := range []string{"API: yes", "DisableUpdates: yes", "UseWhitelist: yes"} {
		if !strings.Contains(content, want) {
			t.Errorf("expected %q in config: %s", want, content)
		}
	}
	for _, unwanted := range []string{"API: no", "DisableUpdates: no"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("found %q in config: %s", unwanted, content)
		}
	}
	for _, section := range []string{
		"FakeOffline", "DepotBlacklist", "FakeAppIds", "ManifestIds",
		"AppTokens", "CDKeys", "IdleStatus", "GameTitles",
		"SubscriptionTimestamps", "SteamIdOverride",
	} {
		if !strings.Contains(content, section+":") {
			t.Errorf("expected %s to be backfilled: %s", section, content)
		}
	}

	first := content
	if err := ConfigureSLSsteamConfig(cfgFile); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(cfgFile)
	if string(data) != first {
		t.Errorf("ConfigureSLSsteamConfig is not idempotent")
	}
}

func TestConfigureSLSsteamConfigSkipsUnchangedWrite(t *testing.T) {
	cfgFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := ConfigureSLSsteamConfig(cfgFile); err != nil {
		t.Fatalf("ConfigureSLSsteamConfig failed: %v", err)
	}

	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(cfgFile, old, old); err != nil {
		t.Fatalf("Chtimes failed: %v", err)
	}
	if err := ConfigureSLSsteamConfig(cfgFile); err != nil {
		t.Fatalf("ConfigureSLSsteamConfig failed on unchanged file: %v", err)
	}

	fi, err := os.Stat(cfgFile)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if fi.ModTime().After(old.Add(time.Minute)) {
		t.Errorf("unchanged config was rewritten (mtime=%s)", fi.ModTime())
	}
}

func TestConfigureAllSLSsteamConfigsUsesSinglePath(t *testing.T) {
	tempHome := t.TempDir()
	defaultHomeConfig := filepath.Join(tempHome, ".config/SLSsteam/config.yaml")
	if err := os.MkdirAll(filepath.Dir(defaultHomeConfig), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defaultHomeConfig, []byte("API: no\n"), 0644); err != nil {
		t.Fatal(err)
	}

	customConfigHome := filepath.Join(tempHome, "custom-config")
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tempHome, "data"))
	t.Setenv("XDG_CONFIG_HOME", customConfigHome)
	managedPath := filepath.Join(customConfigHome, "SLSsteam/config.yaml")
	if err := os.MkdirAll(filepath.Dir(managedPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(managedPath, []byte("DisableUpdates: no\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if paths := GetSLSsteamConfigPaths(); len(paths) != 1 || paths[0] != managedPath {
		t.Fatalf("unexpected config paths: %v", paths)
	}
	if err := ConfigureAllSLSsteamConfigs(); err != nil {
		t.Fatalf("ConfigureAllSLSsteamConfigs failed: %v", err)
	}

	managedData, err := os.ReadFile(managedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(managedData), "API: yes") || !strings.Contains(string(managedData), "DisableUpdates: yes") {
		t.Errorf("managed config was not hardened: %s", string(managedData))
	}

	defaultData, err := os.ReadFile(defaultHomeConfig)
	if err != nil {
		t.Fatal(err)
	}
	if string(defaultData) != "API: no\n" {
		t.Errorf("unmanaged config was modified: %s", string(defaultData))
	}
}

func TestEnsureCloudRedirectConfig(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tempHome, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tempHome, "config"))

	if err := EnsureCloudRedirectConfig(); err != nil {
		t.Fatalf("EnsureCloudRedirectConfig failed: %v", err)
	}

	cfgDir := filepath.Join(tempHome, "config", "CloudRedirect")
	cfgPath := filepath.Join(cfgDir, "config.json")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("failed to read config.json: %v", err)
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("failed to parse config.json: %v", err)
	}
	if cfg["stats_sync_enabled"] != false || cfg["sync_achievements"] != false || cfg["sync_playtime"] != false {
		t.Errorf("unexpected CloudRedirect config: %v", cfg)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "storage")); err != nil {
		t.Errorf("expected local save storage directory: %v", err)
	}
}

func makeTestHook(markers ...string) []byte {
	data := make([]byte, 1024)
	copy(data[:4], []byte{0x7f, 'E', 'L', 'F'})
	data[4] = 2
	copy(data[128:], []byte(strings.Join(markers, "\n")))
	return data
}

func TestEnsureOfficialHookOverwritesLegacyHook(t *testing.T) {
	slsDir := t.TempDir()
	binDir := filepath.Join(slsDir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}

	official := makeTestHook("src/config.cpp")
	if err := os.WriteFile(filepath.Join(binDir, "SLSsteam.so"), official, 0755); err != nil {
		t.Fatal(err)
	}
	legacy := makeTestHook("slsteam-moon loaded successfully.")
	if err := os.WriteFile(filepath.Join(slsDir, "SLSsteam.so"), legacy, 0755); err != nil {
		t.Fatal(err)
	}

	if err := EnsureOfficialHook(slsDir); err != nil {
		t.Fatalf("EnsureOfficialHook failed: %v", err)
	}
	installed, err := os.ReadFile(filepath.Join(slsDir, "SLSsteam.so"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installed, official) {
		t.Fatal("official hook did not replace the legacy hook")
	}
	if err := VerifyAceSLSHook(filepath.Join(slsDir, "SLSsteam.so")); err != nil {
		t.Fatalf("VerifyAceSLSHook failed after install: %v", err)
	}
}

func TestVerifyAceSLSHookRejectsLegacyHook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "SLSsteam.so")
	if err := os.WriteFile(path, makeTestHook("slsteam-moon loaded successfully."), 0755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyAceSLSHook(path); err == nil {
		t.Fatal("expected legacy moon hook to be rejected")
	}
}

func TestWriteOfficialWrapper(t *testing.T) {
	slsDir := t.TempDir()
	wrapperPath := filepath.Join(slsDir, "path", "steam")
	if err := os.MkdirAll(filepath.Dir(wrapperPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrapperPath, []byte("#!/bin/sh\nslsteam-moon\n"), 0755); err != nil {
		t.Fatal(err)
	}

	if err := writeOfficialWrapper(slsDir, "/usr/lib/steam/steam"); err != nil {
		t.Fatalf("writeOfficialWrapper failed: %v", err)
	}
	data, err := os.ReadFile(wrapperPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, wrapper.XDGRuntimeSetup) {
		t.Fatalf("official wrapper does not resolve XDG data home at runtime: %s", content)
	}
	if !strings.Contains(content, `LD_AUDIT="$STM_DATA_HOME/SLSsteam/SLSsteam.so" exec '/usr/lib/steam/steam' "$@"`) {
		t.Fatalf("unexpected official wrapper content: %s", content)
	}
	if strings.Contains(content, "$HOME/.local/share/SLSsteam") {
		t.Fatalf("official wrapper has a hardcoded data home: %s", content)
	}
	if err := VerifyOfficialSLSWrapper(wrapperPath); err != nil {
		t.Fatalf("VerifyOfficialSLSWrapper failed: %v", err)
	}
}

func TestSLSInstallDirsUseXDGHome(t *testing.T) {
	home := t.TempDir()
	dataHome := filepath.Join(home, "data")
	configHome := filepath.Join(home, "config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("XDG_CONFIG_HOME", configHome)

	if got, want := slsInstallDir(), filepath.Join(dataHome, "SLSsteam"); got != want {
		t.Errorf("slsInstallDir() = %q, want %q", got, want)
	}
	if got, want := slsConfigDir(), filepath.Join(configHome, "SLSsteam"); got != want {
		t.Errorf("slsConfigDir() = %q, want %q", got, want)
	}

	t.Setenv("XDG_DATA_HOME", "relative/data")
	t.Setenv("XDG_CONFIG_HOME", "relative/config")
	if got, want := slsInstallDir(), filepath.Join(home, ".local/share/SLSsteam"); got != want {
		t.Errorf("slsInstallDir() with relative XDG = %q, want %q", got, want)
	}
	if got, want := slsConfigDir(), filepath.Join(home, ".config/SLSsteam"); got != want {
		t.Errorf("slsConfigDir() with relative XDG = %q, want %q", got, want)
	}
}

func TestFind7zBinaryFallback(t *testing.T) {
	original := sevenZipLookPath
	t.Cleanup(func() { sevenZipLookPath = original })

	tried := make([]string, 0, 3)
	sevenZipLookPath = func(name string) (string, error) {
		tried = append(tried, name)
		if name == "7za" {
			return "/mock/bin/7za", nil
		}
		return "", fmt.Errorf("%s not found", name)
	}
	bin, err := find7zBinary()
	if err != nil || bin != "/mock/bin/7za" {
		t.Fatalf("find7zBinary() = %q, %v", bin, err)
	}
	if got, want := strings.Join(tried, ","), "7z,7za"; got != want {
		t.Fatalf("looked up %q, want %q", got, want)
	}

	tried = nil
	sevenZipLookPath = func(name string) (string, error) {
		tried = append(tried, name)
		return "", fmt.Errorf("%s not found", name)
	}
	if _, err := find7zBinary(); err == nil || !strings.Contains(err.Error(), "7zz") {
		t.Fatalf("expected clear preflight error listing 7zz, got %v", err)
	}
	if got, want := strings.Join(tried, ","), "7z,7za,7zz"; got != want {
		t.Fatalf("looked up %q, want %q", got, want)
	}
}

func TestExtractArchiveUsesFallback7zBinary(t *testing.T) {
	original := sevenZipLookPath
	t.Cleanup(func() { sevenZipLookPath = original })

	tmpDir := t.TempDir()
	archivePath := filepath.Join(tmpDir, "archive.7z")
	if err := os.WriteFile(archivePath, []byte("7z\xbc\xaf\x27\x1c"), 0644); err != nil {
		t.Fatal(err)
	}

	logPath := filepath.Join(tmpDir, "calls.log")
	binPath := filepath.Join(tmpDir, "7za")
	script := "#!/bin/sh\nprintf '%s\\n' \"$0\" \"$@\" >> \"$STM_TEST_LOG\"\nif [ \"$1\" = \"l\" ]; then\n  printf '%s\\n' '----------' 'Path = ok.txt'\nfi\n"
	if err := os.WriteFile(binPath, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	sevenZipLookPath = func(name string) (string, error) {
		if name == "7za" {
			return binPath, nil
		}
		return "", fmt.Errorf("not found")
	}
	t.Setenv("STM_TEST_LOG", logPath)

	destDir := filepath.Join(tmpDir, "out")
	if err := ExtractArchive(archivePath, destDir); err != nil {
		t.Fatalf("ExtractArchive failed with 7za fallback: %v", err)
	}
	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	calls := string(log)
	for _, want := range []string{binPath + "\nl\n", binPath + "\nx\n", "-o" + destDir} {
		if !strings.Contains(calls, want) {
			t.Errorf("7za calls missing %q: %s", want, calls)
		}
	}
}

func TestExtractArchive7zPreflightWithoutBinary(t *testing.T) {
	original := sevenZipLookPath
	t.Cleanup(func() { sevenZipLookPath = original })
	sevenZipLookPath = func(string) (string, error) { return "", fmt.Errorf("not found") }

	tmpDir := t.TempDir()
	archivePath := filepath.Join(tmpDir, "archive.7z")
	if err := os.WriteFile(archivePath, []byte("7z\xbc\xaf\x27\x1c"), 0644); err != nil {
		t.Fatal(err)
	}
	destDir := filepath.Join(tmpDir, "out")
	err := ExtractArchive(archivePath, destDir)
	if err == nil || !strings.Contains(err.Error(), "tried 7z, 7za, 7zz") {
		t.Fatalf("expected preflight error listing all 7z binaries, got %v", err)
	}
	if _, err := os.Stat(destDir); !os.IsNotExist(err) {
		t.Errorf("destination should not be created before preflight, got %v", err)
	}
}

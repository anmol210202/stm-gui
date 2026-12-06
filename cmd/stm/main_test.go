package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"stm/internal/appstate"
	"stm/internal/cloud"
	"stm/internal/config"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/ui"
)

func captureOutput(f func()) string {
	r, w, _ := os.Pipe()
	oldStdout := os.Stdout
	os.Stdout = w

	f()

	_ = w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	return buf.String()
}

func commandListed(out, name string) bool {
	return strings.Contains(out, fmt.Sprintf("   %s%-12s", ui.Cyan, name))
}

func TestPrintHelp(t *testing.T) {
	out := captureOutput(printHelp)
	visibleCommands := []string{
		"tui",
		"game",
		"metadata",
		"system",
		"cloud",
		"config",
		"report",
		"logs",
		"completion",
		"version",
		"help",
	}
	for _, name := range visibleCommands {
		if !commandListed(out, name) {
			t.Errorf("printHelp output missing command: %s", name)
		}
	}

	for _, name := range []string{"status", "fix", "snapshot", "rollback", "launch-hook", "purge", "credits", "search", "add", "plan", "post", "remove", "list", "verify", "doctor", "install", "cheevo", "update", "launch"} {
		if commandListed(out, name) {
			t.Errorf("printHelp output still lists hidden command: %s", name)
		}
	}

	lower := strings.ToLower(out)
	for _, token := range []string{"proton", "lumen", "luatools", "cef", "slsteam-moon", "login", "channel", "bleeding"} {
		if strings.Contains(lower, token) {
			t.Errorf("printHelp output must not contain %s", token)
		}
	}
}

func TestPrintVersion(t *testing.T) {
	out := captureOutput(printVersion)
	if !strings.Contains(out, Version) {
		t.Errorf("printVersion output missing version %s", Version)
	}
	if !strings.Contains(out, "Curated Manifest") {
		t.Error("printVersion output missing manifest metadata")
	}
}

func TestRunVersionCommandCredits(t *testing.T) {
	out := captureOutput(func() { runVersionCommand([]string{"--credits"}) })
	if !strings.Contains(out, Version) {
		t.Errorf("version --credits output missing version %s", Version)
	}
	if !strings.Contains(out, "Upstream Authors & Community Credits") {
		t.Error("version --credits output missing credits")
	}
}

func TestMetadataStatusHint(t *testing.T) {
	if got := metadataStatusHint("unavailable: unauthorized (HTTP 401)", "", "", ""); !strings.Contains(got, "Replace it") {
		t.Fatalf("expected key replacement hint, got %q", got)
	}
	if got := metadataStatusHint("", "unavailable: status 429", "", ""); !strings.Contains(got, "rate-limited") {
		t.Fatalf("expected rate limit hint, got %q", got)
	}
	if got := metadataStatusHint("", "", "", "manifest access denied; an app token may be required"); !strings.Contains(got, "app token") {
		t.Fatalf("expected app token hint, got %q", got)
	}
}

func TestRunDoctorCommandStatus(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	out := captureOutput(func() { runDoctorCommand([]string{"--status"}) })
	if !strings.Contains(out, "Steam Tool Manager Status") {
		t.Errorf("doctor --status output missing status panel: %s", out)
	}
}

func TestReportLogsFlag(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	out := captureOutput(func() { runReportCommand([]string{"--logs", "3"}) })
	if !strings.Contains(out, "Recent AceSLS Logs (Last 3 Lines)") {
		t.Errorf("report --logs output missing log tail header: %s", out)
	}
	if strings.Contains(out, "Report saved successfully") {
		t.Error("report --logs should not generate a support bundle")
	}
}

func TestShowStatus(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	out := captureOutput(showStatus)
	if !strings.Contains(out, "Steam Tool Manager Status") {
		t.Error("showStatus missing title")
	}
	if !strings.Contains(out, "Status") {
		t.Error("showStatus missing Status line")
	}
	if strings.Contains(strings.ToLower(out), "cef") {
		t.Error("showStatus must not contain CEF wording")
	}
}

func TestCheevoSetKey(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("STEAM_API_KEY", "")

	if key := config.GetSteamAPIKey(); key != "" {
		t.Errorf("expected empty API key, got %q", key)
	}

	out := captureOutput(func() {
		runCheevoCommand([]string{"set-key", "0123456789abcdef0123456789abcdef"})
	})
	if !strings.Contains(out, "saved successfully") {
		t.Errorf("expected success message, got: %s", out)
	}

	if key := config.GetSteamAPIKey(); key != "0123456789abcdef0123456789abcdef" {
		t.Errorf("expected key to be saved, got %q", key)
	}
}

func TestReportAndCompletionCommands(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	reportFile := filepath.Join(tempHome, "test-rep.txt")
	out := captureOutput(func() {
		runReportCommand([]string{"--output", reportFile})
	})
	if !strings.Contains(out, "Report saved successfully") {
		t.Errorf("expected report saved message, got: %s", out)
	}
	if _, err := os.Stat(reportFile); err != nil {
		t.Errorf("expected report file at %s: %v", reportFile, err)
	}

	bashComp := captureOutput(func() {
		runCompletionCommand([]string{"bash"})
	})
	if !strings.Contains(bashComp, "_stm_completions()") {
		t.Errorf("expected bash completion function, got: %s", bashComp)
	}

	zshComp := captureOutput(func() {
		runCompletionCommand([]string{"zsh"})
	})
	if !strings.Contains(zshComp, "#compdef stm") {
		t.Errorf("expected zsh completion header, got: %s", zshComp)
	}

	fishComp := captureOutput(func() {
		runCompletionCommand([]string{"fish"})
	})
	if !strings.Contains(fishComp, "complete -c stm") {
		t.Errorf("expected fish completion command, got: %s", fishComp)
	}

	for name, script := range map[string]string{"bash": bashComp, "zsh": zshComp, "fish": fishComp} {
		lower := strings.ToLower(script)
		for _, token := range []string{"lumen", "luatools.lua", "cef", "slsteam-moon", "login"} {
			if strings.Contains(lower, token) {
				t.Errorf("%s completion must not contain %s", name, token)
			}
		}
	}
}

func TestConfigCommands(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("STEAM_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HUBCAP_API_KEY", "")
	t.Setenv("STEAM_API_KEY", "")

	out := captureOutput(func() {
		runConfigCommand([]string{"get"})
	})
	if !strings.Contains(out, "Hubcap API Key") {
		t.Fatalf("expected config get to display the Hubcap API key row, got:\n%s", out)
	}
	if strings.Contains(out, "Steam Web API Key") {
		t.Fatalf("config get should not display the optional Steam Web API key row, got:\n%s", out)
	}
	lower := strings.ToLower(out)
	for _, token := range []string{"luatools.lua", "lua_tools_auth", "cef", "lumen", "slsteam-moon", "stm login"} {
		if strings.Contains(lower, token) {
			t.Errorf("config output must not contain %s", token)
		}
	}

	outSet := captureOutput(func() {
		runConfigCommand([]string{"set", "hubcap_key", "hubcap_secret_12345"})
	})
	if !strings.Contains(outSet, "Hubcap API Key saved successfully") {
		t.Fatalf("expected hubcap key saved confirmation, got:\n%s", outSet)
	}
	if config.GetHubcapKey() != "hubcap_secret_12345" {
		t.Fatalf("expected hubcap key to be saved, got: %s", config.GetHubcapKey())
	}

	outSteam := captureOutput(func() {
		runConfigCommand([]string{"set", "steam_api_key", "steam_secret_12345"})
	})
	if !strings.Contains(outSteam, "Steam Web API Key saved successfully") {
		t.Fatalf("expected Steam API key saved confirmation, got:\n%s", outSteam)
	}
	if config.GetSteamAPIKey() != "steam_secret_12345" {
		t.Fatalf("expected Steam API key to be saved, got: %s", config.GetSteamAPIKey())
	}

	outUnset := captureOutput(func() {
		runConfigCommand([]string{"unset", "hubcap_key"})
	})
	if !strings.Contains(outUnset, "Hubcap API Key removed") {
		t.Fatalf("expected hubcap key removed confirmation, got:\n%s", outUnset)
	}
	if config.GetHubcapKey() != "" {
		t.Fatalf("expected hubcap key to be cleared, got: %s", config.GetHubcapKey())
	}

	outUnsetSteam := captureOutput(func() {
		runConfigCommand([]string{"unset", "steam_api_key"})
	})
	if !strings.Contains(outUnsetSteam, "Steam Web API Key removed") {
		t.Fatalf("expected Steam API key removed confirmation, got:\n%s", outUnsetSteam)
	}
	if config.GetSteamAPIKey() != "" {
		t.Fatalf("expected Steam API key to be cleared, got: %s", config.GetSteamAPIKey())
	}
}

func TestParseCloudSyncArgs(t *testing.T) {
	appIDs, account, syncAll, wantHelp, err := parseCloudSyncArgs([]string{"--account", "--all"})
	if err == nil {
		t.Error("--account must not consume --all as an account ID")
	}
	if wantHelp || syncAll || account != "" || len(appIDs) != 0 {
		t.Errorf("unexpected parse result: appIDs=%v account=%q syncAll=%v wantHelp=%v", appIDs, account, syncAll, wantHelp)
	}

	if _, _, _, _, err := parseCloudSyncArgs([]string{"--account="}); err == nil {
		t.Error("empty --account value must be rejected")
	}
	if _, _, _, _, err := parseCloudSyncArgs([]string{"not-an-appid"}); err == nil {
		t.Error("invalid AppID must be rejected")
	}
	if _, _, _, _, err := parseCloudSyncArgs([]string{"not-an-appid", "--help"}); err == nil {
		t.Error("--help must not mask an invalid AppID")
	}

	appIDs, account, syncAll, wantHelp, err = parseCloudSyncArgs([]string{"--help", "--all", "--account", "123", "42"})
	if err != nil {
		t.Fatalf("valid flags rejected: %v", err)
	}
	if !wantHelp || !syncAll || account != "123" || len(appIDs) != 1 || appIDs[0] != 42 {
		t.Errorf("unexpected parse result: appIDs=%v account=%q syncAll=%v wantHelp=%v", appIDs, account, syncAll, wantHelp)
	}

	appIDs, account, syncAll, wantHelp, err = parseCloudSyncArgs(nil)
	if err != nil || wantHelp || syncAll || account != "" || len(appIDs) != 0 {
		t.Errorf("bare sync must not default to sync-all: appIDs=%v account=%q syncAll=%v wantHelp=%v err=%v", appIDs, account, syncAll, wantHelp, err)
	}
}

func TestParseAppIDArg(t *testing.T) {
	if id, ok := parseAppIDArg([]string{"1091500"}); !ok || id != 1091500 {
		t.Fatalf("unexpected parse result: id=%d ok=%v", id, ok)
	}
	if _, ok := parseAppIDArg([]string{"nope"}); ok {
		t.Fatal("expected non-numeric app id to be rejected")
	}
	if _, ok := parseAppIDArg(nil); ok {
		t.Fatal("expected missing app id to be rejected")
	}
}

func TestInstallStateFromStatus(t *testing.T) {
	state, installed := installStateFromStatus(&handoff.NativeInstallStatus{
		Started:         true,
		Detail:          "downloading",
		BytesToDownload: 1024,
		SizeOnDisk:      512,
	}, nil)
	if installed || state.State != "downloading" || state.BytesToDownload != 1024 {
		t.Fatalf("unexpected download state: %+v", state)
	}

	state, installed = installStateFromStatus(&handoff.NativeInstallStatus{Complete: true, Detail: "installed"}, nil)
	if !installed || state.State != "installed" {
		t.Fatalf("unexpected completed state: %+v", state)
	}

	state, _ = installStateFromStatus(nil, io.EOF)
	if state.State != "failed" || !strings.Contains(state.Detail, "EOF") {
		t.Fatalf("unexpected failed state: %+v", state)
	}
}

func TestFormatAndTruncateText(t *testing.T) {
	if got := formatBytes(1536); got != "1.5 KB" {
		t.Fatalf("unexpected byte format: %q", got)
	}
	if got := truncateText("Cyberpunk 2077", 8); got != "Cyberpu…" {
		t.Fatalf("unexpected truncation: %q", got)
	}
}

func TestIsLuaImportPath(t *testing.T) {
	for _, path := range []string{"620.lua", "bundle.ZIP", "/tmp/620_123.lua"} {
		if !isLuaImportPath(path) {
			t.Fatalf("expected import path for %q", path)
		}
	}
	if isLuaImportPath("620") {
		t.Fatal("numeric AppID must not be treated as an import path")
	}
}

func TestPrepareLuaImportBuildVariantLocksPins(t *testing.T) {
	oldFetch := fetchAppDetails
	t.Cleanup(func() { fetchAppDetails = oldFetch })
	fetchAppDetails = func(appID int) (*metadata.GameInfo, error) {
		return &metadata.GameInfo{
			AppID:     appID,
			Name:      "Portal 2",
			DLCAppIDs: []int{1001},
			DLCNames:  map[int]string{1001: "Store DLC"},
		}, nil
	}

	key := strings.Repeat("a", 64)
	path := filepath.Join(t.TempDir(), "620_12345.lua")
	content := `addappid(620, 1, "` + key + `")
addappid(621, 1, "` + key + `")
addappid(999)
setManifestid(621, "111")
`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	prepared, err := prepareLuaImport(path, false, 0, "Portal 2", -1)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.appID != 620 || prepared.appName != "Portal 2" {
		t.Fatalf("unexpected prepared app: %+v", prepared)
	}
	if !prepared.opts.PreservePins || prepared.opts.PinnedManifests[621] != "111" {
		t.Fatalf("build variant must lock active pins: %+v", prepared.opts)
	}
	if len(prepared.dlcs) != 2 || prepared.dlcs[0] != 999 || prepared.dlcs[1] != 1001 {
		t.Fatalf("expected Lua and Store DLCs to be merged, got %v", prepared.dlcs)
	}
	if prepared.dlcNames[1001] != "Store DLC" || prepared.opts.DLCDetails[1001] != "Store DLC" {
		t.Fatalf("expected Store DLC names to be preserved: %+v", prepared)
	}
	if !strings.Contains(prepared.note, "build 12345") || !strings.Contains(prepared.note, "lock on") {
		t.Fatalf("unexpected import note %q", prepared.note)
	}

	unlocked, err := prepareLuaImport(path, false, 0, "Portal 2", 0)
	if err != nil {
		t.Fatal(err)
	}
	if unlocked.opts.PreservePins || len(unlocked.opts.PinnedManifests) != 0 {
		t.Fatalf("--no-lock must ignore active pins: %+v", unlocked.opts)
	}
	if !strings.Contains(unlocked.note, "lock off") {
		t.Fatalf("unexpected unlocked note %q", unlocked.note)
	}
}

func TestPrepareLuaImportUsesLuaDLCNames(t *testing.T) {
	oldFetch := fetchAppDetails
	t.Cleanup(func() { fetchAppDetails = oldFetch })
	fetchAppDetails = func(appID int) (*metadata.GameInfo, error) {
		return &metadata.GameInfo{
			AppID:     appID,
			Name:      "Lies of P",
			DLCAppIDs: []int{2325280, 2325281},
			DLCNames:  map[int]string{2325280: "App 2325280", 2325281: "App 2325281"},
		}, nil
	}

	key := strings.Repeat("a", 64)
	path := filepath.Join(t.TempDir(), "1627720.lua")
	content := `addappid(1627720, 1, "` + key + `")
addappid(2325280) -- Lies of P : Pre-Order Bonus
-- Lies of P: Prince of Krat Cosmetics Pack (AppID: 2325281)
addappid(2325281)
`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	prepared, err := prepareLuaImport(path, false, 0, "", -1)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]string{
		2325280: "Lies of P : Pre-Order Bonus",
		2325281: "Lies of P: Prince of Krat Cosmetics Pack",
	}
	for id, name := range want {
		if prepared.dlcNames[id] != name || prepared.opts.DLCDetails[id] != name {
			t.Fatalf("DLC %d names = %q/%q, want %q", id, prepared.dlcNames[id], prepared.opts.DLCDetails[id], name)
		}
	}
}

func TestLookupAppMetadataFallsBackWhenStoreHasNoDLCs(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))

	cfgPath, err := handoff.ResolveConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig("")
	mgr.EnsureStandardSchema()
	mgr.SetDLCData(620, map[int]string{621: "Cached DLC"})
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := appstate.Upsert(appstate.Record{
		AppID: 620,
		Achievements: appstate.AchievementState{
			CheckedAppIDs: []int{620, 622},
		},
	}); err != nil {
		t.Fatal(err)
	}

	oldFetch := fetchAppDetails
	t.Cleanup(func() { fetchAppDetails = oldFetch })
	fetchAppDetails = func(appID int) (*metadata.GameInfo, error) {
		return &metadata.GameInfo{AppID: appID, Name: "Store Name"}, nil
	}

	name, ids, names := lookupAppMetadata(620)
	if name != "Store Name" {
		t.Fatalf("expected Store name, got %q", name)
	}
	if len(ids) != 2 || ids[0] != 621 || ids[1] != 622 {
		t.Fatalf("expected cached DLC IDs, got %v", ids)
	}
	if names[621] != "Cached DLC" || names[622] != "App 622" {
		t.Fatalf("unexpected DLC names: %+v", names)
	}
}

func TestParseCloudViewArgs(t *testing.T) {
	opts, err := parseCloudViewArgs([]string{"--wait", "--timeout", "90s"})
	if err != nil || !opts.wait || opts.timeout != 90*time.Second {
		t.Fatalf("unexpected options: %+v err=%v", opts, err)
	}
	opts, err = parseCloudViewArgs([]string{"--no-scan"})
	if err != nil || !opts.noScan {
		t.Fatalf("unexpected options: %+v err=%v", opts, err)
	}
	if _, err := parseCloudViewArgs([]string{"--timeout"}); err == nil {
		t.Fatal("expected missing timeout error")
	}
	if _, err := parseCloudViewArgs([]string{"--unknown"}); err == nil {
		t.Fatal("expected unknown option error")
	}
}

func TestCloudScanIsStale(t *testing.T) {
	if !cloudScanIsStale(nil) {
		t.Fatal("nil status should be stale")
	}
	if cloudScanIsStale(&cloud.CloudStatus{ScannedAt: time.Now().Format(time.RFC3339)}) {
		t.Fatal("recent scan should not be stale")
	}
	if !cloudScanIsStale(&cloud.CloudStatus{ScannedAt: time.Now().Add(-11 * time.Minute).Format(time.RFC3339)}) {
		t.Fatal("old scan should be stale")
	}
}

func TestPrepareLuaImportHubcapZipSeedsManifests(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, ".local/share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, ".local/state"))
	t.Setenv("STEAM_DIR", filepath.Join(tmp, "steam"))

	origDetails := fetchAppDetails
	fetchAppDetails = func(int) (*metadata.GameInfo, error) {
		return nil, fmt.Errorf("offline")
	}
	t.Cleanup(func() { fetchAppDetails = origDetails })

	keyA := strings.Repeat("a", 64)
	keyB := strings.Repeat("b", 64)
	keyC := strings.Repeat("c", 64)
	lua := `-- 2050650's Lua and Manifest Created by Hubcap Manifest
-- Build: 22377325 (public branch)
-- Blacklisted Depots: 1
--   Depot 2050652: Blacklisted
-- MAIN APP DEPOTS
addappid(2050650, 1, "` + keyA + `")
addappid(2050651, 1, "` + keyB + `")
setManifestid(2050651, "293145186259371865", 61570727500)
-- DLCS WITH DEDICATED DEPOTS
-- Test DLC (AppID: 2109300)
addappid(2109300)
addappid(2109300, 1, "` + keyC + `")
setManifestid(2109300, "5618180671040197314", 10657209584)
`
	zipPath := filepath.Join(tmp, "hubcap.zip")
	file, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, content := range map[string]string{
		"2050650.lua":                          lua,
		"2050651_293145186259371865.manifest":  "base-manifest",
		"2109300_5618180671040197314.manifest": "dlc-manifest",
		"999_111.manifest":                     "unmatched-manifest",
	} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	prepared, err := prepareLuaImport(zipPath, false, 0, "Hubcap Game", -1)
	if err != nil {
		t.Fatalf("prepareLuaImport failed: %v", err)
	}
	if prepared.appID != 2050650 || prepared.appName != "Hubcap Game" {
		t.Fatalf("unexpected prepared app: %d %q", prepared.appID, prepared.appName)
	}
	if len(prepared.dlcs) != 1 || prepared.dlcs[0] != 2109300 {
		t.Fatalf("unexpected DLCs: %v", prepared.dlcs)
	}
	if !prepared.opts.PreservePins {
		t.Fatal("expected Hubcap build comment to enable locking")
	}
	if len(prepared.opts.PinnedManifests) != 2 {
		t.Fatalf("unexpected pinned manifests: %+v", prepared.opts.PinnedManifests)
	}
	if len(prepared.opts.LocalManifestFiles) != 2 {
		t.Fatalf("expected two matching manifests, got %+v", prepared.opts.LocalManifestFiles)
	}
	if len(prepared.opts.BlacklistedDepots) != 1 || prepared.opts.BlacklistedDepots[0] != 2050652 {
		t.Fatalf("unexpected blacklisted depots: %v", prepared.opts.BlacklistedDepots)
	}
	if string(prepared.opts.LocalManifestFiles[2050651]) != "base-manifest" {
		t.Fatalf("missing base manifest: %+v", prepared.opts.LocalManifestFiles)
	}
	if string(prepared.opts.LocalManifestFiles[2109300]) != "dlc-manifest" {
		t.Fatalf("missing DLC manifest: %+v", prepared.opts.LocalManifestFiles)
	}
	if _, ok := prepared.opts.LocalManifestFiles[999]; ok {
		t.Fatal("unmatched manifest should not be imported")
	}
}

func TestWarnLargeBaseDepots(t *testing.T) {
	large := int64(20 << 30)
	out := captureOutput(func() {
		warnLargeBaseDepots(123, []metadata.AppDepot{
			{ID: 111, Role: "base", Size: large},
			{ID: 112, Role: "base", Size: large},
		}, nil)
	})
	for _, want := range []string{"Multiple large base depots", "depot 111", "depot 112", "stm tui"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in warning output: %s", want, out)
		}
	}

	out = captureOutput(func() {
		warnLargeBaseDepots(123, []metadata.AppDepot{
			{ID: 111, Role: "base", Size: large},
			{ID: 112, Role: "base", Size: large, Blacklisted: true},
		}, nil)
	})
	if strings.Contains(out, "Multiple large base depots") {
		t.Fatalf("blacklisted depot should not trigger the warning: %s", out)
	}

	out = captureOutput(func() {
		warnLargeBaseDepots(123, []metadata.AppDepot{
			{ID: 111, Role: "base", Size: large},
			{ID: 112, Role: "base", Size: large},
		}, map[int]bool{111: true, 112: false})
	})
	if strings.Contains(out, "Multiple large base depots") {
		t.Fatalf("unselected depot should not trigger the warning: %s", out)
	}

	out = captureOutput(func() {
		warnLargeBaseDepots(123, []metadata.AppDepot{
			{ID: 111, Role: "base", Size: large},
			{ID: 112, Role: "base", Size: large, OSList: []string{"android"}},
		}, nil)
	})
	if strings.Contains(out, "Multiple large base depots") {
		t.Fatalf("incompatible OS depot should not trigger the warning: %s", out)
	}

	out = captureOutput(func() {
		warnLargeBaseDepots(123, []metadata.AppDepot{
			{ID: 111, Role: "base", Size: large, OSList: []string{"linux"}},
			{ID: 112, Role: "base", Size: large, OSList: []string{"windows"}},
		}, nil)
	})
	if strings.Contains(out, "Multiple large base depots") {
		t.Fatalf("native base depot should take precedence over Proton variant: %s", out)
	}
}

func TestCloudPublishUsage(t *testing.T) {
	out := captureOutput(func() { runCloudPublishCommand([]string{"help"}) })
	if !strings.Contains(out, "Usage: stm cloud publish") {
		t.Fatalf("missing publish usage: %s", out)
	}
}

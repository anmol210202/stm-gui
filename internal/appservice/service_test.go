package appservice

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"stm/internal/appstate"
	"stm/internal/config"
	"stm/internal/progress"
	"stm/internal/slsapi"
)

func setupIsolatedEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local/state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("TMPDIR", filepath.Join(home, "tmp"))
	t.Setenv("STEAM_DIR", filepath.Join(home, ".local/share/Steam"))
	t.Setenv("STEAM_API_KEY", "")
	t.Setenv("HUBCAP_API_KEY", "")
	t.Setenv("RYUU_AUTH_KEY", "")
	t.Setenv("STM_RYUU_AUTH_KEY", "")
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("STM_METADATA_PRIORITY", "")
	t.Setenv("STM_HUBCAP_BUDGET_MODE", "")
	if err := os.MkdirAll(filepath.Join(home, "tmp"), 0755); err != nil {
		t.Fatal(err)
	}
	slsapi.SetCustomPipePath(filepath.Join(home, "missing.api"))
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })
	return home
}

func TestConfigSnapshotAndMutation(t *testing.T) {
	setupIsolatedEnv(t)
	svc := New("4.0.3")

	if err := svc.SetConfigValue("hubcap_key", "hubcap_secret_123456"); err != nil {
		t.Fatalf("SetConfigValue hubcap_key: %v", err)
	}
	if err := svc.SetConfigValue("metadata_priority", "ryuu"); err != nil {
		t.Fatalf("SetConfigValue metadata_priority: %v", err)
	}
	if err := svc.SetConfigValue("hubcap_budget_mode", "server"); err != nil {
		t.Fatalf("SetConfigValue hubcap_budget_mode: %v", err)
	}
	if err := svc.SetConfigValue("unknown_key", "val"); err == nil {
		t.Fatal("expected error for unknown configuration key")
	}

	snap := svc.GetConfigSnapshot()
	if !snap.HubcapConfigured || snap.HubcapKeyMasked != "hubc...3456" {
		t.Fatalf("unexpected Hubcap masked snapshot: %+v", snap)
	}
	if snap.MetadataPriority != config.MetadataPriorityRyuu {
		t.Fatalf("expected priority ryuu, got %q", snap.MetadataPriority)
	}
	if snap.HubcapBudgetMode != config.HubcapBudgetServer {
		t.Fatalf("expected budget mode server, got %q", snap.HubcapBudgetMode)
	}

	if err := svc.UnsetConfigValue("hubcap_key"); err != nil {
		t.Fatalf("UnsetConfigValue: %v", err)
	}
	snap = svc.GetConfigSnapshot()
	if snap.HubcapConfigured {
		t.Fatal("expected hubcap_key to be cleared")
	}
}

func TestPreviewLuaImportStaticLocking(t *testing.T) {
	setupIsolatedEnv(t)
	svc := New("4.0.3")

	luaDir := t.TempDir()
	luaPath := filepath.Join(luaDir, "620_999888.lua")
	content := strings.Join([]string{
		"-- Build: 999888",
		`addappid(620)`,
		`addappid(621, 1, "` + strings.Repeat("a", 64) + `")`,
		`setManifestid(621, "111222333444555666", 1024)`,
		`addtoken(620, "tok_abc123")`,
	}, "\n")
	if err := os.WriteFile(luaPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	preview, err := svc.PreviewLuaImport(luaPath, 0, -1)
	if err != nil {
		t.Fatalf("PreviewLuaImport failed: %v", err)
	}
	if preview.AppID != 620 || preview.BuildID != "999888" {
		t.Fatalf("unexpected preview identity: %+v", preview)
	}
	if !preview.AutoLock || !preview.EffectiveLock {
		t.Fatalf("expected auto-lock to enable lock, got %+v", preview)
	}
	if preview.ActivePinCount != 1 || preview.DepotKeyCount != 1 || preview.AppTokenCount != 1 {
		t.Fatalf("unexpected preview counts: %+v", preview)
	}

	unlocked, err := svc.PreviewLuaImport(luaPath, 0, 0)
	if err != nil {
		t.Fatalf("PreviewLuaImport --no-lock failed: %v", err)
	}
	if unlocked.EffectiveLock {
		t.Fatal("expected lockOverride=0 to disable EffectiveLock")
	}
}

func TestListLibraryVerifyAndRemoveGame(t *testing.T) {
	home := setupIsolatedEnv(t)
	svc := New("4.0.3")

	cfgPath := filepath.Join(home, ".config/SLSsteam/config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("API: yes\nPlugins: yes\nAdditionalApps:\n  - 620\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := appstate.Upsert(appstate.Record{AppID: 620, Name: "Portal 2"}); err != nil {
		t.Fatal(err)
	}

	list, err := svc.ListLibrary()
	if err != nil {
		t.Fatalf("ListLibrary failed: %v", err)
	}
	if len(list) != 1 || list[0].AppID != 620 || list[0].Name != "Portal 2" {
		t.Fatalf("unexpected library list: %+v", list)
	}

	verifyRes, err := svc.VerifyGame(620)
	if err != nil {
		t.Fatalf("VerifyGame failed: %v", err)
	}
	if verifyRes.Passed {
		t.Fatal("expected VerifyGame to fail closed in incomplete test env")
	}

	if err := svc.RemoveGame(620); err != nil {
		t.Fatalf("RemoveGame failed: %v", err)
	}
	listAfter, err := svc.ListLibrary()
	if err != nil {
		t.Fatalf("ListLibrary after remove failed: %v", err)
	}
	if len(listAfter) != 0 {
		t.Fatalf("expected empty library after remove, got %+v", listAfter)
	}
}

func TestAddGameStrictPreflightBlocksStaging(t *testing.T) {
	setupIsolatedEnv(t)
	svc := New("4.0.3")

	var events []progress.Event
	res, err := svc.AddGame(AddGameRequest{
		AppID:  620,
		Strict: true,
	}, progress.SinkFunc(func(ev progress.Event) {
		events = append(events, ev)
	}))
	if err == nil {
		t.Fatal("expected strict AddGame to fail when preflight has warnings/blockers")
	}
	if len(res.Preflight.Checks) == 0 {
		t.Fatal("expected preflight checks to be populated")
	}
	if res.Handoff != nil {
		t.Fatal("expected no handoff staging when strict check fails")
	}
}

func TestSystemOverviewDiagnoseReportAndCredits(t *testing.T) {
	home := setupIsolatedEnv(t)
	svc := New("4.0.3")

	logPath := filepath.Join(home, ".SLSsteam.log")
	secret := "0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(logPath, []byte("token="+secret+" user=test@example.com [U:1:123456]\n"), 0644); err != nil {
		t.Fatal(err)
	}

	overview := svc.GetSystemOverview()
	if overview.Version != "4.0.3" || overview.ActiveArch != "unmanaged" {
		t.Fatalf("unexpected overview: %+v", overview)
	}

	rep := svc.DiagnoseSystem()
	if len(rep.Checks) == 0 || rep.Healthy {
		t.Fatalf("expected non-healthy diagnostic report in empty env, got %+v", rep)
	}

	bundle := svc.GetSupportBundle(20)
	if strings.Contains(bundle.LogTail, secret) || strings.Contains(bundle.LogTail, "test@example.com") || strings.Contains(bundle.LogTail, "123456") {
		t.Fatalf("expected sanitized log tail, got: %s", bundle.LogTail)
	}
	if !strings.Contains(bundle.Report, "[REDACTED_32HEX]") {
		t.Fatalf("expected redacted token marker in support report")
	}

	cred := svc.GetCredits()
	if len(cred.Upstream) == 0 || len(cred.Testers) == 0 {
		t.Fatalf("expected populated credits, got %+v", cred)
	}
}

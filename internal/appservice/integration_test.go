package appservice

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"stm/internal/appstate"
	"stm/internal/install"
	"stm/internal/progress"
	"stm/internal/slsapi"
)

func createTestZipBundle(t *testing.T, zipPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAddGameLuaZipBundleEndToEnd(t *testing.T) {
	home := setupIsolatedEnv(t)
	svc := New("4.0.3")

	steamDir := filepath.Join(home, ".local/share/Steam")
	if err := os.MkdirAll(filepath.Join(steamDir, "depotcache"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(steamDir, "steamapps"), 0755); err != nil {
		t.Fatal(err)
	}

	pipePath := filepath.Join(home, "SLSsteam.API")
	if err := os.WriteFile(pipePath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	slsapi.SetCustomPipePath(pipePath)

	zipPath := filepath.Join(t.TempDir(), "620_bundle.zip")
	depotKey := strings.Repeat("b", 64)
	luaText := strings.Join([]string{
		"-- Build: 777888",
		"-- Depot 622: Blacklisted",
		"addappid(620)",
		`addappid(621, 1, "` + depotKey + `")`,
		`setManifestid(621, "111222333444555666", 2048)`,
		`addtoken(620, "tok_zip_test")`,
	}, "\n")
	createTestZipBundle(t, zipPath, map[string]string{
		"620_777888.lua":                luaText,
		"621_111222333444555666.manifest": "manifest-payload-bytes",
	})

	var events []progress.Event
	res, err := svc.AddGame(AddGameRequest{
		ImportSource: zipPath,
		OverrideName: "Portal 2 Zip",
		LockOverride: -1,
		LibraryOnly:  true,
	}, progress.SinkFunc(func(ev progress.Event) {
		events = append(events, ev)
	}))
	if err != nil {
		t.Fatalf("AddGame failed: %v", err)
	}
	if res.AppID != 620 || res.AppName != "Portal 2 Zip" {
		t.Fatalf("unexpected AddGame identity: %+v", res)
	}
	if res.Handoff == nil || !res.Handoff.ConfigSaved {
		t.Fatalf("expected ConfigSaved=true, got %+v", res.Handoff)
	}
	if res.Handoff.ManifestsSeeded == 0 {
		t.Fatalf("expected manifest file to be seeded, got %+v", res.Handoff)
	}
	if len(events) == 0 {
		t.Fatal("expected progress events from AddGame")
	}

	cfgPath := filepath.Join(home, ".config/SLSsteam/config.yaml")
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.yaml: %v", err)
	}
	mgr := install.ParseSLSConfig(string(rawCfg))
	if got, ok := mgr.GetMapEntry("DecryptionKeys", "621"); !ok || got != depotKey {
		t.Fatalf("expected DecryptionKeys[621]=%s, got %q (ok=%t)", depotKey, got, ok)
	}
	if got, ok := mgr.GetMapEntry("ManifestIds", "621"); !ok || got != "111222333444555666" {
		t.Fatalf("expected ManifestIds[621]=111222333444555666, got %q (ok=%t)", got, ok)
	}
	if !slices.Contains(mgr.GetAppIDs("DepotBlacklist"), 622) {
		t.Fatalf("expected DepotBlacklist to contain 622, config:\n%s", string(rawCfg))
	}
	if !slices.Contains(mgr.GetAppIDs("AdditionalApps"), 620) {
		t.Fatalf("expected AdditionalApps to contain 620")
	}

	seededManifest := filepath.Join(steamDir, "depotcache/621_111222333444555666.manifest")
	if data, err := os.ReadFile(seededManifest); err != nil || string(data) != "manifest-payload-bytes" {
		t.Fatalf("expected seeded manifest at %s, err=%v data=%q", seededManifest, err, string(data))
	}

	unlocked, err := appstate.UnlockedApps()
	if err != nil || len(unlocked) == 0 || unlocked[0] != 620 {
		t.Fatalf("expected 620 in unlocked_apps.json, got %v err=%v", unlocked, err)
	}
}

func TestCloudPruneAndSyncWithMockCLI(t *testing.T) {
	home := setupIsolatedEnv(t)
	svc := New("4.0.3")

	// Verify child execution strips inherited Steam preloads.
	t.Setenv("LD_PRELOAD", "/tmp/fake_cloud_redirect.so")
	t.Setenv("LD_AUDIT", "/tmp/fake_SLSsteam.so")

	crInstall := filepath.Join(home, ".local/share/CloudRedirect")
	if err := os.MkdirAll(crInstall, 0755); err != nil {
		t.Fatal(err)
	}
	cliPath := filepath.Join(crInstall, "cloud_redirect_cli")
	cliScript := `#!/bin/sh
if [ -n "$LD_PRELOAD" ] || [ -n "$LD_AUDIT" ]; then
  echo '{"error":"inherited preload"}'
  exit 1
fi
case "$1" in
  auth-status)
    echo '{"authenticated":true,"token_path":"token"}'
    ;;
  scan-all)
    echo '{"success":true,"apps":[{"account_id":"12345","app_id":"620"}]}'
    ;;
  list-remote-app-ids)
    echo '{"success":true,"app_ids":["620","730","570"]}'
    ;;
  list-remote-app-files)
    if [ "$4" = "730" ]; then
      echo '{"success":true,"complete":true,"files":[{"path":"state.cloudredirect"}]}'
    else
      echo '{"success":true,"complete":true,"files":[{"path":"state.cloudredirect"},{"path":"save.dat"}]}'
    fi
    ;;
  delete-remote-app)
    echo '{"success":true}'
    ;;
  sync-remote-app)
    echo '{"success":true,"had_newer":true,"local_file_count":2}'
    ;;
  publish-full-manifest)
    echo '{"success":true,"manifest_published":true,"cn_published":true,"drained":true}'
    ;;
  *)
    echo '{"success":true}'
    ;;
esac
`
	if err := os.WriteFile(cliPath, []byte(cliScript), 0755); err != nil {
		t.Fatal(err)
	}

	crCfgDir := filepath.Join(home, ".config/CloudRedirect")
	if err := os.MkdirAll(crCfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Use onedrive provider so DeleteRemoteApp goes through the mock CLI rather than live Drive REST.
	if err := os.WriteFile(filepath.Join(crCfgDir, "config.json"), []byte(`{"provider":"local","remote_provider":"onedrive"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(crCfgDir, "tokens_onedrive.json"), []byte(`{"refresh_token":"tok"}`), 0600); err != nil {
		t.Fatal(err)
	}

	slsCfg := filepath.Join(home, ".config/SLSsteam/config.yaml")
	if err := os.MkdirAll(filepath.Dir(slsCfg), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(slsCfg, []byte("API: yes\nAdditionalApps:\n  - 620\n"), 0644); err != nil {
		t.Fatal(err)
	}

	ov, err := svc.GetCloudOverview(true, 0)
	if err != nil {
		t.Fatalf("GetCloudOverview failed: %v", err)
	}
	if !ov.Status.Authenticated || len(ov.Status.Apps) != 1 || ov.Status.Apps[0].AppID != 620 {
		t.Fatalf("unexpected CloudOverview: %+v", ov.Status)
	}

	dryRep, err := svc.PruneCloudFolders("12345", true, false)
	if err != nil {
		t.Fatalf("PruneCloudFolders dry-run failed: %v", err)
	}
	if dryRep.PrunedCount != 1 || dryRep.KeptWithData != 1 {
		t.Fatalf("unexpected dry-run prune counts: %+v", dryRep)
	}

	liveRep, err := svc.PruneCloudFolders("12345", false, false)
	if err != nil {
		t.Fatalf("PruneCloudFolders live failed: %v", err)
	}
	if liveRep.PrunedCount != 1 || liveRep.KeptWithData != 1 || liveRep.FailedCount != 0 {
		t.Fatalf("unexpected live prune counts: %+v", liveRep)
	}

	if _, err := svc.SyncCloudApps([]int{999}, false, "12345", false); err == nil {
		t.Fatal("expected unmanaged AppID sync without force=true to fail")
	}
	syncRes, err := svc.SyncCloudApps([]int{620}, false, "12345", false)
	if err != nil || len(syncRes) != 1 || !syncRes[0].Success {
		t.Fatalf("expected SyncCloudApps success, got %+v err=%v", syncRes, err)
	}

	pubRes, err := svc.PublishCloudApps([]int{620}, "12345")
	if err != nil || len(pubRes) != 1 || !pubRes[0].Success || !pubRes[0].CNPublished || !pubRes[0].Drained {
		t.Fatalf("expected PublishCloudApps success, got %+v err=%v", pubRes, err)
	}
}

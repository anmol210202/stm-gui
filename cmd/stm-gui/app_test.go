package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"stm/internal/appservice"
	"stm/internal/progress"
	"stm/internal/slsapi"
)

func TestSafeErrRedactsConfiguredSecrets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local/state"))
	t.Setenv("HUBCAP_API_KEY", "hubcap_super_secret_key_999")

	err := safeErr(errors.New("request failed with key hubcap_super_secret_key_999"))
	if err == nil {
		t.Fatal("expected non-nil error")
	}
	if strings.Contains(err.Error(), "hubcap_super_secret_key_999") {
		t.Fatalf("expected secret to be redacted, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "<redacted>") {
		t.Fatalf("expected <redacted> marker, got %q", err.Error())
	}
}

func TestOpenExternalURLRejectsNonHTTP(t *testing.T) {
	app := NewApp()
	if err := app.OpenExternalURL("file:///etc/passwd"); err == nil {
		t.Fatal("expected file:// URL to be rejected")
	}
	if err := app.OpenExternalURL("javascript:alert(1)"); err == nil {
		t.Fatal("expected javascript: URL to be rejected")
	}
	if err := app.OpenExternalURL("https://steamdb.info/app/620/"); err != nil {
		t.Fatalf("expected valid https URL to succeed without ctx, got %v", err)
	}
}

func TestSanitizeProcessEnvUnsetsHooks(t *testing.T) {
	t.Setenv("LD_PRELOAD", "/tmp/cloud_redirect.so")
	t.Setenv("LD_AUDIT", "/tmp/SLSsteam.so")

	sanitizeProcessEnv()

	if val := os.Getenv("LD_PRELOAD"); val != "" {
		t.Fatalf("expected LD_PRELOAD cleared, got %q", val)
	}
	if val := os.Getenv("LD_AUDIT"); val != "" {
		t.Fatalf("expected LD_AUDIT cleared, got %q", val)
	}
}

func TestAppBindingsRoundTripContract(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local/state"))
	t.Setenv("TMPDIR", filepath.Join(home, "tmp"))
	t.Setenv("STEAM_DIR", filepath.Join(home, ".local/share/Steam"))
	t.Setenv("HUBCAP_API_KEY", "")
	t.Setenv("RYUU_AUTH_KEY", "")
	t.Setenv("STM_RYUU_AUTH_KEY", "")
	t.Setenv("STEAM_API_KEY", "")
	_ = os.MkdirAll(filepath.Join(home, "tmp"), 0755)

	slsapi.SetCustomPipePath(filepath.Join(home, "missing.api"))
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })

	app := NewApp()
	if err := app.SetConfigValue("hubcap_key", "hc_key_abcdef123456"); err != nil {
		t.Fatalf("SetConfigValue failed: %v", err)
	}
	snap := app.GetConfigSnapshot()
	if !snap.HubcapConfigured || snap.HubcapKeyMasked != "hc_k...3456" {
		t.Fatalf("unexpected config snapshot: %+v", snap)
	}

	luaPath := filepath.Join(home, "620_555.lua")
	if err := os.WriteFile(luaPath, []byte("-- Build: 555\naddappid(620)\n"), 0644); err != nil {
		t.Fatal(err)
	}
	prev, err := app.PreviewLuaImport(luaPath, 0, -1)
	if err != nil || prev.AppID != 620 || !prev.EffectiveLock {
		t.Fatalf("PreviewLuaImport unexpected: %+v err=%v", prev, err)
	}

	addRes, err := app.AddGame(appservice.AddGameRequest{
		ImportSource: luaPath,
		OverrideName: "Portal 2",
		LockOverride: -1,
		LibraryOnly:  true,
	})
	if err != nil || addRes.AppID != 620 {
		t.Fatalf("AddGame failed: %+v err=%v", addRes, err)
	}

	lib, err := app.ListLibrary()
	if err != nil || len(lib) != 1 || lib[0].AppID != 620 {
		t.Fatalf("ListLibrary unexpected: %+v err=%v", lib, err)
	}

	meta := app.GetMetadataOverview()
	if len(meta.Providers) != 3 {
		t.Fatalf("expected 3 metadata providers, got %+v", meta.Providers)
	}

	sys := app.GetSystemOverview()
	if sys.Version != Version {
		t.Fatalf("expected version %s, got %s", Version, sys.Version)
	}

	rep := app.DiagnoseSystem()
	if len(rep.Checks) == 0 || rep.Healthy {
		t.Fatalf("expected non-healthy diagnostic report in empty env, got %+v", rep)
	}

	sink := app.progressSink("test")
	progress.Info(sink, "ok")
	app.CancelCloudOAuth()
	app.CancelLuaToolsOAuth()
}

func TestWindowStateClampsOutOfBounds(t *testing.T) {
	home := t.TempDir()
	stateHome := filepath.Join(home, ".local/state")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", stateHome)

	p := windowStatePath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"width":100,"height":99999,"maximised":true}`), 0644); err != nil {
		t.Fatal(err)
	}
	st := loadWindowState()
	if st.Width != defaultWindowWidth || st.Height != defaultWindowHeight || !st.Maximised {
		t.Fatalf("expected out-of-bounds dimensions reset to defaults, got %+v", st)
	}
}

func TestFirstExistingImportArgAndHostEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	luaFile := filepath.Join(home, "620.lua")
	if err := os.WriteFile(luaFile, []byte("addappid(620)\n"), 0644); err != nil {
		t.Fatal(err)
	}
	got := firstExistingImportArg([]string{"--flag", "/nonexistent/file.lua", luaFile})
	if got != luaFile {
		t.Fatalf("firstExistingImportArg() = %q, want %q", got, luaFile)
	}

	app := NewApp()
	if err := app.OpenLocalFolder("relative/path"); err == nil {
		t.Fatal("expected relative path to be rejected by OpenLocalFolder")
	}
	env := app.GetHostEnvironment()
	if env.ConfigDir == "" || env.DataDir == "" {
		t.Fatalf("expected non-empty HostEnvironment dirs, got %+v", env)
	}
}

func TestCheckGUIUpdateUsesGitHubCommit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sha":"abcdef1234567890","commit":{"message":"Add new polish\nextra details"}}`))
	}))
	defer srv.Close()

	oldURL := guiCommitAPIURL
	oldCommit := BuildCommit
	t.Cleanup(func() {
		guiCommitAPIURL = oldURL
		BuildCommit = oldCommit
	})
	guiCommitAPIURL = srv.URL

	BuildCommit = "1111111"
	res, err := checkGUIUpdate(context.Background())
	if err != nil {
		t.Fatalf("checkGUIUpdate mismatch err: %v", err)
	}
	if !res.UpdateAvailable || res.LatestVersion != "abcdef1" || res.CommitMessage != "Add new polish" {
		t.Fatalf("expected update available, got %+v", res)
	}

	BuildCommit = "abcdef1"
	res2, err := checkGUIUpdate(context.Background())
	if err != nil {
		t.Fatalf("checkGUIUpdate match err: %v", err)
	}
	if res2.UpdateAvailable {
		t.Fatalf("expected no update when commit matches, got %+v", res2)
	}
}

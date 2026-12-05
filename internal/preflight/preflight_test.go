package preflight

import (
	"os"
	"path/filepath"
	"testing"
)

func setupPreflightEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local/state"))
	t.Setenv("HUBCAP_API_KEY", "")
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("RYUU_AUTH_KEY", "")
	t.Setenv("STM_RYUU_AUTH_KEY", "")
	t.Setenv("STM_METADATA_PRIORITY", "")
}

func findCheck(report Report, id string) *Check {
	for i := range report.Checks {
		if report.Checks[i].ID == id {
			return &report.Checks[i]
		}
	}
	return nil
}

func TestNoMetadataProvidersWarnsForLibraryUnlock(t *testing.T) {
	setupPreflightEnv(t)

	report := Evaluate(Options{AppID: 620})
	check := findCheck(report, "metadata.providers")
	if check == nil {
		t.Fatal("expected metadata provider check")
	}
	if check.Severity != Warning {
		t.Fatalf("expected warning, got %s", check.Severity)
	}
	if len(check.Actions) < 2 {
		t.Fatalf("expected setup actions, got %+v", check.Actions)
	}
}

func TestNoMetadataProvidersBlocksNativeInstall(t *testing.T) {
	setupPreflightEnv(t)

	report := Evaluate(Options{AppID: 620, AutoInstall: true})
	if !report.HasBlocking() {
		t.Fatal("expected native install to be blocked without metadata")
	}
	check := findCheck(report, "metadata.providers")
	if check == nil || check.Severity != Blocking {
		t.Fatalf("expected blocking metadata check, got %+v", check)
	}
}

func TestConfiguredProviderSkipsMetadataWarning(t *testing.T) {
	setupPreflightEnv(t)
	t.Setenv("HUBCAP_API_KEY", "test-key")

	report := Evaluate(Options{AppID: 620})
	if check := findCheck(report, "metadata.providers"); check != nil {
		t.Fatalf("unexpected provider warning: %+v", check)
	}
}

func TestPreferredProviderWithoutCredentialsWarns(t *testing.T) {
	setupPreflightEnv(t)
	t.Setenv("HUBCAP_API_KEY", "test-key")

	report := Evaluate(Options{AppID: 620, MetadataPriority: "luatools"})
	check := findCheck(report, "metadata.priority")
	if check == nil || check.Severity != Warning {
		t.Fatalf("expected priority warning, got %+v", check)
	}
}

func TestRyuuProviderSkipsMetadataWarning(t *testing.T) {
	setupPreflightEnv(t)
	t.Setenv("RYUU_AUTH_KEY", "test-key")

	report := Evaluate(Options{AppID: 620, MetadataPriority: "ryuu"})
	if check := findCheck(report, "metadata.providers"); check != nil {
		t.Fatalf("unexpected provider warning: %+v", check)
	}
	if check := findCheck(report, "metadata.priority"); check != nil {
		t.Fatalf("unexpected priority warning: %+v", check)
	}
}

func TestPreferredRyuuWithoutCredentialsWarns(t *testing.T) {
	setupPreflightEnv(t)
	t.Setenv("HUBCAP_API_KEY", "test-key")

	report := Evaluate(Options{AppID: 620, MetadataPriority: "ryuu"})
	check := findCheck(report, "metadata.priority")
	if check == nil || check.Severity != Warning {
		t.Fatalf("expected priority warning, got %+v", check)
	}
}

func TestSteamClientCompatibilityWarnsOnMismatch(t *testing.T) {
	setupPreflightEnv(t)
	steamDir := t.TempDir()
	t.Setenv("STEAM_DIR", steamDir)
	pkgDir := filepath.Join(steamDir, "package")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "steam_client_steamrt64.manifest"),
		[]byte(`"version" "1"`), 0644); err != nil {
		t.Fatal(err)
	}

	report := Evaluate(Options{})
	check := findCheck(report, "steam.client-version")
	if check == nil || check.Severity != Warning {
		t.Fatalf("expected Steam client compatibility warning, got %+v", check)
	}
}

func TestImportedMetadataCoversMissingProviders(t *testing.T) {
	setupPreflightEnv(t)

	report := Evaluate(Options{
		AppID:          620,
		DepotKeys:      map[int]string{621: "key"},
		ManifestIDs:    map[int]string{621: "111"},
		SelectedDepots: map[int]bool{621: true},
	})
	check := findCheck(report, "metadata.providers")
	if check == nil || check.Severity != Info {
		t.Fatalf("expected informational coverage check, got %+v", check)
	}
}

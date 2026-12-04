package cloud

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupLogoutEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	root := filepath.Join(home, ".config/CloudRedirect")
	if err := os.MkdirAll(filepath.Join(root, "storage", "620"), 0755); err != nil {
		t.Fatal(err)
	}
	cfg := `{
  "provider": "local",
  "remote_provider": "gdrive",
  "sync_path": "keep-me",
  "token_paths": {
    "gdrive": "tokens_gdrive.json",
    "onedrive": "tokens_onedrive.json"
  }
}`
	if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tokens_gdrive.json", "tokens_onedrive.json"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(`{"access_token":"x"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "storage", "620", "save.dat"), []byte("save"), 0644); err != nil {
		t.Fatal(err)
	}
	return root
}

func readLogoutConfig(t *testing.T, root string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestLogoutRemovesOnlySelectedProvider(t *testing.T) {
	root := setupLogoutEnv(t)

	result, err := Logout("gdrive")
	if err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if !result.TokenRemoved {
		t.Fatal("expected token removal")
	}
	if _, err := os.Stat(filepath.Join(root, "tokens_gdrive.json")); !os.IsNotExist(err) {
		t.Fatal("gdrive token should be gone")
	}
	if _, err := os.Stat(filepath.Join(root, "tokens_onedrive.json")); err != nil {
		t.Fatalf("onedrive token should remain: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "storage", "620", "save.dat")); err != nil {
		t.Fatalf("local save data should remain: %v", err)
	}

	cfg := readLogoutConfig(t, root)
	if cfg["provider"] != "local" {
		t.Fatalf("provider should remain local, got %v", cfg["provider"])
	}
	if cfg["remote_provider"] != "" {
		t.Fatalf("remote_provider should be cleared, got %v", cfg["remote_provider"])
	}
	if cfg["sync_path"] != "keep-me" {
		t.Fatalf("unrelated config was not preserved: %v", cfg["sync_path"])
	}
	paths, _ := cfg["token_paths"].(map[string]any)
	if _, ok := paths["gdrive"]; ok {
		t.Fatal("gdrive token path should be removed")
	}
	if _, ok := paths["onedrive"]; !ok {
		t.Fatal("onedrive token path should remain")
	}
}

func TestLogoutAllRemovesConfiguredProviders(t *testing.T) {
	root := setupLogoutEnv(t)

	results, err := LogoutAll()
	if err != nil {
		t.Fatalf("LogoutAll failed: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected two providers, got %d", len(results))
	}
	for _, name := range []string{"tokens_gdrive.json", "tokens_onedrive.json"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed", name)
		}
	}
	cfg := readLogoutConfig(t, root)
	if _, ok := cfg["token_paths"]; ok {
		t.Fatalf("token_paths should be cleared, got %v", cfg["token_paths"])
	}
}

func TestLogoutRejectsUnknownProvider(t *testing.T) {
	setupLogoutEnv(t)
	if _, err := Logout("dropbox"); err == nil || !strings.Contains(err.Error(), "unsupported cloud provider") {
		t.Fatalf("expected unsupported provider error, got %v", err)
	}
}

func TestLogoutRejectsUnsafeTokenPath(t *testing.T) {
	root := setupLogoutEnv(t)
	cfgPath := filepath.Join(root, "config.json")
	cfg := `{"provider":"local","remote_provider":"gdrive","token_paths":{"gdrive":"../../outside.json"}}`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Logout("gdrive"); err == nil || !strings.Contains(err.Error(), "unsafe token path") {
		t.Fatalf("expected unsafe path rejection, got %v", err)
	}
}

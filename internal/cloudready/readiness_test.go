package cloudready

import (
	"os"
	"path/filepath"
	"testing"
)

func writeELF64(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 64)
	copy(data[:4], []byte{0x7f, 'E', 'L', 'F'})
	data[4] = 2
	if err := os.WriteFile(path, data, 0755); err != nil {
		t.Fatal(err)
	}
}

func setupHome(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("STM_CLOUDREDIRECT", "auto")
	hook := filepath.Join(home, ".local/share/CloudRedirect/x86_64/cloud_redirect.so")
	return home, hook
}

func TestCheckUnavailableWithoutHook(t *testing.T) {
	setupHome(t)
	status := Check()
	if status.Mode != Unavailable || status.Inject() {
		t.Fatalf("expected unavailable without hook, got %+v", status)
	}
}

func TestCheckLocalOnlyWithoutCredentials(t *testing.T) {
	_, hook := setupHome(t)
	writeELF64(t, hook)

	status := Check()
	if status.Mode != LocalOnly || !status.Inject() {
		t.Fatalf("expected local-only hook, got %+v", status)
	}
	if status.LibraryPath != hook {
		t.Fatalf("unexpected hook path %q", status.LibraryPath)
	}
}

func TestCheckConfiguredWithToken(t *testing.T) {
	home, hook := setupHome(t)
	writeELF64(t, hook)
	token := filepath.Join(home, ".config/CloudRedirect/tokens_gdrive.json")
	if err := os.MkdirAll(filepath.Dir(token), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := `{"provider":"gdrive","token_paths":{"gdrive":"` + token + `"}}`
	if err := os.WriteFile(filepath.Join(home, ".config/CloudRedirect/config.json"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	status := Check()
	if status.Mode != Configured {
		t.Fatalf("expected configured hook, got %+v", status)
	}
}

func TestCheckManagedLocalFirstConfig(t *testing.T) {
	home, hook := setupHome(t)
	writeELF64(t, hook)
	token := filepath.Join(home, ".config/CloudRedirect/tokens_gdrive.json")
	if err := os.MkdirAll(filepath.Dir(token), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := `{"provider":"local","remote_provider":"gdrive","stats_sync_enabled":false}`
	if err := os.WriteFile(filepath.Join(home, ".config/CloudRedirect/config.json"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	status := Check()
	if status.Mode != LocalOnly || !status.Inject() || !status.CloudSyncReady {
		t.Fatalf("expected local-first hook with background sync, got %+v", status)
	}
}

func TestCheckUsesXDGDirectories(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, "xdg-data")
	cfg := filepath.Join(home, "xdg-config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("STM_CLOUDREDIRECT", "auto")

	hook := filepath.Join(data, "CloudRedirect", "x86_64", "cloud_redirect.so")
	writeELF64(t, hook)
	token := filepath.Join(cfg, "CloudRedirect", "tokens_gdrive.json")
	if err := os.MkdirAll(filepath.Dir(token), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(cfg, "CloudRedirect", "config.json")
	configJSON := `{"provider":"gdrive","token_paths":{"gdrive":"` + token + `"}}`
	if err := os.WriteFile(cfgFile, []byte(configJSON), 0644); err != nil {
		t.Fatal(err)
	}

	status := Check()
	if status.Mode != Configured || status.LibraryPath != hook {
		t.Fatalf("expected configured hook at %s, got %+v", hook, status)
	}
	if status.TokenPath != token {
		t.Fatalf("expected token path %s, got %s", token, status.TokenPath)
	}
	if got, want := status.StorageRoot, filepath.Join(cfg, "CloudRedirect", "storage"); got != want {
		t.Fatalf("expected storage root %s, got %s", want, got)
	}

	disable := filepath.Join(cfg, "CloudRedirect", "disable")
	if err := os.WriteFile(disable, nil, 0644); err != nil {
		t.Fatal(err)
	}
	status = Check()
	if status.Mode != Unavailable || status.DisableFile != disable {
		t.Fatalf("expected XDG disable file to block hook, got %+v", status)
	}
}

func TestCheckDisableFileAndOverride(t *testing.T) {
	home, hook := setupHome(t)
	writeELF64(t, hook)
	disable := filepath.Join(home, ".config/CloudRedirect/disable")
	if err := os.MkdirAll(filepath.Dir(disable), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(disable, nil, 0644); err != nil {
		t.Fatal(err)
	}

	if status := Check(); status.Mode != Unavailable {
		t.Fatalf("expected disable file to block hook, got %+v", status)
	}
	t.Setenv("STM_CLOUDREDIRECT", "force")
	if status := ApplyOverride(Check()); status.Mode != Configured {
		t.Fatalf("expected force override to inject hook, got %+v", status)
	}
	t.Setenv("STM_CLOUDREDIRECT", "off")
	if status := ApplyOverride(Check()); status.Mode != Unavailable {
		t.Fatalf("expected off override to skip hook, got %+v", status)
	}
}

package steam

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindClientVersion(t *testing.T) {
	steamDir := t.TempDir()
	pkgDir := filepath.Join(steamDir, "package")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "steam_client_steamrt64.manifest"), []byte(`{
		"version"		"1794536281"
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := FindClientVersion(steamDir)
	if err != nil {
		t.Fatalf("FindClientVersion failed: %v", err)
	}
	if got.Version != "1794536281" || got.Channel != "stable" {
		t.Fatalf("unexpected client version: %+v", got)
	}
}

func TestFindClientVersionFallsBackToBeta(t *testing.T) {
	steamDir := t.TempDir()
	pkgDir := filepath.Join(steamDir, "package")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "steam_client_publicbeta_steamrt64.manifest"), []byte(`"version" "1794536282"`), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := FindClientVersion(steamDir)
	if err != nil {
		t.Fatalf("FindClientVersion failed: %v", err)
	}
	if got.Version != "1794536282" || got.Channel != "beta" {
		t.Fatalf("unexpected client version: %+v", got)
	}
}

func TestFindClientVersionMissing(t *testing.T) {
	if _, err := FindClientVersion(t.TempDir()); err == nil {
		t.Fatal("expected missing manifest error")
	}
}

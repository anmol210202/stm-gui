package metadata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultKeyStorePathRespectsXDGStateHome(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "xdg-state")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", state)

	want := filepath.Join(state, "stm", "cache", "keys.json")
	if got := DefaultKeyStorePath(); got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}
	ks, err := LoadKeyStore()
	if err != nil {
		t.Fatal(err)
	}
	ks.SetDepotKey(620, strings.Repeat("a", 64))
	if err := ks.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("keystore was not written to XDG state home: %v", err)
	}

	t.Setenv("XDG_STATE_HOME", "relative-state")
	if got, want := DefaultKeyStorePath(), filepath.Join(home, ".local/state/stm/cache/keys.json"); got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}
}

func TestKeyStoreSaveReplacesCorruptFile(t *testing.T) {
	tmpDir := t.TempDir()
	keyFile := filepath.Join(tmpDir, "keys.json")

	ks, err := LoadKeyStore(keyFile)
	if err != nil {
		t.Fatalf("LoadKeyStore failed: %v", err)
	}
	if err := os.WriteFile(keyFile, []byte(`{}"junk"`), 0644); err != nil {
		t.Fatal(err)
	}

	ks.SetDepotKey(621, strings.Repeat("a", 64))
	if err := ks.Save(); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	reloaded, err := LoadKeyStore(keyFile)
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	if _, ok := reloaded.GetDepotKey(621); !ok {
		t.Fatal("expected depot key after replacing corrupt keystore")
	}

	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "keys.json" {
		t.Fatalf("unexpected files after save: %v", entries)
	}
}

func TestKeyStoreOperations(t *testing.T) {
	tmpDir := t.TempDir()
	keyFile := filepath.Join(tmpDir, "keys.json")

	ks, err := LoadKeyStore(keyFile)
	if err != nil {
		t.Fatalf("LoadKeyStore failed: %v", err)
	}

	// Set keys and manifest
	ks.SetDepotKey(621, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	ks.SetManifestID(621, "1234567890123456789")

	if err := ks.Save(); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// Reload in fresh instance
	reloaded, err := LoadKeyStore(keyFile)
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}

	k, ok := reloaded.GetDepotKey(621)
	if !ok || k != "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected depot key: %s (ok=%v)", k, ok)
	}

	m, ok := reloaded.GetManifestID(621)
	if !ok || m != "1234567890123456789" {
		t.Fatalf("unexpected manifest ID: %s (ok=%v)", m, ok)
	}

	// Test AppName caching
	ks.SetAppName(517630, "Just Cause 4")
	if err := ks.Save(); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	reloaded2, err := LoadKeyStore(keyFile)
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	name, ok := reloaded2.GetAppName(517630)
	if !ok || name != "Just Cause 4" {
		t.Fatalf("unexpected app name: %s (ok=%v)", name, ok)
	}
}

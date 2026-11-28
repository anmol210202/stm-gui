package metadata

import (
	"path/filepath"
	"testing"
)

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

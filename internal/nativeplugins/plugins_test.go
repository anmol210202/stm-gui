package nativeplugins

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureDeployedAndVerify(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	deployed, err := EnsureDeployed()
	if err != nil {
		t.Fatalf("EnsureDeployed failed: %v", err)
	}
	if len(deployed) != len(Plugins) {
		t.Fatalf("expected %d plugins, got %d", len(Plugins), len(deployed))
	}
	if err := Verify(); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}

	legacy := filepath.Join(PluginDir(), "download.lua")
	if err := os.WriteFile(legacy, []byte("legacy"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureDeployed(); err != nil {
		t.Fatalf("second EnsureDeployed failed: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy interceptor was not removed: %v", err)
	}

	target := filepath.Join(PluginDir(), Plugins[0].File)
	if err := os.WriteFile(target, []byte("tampered"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Verify(); err == nil {
		t.Fatal("Verify must reject a modified plugin")
	}
	if _, err := EnsureDeployed(); err != nil {
		t.Fatalf("EnsureDeployed did not repair modified plugin: %v", err)
	}
	if err := Verify(); err != nil {
		t.Fatalf("Verify failed after repair: %v", err)
	}
}

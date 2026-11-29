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

func TestEnsureDeployedWithChangesReportsWrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	_, changed, err := EnsureDeployedWithChanges()
	if err != nil {
		t.Fatalf("EnsureDeployedWithChanges failed: %v", err)
	}
	if len(changed) != len(Plugins) {
		t.Fatalf("expected %d changed plugins, got %v", len(Plugins), changed)
	}

	_, changed, err = EnsureDeployedWithChanges()
	if err != nil {
		t.Fatalf("second EnsureDeployedWithChanges failed: %v", err)
	}
	if len(changed) != 0 {
		t.Fatalf("unchanged deployment must report no changes, got %v", changed)
	}

	legacy := filepath.Join(PluginDir(), "download.lua")
	if err := os.WriteFile(legacy, []byte("legacy"), 0644); err != nil {
		t.Fatal(err)
	}
	_, changed, err = EnsureDeployedWithChanges()
	if err != nil {
		t.Fatalf("third EnsureDeployedWithChanges failed: %v", err)
	}
	found := false
	for _, name := range changed {
		if name == "download.lua" {
			found = true
		}
	}
	if !found {
		t.Fatalf("retired interceptor removal must be reported, got %v", changed)
	}
}

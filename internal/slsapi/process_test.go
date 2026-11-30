package slsapi

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckFileWatcherHealthy(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "test.log")
	if !CheckFileWatcherHealthy(logPath) {
		t.Fatal("missing log must be considered healthy")
	}

	if err := os.WriteFile(logPath, []byte("[SLSsteam] Initialized successfully\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !CheckFileWatcherHealthy(logPath) {
		t.Fatal("expected healthy file watcher")
	}

	if err := os.WriteFile(logPath, []byte("[SLSsteam] Failed to read from FileWatcher\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if CheckFileWatcherHealthy(logPath) {
		t.Fatal("expected crashed file watcher to be detected")
	}

	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(logPath, old, old); err != nil {
		t.Fatal(err)
	}
	if !CheckFileWatcherHealthy(logPath) {
		t.Fatal("stale crash signature must not report an active failure")
	}
}

func TestResolveSLSConfigDir(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_CONFIG_HOME", "")

	if got, want := ResolveSLSConfigDir(), filepath.Join(tempHome, ".config", "SLSsteam"); got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}

	xdg := filepath.Join(tempHome, "xdg-config")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if got, want := ResolveSLSConfigDir(), filepath.Join(xdg, "SLSsteam"); got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}

	t.Setenv("XDG_CONFIG_HOME", "relative-config")
	if got, want := ResolveSLSConfigDir(), filepath.Join(tempHome, ".config", "SLSsteam"); got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestDefaultLogPath(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	if got, want := DefaultLogPath(), filepath.Join(tempHome, ".SLSsteam.log"); got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

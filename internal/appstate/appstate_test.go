package appstate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpsertPersistsRecord(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))

	if err := Upsert(Record{
		AppID:     1091500,
		Name:      "Cyberpunk 2077",
		Installed: true,
		Download:  DownloadState{State: "installed", SizeOnDisk: 63000000000},
		Saves:     SaveState{Ready: true, Provider: "gdrive"},
	}); err != nil {
		t.Fatal(err)
	}

	record, ok, err := Get(1091500)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected persisted record")
	}
	if record.Name != "Cyberpunk 2077" || !record.Installed || !record.Saves.Ready {
		t.Fatalf("unexpected record: %+v", record)
	}
	if record.LastVerified == "" {
		t.Fatal("expected LastVerified to be set")
	}
}

func TestLoadMissingFileReturnsEmptyStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))

	store, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Apps) != 0 {
		t.Fatalf("expected empty store, got %+v", store.Apps)
	}
}

func TestUnlockedAppsTracksHandoffAndRemoval(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))

	if err := MarkUnlocked(4348910, 5113870, 4348910); err != nil {
		t.Fatal(err)
	}
	apps, err := UnlockedApps()
	if err != nil {
		t.Fatal(err)
	}
	want := []int{4348910, 5113870}
	if len(apps) != len(want) {
		t.Fatalf("UnlockedApps() = %v, want %v", apps, want)
	}
	for i := range want {
		if apps[i] != want[i] {
			t.Fatalf("UnlockedApps() = %v, want %v", apps, want)
		}
	}

	if err := ForgetUnlocked(5113870); err != nil {
		t.Fatal(err)
	}
	apps, err = UnlockedApps()
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 || apps[0] != 4348910 {
		t.Fatalf("UnlockedApps() after removal = %v, want [4348910]", apps)
	}
}

func TestLoadRejectsMalformedFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))

	if err := os.MkdirAll(filepath.Dir(FilePath()), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(FilePath(), []byte("not-json"), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(); err == nil {
		t.Fatal("expected malformed apps.json to fail")
	}
}

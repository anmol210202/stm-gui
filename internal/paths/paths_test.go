package paths

import (
	"path/filepath"
	"testing"
)

func TestXDGHomes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg-data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg-config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "xdg-state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "xdg-cache"))

	if got, want := DataHome(), filepath.Join(home, "xdg-data"); got != want {
		t.Errorf("DataHome() = %q, want %q", got, want)
	}
	if got, want := ConfigHome(), filepath.Join(home, "xdg-config"); got != want {
		t.Errorf("ConfigHome() = %q, want %q", got, want)
	}
	if got, want := StateHome(), filepath.Join(home, "xdg-state"); got != want {
		t.Errorf("StateHome() = %q, want %q", got, want)
	}
	if got, want := CacheHome(), filepath.Join(home, "xdg-cache"); got != want {
		t.Errorf("CacheHome() = %q, want %q", got, want)
	}
}

func TestXDGHomesIgnoreRelativeValues(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(key, "relative")
	}

	if got, want := DataHome(), filepath.Join(home, ".local/share"); got != want {
		t.Errorf("DataHome() = %q, want %q", got, want)
	}
	if got, want := ConfigHome(), filepath.Join(home, ".config"); got != want {
		t.Errorf("ConfigHome() = %q, want %q", got, want)
	}
	if got, want := StateHome(), filepath.Join(home, ".local/state"); got != want {
		t.Errorf("StateHome() = %q, want %q", got, want)
	}
	if got, want := CacheHome(), filepath.Join(home, ".cache"); got != want {
		t.Errorf("CacheHome() = %q, want %q", got, want)
	}
}

func TestSanitizedChildEnvStripsPreloadAndAudit(t *testing.T) {
	in := []string{
		"PATH=/usr/bin",
		"LD_PRELOAD=/tmp/cloud_redirect.so",
		"LD_AUDIT=/tmp/SLSsteam.so",
		"HOME=/home/test",
	}
	got := SanitizedChildEnv(in)
	if len(got) != 2 || got[0] != "PATH=/usr/bin" || got[1] != "HOME=/home/test" {
		t.Fatalf("unexpected sanitized env: %v", got)
	}
}

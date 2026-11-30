package paths

import (
	"os"
	"path/filepath"
	"strings"
)

func Home() string {
	if home := strings.TrimSpace(os.Getenv("HOME")); home != "" {
		return home
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "."
}

func xdgHome(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" && filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Join(Home(), fallback)
}

func DataHome() string {
	return xdgHome("XDG_DATA_HOME", ".local/share")
}

func ConfigHome() string {
	return xdgHome("XDG_CONFIG_HOME", ".config")
}

func StateHome() string {
	return xdgHome("XDG_STATE_HOME", ".local/state")
}

func CacheHome() string {
	return xdgHome("XDG_CACHE_HOME", ".cache")
}

func SLSsteamInstallDir() string {
	return filepath.Join(DataHome(), "SLSsteam")
}

func CloudRedirectInstallDir() string {
	return filepath.Join(DataHome(), "CloudRedirect")
}

func CloudRedirectConfigDir() string {
	return filepath.Join(ConfigHome(), "CloudRedirect")
}

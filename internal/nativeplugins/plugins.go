package nativeplugins

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"stm/internal/slsapi"
)

//go:embed assets/*.lua
var assets embed.FS

// Plugin is a pinned Lua plugin executed by the official AceSLS plugin runtime.
type Plugin struct {
	File   string
	SHA256 string
}

var Plugins = []Plugin{
	{"spacebunny.lua", "0376922f29f0ad467d4643f859145af77b3c95cf2ef06d58a949c134a98f2452"},
	{"styx.lua", "d85ed2a268461e7ff2e5ccfd44d26fd792526a37e2d38086afad7abcaec63fbc"},
	{"lobster.lua", "a8e4d8f80c69c126a36e19a05914e90478ed9a81f0ccbc8bdb88492579d38121"},
	{"lettuce.lua", "e0e18caa4f229c59119d3becd1241e11333eadea91f7093511491a8b611ffe09"},
	{"zz_mrcseed.lua", "e8c16f5fc7f5efc3e94a8a31ca41f3d20f9a75eb1894ac09066b87341b3d2d3e"},
}

var retiredInterceptors = []string{"download.lua", "spacebunny1.5.lua"}

// PluginDir returns the AceSLS-managed plugin directory.
func PluginDir() string {
	return filepath.Join(slsapi.ResolveSLSConfigDir(), "plugins")
}

// EnsureDeployed writes the pinned plugin set to the AceSLS plugin directory.
func EnsureDeployed() ([]string, error) {
	deployed, _, err := EnsureDeployedWithChanges()
	return deployed, err
}

// EnsureDeployedWithChanges writes the pinned plugin set and reports files that changed.
func EnsureDeployedWithChanges() ([]string, []string, error) {
	dir := PluginDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, nil, fmt.Errorf("create plugin directory: %w", err)
	}

	changed := make([]string, 0, len(Plugins))
	for _, name := range retiredInterceptors {
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); err == nil {
			_ = os.Remove(path)
			changed = append(changed, name)
		}
	}

	deployed := make([]string, 0, len(Plugins))
	for _, plugin := range Plugins {
		data, err := assets.ReadFile("assets/" + plugin.File)
		if err != nil {
			return nil, nil, fmt.Errorf("read embedded plugin %s: %w", plugin.File, err)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != plugin.SHA256 {
			return nil, nil, fmt.Errorf("embedded plugin %s failed checksum verification", plugin.File)
		}

		target := filepath.Join(dir, plugin.File)
		if existing, err := os.ReadFile(target); err == nil {
			if sum := sha256.Sum256(existing); hex.EncodeToString(sum[:]) == plugin.SHA256 {
				deployed = append(deployed, plugin.File)
				continue
			}
		}

		tmp, err := os.CreateTemp(dir, "."+plugin.File+".tmp")
		if err != nil {
			return nil, nil, fmt.Errorf("create temp file for %s: %w", plugin.File, err)
		}
		tmpName := tmp.Name()
		if _, err := tmp.Write(data); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			return nil, nil, fmt.Errorf("write plugin %s: %w", plugin.File, err)
		}
		if err := tmp.Chmod(0644); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			return nil, nil, fmt.Errorf("chmod plugin %s: %w", plugin.File, err)
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpName)
			return nil, nil, fmt.Errorf("close plugin %s: %w", plugin.File, err)
		}
		if err := os.Rename(tmpName, target); err != nil {
			_ = os.Remove(tmpName)
			return nil, nil, fmt.Errorf("install plugin %s: %w", plugin.File, err)
		}
		deployed = append(deployed, plugin.File)
		changed = append(changed, plugin.File)
	}

	return deployed, changed, nil
}

// Verify checks that every pinned plugin is installed with the expected hash.
func Verify() error {
	dir := PluginDir()
	for _, plugin := range Plugins {
		data, err := os.ReadFile(filepath.Join(dir, plugin.File))
		if err != nil {
			return fmt.Errorf("plugin %s is not deployed: %w", plugin.File, err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != plugin.SHA256 {
			return fmt.Errorf("plugin %s checksum mismatch", plugin.File)
		}
	}
	return nil
}

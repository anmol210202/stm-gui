package metadata

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"

	"stm/internal/filelock"
	"stm/internal/paths"
)

// KeyStore manages local depot decryption keys and manifest IDs.
type KeyStore struct {
	mu       sync.RWMutex
	filePath string
	// DepotKeys: DepotID -> Decryption Key (hex string)
	DepotKeys map[string]string `json:"depot_keys"`
	// ManifestIDs: DepotID -> Manifest GID (string)
	ManifestIDs map[string]string `json:"manifest_ids"`
	// AppNames: AppID -> Game Title
	AppNames map[string]string `json:"app_names,omitempty"`
}

// DefaultKeyStorePath returns the standard persistent cache path.
func DefaultKeyStorePath() string {
	return filepath.Join(paths.StateHome(), "stm", "cache", "keys.json")
}

// LoadKeyStore loads or initializes the depot keys cache.
func LoadKeyStore(customPath ...string) (*KeyStore, error) {
	p := DefaultKeyStorePath()
	if len(customPath) > 0 && customPath[0] != "" {
		p = customPath[0]
	}

	ks := &KeyStore{
		filePath:    p,
		DepotKeys:   make(map[string]string),
		ManifestIDs: make(map[string]string),
		AppNames:    make(map[string]string),
	}

	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return ks, nil
		}
		return nil, fmt.Errorf("failed reading keystore %s: %w", p, err)
	}

	if len(data) > 0 {
		if err := json.Unmarshal(data, ks); err != nil {
			return nil, fmt.Errorf("failed parsing keystore JSON: %w", err)
		}
	}

	if ks.DepotKeys == nil {
		ks.DepotKeys = make(map[string]string)
	}
	if ks.ManifestIDs == nil {
		ks.ManifestIDs = make(map[string]string)
	}
	if ks.AppNames == nil {
		ks.AppNames = make(map[string]string)
	}

	return ks, nil
}

// Save persists the keystore to disk.
func (ks *KeyStore) Save() error {
	return filelock.WithLock(ks.filePath, func() error {
		return ks.saveUnlocked()
	})
}

func (ks *KeyStore) saveUnlocked() error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	dir := filepath.Dir(ks.filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed creating keystore dir %s: %w", dir, err)
	}

	data, err := json.MarshalIndent(ks, "", "  ")
	if err != nil {
		return fmt.Errorf("failed serializing keystore: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".keys-*.tmp")
	if err != nil {
		return fmt.Errorf("failed creating temporary keystore: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("failed writing temporary keystore: %w", err)
	}
	if err := tmp.Chmod(0644); err != nil {
		tmp.Close()
		return fmt.Errorf("failed setting keystore permissions: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("failed syncing temporary keystore: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed closing temporary keystore: %w", err)
	}
	if err := os.Rename(tmpPath, ks.filePath); err != nil {
		return fmt.Errorf("failed replacing keystore: %w", err)
	}
	return nil
}

// UpdateKeyStore loads, mutates, and persists the keystore under an exclusive file lock.
func UpdateKeyStore(customPath string, mutate func(*KeyStore) bool) error {
	p := DefaultKeyStorePath()
	if customPath != "" {
		p = customPath
	}
	return filelock.WithLock(p, func() error {
		ks, err := LoadKeyStore(p)
		if err != nil {
			return err
		}
		if mutate == nil || !mutate(ks) {
			return nil
		}
		return ks.saveUnlocked()
	})
}

// SetDepotKey stores a decryption key for a depot ID.
func (ks *KeyStore) SetDepotKey(depotID int, keyHex string) {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	ks.DepotKeys[strconv.Itoa(depotID)] = keyHex
}

// GetDepotKey retrieves the decryption key for a depot ID.
func (ks *KeyStore) GetDepotKey(depotID int) (string, bool) {
	ks.mu.RLock()
	defer ks.mu.RUnlock()
	k, ok := ks.DepotKeys[strconv.Itoa(depotID)]
	return k, ok
}

// SetManifestID stores a pinned manifest GID for a depot ID.
func (ks *KeyStore) SetManifestID(depotID int, manifestGID string) {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	ks.ManifestIDs[strconv.Itoa(depotID)] = manifestGID
}

// GetManifestID retrieves the pinned manifest GID for a depot ID.
func (ks *KeyStore) GetManifestID(depotID int) (string, bool) {
	ks.mu.RLock()
	defer ks.mu.RUnlock()
	m, ok := ks.ManifestIDs[strconv.Itoa(depotID)]
	return m, ok
}

// SetAppName stores a human-readable title for an AppID.
func (ks *KeyStore) SetAppName(appID int, name string) {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	if ks.AppNames == nil {
		ks.AppNames = make(map[string]string)
	}
	ks.AppNames[strconv.Itoa(appID)] = name
}

// GetAppName retrieves the title for an AppID.
func (ks *KeyStore) GetAppName(appID int) (string, bool) {
	ks.mu.RLock()
	defer ks.mu.RUnlock()
	if ks.AppNames == nil {
		return "", false
	}
	n, ok := ks.AppNames[strconv.Itoa(appID)]
	return n, ok
}

// GetAllDepotKeys returns a copy of all registered depot keys.
func (ks *KeyStore) GetAllDepotKeys() map[string]string {
	ks.mu.RLock()
	defer ks.mu.RUnlock()
	res := make(map[string]string, len(ks.DepotKeys))
	for k, v := range ks.DepotKeys {
		res[k] = v
	}
	return res
}

var acfNameRegex = regexp.MustCompile(`(?i)"name"\s+"([^"]+)"`)

// ResolveAppName attempts to resolve a title from KeyStore cache or local Steam appmanifest files.
func ResolveAppName(appID int) string {
	if appID <= 0 {
		return ""
	}

	if ks, err := LoadKeyStore(); err == nil {
		if name, ok := ks.GetAppName(appID); ok && name != "" {
			return name
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	manifestFile := fmt.Sprintf("appmanifest_%d.acf", appID)
	candidates := []string{
		filepath.Join(paths.DataHome(), "Steam", "steamapps", manifestFile),
		filepath.Join(home, ".local", "share", "Steam", "steamapps", manifestFile),
		filepath.Join(home, ".steam", "steam", "steamapps", manifestFile),
		filepath.Join(home, ".steam", "debian-installation", "steamapps", manifestFile),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", "data", "Steam", "steamapps", manifestFile),
	}

	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil {
			matches := acfNameRegex.FindStringSubmatch(string(data))
			if len(matches) > 1 && matches[1] != "" {
				name := matches[1]
				_ = UpdateKeyStore("", func(ks *KeyStore) bool {
					ks.SetAppName(appID, name)
					return true
				})
				return name
			}
		}
	}

	if name := ResolveAppNameFromAppInfo(appID); name != "" {
		_ = UpdateKeyStore("", func(ks *KeyStore) bool {
			ks.SetAppName(appID, name)
			return true
		})
		return name
	}

	return ""
}

package appstate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"stm/internal/config"
	"stm/internal/filelock"
)

type DownloadState struct {
	State           string `json:"state,omitempty"`
	Detail          string `json:"detail,omitempty"`
	BytesToDownload int64  `json:"bytes_to_download,omitempty"`
	SizeOnDisk      int64  `json:"size_on_disk,omitempty"`
	LastChecked     string `json:"last_checked,omitempty"`
}

type SaveState struct {
	Ready       bool     `json:"ready"`
	Provider    string   `json:"provider,omitempty"`
	AccountID   string   `json:"account_id,omitempty"`
	Issues      []string `json:"issues,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
	LastChecked string   `json:"last_checked,omitempty"`
}

type AchievementState struct {
	Ready         bool           `json:"ready"`
	CheckedAppIDs []int          `json:"checked_app_ids,omitempty"`
	SchemaPresent map[int]bool   `json:"schema_present,omitempty"`
	Skipped       map[int]string `json:"skipped,omitempty"`
	Issues        []string       `json:"issues,omitempty"`
	LastChecked   string         `json:"last_checked,omitempty"`
}

type Record struct {
	AppID        int              `json:"app_id"`
	Name         string           `json:"name,omitempty"`
	Installed    bool             `json:"installed"`
	Download     DownloadState    `json:"download"`
	Saves        SaveState        `json:"saves"`
	Achievements AchievementState `json:"achievements"`
	LastVerified string           `json:"last_verified,omitempty"`
}

type Store struct {
	Version int               `json:"version"`
	Apps    map[string]Record `json:"apps"`
}

func FilePath() string {
	return filepath.Join(config.GetSTMDir(), "apps.json")
}

func NewStore() *Store {
	return &Store{Version: 1, Apps: make(map[string]Record)}
}

func Load() (*Store, error) {
	data, err := os.ReadFile(FilePath())
	if os.IsNotExist(err) {
		return NewStore(), nil
	}
	if err != nil {
		return nil, err
	}

	var store Store
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, fmt.Errorf("failed parsing %s: %w", FilePath(), err)
	}
	if store.Apps == nil {
		store.Apps = make(map[string]Record)
	}
	if store.Version == 0 {
		store.Version = 1
	}
	return &store, nil
}

func (s *Store) Save() error {
	return filelock.WithLock(FilePath(), func() error {
		return s.saveUnlocked()
	})
}

func (s *Store) saveUnlocked() error {
	if s.Apps == nil {
		s.Apps = make(map[string]Record)
	}
	if s.Version == 0 {
		s.Version = 1
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	dir := filepath.Dir(FilePath())
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "apps-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, FilePath())
}

func (s *Store) Get(appID int) (Record, bool) {
	record, ok := s.Apps[fmt.Sprintf("%d", appID)]
	return record, ok
}

func (s *Store) Upsert(record Record) {
	if record.AppID <= 0 {
		return
	}
	if record.LastVerified == "" {
		record.LastVerified = time.Now().Format(time.RFC3339)
	}
	s.Apps[fmt.Sprintf("%d", record.AppID)] = record
}

func (s *Store) Delete(appID int) {
	delete(s.Apps, fmt.Sprintf("%d", appID))
}

func Upsert(record Record) error {
	return filelock.WithLock(FilePath(), func() error {
		store, err := Load()
		if err != nil {
			return err
		}
		store.Upsert(record)
		return store.saveUnlocked()
	})
}

func Get(appID int) (Record, bool, error) {
	store, err := Load()
	if err != nil {
		return Record{}, false, err
	}
	record, ok := store.Get(appID)
	return record, ok, nil
}

type UnlockedStore struct {
	Version   int    `json:"version"`
	AppIDs    []int  `json:"app_ids"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func UnlockedFilePath() string {
	return filepath.Join(config.GetSTMDir(), "unlocked_apps.json")
}

func LoadUnlocked() (*UnlockedStore, error) {
	data, err := os.ReadFile(UnlockedFilePath())
	if os.IsNotExist(err) {
		return &UnlockedStore{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}

	var store UnlockedStore
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, fmt.Errorf("failed parsing %s: %w", UnlockedFilePath(), err)
	}
	if store.Version == 0 {
		store.Version = 1
	}
	store.normalize()
	return &store, nil
}

func (s *UnlockedStore) normalize() {
	seen := make(map[int]bool, len(s.AppIDs))
	appIDs := make([]int, 0, len(s.AppIDs))
	for _, appID := range s.AppIDs {
		if appID <= 0 || seen[appID] {
			continue
		}
		seen[appID] = true
		appIDs = append(appIDs, appID)
	}
	sort.Ints(appIDs)
	s.AppIDs = appIDs
}

func (s *UnlockedStore) Save() error {
	return filelock.WithLock(UnlockedFilePath(), func() error {
		return s.saveUnlocked()
	})
}

func (s *UnlockedStore) saveUnlocked() error {
	s.normalize()
	if s.UpdatedAt == "" {
		s.UpdatedAt = time.Now().Format(time.RFC3339)
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	dir := filepath.Dir(UnlockedFilePath())
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "unlocked-apps-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, UnlockedFilePath())
}

func UnlockedApps() ([]int, error) {
	store, err := LoadUnlocked()
	if err != nil {
		return nil, err
	}
	return append([]int(nil), store.AppIDs...), nil
}

func MarkUnlocked(appIDs ...int) error {
	return filelock.WithLock(UnlockedFilePath(), func() error {
		store, err := LoadUnlocked()
		if err != nil {
			return err
		}
		store.AppIDs = append(store.AppIDs, appIDs...)
		store.UpdatedAt = time.Now().Format(time.RFC3339)
		return store.saveUnlocked()
	})
}

func ForgetUnlocked(appIDs ...int) error {
	return filelock.WithLock(UnlockedFilePath(), func() error {
		store, err := LoadUnlocked()
		if err != nil {
			return err
		}
		forget := make(map[int]bool, len(appIDs))
		for _, appID := range appIDs {
			forget[appID] = true
		}
		kept := make([]int, 0, len(store.AppIDs))
		for _, appID := range store.AppIDs {
			if !forget[appID] {
				kept = append(kept, appID)
			}
		}
		store.AppIDs = kept
		store.UpdatedAt = time.Now().Format(time.RFC3339)
		return store.saveUnlocked()
	})
}

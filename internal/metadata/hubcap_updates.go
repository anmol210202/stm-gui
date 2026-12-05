package metadata

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"stm/internal/paths"
)

type hubcapSnapshot struct {
	AppID           int            `json:"app_id"`
	ManifestUpdated string         `json:"manifest_updated,omitempty"`
	LastModified    string         `json:"last_modified,omitempty"`
	Manifests       map[int]string `json:"manifests,omitempty"`
	CheckedAt       string         `json:"checked_at,omitempty"`
}

type hubcapSnapshotFile struct {
	Version int                       `json:"version"`
	Apps    map[string]hubcapSnapshot `json:"apps"`
}

// HubcapUpdate describes whether Hubcap has a new manifest for one AppID.
type HubcapUpdate struct {
	AppID           int
	Name            string
	Status          string // new, changed, same, missing, error
	PreviousUpdated string
	CurrentUpdated  string
	LastModified    string
	AddedDepots     []int
	RemovedDepots   []int
	ChangedDepots   []int
	Err             error
}

func hubcapSnapshotsPath() string {
	return filepath.Join(paths.StateHome(), "stm", "hubcap_snapshots.json")
}

func loadHubcapSnapshots() hubcapSnapshotFile {
	file := hubcapSnapshotFile{Version: 1, Apps: map[string]hubcapSnapshot{}}
	data, err := os.ReadFile(hubcapSnapshotsPath())
	if err != nil {
		return file
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return hubcapSnapshotFile{Version: 1, Apps: map[string]hubcapSnapshot{}}
	}
	if file.Apps == nil {
		file.Apps = map[string]hubcapSnapshot{}
	}
	return file
}

func saveHubcapSnapshots(file hubcapSnapshotFile) {
	if file.Apps == nil {
		file.Apps = map[string]hubcapSnapshot{}
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return
	}
	path := hubcapSnapshotsPath()
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	_ = os.WriteFile(path, data, 0600)
}

// CheckHubcapUpdates compares Hubcap's current manifest state with the last
// snapshot stored by stm. It uses only free endpoints.
func CheckHubcapUpdates(appIDs []int) []HubcapUpdate {
	if len(appIDs) == 0 {
		return nil
	}
	games, err := FetchHubcapLibraryApps(appIDs)
	if err != nil {
		updates := make([]HubcapUpdate, 0, len(appIDs))
		for _, appID := range appIDs {
			updates = append(updates, HubcapUpdate{AppID: appID, Status: "error", Err: err})
		}
		return updates
	}
	byID := make(map[string]HubcapLibraryGame, len(games))
	for _, game := range games {
		byID[game.GameID] = game
	}

	snapshots := loadHubcapSnapshots()
	updates := make([]HubcapUpdate, 0, len(appIDs))
	changed := false
	for _, appID := range appIDs {
		game, ok := byID[strconv.Itoa(appID)]
		if !ok || !game.ManifestAvailable {
			updates = append(updates, HubcapUpdate{
				AppID:  appID,
				Name:   game.GameName,
				Status: "missing",
			})
			continue
		}
		prev, hadPrev := snapshots.Apps[strconv.Itoa(appID)]
		if !hadPrev {
			current := hubcapSnapshot{
				AppID:           appID,
				ManifestUpdated: game.ManifestUpdated,
				CheckedAt:       time.Now().Format(time.RFC3339),
			}
			snapshots.Apps[strconv.Itoa(appID)] = current
			changed = true
			updates = append(updates, HubcapUpdate{
				AppID:          appID,
				Name:           game.GameName,
				Status:         "new",
				CurrentUpdated: game.ManifestUpdated,
			})
			continue
		}
		if prev.ManifestUpdated != "" && game.ManifestUpdated != "" && prev.ManifestUpdated == game.ManifestUpdated {
			updates = append(updates, HubcapUpdate{
				AppID:           appID,
				Name:            game.GameName,
				Status:          "same",
				PreviousUpdated: prev.ManifestUpdated,
				CurrentUpdated:  game.ManifestUpdated,
				LastModified:    prev.LastModified,
			})
			continue
		}

		contents, err := FetchHubcapManifestContents(appID)
		if err != nil {
			updates = append(updates, HubcapUpdate{AppID: appID, Name: game.GameName, Status: "error", Err: err})
			continue
		}
		current := snapshotFromContents(appID, contents, game.ManifestUpdated)
		update := HubcapUpdate{
			AppID:           appID,
			Name:            game.GameName,
			Status:          "changed",
			CurrentUpdated:  game.ManifestUpdated,
			PreviousUpdated: prev.ManifestUpdated,
			LastModified:    current.LastModified,
		}
		if len(prev.Manifests) > 0 {
			update.AddedDepots, update.RemovedDepots, update.ChangedDepots = diffHubcapManifests(prev.Manifests, current.Manifests)
		}
		snapshots.Apps[strconv.Itoa(appID)] = current
		changed = true
		updates = append(updates, update)
	}
	if changed {
		saveHubcapSnapshots(snapshots)
	}
	return updates
}

// CheckHubcapUpdate checks one AppID.
func CheckHubcapUpdate(appID int) HubcapUpdate {
	updates := CheckHubcapUpdates([]int{appID})
	if len(updates) == 0 {
		return HubcapUpdate{AppID: appID, Status: "missing"}
	}
	return updates[0]
}

func snapshotFromContents(appID int, contents *HubcapManifestContents, manifestUpdated string) hubcapSnapshot {
	snapshot := hubcapSnapshot{
		AppID:           appID,
		ManifestUpdated: manifestUpdated,
		LastModified:    contents.LastModified,
		Manifests:       make(map[int]string, len(contents.Manifests)),
		CheckedAt:       time.Now().Format(time.RFC3339),
	}
	for _, item := range contents.Manifests {
		depotID, err := strconv.Atoi(item.DepotID)
		if err == nil && depotID > 0 && item.ManifestID != "" {
			snapshot.Manifests[depotID] = item.ManifestID
		}
	}
	return snapshot
}

func diffHubcapManifests(previous, current map[int]string) (added, removed, changed []int) {
	for depotID, manifestID := range current {
		old, ok := previous[depotID]
		if !ok {
			added = append(added, depotID)
		} else if old != manifestID {
			changed = append(changed, depotID)
		}
	}
	for depotID := range previous {
		if _, ok := current[depotID]; !ok {
			removed = append(removed, depotID)
		}
	}
	sort.Ints(added)
	sort.Ints(removed)
	sort.Ints(changed)
	return
}

// HubcapUpdateSummary formats a compact change summary.
func HubcapUpdateSummary(update HubcapUpdate) string {
	if update.Err != nil {
		return fmt.Sprintf("error: %v", update.Err)
	}
	switch update.Status {
	case "new":
		return "new baseline"
	case "same":
		return "up to date"
	case "missing":
		return "no Hubcap manifest"
	case "changed":
		parts := make([]string, 0, 3)
		if len(update.AddedDepots) > 0 {
			parts = append(parts, fmt.Sprintf("added %v", update.AddedDepots))
		}
		if len(update.RemovedDepots) > 0 {
			parts = append(parts, fmt.Sprintf("removed %v", update.RemovedDepots))
		}
		if len(update.ChangedDepots) > 0 {
			parts = append(parts, fmt.Sprintf("changed %v", update.ChangedDepots))
		}
		if len(parts) == 0 {
			return fmt.Sprintf("updated %s -> %s", update.PreviousUpdated, update.CurrentUpdated)
		}
		return fmt.Sprintf("updated %s -> %s; %s", update.PreviousUpdated, update.CurrentUpdated, strings.Join(parts, ", "))
	default:
		return update.Status
	}
}

package metadata

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

var steamCMDInfoURL = "https://api.steamcmd.net/v1/info/%d"

type steamCMDResponse struct {
	Status string                     `json:"status"`
	Data   map[string]json.RawMessage `json:"data"`
}

type steamCMDApp struct {
	Depots map[string]json.RawMessage `json:"depots"`
}

type steamCMDDepot struct {
	Config        map[string]json.RawMessage  `json:"config"`
	Manifests     map[string]steamCMDManifest `json:"manifests"`
	DLCAppID      json.RawMessage             `json:"dlcappid"`
	SharedInstall json.RawMessage             `json:"sharedinstall"`
	DepotFromApp  json.RawMessage             `json:"depotfromapp"`
}

type steamCMDManifest struct {
	Size     json.RawMessage `json:"size"`
	Download json.RawMessage `json:"download"`
}

// FetchAppDepots refreshes depot metadata from the SteamCMD appinfo API and
// updates the local cache.
func FetchAppDepots(appID int) (DepotMetadata, error) {
	if appID <= 0 {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("invalid app ID: %d", appID)
	}
	if !DepotMetadataEnabled() {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("remote depot metadata is disabled")
	}

	url := fmt.Sprintf(steamCMDInfoURL, appID)
	resp, err := httpClient.Get(url)
	if err != nil {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("depot metadata request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("depot metadata request returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("failed reading depot metadata: %w", err)
	}

	var response steamCMDResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("invalid depot metadata JSON: %w", err)
	}
	rawApp, ok := response.Data[strconv.Itoa(appID)]
	if !ok || len(rawApp) == 0 {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("no depot metadata for AppID %d", appID)
	}
	var app steamCMDApp
	if err := json.Unmarshal(rawApp, &app); err != nil {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("invalid app depot metadata: %w", err)
	}

	depots := steamCMDDeps(app.Depots)
	if len(depots) == 0 {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("AppID %d has no depot metadata", appID)
	}
	if err := saveDepotCache(appID, "steamcmd-api", depots); err != nil {
		return DepotMetadata{AppID: appID, Source: "missing"}, fmt.Errorf("failed caching depot metadata: %w", err)
	}
	return DepotMetadata{AppID: appID, Depots: depots, Source: "steamcmd-api", FetchedAt: time.Now()}, nil
}

func steamCMDDeps(depots map[string]json.RawMessage) []AppDepot {
	ids := make([]int, 0, len(depots))
	parsed := make(map[int]steamCMDDepot, len(depots))
	for key, raw := range depots {
		id, err := strconv.Atoi(strings.TrimSpace(key))
		if err != nil || id <= 0 {
			continue
		}
		var depot steamCMDDepot
		if err := json.Unmarshal(raw, &depot); err != nil {
			continue
		}
		ids = append(ids, id)
		parsed[id] = depot
	}
	sort.Ints(ids)

	result := make([]AppDepot, 0, len(ids))
	for _, id := range ids {
		result = append(result, steamCMDDepotInfo(id, parsed[id]))
	}
	return result
}

func steamCMDDepotInfo(id int, depot steamCMDDepot) AppDepot {
	result := AppDepot{ID: id, Role: "base"}
	if len(depot.SharedInstall) > 0 || len(depot.DepotFromApp) > 0 {
		result.Role = "shared"
		result.Shared = true
		result.DepotFromApp = int(rawInt64(depot.DepotFromApp))
	}
	if dlcID := int(rawInt64(depot.DLCAppID)); dlcID > 0 {
		result.Role = "dlc"
		result.DLCAppID = dlcID
	}

	if raw, ok := depot.Config["oslist"]; ok {
		result.OSList = splitCSVString(rawString(raw))
	}
	if raw, ok := depot.Config["language"]; ok {
		result.Language = strings.TrimSpace(rawString(raw))
	}
	if raw, ok := depot.Config["osarch"]; ok {
		result.Arch = strings.TrimSpace(rawString(raw))
	}

	branch := "public"
	manifest, ok := depot.Manifests[branch]
	if !ok {
		branch = ""
		keys := make([]string, 0, len(depot.Manifests))
		for key := range depot.Manifests {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			branch = keys[0]
			manifest = depot.Manifests[branch]
		}
	}
	if branch != "" {
		result.Branch = branch
		result.Size = rawInt64(manifest.Size)
		result.Download = rawInt64(manifest.Download)
	}
	if result.Role == "base" && result.Branch == "" {
		result.Role = "unknown"
	}
	return result
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}
	return strings.Trim(strings.TrimSpace(string(raw)), `"`)
}

func rawInt64(raw json.RawMessage) int64 {
	if len(raw) == 0 {
		return 0
	}
	var value string
	if err := json.Unmarshal(raw, &value); err == nil {
		parsed, _ := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		return parsed
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		parsed, _ := strconv.ParseInt(number.String(), 10, 64)
		return parsed
	}
	return 0
}

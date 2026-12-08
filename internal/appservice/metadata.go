package appservice

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"stm/internal/config"
	"stm/internal/depotplan"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/metadata"
)

// ProviderBudgetSnapshot summarizes daily local usage and limit for one provider.
type ProviderBudgetSnapshot struct {
	Provider   string `json:"provider"`
	Configured bool   `json:"configured"`
	Used       int    `json:"used"`
	Limit      int    `json:"limit"`
	FreshCache int    `json:"fresh_cache"`
	StaleCache int    `json:"stale_cache"`
}

// MetadataOverview aggregates provider health, quotas, budgets, and cache counts.
type MetadataOverview struct {
	Priority             string                         `json:"priority"`
	ProviderOrder        []string                       `json:"provider_order"`
	LastFallback         string                         `json:"last_fallback,omitempty"`
	HubcapBudgetMode     string                         `json:"hubcap_budget_mode"`
	HubcapHealth         *metadata.HubcapHealth         `json:"hubcap_health,omitempty"`
	HubcapHealthError    string                         `json:"hubcap_health_error,omitempty"`
	HubcapStats          *metadata.HubcapAccountStats   `json:"hubcap_stats,omitempty"`
	HubcapStatsError     string                         `json:"hubcap_stats_error,omitempty"`
	HubcapGenUsage       *metadata.HubcapGenerationUsage `json:"hubcap_gen_usage,omitempty"`
	HubcapGenError       string                         `json:"hubcap_gen_error,omitempty"`
	Providers            []ProviderBudgetSnapshot       `json:"providers"`
}

// HubcapApplyResult reports the outcome of applying a single Hubcap update.
type HubcapApplyResult struct {
	AppID   int                   `json:"app_id"`
	Success bool                  `json:"success"`
	Error   string                `json:"error,omitempty"`
	Updated *metadata.HubcapUpdate `json:"updated,omitempty"`
}

// MetadataExplainResult combines provider state and local depot plan for one app.
type MetadataExplainResult struct {
	AppID        int                              `json:"app_id"`
	Priority     string                           `json:"priority"`
	Order        []string                         `json:"order"`
	HubcapStatus *metadata.HubcapAppStatus        `json:"hubcap_status,omitempty"`
	HubcapError  string                           `json:"hubcap_error,omitempty"`
	HubcapDepots []string                         `json:"hubcap_depots,omitempty"`
	DepotPlan    depotplan.Plan                   `json:"depot_plan"`
}

// ManifestRepairRequest configures generating and seeding one depot manifest via Hubcap.
type ManifestRepairRequest struct {
	AppID      int    `json:"app_id"`
	DepotID    int    `json:"depot_id"`
	ManifestID string `json:"manifest_id,omitempty"`
}

// ManifestRepairResult reports the result of RepairManifest.
type ManifestRepairResult struct {
	AppID          int    `json:"app_id"`
	DepotID        int    `json:"depot_id"`
	ManifestID     string `json:"manifest_id"`
	CachesWritten  int    `json:"caches_written"`
	PinnedInConfig bool   `json:"pinned_in_config"`
	Warning        string `json:"warning,omitempty"`
}

// GetMetadataOverview returns provider health, server quotas, local budgets, and cache freshness.
func (s *Service) GetMetadataOverview() MetadataOverview {
	priority := config.GetMetadataPriority()
	budget := metadata.RefreshBudgetCounts()
	cacheSnap := metadata.MetadataStatusSnapshot()
	state, _ := config.LoadState()

	overview := MetadataOverview{
		Priority:         priority,
		ProviderOrder:    config.MetadataProviderOrder(priority),
		LastFallback:     state.LastMetadataFallback,
		HubcapBudgetMode: config.GetHubcapBudgetMode(),
		Providers: []ProviderBudgetSnapshot{
			{
				Provider:   config.MetadataPriorityHubcap,
				Configured: config.GetHubcapKey() != "",
				Used:       budget[config.MetadataPriorityHubcap],
				Limit:      metadata.DailyRefreshLimitFor(config.MetadataPriorityHubcap),
				FreshCache: cacheSnap.Hubcap.Fresh,
				StaleCache: cacheSnap.Hubcap.Stale,
			},
			{
				Provider:   config.MetadataPriorityLuaTools,
				Configured: metadata.LuaToolsSessionAvailable(),
				Used:       budget[config.MetadataPriorityLuaTools],
				Limit:      metadata.DailyRefreshLimitFor(config.MetadataPriorityLuaTools),
				FreshCache: cacheSnap.LuaTools.Fresh,
				StaleCache: cacheSnap.LuaTools.Stale,
			},
			{
				Provider:   config.MetadataPriorityRyuu,
				Configured: config.GetRyuuKey() != "",
				Used:       budget[config.MetadataPriorityRyuu],
				Limit:      metadata.DailyRefreshLimitFor(config.MetadataPriorityRyuu),
				FreshCache: cacheSnap.Ryuu.Fresh,
				StaleCache: cacheSnap.Ryuu.Stale,
			},
		},
	}

	if config.GetHubcapKey() != "" {
		if health, err := metadata.FetchHubcapHealth(); err == nil {
			overview.HubcapHealth = health
		} else {
			overview.HubcapHealthError = err.Error()
		}
		if stats, err := metadata.FetchHubcapAccountStats(); err == nil {
			overview.HubcapStats = stats
		} else {
			overview.HubcapStatsError = err.Error()
		}
		if usage, err := metadata.FetchHubcapGenerationUsage(); err == nil {
			overview.HubcapGenUsage = usage
		} else {
			overview.HubcapGenError = err.Error()
		}
	}
	return overview
}

// GetHubcapContents lists depot manifests inside a Hubcap package without downloading the ZIP.
func (s *Service) GetHubcapContents(appID int) (*metadata.HubcapManifestContents, error) {
	if appID <= 0 {
		return nil, fmt.Errorf("invalid AppID %d", appID)
	}
	return metadata.FetchHubcapManifestContents(appID)
}

// CheckHubcapUpdates compares managed apps against Hubcap and stored baselines.
func (s *Service) CheckHubcapUpdates() ([]metadata.HubcapUpdate, error) {
	if config.GetHubcapKey() == "" {
		return nil, fmt.Errorf("Hubcap API key is not configured")
	}
	apps, err := handoff.ListUnlockedApps()
	if err != nil {
		return nil, fmt.Errorf("could not read managed apps: %w", err)
	}
	if len(apps) == 0 {
		return nil, nil
	}
	return metadata.CheckHubcapUpdates(apps), nil
}

// ApplyHubcapUpdates re-runs handoff (without auto-install) for each specified AppID
// and refreshes its stored Hubcap snapshot.
func (s *Service) ApplyHubcapUpdates(appIDs []int, ignoreBudget bool) []HubcapApplyResult {
	results := make([]HubcapApplyResult, 0, len(appIDs))
	for _, appID := range appIDs {
		if appID <= 0 {
			continue
		}
		name, _, dlcIDs, dlcNames := resolveAppMetadata(appID)
		_, err := handoff.PerformHandoff(handoff.HandoffOptions{
			AppID:                appID,
			AppName:              name,
			DLCAppIDs:            dlcIDs,
			DLCDetails:           dlcNames,
			MetadataPriority:     config.MetadataPriorityHubcap,
			IgnoreMetadataBudget: ignoreBudget || handoff.IgnoreMetadataBudgetFromEnv(),
		})
		if err != nil {
			results = append(results, HubcapApplyResult{
				AppID:   appID,
				Success: false,
				Error:   err.Error(),
			})
			continue
		}
		updated := metadata.CheckHubcapUpdate(appID)
		results = append(results, HubcapApplyResult{
			AppID:   appID,
			Success: true,
			Updated: &updated,
		})
	}
	return results
}

// ExplainMetadata returns provider coverage and local depot readiness for appID.
func (s *Service) ExplainMetadata(appID int) (MetadataExplainResult, error) {
	if appID <= 0 {
		return MetadataExplainResult{}, fmt.Errorf("invalid AppID %d", appID)
	}
	priority := config.GetMetadataPriority()
	res := MetadataExplainResult{
		AppID:     appID,
		Priority:  priority,
		Order:     config.MetadataProviderOrder(priority),
		DepotPlan: depotplan.Load(appID, nil, runtime.GOOS),
	}
	if config.GetHubcapKey() != "" {
		if status, err := metadata.FetchHubcapAppStatus(appID); err == nil {
			res.HubcapStatus = status
		} else {
			res.HubcapError = err.Error()
		}
		if contents, err := metadata.FetchHubcapManifestContents(appID); err == nil && contents != nil {
			covered := make([]string, 0, len(contents.Manifests))
			for _, item := range contents.Manifests {
				covered = append(covered, item.DepotID)
			}
			res.HubcapDepots = covered
		}
	}
	return res, nil
}

// RepairManifest generates one depot manifest via Hubcap and seeds Steam's depot cache.
func (s *Service) RepairManifest(req ManifestRepairRequest) (ManifestRepairResult, error) {
	if req.AppID <= 0 || req.DepotID <= 0 {
		return ManifestRepairResult{}, fmt.Errorf("AppID and DepotID must be positive")
	}
	manifestID := strings.TrimSpace(req.ManifestID)
	if manifestID == "" {
		for _, path := range install.GetSLSsteamConfigPaths() {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				continue
			}
			if value, ok := install.ParseSLSConfig(string(data)).GetMapEntry("ManifestIds", strconv.Itoa(req.DepotID)); ok {
				manifestID = strings.TrimSpace(value)
			}
			break
		}
	}
	if manifestID == "" {
		return ManifestRepairResult{}, fmt.Errorf("no manifest ID configured for depot %d; specify manifest_id", req.DepotID)
	}

	data, err := metadata.FetchHubcapGeneratedManifest(req.DepotID, manifestID)
	if err != nil {
		return ManifestRepairResult{}, err
	}
	written := handoff.SaveManifestToDepotCache(req.DepotID, manifestID, data)
	if written == 0 {
		return ManifestRepairResult{}, fmt.Errorf("generated manifest could not be written to any Steam depot cache directory")
	}

	res := ManifestRepairResult{
		AppID:         req.AppID,
		DepotID:       req.DepotID,
		ManifestID:    manifestID,
		CachesWritten: written,
	}
	if cfgPath, cfgErr := handoff.ResolveConfigFile(); cfgErr == nil {
		if content, readErr := os.ReadFile(cfgPath); readErr == nil {
			mgr := install.ParseSLSConfig(string(content))
			if mgr.SetMapEntry("ManifestIds", strconv.Itoa(req.DepotID), manifestID) {
				if saveErr := mgr.SaveWithBackup(cfgPath); saveErr != nil {
					res.Warning = fmt.Sprintf("manifest seeded but could not be pinned: %v", saveErr)
				} else {
					res.PinnedInConfig = true
				}
			}
		}
	}
	return res, nil
}

// RequestRyuu submits a game, update, or branch request to Ryuu.
func (s *Service) RequestRyuu(kind string, appID int, branch string) (string, error) {
	if appID <= 0 {
		return "", fmt.Errorf("invalid AppID %d", appID)
	}
	branch = strings.TrimSpace(branch)
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "request":
		return metadata.RequestRyuuGame(appID)
	case "update", "request-update":
		return metadata.RequestRyuuUpdate(appID, branch)
	case "branch", "request-branch":
		return metadata.RequestRyuuBranch(appID, branch)
	default:
		return "", fmt.Errorf("unknown Ryuu request kind %q", kind)
	}
}

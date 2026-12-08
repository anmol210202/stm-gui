package appservice

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"stm/internal/cloud"
	"stm/internal/cloudready"
	"stm/internal/config"
	"stm/internal/handoff"
	"stm/internal/metadata"
	"stm/internal/steam"
)

// CloudOverview aggregates CloudRedirect status, hook readiness, config, and queued publishes.
type CloudOverview struct {
	Status       *cloud.CloudStatus   `json:"status"`
	Ready        cloudready.Status    `json:"ready"`
	Config       *cloud.CloudConfig   `json:"config,omitempty"`
	PendingQueue []cloud.QueuedPublish `json:"pending_queue,omitempty"`
}

// ExcludeOwnedResult summarizes owned/family-shared game exclusion.
type ExcludeOwnedResult struct {
	PublicFamilyAccounts int `json:"public_family_accounts"`
	OwnedAppsCached      int `json:"owned_apps_cached"`
	RemovedCount         int `json:"removed_count"`
}

// PruneItem describes one unmanaged remote CloudRedirect folder evaluated by prune.
type PruneItem struct {
	AppID      int    `json:"app_id"`
	AppName    string `json:"app_name"`
	FileCount  int    `json:"file_count"`
	HasPayload bool   `json:"has_payload"`
	Action     string `json:"action"` // would_remove, removed, kept_with_data, failed
	Error      string `json:"error,omitempty"`
}

// PruneReport summarizes a dry-run or live prune across remote CloudRedirect folders.
type PruneReport struct {
	AccountID        string      `json:"account_id"`
	Provider         string      `json:"provider"`
	DryRun           bool        `json:"dry_run"`
	ManagedCount     int         `json:"managed_count"`
	RemoteCount      int         `json:"remote_count"`
	PrunedCount      int         `json:"pruned_count"`
	KeptWithData     int         `json:"kept_with_data"`
	FailedCount      int         `json:"failed_count"`
	Items            []PruneItem `json:"items"`
}

// GetCloudOverview inspects CloudRedirect state, optionally blocking on a remote scan.
func (s *Service) GetCloudOverview(waitScan bool, timeout time.Duration) (CloudOverview, error) {
	if waitScan {
		if timeout > 0 {
			if _, err := cloud.ScanCloudAppsWithTimeout(timeout); err != nil && err != cloud.ErrScanInProgress {
				return CloudOverview{}, err
			}
		} else {
			if _, err := cloud.ScanCloudApps(); err != nil && err != cloud.ErrScanInProgress {
				return CloudOverview{}, err
			}
		}
	}

	status, err := cloud.GetCloudStatus()
	if err != nil {
		return CloudOverview{}, err
	}
	cfg, _ := cloud.GetCloudConfig()
	queue, _ := cloud.PendingPublishes()
	ready := cloudready.ApplyOverride(cloudready.Check())

	return CloudOverview{
		Status:       status,
		Ready:        ready,
		Config:       cfg,
		PendingQueue: queue,
	}, nil
}

// ScanCloudApps forces a synchronous CloudRedirect remote scan.
func (s *Service) ScanCloudApps(timeout time.Duration) (*cloud.CloudScanResult, error) {
	if timeout > 0 {
		return cloud.ScanCloudAppsWithTimeout(timeout)
	}
	return cloud.ScanCloudApps()
}

// StartCloudOAuth runs PKCE OAuth login for gdrive or onedrive with cancellable ctx.
func (s *Service) StartCloudOAuth(ctx context.Context, provider string, onAuthURL func(string)) (*cloud.LoginResult, error) {
	return cloud.LoginWithDeps(provider, cloud.LoginDeps{
		Context:   ctx,
		OnAuthURL: onAuthURL,
	})
}

// LogoutCloud removes local CloudRedirect OAuth tokens without deleting local saves.
func (s *Service) LogoutCloud(provider string, all bool) ([]*cloud.LogoutResult, error) {
	if all && strings.TrimSpace(provider) != "" {
		return nil, fmt.Errorf("specify either a provider or all, not both")
	}
	if all {
		return cloud.LogoutAll()
	}
	target := strings.TrimSpace(provider)
	if target == "" {
		if cfg, err := cloud.GetCloudConfig(); err == nil {
			target = cloud.CloudSyncProvider(cfg)
		}
		if target == "" {
			return nil, fmt.Errorf("no remote provider is configured; specify gdrive or onedrive")
		}
	}
	res, err := cloud.Logout(target)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, nil
	}
	return []*cloud.LogoutResult{res}, nil
}

// SetCloudStatsSync enables or disables CloudRedirect achievement/playtime sync.
func (s *Service) SetCloudStatsSync(enabled bool) error {
	return cloud.SetStatsSync(enabled)
}

// ExcludeFromCloud removes base AppIDs from SLSsteam AdditionalApps while preserving DLCs/depots.
func (s *Service) ExcludeFromCloud(appIDs []int) (int, error) {
	return handoff.ExcludeFromCloudMany(appIDs)
}

// ExcludeOwnedFromCloud detects owned and family-shared apps and excludes them from AdditionalApps.
func (s *Service) ExcludeOwnedFromCloud(webToken string) (ExcludeOwnedResult, error) {
	games := make(map[int]string)
	var accounts []uint32

	if apiKey := config.GetSteamAPIKey(); apiKey != "" {
		owned, ids := steam.FamilyOwnedGames(apiKey)
		accounts = ids
		for appID, name := range owned {
			games[appID] = name
		}
	}
	token := strings.TrimSpace(webToken)
	if token != "" {
		shared, err := steam.FamilySharedGames(token)
		if err != nil {
			return ExcludeOwnedResult{}, fmt.Errorf("Steam Family lookup failed: %w", err)
		}
		for appID, name := range shared {
			games[appID] = name
		}
	}
	if len(games) == 0 {
		return ExcludeOwnedResult{}, fmt.Errorf("no owned or family-shared games were returned; configure a Steam Web API key or pass a Store webapi_token")
	}

	appIDs := make([]int, 0, len(games))
	for appID := range games {
		appIDs = append(appIDs, appID)
	}
	sort.Ints(appIDs)

	removed, err := handoff.ExcludeFromCloudMany(appIDs)
	if err != nil {
		return ExcludeOwnedResult{}, err
	}
	if err := config.SetFamilyOwnedAppIDs(games); err != nil {
		return ExcludeOwnedResult{}, err
	}

	return ExcludeOwnedResult{
		PublicFamilyAccounts: len(accounts),
		OwnedAppsCached:      len(games),
		RemovedCount:         removed,
	}, nil
}

// PruneCloudFolders previews (dryRun=true) or deletes (dryRun=false) stale unmanaged remote folders.
func (s *Service) PruneCloudFolders(accountID string, dryRun, force bool) (PruneReport, error) {
	provider, err := cloud.RemoteProvider()
	if err != nil {
		return PruneReport{}, err
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		_, discovered, scanErr := cloud.ListCloudApps(provider)
		if scanErr != nil {
			return PruneReport{}, fmt.Errorf("could not discover CloudRedirect account: %w", scanErr)
		}
		accountID = discovered
	}
	if accountID == "" {
		return PruneReport{}, fmt.Errorf("could not discover CloudRedirect account; specify account_id")
	}

	managedIDs, err := handoff.ListUnlockedApps()
	if err != nil {
		return PruneReport{}, fmt.Errorf("could not read SLSsteam AdditionalApps: %w", err)
	}
	managed := make(map[int]bool, len(managedIDs))
	for _, id := range managedIDs {
		managed[id] = true
	}

	remoteIDs, err := cloud.RemoteAppIDs(accountID)
	if err != nil {
		return PruneReport{}, fmt.Errorf("could not list remote CloudRedirect apps: %w", err)
	}

	report := PruneReport{
		AccountID:    accountID,
		Provider:     provider,
		DryRun:       dryRun,
		ManagedCount: len(managed),
		RemoteCount:  len(remoteIDs),
		Items:        make([]PruneItem, 0),
	}

	for _, appID := range remoteIDs {
		if managed[appID] {
			continue
		}
		name := metadata.ResolveAppName(appID)
		if name == "" {
			name = fmt.Sprintf("AppID %d", appID)
		}

		files, fileErr := cloud.RemoteAppFiles(appID, accountID)
		if fileErr != nil {
			report.FailedCount++
			report.Items = append(report.Items, PruneItem{
				AppID:   appID,
				AppName: name,
				Action:  "failed",
				Error:   fileErr.Error(),
			})
			continue
		}

		hasPayload := false
		for _, file := range files {
			if filepath.Base(file) != "state.cloudredirect" {
				hasPayload = true
				break
			}
		}
		if hasPayload && !force {
			report.KeptWithData++
			report.Items = append(report.Items, PruneItem{
				AppID:      appID,
				AppName:    name,
				FileCount:  len(files),
				HasPayload: true,
				Action:     "kept_with_data",
			})
			continue
		}

		if dryRun {
			report.PrunedCount++
			report.Items = append(report.Items, PruneItem{
				AppID:      appID,
				AppName:    name,
				FileCount:  len(files),
				HasPayload: hasPayload,
				Action:     "would_remove",
			})
			continue
		}

		var delErr error
		if provider == "gdrive" {
			_, delErr = cloud.DeleteRemoteFolder(appID, accountID)
		} else {
			delErr = cloud.DeleteRemoteApp(appID, accountID)
		}
		if delErr != nil {
			report.FailedCount++
			report.Items = append(report.Items, PruneItem{
				AppID:      appID,
				AppName:    name,
				FileCount:  len(files),
				HasPayload: hasPayload,
				Action:     "failed",
				Error:      delErr.Error(),
			})
			continue
		}

		report.PrunedCount++
		report.Items = append(report.Items, PruneItem{
			AppID:      appID,
			AppName:    name,
			FileCount:  len(files),
			HasPayload: hasPayload,
			Action:     "removed",
		})
	}

	return report, nil
}

// SyncCloudApps pulls remote CloudRedirect saves for selected or all managed apps.
func (s *Service) SyncCloudApps(appIDs []int, syncAll bool, accountID string, force bool) ([]*cloud.SyncResult, error) {
	if syncAll && len(appIDs) > 0 {
		return nil, fmt.Errorf("use either syncAll or explicit AppIDs, not both")
	}
	if !syncAll && len(appIDs) == 0 {
		return nil, fmt.Errorf("specify AppIDs or syncAll")
	}

	managed := make(map[int]bool)
	if ids, err := handoff.ListUnlockedApps(); err == nil {
		for _, id := range ids {
			managed[id] = true
		}
	}

	targetIDs := appIDs
	if syncAll {
		var err error
		targetIDs, err = handoff.ListUnlockedApps()
		if err != nil {
			return nil, err
		}
	} else if !force {
		for _, appID := range targetIDs {
			if !managed[appID] {
				return nil, fmt.Errorf("AppID %d is not in SLSsteam AdditionalApps; pass force=true to sync anyway", appID)
			}
		}
	}

	results := make([]*cloud.SyncResult, 0, len(targetIDs))
	for _, appID := range targetIDs {
		res, err := cloud.SyncRemoteApp(appID, accountID)
		if err != nil {
			results = append(results, &cloud.SyncResult{
				Success: false,
				AppID:   appID,
				Message: err.Error(),
			})
			continue
		}
		results = append(results, res)
	}
	return results, nil
}

// PublishCloudApps pushes local CloudRedirect saves for the given AppIDs.
func (s *Service) PublishCloudApps(appIDs []int, accountID string) ([]*cloud.PublishResult, error) {
	if len(appIDs) == 0 {
		return nil, fmt.Errorf("specify at least one AppID")
	}
	results := make([]*cloud.PublishResult, 0, len(appIDs))
	for _, appID := range appIDs {
		res, err := cloud.PublishLocalApp(appID, accountID)
		if err != nil {
			results = append(results, &cloud.PublishResult{
				Success: false,
				AppID:   appID,
				Message: err.Error(),
			})
			continue
		}
		results = append(results, res)
	}
	return results, nil
}

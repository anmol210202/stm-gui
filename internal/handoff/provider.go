package handoff

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"stm/internal/config"
	"stm/internal/metadata"
	providerpkg "stm/internal/provider"
)

func resolveLuaToolsMetadata(opts *HandoffOptions) string {
	return resolveProviderLuaMetadata(opts, "lua.tools", fetchLuaToolsManifest)
}

func resolveRyuuMetadata(opts *HandoffOptions) string {
	if strings.TrimSpace(opts.RyuuBranch) != "" {
		manifest, err := metadata.FetchRyuuManifestBranch(opts.AppID, opts.RyuuBranch, opts.IgnoreMetadataBudget)
		if err != nil {
			return fmt.Sprintf("Ryuu metadata unavailable: %v", err)
		}
		return applyProviderManifest(opts, manifest)
	}
	return resolveProviderLuaMetadata(opts, "Ryuu", fetchRyuuManifest)
}

func resolveProviderLuaMetadata(opts *HandoffOptions, label string, fetch func(int, bool) (*metadata.LuaToolsManifest, error)) string {
	manifest, err := fetch(opts.AppID, opts.IgnoreMetadataBudget)
	if err != nil {
		return fmt.Sprintf("%s metadata unavailable: %v", label, err)
	}
	return applyProviderManifest(opts, manifest)
}

func applyProviderManifest(opts *HandoffOptions, manifest *metadata.LuaToolsManifest) string {
	if manifest == nil {
		return ""
	}
	warning := manifest.Warning

	mergeDepotMetadata(opts.DepotKeys, opts.ManifestIDs, manifest.DepotKeys, manifest.ManifestIDs)
	for appID, token := range manifest.AppTokens {
		if opts.AppTokens[appID] == "" {
			opts.AppTokens[appID] = token
		}
	}

	known := make(map[int]bool, len(opts.DLCAppIDs))
	for _, appID := range opts.DLCAppIDs {
		known[appID] = true
	}
	for _, appID := range manifest.ExtraAppIDs {
		if !known[appID] {
			known[appID] = true
			opts.DLCAppIDs = append(opts.DLCAppIDs, appID)
		}
	}
	for appID, name := range manifest.ExtraAppNames {
		if known[appID] && metadata.IsPlaceholderDLCName(appID, opts.DLCDetails[appID]) {
			opts.DLCDetails[appID] = name
		}
	}
	return warning
}

func resolveMRCIDs(manifestIDs map[int]string, known map[string]string) map[string]string {
	resolved := make(map[string]string)
	seen := make(map[string]bool)
	manifests := make([]string, 0, len(manifestIDs))

	for _, manifestID := range manifestIDs {
		manifestID = strings.TrimSpace(manifestID)
		if manifestID == "" || seen[manifestID] {
			continue
		}
		seen[manifestID] = true
		if code := strings.TrimSpace(known[manifestID]); code != "" && code != manifestID {
			resolved[manifestID] = code
			continue
		}
		manifests = append(manifests, manifestID)
	}
	sort.Strings(manifests)

	const maxWorkers = 4
	workers := maxWorkers
	if len(manifests) < workers {
		workers = len(manifests)
	}
	if workers == 0 {
		return resolved
	}

	jobs := make(chan string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for manifestID := range jobs {
				code, err := fetchMRC(manifestID)
				if err != nil || code == "" {
					continue
				}
				mu.Lock()
				resolved[manifestID] = code
				mu.Unlock()
			}
		}()
	}
	for _, manifestID := range manifests {
		jobs <- manifestID
	}
	close(jobs)
	wg.Wait()
	return resolved
}

func validDepotKey(keyHex string) bool {
	if len(keyHex) != 64 {
		return false
	}
	_, err := hex.DecodeString(keyHex)
	return err == nil
}

func saveDepotMetadata(appID int, appName string, depotKeys, manifestIDs map[int]string) (int, int, error) {
	ks, err := metadata.LoadKeyStore()
	if err != nil {
		return 0, 0, fmt.Errorf("failed loading depot key store: %w", err)
	}

	keysAdded := 0
	for depotID, keyHex := range depotKeys {
		if depotID <= 0 || !validDepotKey(keyHex) {
			continue
		}
		if _, exists := ks.GetDepotKey(depotID); !exists {
			keysAdded++
		}
		ks.SetDepotKey(depotID, keyHex)
	}

	manifestsAdded := 0
	for depotID, manifestGID := range manifestIDs {
		if depotID <= 0 || manifestGID == "" {
			continue
		}
		if _, exists := ks.GetManifestID(depotID); !exists {
			manifestsAdded++
		}
		ks.SetManifestID(depotID, manifestGID)
	}

	if appName != "" {
		ks.SetAppName(appID, appName)
	}

	if err := ks.Save(); err != nil {
		return 0, 0, fmt.Errorf("failed saving depot key store: %w", err)
	}
	return keysAdded, manifestsAdded, nil
}

type depotMetadataResult struct {
	manifestsSeeded int
	hubcapStatus    string
	luaToolsStatus  string
	ryuuStatus      string
	priority        string
	fallback        string
	warning         string
	luaDLCIDs       []int
}

func resolveDepotMetadata(opts *HandoffOptions) depotMetadataResult {
	res := depotMetadataResult{priority: config.ResolveMetadataPriority(opts.MetadataPriority)}
	order := config.MetadataProviderOrder(res.priority)

	var hubcapPkg *metadata.HubcapPackage
	var skipped []string
	covered := false
	for idx, provider := range order {
		var status string
		var ready bool
		var reason string
		switch provider {
		case config.MetadataPriorityHubcap:
			status, ready, reason, hubcapPkg = applyHubcapMetadata(opts)
			res.hubcapStatus = status
		case config.MetadataPriorityLuaTools:
			var dlcIDs []int
			status, ready, reason, dlcIDs = applyLuaToolsMetadata(opts)
			res.luaToolsStatus = status
			res.luaDLCIDs = append(res.luaDLCIDs, dlcIDs...)
		case config.MetadataPriorityRyuu:
			var dlcIDs []int
			status, ready, reason, dlcIDs = applyRyuuMetadata(opts)
			res.ryuuStatus = status
			res.luaDLCIDs = append(res.luaDLCIDs, dlcIDs...)
		}
		if ready {
			covered = true
			break
		}
		if reason != "" {
			skipped = append(skipped, fmt.Sprintf("%s: %s", providerLabel(provider), reason))
		}
		if idx == 0 && reason != "" {
			res.fallback = fmt.Sprintf("%s: %s", providerLabel(provider), reason)
		}
	}

	preseedDepotCache()
	res.manifestsSeeded = copyLocalManifests(opts.ManifestIDs)
	if hubcapPkg != nil {
		for depotID, manifestGID := range opts.ManifestIDs {
			if opts.PreservePins && opts.PinnedManifests[depotID] != "" {
				continue
			}
			if hasDepotManifest(depotID, manifestGID) {
				continue
			}
			data, ok := hubcapPkg.ManifestFiles[depotID]
			if !ok || len(data) == 0 {
				continue
			}
			res.manifestsSeeded += saveManifestToDepotCache(depotID, manifestGID, data)
		}
	}
	if !covered {
		res.warning = strings.Join(skipped, "; ")
	}
	return res
}

func providerLabel(provider string) string {
	return providerpkg.DescriptorFor(provider).Name
}

func hubcapPreflightCoverage(opts *HandoffOptions) (bool, string, error) {
	if opts == nil || opts.NoProviderPreflight {
		return true, "", nil
	}
	selected := requiredSelectedDepots(opts)
	if len(selected) == 0 {
		return true, "", nil
	}
	for id := range selected {
		if opts.DepotKeys[id] != "" && opts.ManifestIDs[id] != "" {
			delete(selected, id)
		}
	}
	for _, depot := range metadata.ResolveDepotCatalog(opts.AppID) {
		if depot.Shared {
			delete(selected, depot.ID)
		}
	}
	if len(selected) == 0 {
		return true, "", nil
	}
	status, err := fetchHubcapAppStatus(opts.AppID)
	if err != nil {
		return true, "", err
	}
	if !status.ManifestFileExists {
		return false, fmt.Sprintf("Hubcap has no manifest for AppID %d", opts.AppID), nil
	}
	contents, err := fetchHubcapContents(opts.AppID)
	if err != nil {
		return true, "", err
	}
	covered := make(map[int]bool, len(contents.Manifests))
	for _, item := range contents.Manifests {
		id, err := strconv.Atoi(strings.TrimSpace(item.DepotID))
		if err == nil && id > 0 {
			covered[id] = true
		}
	}
	var missing []int
	for id := range selected {
		if !covered[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		sort.Ints(missing)
		return false, fmt.Sprintf("Hubcap manifest does not cover selected depot(s) %v", missing), nil
	}
	return true, fmt.Sprintf("Hubcap manifest covers %d selected depot(s)", len(selected)), nil
}

func applyHubcapMetadata(opts *HandoffOptions) (string, bool, string, *metadata.HubcapPackage) {
	hubcapKey := config.GetHubcapKey()
	if hubcapKey == "" {
		return "skipped (no API key)", false, "skipped (no API key)", nil
	}
	if opts.HubcapMode == "lua" || opts.HubcapMode == "lua-base" {
		luaOpts := cloneHandoffOptions(opts)
		manifest, err := metadata.FetchHubcapLua(opts.AppID, opts.HubcapMode == "lua-base", opts.IgnoreMetadataBudget)
		if err != nil {
			status := fmt.Sprintf("unavailable: %v", err)
			return status, false, status, nil
		}
		_ = checkHubcapSnapshot(opts.AppID)
		warning := applyProviderManifest(luaOpts, manifest)
		mergeHandoffOptions(opts, luaOpts)
		if opts.SelectionAuthoritative {
			filterSelectedDepotMaps(opts)
		}
		ready := metadataCoversSelectedDepots(opts)
		status := fmt.Sprintf("applied %d depot key(s) and %d manifest ID(s)", len(luaOpts.DepotKeys), len(luaOpts.ManifestIDs))
		if warning != "" {
			status += "; " + warning
		}
		reason := ""
		if !ready {
			reason = "insufficient coverage for selected depots"
		}
		return status, ready, reason, nil
	}

	preflightNote := ""
	if ok, detail, err := hubcapPreflightCoverage(opts); err == nil {
		if !ok {
			return "preflight: " + detail, false, detail, nil
		}
		preflightNote = detail
	}

	pkg, err := fetchHubcapPackage(opts.AppID, hubcapKey, opts.IgnoreMetadataBudget)
	if err != nil {
		status := fmt.Sprintf("unavailable: %v", err)
		return status, false, status, nil
	}
	_ = checkHubcapSnapshot(opts.AppID)

	status := "checked (no metadata for this app)"
	reason := "no metadata for this app"
	if preflightNote != "" {
		status = preflightNote + "; " + status
	}
	ready := false
	if len(pkg.DepotKeys) > 0 || len(pkg.ManifestIDs) > 0 {
		mergeDepotMetadata(opts.DepotKeys, opts.ManifestIDs, pkg.DepotKeys, pkg.ManifestIDs)
		ready = metadataCoversSelectedDepots(opts)
		status = fmt.Sprintf("applied %d depot key(s) and %d manifest ID(s)", len(pkg.DepotKeys), len(pkg.ManifestIDs))
		if !ready {
			reason = "insufficient coverage for selected depots"
		}
	}
	if pkg.Warning != "" {
		status += "; " + pkg.Warning
		if !ready {
			reason += "; " + pkg.Warning
		}
	}
	return status, ready, reason, pkg
}

func applyLuaToolsMetadata(opts *HandoffOptions) (string, bool, string, []int) {
	if !metadata.LuaToolsSessionAvailable() {
		return "skipped (no session)", false, "skipped (no session)", nil
	}
	return applyLuaLikeMetadata(opts, resolveLuaToolsMetadata)
}

func applyRyuuMetadata(opts *HandoffOptions) (string, bool, string, []int) {
	if strings.TrimSpace(config.GetRyuuKey()) == "" {
		return "skipped (no auth key)", false, "skipped (no auth key)", nil
	}
	return applyLuaLikeMetadata(opts, resolveRyuuMetadata)
}

func applyLuaLikeMetadata(opts *HandoffOptions, resolve func(*HandoffOptions) string) (string, bool, string, []int) {
	luaOpts := cloneHandoffOptions(opts)
	warning := resolve(luaOpts)
	dlcIDs := append([]int(nil), luaOpts.DLCAppIDs...)
	mergeHandoffOptions(opts, luaOpts)
	if opts.SelectionAuthoritative {
		filterSelectedDepotMaps(opts)
	}

	ready := metadataCoversSelectedDepots(opts)
	status := fmt.Sprintf("applied %d depot key(s) and %d manifest ID(s)", len(luaOpts.DepotKeys), len(luaOpts.ManifestIDs))
	if warning != "" {
		status += "; " + warning
	}
	reason := ""
	if !ready {
		reason = "insufficient coverage for selected depots"
		if warning != "" {
			reason += "; " + warning
		}
	}
	return status, ready, reason, dlcIDs
}

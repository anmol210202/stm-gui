package handoff

import (
	"strconv"
	"strings"

	"stm/internal/install"
	"stm/internal/metadata"
)

func filterSelectedDepotMaps(opts *HandoffOptions) {
	if len(opts.SelectedDepots) == 0 {
		return
	}
	keep := func(depotID int) bool {
		return opts.SelectedDepots[depotID]
	}
	for id := range opts.DepotKeys {
		if !keep(id) {
			delete(opts.DepotKeys, id)
		}
	}
	for id := range opts.ManifestIDs {
		if !keep(id) {
			delete(opts.ManifestIDs, id)
		}
	}
	for id := range opts.PinnedManifests {
		if !keep(id) {
			delete(opts.PinnedManifests, id)
		}
	}
	for id := range opts.LocalManifestFiles {
		if !keep(id) {
			delete(opts.LocalManifestFiles, id)
		}
	}
}

func filterBlacklistedDepots(opts *HandoffOptions) {
	for _, depotID := range opts.BlacklistedDepots {
		if depotID <= 0 {
			continue
		}
		delete(opts.DepotKeys, depotID)
		delete(opts.ManifestIDs, depotID)
		delete(opts.PinnedManifests, depotID)
		delete(opts.LocalManifestFiles, depotID)
		if opts.SelectedDepots != nil {
			opts.SelectedDepots[depotID] = false
		}
	}
}

func resetSourceDepotBlacklist(opts *HandoffOptions, mgr *install.SLSConfigManager, catalog []metadata.AppDepot) {
	if strings.TrimSpace(opts.ImportSource) == "" {
		return
	}
	for _, depot := range catalog {
		if depot.ID > 0 {
			mgr.RemoveAppID("DepotBlacklist", depot.ID)
		}
	}
}

func applyBlacklistedDepots(opts *HandoffOptions, mgr *install.SLSConfigManager) {
	for _, depotID := range opts.BlacklistedDepots {
		if depotID <= 0 {
			continue
		}
		mgr.AddAppID("DepotBlacklist", depotID)
		mgr.RemoveAppID("AdditionalDepots", depotID)
		mgr.RemoveMapEntry("ManifestIds", strconv.Itoa(depotID))
		mgr.RemoveMapEntry("DecryptionKeys", strconv.Itoa(depotID))
	}
}

func pruneUnselectedContent(opts *HandoffOptions, mgr *install.SLSConfigManager, catalog []metadata.AppDepot) {
	if !opts.PreserveUnlistedDLCs {
		selectedDLCs := make(map[int]bool, len(opts.DLCAppIDs))
		for _, id := range opts.DLCAppIDs {
			selectedDLCs[id] = true
		}
		for dlcID := range mgr.GetDLCData(opts.AppID) {
			if selectedDLCs[dlcID] {
				continue
			}
			mgr.RemoveAppID("AdditionalApps", dlcID)
			mgr.RemoveAppID("AdditionalDepots", dlcID)
			mgr.RemoveMapEntry("ManifestIds", strconv.Itoa(dlcID))
			mgr.RemoveMapEntry("DecryptionKeys", strconv.Itoa(dlcID))
		}
	}

	if opts.SelectedDepots == nil {
		return
	}
	syncDepotBlacklist(opts, mgr, catalog)
	for _, depot := range catalog {
		if depot.Shared || opts.SelectedDepots[depot.ID] {
			continue
		}
		mgr.RemoveAppID("AdditionalDepots", depot.ID)
		mgr.RemoveMapEntry("ManifestIds", strconv.Itoa(depot.ID))
		mgr.RemoveMapEntry("DecryptionKeys", strconv.Itoa(depot.ID))
	}
}

// syncDepotBlacklist prevents Steam from requesting depots the user did not
// select. Without this, SLSsteam can still auto-add an appinfo depot and fail
// with "Missing decryption key" after the key was pruned.
func syncDepotBlacklist(opts *HandoffOptions, mgr *install.SLSConfigManager, catalog []metadata.AppDepot) {
	known := make(map[int]bool, len(catalog))
	for _, depot := range catalog {
		known[depot.ID] = true
		selected, ok := opts.SelectedDepots[depot.ID]
		if !ok {
			continue
		}
		if depot.Shared || selected {
			mgr.RemoveAppID("DepotBlacklist", depot.ID)
			continue
		}
		mgr.AddAppID("DepotBlacklist", depot.ID)
	}
	for depotID, selected := range opts.SelectedDepots {
		if known[depotID] {
			continue
		}
		if selected {
			mgr.RemoveAppID("DepotBlacklist", depotID)
			continue
		}
		mgr.AddAppID("DepotBlacklist", depotID)
	}
}

func installPrerequisiteIssues(opts HandoffOptions, mrcs map[string]string, manifestsSeeded int) []string {
	var issues []string
	usableDepots := 0
	for depotID, manifestID := range opts.ManifestIDs {
		manifestID = strings.TrimSpace(manifestID)
		if depotID <= 0 || manifestID == "" {
			continue
		}
		if validDepotKey(opts.DepotKeys[depotID]) || hasDepotManifest(depotID, manifestID) {
			usableDepots++
		}
	}
	if usableDepots == 0 {
		issues = append(issues, "no download-ready depot: a depot needs a manifest ID plus a decryption key or cached manifest file")
	}
	if len(mrcs) == 0 && manifestsSeeded == 0 {
		issues = append(issues, "no manifest request code was resolved and no manifest file was seeded")
	}
	return issues
}

func cloneHandoffOptions(opts *HandoffOptions) *HandoffOptions {
	clone := *opts
	clone.DLCAppIDs = append([]int(nil), opts.DLCAppIDs...)
	clone.DLCDetails = cloneIntStringMap(opts.DLCDetails)
	clone.DepotKeys = cloneIntStringMap(opts.DepotKeys)
	clone.ManifestIDs = cloneIntStringMap(opts.ManifestIDs)
	clone.AppTokens = cloneIntStringMap(opts.AppTokens)
	clone.PinnedManifests = cloneIntStringMap(opts.PinnedManifests)
	clone.SelectedDepots = make(map[int]bool, len(opts.SelectedDepots))
	for id, selected := range opts.SelectedDepots {
		clone.SelectedDepots[id] = selected
	}
	clone.LocalManifestFiles = make(map[int][]byte, len(opts.LocalManifestFiles))
	for depotID, data := range opts.LocalManifestFiles {
		clone.LocalManifestFiles[depotID] = append([]byte(nil), data...)
	}
	return &clone
}

func mergeHandoffOptions(dst, src *HandoffOptions) {
	mergeDepotMetadata(dst.DepotKeys, dst.ManifestIDs, src.DepotKeys, src.ManifestIDs)
	for appID, token := range src.AppTokens {
		if dst.AppTokens[appID] == "" {
			dst.AppTokens[appID] = token
		}
	}
	if len(src.DLCDetails) > 0 {
		if dst.DLCDetails == nil {
			dst.DLCDetails = make(map[int]string, len(src.DLCDetails))
		}
		for appID, name := range src.DLCDetails {
			if metadata.IsPlaceholderDLCName(appID, dst.DLCDetails[appID]) {
				dst.DLCDetails[appID] = name
			}
		}
	}
	known := make(map[int]bool, len(dst.DLCAppIDs))
	for _, appID := range dst.DLCAppIDs {
		known[appID] = true
	}
	for _, appID := range src.DLCAppIDs {
		if !known[appID] {
			known[appID] = true
			dst.DLCAppIDs = append(dst.DLCAppIDs, appID)
		}
	}
}

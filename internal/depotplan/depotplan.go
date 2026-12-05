// Package depotplan resolves which depots are locally usable and which should
// be selected for the current platform. It is the single source of truth for
// TUI selection, plan output, and handoff required-depot checks.
package depotplan

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/slsapi"
)

// Source identifies where a depot key or manifest came from.
type Source string

const (
	SourceMissing  Source = ""
	SourceConfig   Source = "config"
	SourceKeyStore Source = "keystore"
)

// Value is a credential value with its origin.
type Value struct {
	Value  string
	Source Source
	Stale  bool
}

// Available reports whether a non-empty value is present.
func (v Value) Available() bool {
	return strings.TrimSpace(v.Value) != ""
}

// Depot is a depot plus its local metadata and selection state.
type Depot struct {
	metadata.AppDepot
	Key      Value
	Manifest Value
	Runnable bool
	Native   bool
	Disabled bool
	Selected bool
	Reason   string
}

// Ready reports whether both a key and a manifest are locally available.
func (d Depot) Ready() bool {
	return d.Key.Available() && d.Manifest.Available()
}

// Plan is the resolved depot decision for one app and platform.
type Plan struct {
	AppID        int
	Platform     string
	Depots       []Depot
	Selected     map[int]bool
	Alternatives map[int]bool
	Warnings     []string
}

// KeyReady reports whether a depot has a locally available key.
func (p Plan) KeyReady(depotID int) bool {
	for _, depot := range p.Depots {
		if depot.ID == depotID {
			return depot.Key.Available()
		}
	}
	return false
}

// ManifestReady reports whether a depot has a locally available manifest.
func (p Plan) ManifestReady(depotID int) bool {
	for _, depot := range p.Depots {
		if depot.ID == depotID {
			return depot.Manifest.Available()
		}
	}
	return false
}

// Ready reports whether a depot has both a key and a manifest.
func (p Plan) Ready(depotID int) bool {
	for _, depot := range p.Depots {
		if depot.ID == depotID {
			return depot.Ready()
		}
	}
	return false
}

// SelectedIDs returns a copy of the selected depot set.
func (p Plan) SelectedIDs() map[int]bool {
	result := make(map[int]bool, len(p.Selected))
	for id, selected := range p.Selected {
		result[id] = selected
	}
	return result
}

// Load resolves an app from local state only: Steam appinfo, SLSsteam config,
// the keystore, and cached provider metadata. It performs no network requests.
func Load(appID int, catalog []metadata.AppDepot, platform string) Plan {
	if platform == "" {
		platform = runtime.GOOS
	}
	if len(catalog) == 0 {
		catalog = metadata.ResolveDepotCatalog(appID)
	}

	keys, manifests, blacklisted := loadConfigured(appID)
	loadKeyStore(keys, manifests)

	local := metadata.LoadLocalProviderMetadata(appID)
	mergeLocal(keys, local.Keys, local.KeySources, local.KeyStale)
	mergeLocal(manifests, local.Manifests, local.ManifestSources, local.ManifestStale)

	for _, depot := range catalog {
		if depot.Blacklisted {
			blacklisted[depot.ID] = true
		}
	}

	plan := Build(appID, catalog, platform, keys, manifests, blacklisted)
	plan.Warnings = append(plan.Warnings, local.Warnings...)
	plan.Warnings = dedupeStrings(plan.Warnings)
	return plan
}

// Build applies the selection policy to a depot catalog and credential maps.
func Build(appID int, catalog []metadata.AppDepot, platform string, keys, manifests map[int]Value, blacklisted map[int]bool) Plan {
	if platform == "" {
		platform = runtime.GOOS
	}
	plan := Plan{
		AppID:        appID,
		Platform:     platform,
		Depots:       make([]Depot, 0, len(catalog)),
		Selected:     make(map[int]bool, len(catalog)),
		Alternatives: make(map[int]bool),
	}

	for _, item := range catalog {
		depot := Depot{
			AppDepot: item,
			Key:      keys[item.ID],
			Manifest: manifests[item.ID],
			Runnable: item.RunsOn(platform),
			Native:   item.NativeOn(platform),
			Disabled: blacklisted[item.ID],
		}
		switch {
		case depot.Disabled:
			depot.Selected = false
			depot.Reason = "disabled in DepotBlacklist"
		case !depot.Runnable:
			depot.Selected = false
			depot.Reason = "not runnable on " + platform
		default:
			depot.Selected = true
		}
		plan.Depots = append(plan.Depots, depot)
		plan.Selected[depot.ID] = depot.Selected
	}

	applyBasePolicy(&plan)
	return plan
}

func applyBasePolicy(plan *Plan) {
	baseIndexes := make([]int, 0, len(plan.Depots))
	for i := range plan.Depots {
		depot := &plan.Depots[i]
		if depot.Role == "base" && len(depot.OSList) > 0 {
			baseIndexes = append(baseIndexes, i)
		}
	}
	if len(baseIndexes) == 0 {
		return
	}

	nativeIndexes := make([]int, 0, len(baseIndexes))
	alternativeIndexes := make([]int, 0, len(baseIndexes))
	for _, index := range baseIndexes {
		if plan.Depots[index].Native {
			nativeIndexes = append(nativeIndexes, index)
		} else {
			alternativeIndexes = append(alternativeIndexes, index)
		}
	}
	if len(nativeIndexes) == 0 {
		return
	}

	nativeReady := false
	nativeIDs := make([]string, 0, len(nativeIndexes))
	for _, index := range nativeIndexes {
		depot := &plan.Depots[index]
		nativeIDs = append(nativeIDs, strconv.Itoa(depot.ID))
		if !depot.Disabled && depot.Ready() {
			nativeReady = true
		}
	}

	readyAlternatives := make([]int, 0, len(alternativeIndexes))
	disabledReadyAlternatives := make([]int, 0, len(alternativeIndexes))
	for _, index := range alternativeIndexes {
		depot := &plan.Depots[index]
		if !depot.Runnable || !depot.Ready() {
			continue
		}
		if depot.Disabled {
			disabledReadyAlternatives = append(disabledReadyAlternatives, index)
			continue
		}
		readyAlternatives = append(readyAlternatives, index)
	}

	if !nativeReady && len(readyAlternatives) > 0 {
		for _, index := range baseIndexes {
			depot := &plan.Depots[index]
			switch {
			case depot.Disabled:
				depot.Selected = false
				depot.Reason = "disabled in DepotBlacklist"
			case depot.Native:
				depot.Selected = false
				depot.Reason = "native base has no local key/manifest"
			case depot.Ready():
				depot.Selected = true
				depot.Reason = "selected via Proton because the native base has no metadata"
			default:
				depot.Selected = false
				depot.Reason = "alternate platform base has no metadata"
			}
			plan.Selected[depot.ID] = depot.Selected
			if !depot.Selected && !depot.Disabled && !depot.Shared {
				plan.Alternatives[depot.ID] = true
			}
		}
		names := make([]string, 0, len(readyAlternatives))
		for _, index := range readyAlternatives {
			names = append(names, strconv.Itoa(plan.Depots[index].ID))
		}
		plan.Warnings = append(plan.Warnings,
			fmt.Sprintf("Native %s base depot(s) %s have no local key/manifest; using depot(s) %s via Proton",
				plan.Platform, strings.Join(nativeIDs, ", "), strings.Join(names, ", ")))
		return
	}

	for _, index := range alternativeIndexes {
		depot := &plan.Depots[index]
		if depot.Disabled {
			continue
		}
		depot.Selected = false
		depot.Reason = "alternate platform base; native base is preferred"
		plan.Selected[depot.ID] = false
		plan.Alternatives[depot.ID] = true
	}

	if nativeReady {
		return
	}
	if len(disabledReadyAlternatives) > 0 {
		ids := make([]string, 0, len(disabledReadyAlternatives))
		for _, index := range disabledReadyAlternatives {
			ids = append(ids, strconv.Itoa(plan.Depots[index].ID))
		}
		plan.Warnings = append(plan.Warnings,
			fmt.Sprintf("Native %s base depot(s) %s have no local key/manifest; depot(s) %s have metadata but are disabled in DepotBlacklist",
				plan.Platform, strings.Join(nativeIDs, ", "), strings.Join(ids, ", ")))
		return
	}
	plan.Warnings = append(plan.Warnings,
		fmt.Sprintf("Native %s base depot(s) %s have no local key/manifest", plan.Platform, strings.Join(nativeIDs, ", ")))
}

func loadConfigured(appID int) (map[int]Value, map[int]Value, map[int]bool) {
	keys := make(map[int]Value)
	manifests := make(map[int]Value)
	blacklisted := make(map[int]bool)

	configPath := filepath.Join(slsapi.ResolveSLSConfigDir(), "config.yaml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return keys, manifests, blacklisted
	}
	mgr := install.ParseSLSConfig(string(data))
	for idText, key := range mgr.GetMapEntries("DecryptionKeys") {
		id, err := strconv.Atoi(strings.TrimSpace(idText))
		if err == nil && id > 0 && strings.TrimSpace(key) != "" {
			keys[id] = Value{Value: key, Source: SourceConfig}
		}
	}
	for idText, manifest := range mgr.GetMapEntries("ManifestIds") {
		id, err := strconv.Atoi(strings.TrimSpace(idText))
		if err == nil && id > 0 && strings.TrimSpace(manifest) != "" {
			manifests[id] = Value{Value: manifest, Source: SourceConfig}
		}
	}
	for _, id := range mgr.GetAppIDs("DepotBlacklist") {
		if id > 0 {
			blacklisted[id] = true
		}
	}
	return keys, manifests, blacklisted
}

func loadKeyStore(keys, manifests map[int]Value) {
	store, err := metadata.LoadKeyStore()
	if err != nil || store == nil {
		return
	}
	for idText, key := range store.DepotKeys {
		id, err := strconv.Atoi(strings.TrimSpace(idText))
		if err != nil || id <= 0 || strings.TrimSpace(key) == "" {
			continue
		}
		if _, exists := keys[id]; !exists {
			keys[id] = Value{Value: key, Source: SourceKeyStore}
		}
	}
	for idText, manifest := range store.ManifestIDs {
		id, err := strconv.Atoi(strings.TrimSpace(idText))
		if err != nil || id <= 0 || strings.TrimSpace(manifest) == "" {
			continue
		}
		if _, exists := manifests[id]; !exists {
			manifests[id] = Value{Value: manifest, Source: SourceKeyStore}
		}
	}
}

func mergeLocal(dst map[int]Value, values map[int]string, sources map[int]string, stale map[int]bool) {
	for id, value := range values {
		if id <= 0 || strings.TrimSpace(value) == "" {
			continue
		}
		if _, exists := dst[id]; exists {
			continue
		}
		dst[id] = Value{
			Value:  value,
			Source: Source(sources[id]),
			Stale:  stale[id],
		}
	}
}

func dedupeStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

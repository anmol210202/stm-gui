package planner

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"

	"stm/internal/assurance"
	"stm/internal/depotplan"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/slsapi"
)

type DepotPlan struct {
	DepotID        string `json:"depot_id"`
	KeyReady       bool   `json:"key_ready"`
	ManifestReady  bool   `json:"manifest_ready"`
	KeySource      string `json:"key_source,omitempty"`
	ManifestSource string `json:"manifest_source,omitempty"`
	Selected       bool   `json:"selected,omitempty"`
	Runnable       bool   `json:"runnable,omitempty"`
	Native         bool   `json:"native,omitempty"`
}

type Plan struct {
	AppID             int         `json:"app_id"`
	Name              string      `json:"name,omitempty"`
	Type              string      `json:"type,omitempty"`
	Language          string      `json:"language,omitempty"`
	DLCIDs            []int       `json:"dlc_ids,omitempty"`
	Depots            []DepotPlan `json:"depots"`
	Registered        bool        `json:"registered"`
	SavesReady        bool        `json:"saves_ready"`
	AchievementsReady bool        `json:"achievements_ready"`
	InstallState      string      `json:"install_state"`
	InstallDetail     string      `json:"install_detail,omitempty"`
	Actions           []string    `json:"actions,omitempty"`
	Warnings          []string    `json:"warnings,omitempty"`
}

type Input struct {
	AppID            int
	Name             string
	Type             string
	Language         string
	DLCIDs           []int
	DepotIDs         []int
	Keys             map[string]string
	ManifestIDs      map[string]string
	ConfigKeys       map[string]string
	ConfigManifests  map[string]string
	CachedKeys       map[string]string
	CachedManifests  map[string]string
	CachedKeySources map[string]string
	CachedManSources map[string]string
	SelectedDepots   map[string]bool
	DepotWarnings    []string
	RegisteredAppIDs []int
	Saves            assurance.SaveStatus
	Achievements     assurance.AchievementStatus
	Install          *handoff.NativeInstallStatus
	InstallErr       error
}

func Collect(appID int, name, appType string, dlcIDs []int, language string) Input {
	input := Input{
		AppID:            appID,
		Name:             name,
		Type:             appType,
		Language:         language,
		DLCIDs:           dlcIDs,
		Keys:             map[string]string{},
		ManifestIDs:      map[string]string{},
		ConfigKeys:       map[string]string{},
		ConfigManifests:  map[string]string{},
		CachedKeys:       map[string]string{},
		CachedManifests:  map[string]string{},
		CachedKeySources: map[string]string{},
		CachedManSources: map[string]string{},
		SelectedDepots:   map[string]bool{},
		Saves:            assurance.CheckSaves(),
		Achievements:     assurance.CheckAchievements(appID, dlcIDs),
	}

	if input.Name == "" {
		input.Name = metadata.ResolveAppName(appID)
	}
	if input.Language == "" {
		input.Language = "english"
	}
	catalog := metadata.ResolveDepotCatalog(appID)
	plan := depotplan.Load(appID, catalog, runtime.GOOS)
	for _, depot := range plan.Depots {
		if depot.ID > 0 {
			input.DepotIDs = append(input.DepotIDs, depot.ID)
			id := strconv.Itoa(depot.ID)
			input.SelectedDepots[id] = depot.Selected
			if depot.Key.Available() {
				input.CachedKeys[id] = depot.Key.Value
				input.CachedKeySources[id] = string(depot.Key.Source)
			}
			if depot.Manifest.Available() {
				input.CachedManifests[id] = depot.Manifest.Value
				input.CachedManSources[id] = string(depot.Manifest.Source)
			}
		}
	}
	input.DepotWarnings = append(input.DepotWarnings, plan.Warnings...)

	if ks, err := metadata.LoadKeyStore(); err == nil && ks != nil {
		for id, key := range ks.DepotKeys {
			input.Keys[id] = key
		}
		for id, manifest := range ks.ManifestIDs {
			input.ManifestIDs[id] = manifest
		}
	}

	configPath := filepath.Join(slsapi.ResolveSLSConfigDir(), "config.yaml")
	if data, err := os.ReadFile(configPath); err == nil {
		mgr := install.ParseSLSConfig(string(data))
		for id, key := range mgr.GetMapEntries("DecryptionKeys") {
			input.ConfigKeys[id] = key
		}
		for id, manifest := range mgr.GetMapEntries("ManifestIds") {
			input.ConfigManifests[id] = manifest
		}
		input.RegisteredAppIDs = append(input.RegisteredAppIDs, mgr.GetAppIDs("AppIds")...)
		input.RegisteredAppIDs = append(input.RegisteredAppIDs, mgr.GetAppIDs("AdditionalApps")...)
	}

	input.Install, input.InstallErr = handoff.InstallStatus(appID)
	return input
}

func Build(input Input) Plan {
	plan := Plan{
		AppID:             input.AppID,
		Name:              input.Name,
		Type:              input.Type,
		Language:          input.Language,
		DLCIDs:            append([]int(nil), input.DLCIDs...),
		Depots:            []DepotPlan{},
		Registered:        containsAppID(input.RegisteredAppIDs, input.AppID),
		SavesReady:        input.Saves.Ready,
		AchievementsReady: input.Achievements.Ready,
		InstallState:      "unknown",
		Actions:           []string{},
		Warnings:          []string{},
	}
	if plan.Language == "" {
		plan.Language = "english"
	}
	sort.Ints(plan.DLCIDs)

	depotIDs := map[string]bool{strconv.Itoa(input.AppID): true}
	for _, id := range input.DLCIDs {
		if id > 0 {
			depotIDs[strconv.Itoa(id)] = true
		}
	}
	for _, id := range input.DepotIDs {
		if id > 0 {
			depotIDs[strconv.Itoa(id)] = true
		}
	}
	for id := range depotIDs {
		key := input.Keys[id]
		keySource := ""
		if key == "" {
			key = input.ConfigKeys[id]
			if key != "" {
				keySource = string(depotplan.SourceConfig)
			}
		} else {
			keySource = string(depotplan.SourceKeyStore)
		}
		if key == "" {
			key = input.CachedKeys[id]
			if key != "" {
				keySource = input.CachedKeySources[id]
			}
		}
		manifest := input.ManifestIDs[id]
		manifestSource := ""
		if manifest == "" {
			manifest = input.ConfigManifests[id]
			if manifest != "" {
				manifestSource = string(depotplan.SourceConfig)
			}
		} else {
			manifestSource = string(depotplan.SourceKeyStore)
		}
		if manifest == "" {
			manifest = input.CachedManifests[id]
			if manifest != "" {
				manifestSource = input.CachedManSources[id]
			}
		}
		plan.Depots = append(plan.Depots, DepotPlan{
			DepotID:        id,
			KeyReady:       key != "",
			ManifestReady:  manifest != "",
			KeySource:      keySource,
			ManifestSource: manifestSource,
			Selected:       input.SelectedDepots[id],
		})
	}
	sort.Slice(plan.Depots, func(i, j int) bool {
		left, leftErr := strconv.Atoi(plan.Depots[i].DepotID)
		right, rightErr := strconv.Atoi(plan.Depots[j].DepotID)
		if leftErr == nil && rightErr == nil {
			return left < right
		}
		return plan.Depots[i].DepotID < plan.Depots[j].DepotID
	})

	baseID := strconv.Itoa(input.AppID)
	baseKey := input.Keys[baseID]
	if baseKey == "" {
		baseKey = input.ConfigKeys[baseID]
	}
	baseManifest := input.ManifestIDs[baseID]
	if baseManifest == "" {
		baseManifest = input.ConfigManifests[baseID]
	}
	if !plan.Registered || baseKey == "" {
		plan.addAction(fmt.Sprintf("stage this app with 'stm game add %d'", input.AppID))
	}
	if baseKey == "" {
		plan.addAction(fmt.Sprintf("resolve depot keys with 'stm game add %d' (Hubcap/LuaTools/MRC)", input.AppID))
	}
	if baseManifest == "" {
		plan.addAction(fmt.Sprintf("seed manifests with 'stm game add %d'", input.AppID))
	}
	if len(input.DLCIDs) > 0 {
		plan.addAction(fmt.Sprintf("include %d DLC AppID(s) in the add/repair handoff", len(input.DLCIDs)))
	}

	if !plan.SavesReady {
		plan.addAction("repair CloudRedirect with 'stm system doctor --fix', then restart Steam via ~/.local/bin/steam")
	}
	if !plan.AchievementsReady {
		plan.addAction(fmt.Sprintf("enable MaxSchemaTries or set a Steam Web API key, then run 'stm game repair %d'", input.AppID))
	}

	if input.Install != nil {
		plan.InstallState = "queued"
		plan.InstallDetail = input.Install.Detail
		switch {
		case input.Install.Complete:
			plan.InstallState = "installed"
			plan.addAction(fmt.Sprintf("verify with 'stm game verify %d', then run optional 'stm game post %d'", input.AppID, input.AppID))
		case input.Install.Started:
			plan.InstallState = "downloading"
			plan.addAction(fmt.Sprintf("wait for Steam to finish, then run 'stm game post %d'", input.AppID))
		default:
			plan.addAction(fmt.Sprintf("queue the native download with 'stm game add %d --install'", input.AppID))
		}
	} else {
		plan.addAction(fmt.Sprintf("inspect install state with 'stm game verify %d'", input.AppID))
	}
	if input.InstallErr != nil {
		plan.InstallState = "failed"
		plan.InstallDetail = input.InstallErr.Error()
		plan.Warnings = append(plan.Warnings, input.InstallErr.Error())
		plan.addAction(fmt.Sprintf("retry staging with 'stm game repair %d' or 'stm game add %d --install'", input.AppID, input.AppID))
	}

	plan.Warnings = append(plan.Warnings, input.Saves.Warnings...)
	plan.Warnings = append(plan.Warnings, input.Achievements.Warnings...)
	plan.Warnings = append(plan.Warnings, input.DepotWarnings...)
	plan.Warnings = appendUnique(plan.Warnings,
		fmt.Sprintf("Steam controls depot language selection (%s); set it in Steam > Settings > Downloads before installing", plan.Language))
	return plan
}

func (p *Plan) addAction(action string) {
	for _, existing := range p.Actions {
		if existing == action {
			return
		}
	}
	p.Actions = append(p.Actions, action)
}

func appendUnique(values []string, additions ...string) []string {
	for _, addition := range additions {
		if addition == "" {
			continue
		}
		found := false
		for _, existing := range values {
			if existing == addition {
				found = true
				break
			}
		}
		if !found {
			values = append(values, addition)
		}
	}
	return values
}

func containsAppID(ids []int, want int) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

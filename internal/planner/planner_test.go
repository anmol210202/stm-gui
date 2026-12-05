package planner

import (
	"errors"
	"strings"
	"testing"

	"stm/internal/assurance"
	"stm/internal/handoff"
)

func readyStatuses() (assurance.SaveStatus, assurance.AchievementStatus) {
	return assurance.SaveStatus{
		Status:    assurance.Status{Ready: true},
		AccountID: "123",
	}, assurance.AchievementStatus{
		Status:        assurance.Status{Ready: true},
		SchemaPresent: map[int]bool{620: true},
	}
}

func TestBuildReadyPlan(t *testing.T) {
	saves, achievements := readyStatuses()
	input := Input{
		AppID:            620,
		Name:             "Portal 2",
		Type:             "game",
		Language:         "english",
		DLCIDs:           []int{621},
		Keys:             map[string]string{"620": "key"},
		ManifestIDs:      map[string]string{"620": "manifest"},
		RegisteredAppIDs: []int{620, 621},
		Saves:            saves,
		Achievements:     achievements,
		Install: &handoff.NativeInstallStatus{
			Started: true,
			Detail:  "downloading",
		},
	}

	plan := Build(input)
	if !plan.SavesReady || !plan.AchievementsReady {
		t.Fatalf("expected ready release gates: %+v", plan)
	}
	if !plan.Registered {
		t.Fatal("expected app to be registered")
	}
	if plan.InstallState != "downloading" {
		t.Fatalf("unexpected install state: %q", plan.InstallState)
	}
	if len(plan.Depots) != 2 {
		t.Fatalf("expected base and DLC depot rows, got %+v", plan.Depots)
	}
	joined := strings.Join(plan.Actions, "\n")
	for _, want := range []string{"1 DLC AppID(s)", "wait for Steam to finish", "stm game post 620"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected action %q in %q", want, joined)
		}
	}
	if strings.Contains(joined, "stm game add 620") {
		t.Fatalf("ready app should not need another staging action: %q", joined)
	}
	if !strings.Contains(strings.Join(plan.Warnings, "\n"), "language selection") {
		t.Fatal("expected a language selection note")
	}
}

func TestBuildUnreadyPlanAddsRepairActions(t *testing.T) {
	saves, achievements := readyStatuses()
	saves.Ready = false
	saves.Issues = []string{"CloudRedirect is not authenticated"}
	achievements.Ready = false
	achievements.Issues = []string{"achievement schema missing for app 620"}

	plan := Build(Input{
		AppID:        620,
		DLCIDs:       []int{},
		Saves:        saves,
		Achievements: achievements,
		InstallErr:   errors.New("manifest request received 401"),
	})

	if plan.InstallState != "failed" {
		t.Fatalf("unexpected install state: %q", plan.InstallState)
	}
	joined := strings.Join(plan.Actions, "\n")
	for _, want := range []string{"stm game repair", "stm game repair 620", "stm game add 620 --install"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected action %q in %q", want, joined)
		}
	}
	if !strings.Contains(strings.Join(plan.Warnings, "\n"), "manifest request received 401") {
		t.Fatal("expected install error warning")
	}
}

func TestBuildFiltersUnrelatedDepots(t *testing.T) {
	plan := Build(Input{
		AppID:       620,
		DLCIDs:      []int{621},
		Keys:        map[string]string{"620": "key", "6860": "other-key"},
		ManifestIDs: map[string]string{"620": "manifest", "6860": "other-manifest"},
	})
	if len(plan.Depots) != 2 {
		t.Fatalf("expected only app and DLC depots, got %+v", plan.Depots)
	}
	for _, depot := range plan.Depots {
		if depot.DepotID != "620" && depot.DepotID != "621" {
			t.Fatalf("unexpected unrelated depot in plan: %+v", depot)
		}
	}
}

func TestBuildIncludesDepotCatalog(t *testing.T) {
	plan := Build(Input{
		AppID:       620,
		DLCIDs:      []int{621},
		DepotIDs:    []int{621, 622, 623},
		Keys:        map[string]string{"621": "key", "622": "key", "6860": "other-key"},
		ManifestIDs: map[string]string{"623": "manifest", "6860": "other-manifest"},
	})
	if len(plan.Depots) != 4 {
		t.Fatalf("expected app, DLC, and catalog depots, got %+v", plan.Depots)
	}
	seen := make(map[string]DepotPlan, len(plan.Depots))
	for _, depot := range plan.Depots {
		seen[depot.DepotID] = depot
	}
	if _, ok := seen["6860"]; ok {
		t.Fatalf("unrelated depot leaked into plan: %+v", plan.Depots)
	}
	if !seen["621"].KeyReady || !seen["622"].KeyReady {
		t.Fatalf("expected catalog keys to be reported: %+v", plan.Depots)
	}
	if !seen["623"].ManifestReady {
		t.Fatalf("expected catalog manifest to be reported: %+v", plan.Depots)
	}
}

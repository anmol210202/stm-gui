package depotplan

import (
	"strings"
	"testing"

	"stm/internal/metadata"
)

func readyValue() Value {
	return Value{Value: "value", Source: SourceKeyStore}
}

func baseDepot(id int, os string) metadata.AppDepot {
	return metadata.AppDepot{ID: id, Role: "base", OSList: []string{os}}
}

func TestBuildPrefersReadyNativeBase(t *testing.T) {
	catalog := []metadata.AppDepot{
		baseDepot(1, "linux"),
		baseDepot(2, "windows"),
		baseDepot(3, "macos"),
	}
	plan := Build(100, catalog, "linux",
		map[int]Value{1: readyValue(), 2: readyValue()},
		map[int]Value{1: readyValue(), 2: readyValue()},
		nil,
	)

	if !plan.Selected[1] {
		t.Fatal("expected native linux base to be selected")
	}
	if plan.Selected[2] || plan.Selected[3] {
		t.Fatalf("expected alternate platform bases to be unselected: %+v", plan.Selected)
	}
	if !plan.Alternatives[2] {
		t.Fatal("expected windows base to be marked as an alternative")
	}
}

func TestBuildFallsBackToReadyProtonBase(t *testing.T) {
	catalog := []metadata.AppDepot{
		baseDepot(1, "linux"),
		baseDepot(2, "windows"),
		baseDepot(3, "macos"),
	}
	plan := Build(100, catalog, "linux",
		map[int]Value{2: readyValue()},
		map[int]Value{2: readyValue()},
		nil,
	)

	if plan.Selected[1] {
		t.Fatal("unready native base should not be selected when a ready proton base exists")
	}
	if !plan.Selected[2] {
		t.Fatal("expected ready windows base to be selected via proton")
	}
	if plan.Selected[3] {
		t.Fatal("macos base must not be selected on linux")
	}
	if len(plan.Warnings) == 0 || !strings.Contains(strings.Join(plan.Warnings, "\n"), "via Proton") {
		t.Fatalf("expected proton fallback warning, got %v", plan.Warnings)
	}
}

func TestBuildKeepsNativeWhenNothingIsReady(t *testing.T) {
	catalog := []metadata.AppDepot{
		baseDepot(1, "linux"),
		baseDepot(2, "windows"),
	}
	plan := Build(100, catalog, "linux", nil, nil, nil)

	if !plan.Selected[1] {
		t.Fatal("expected native base to remain selected when nothing has metadata")
	}
	if plan.Selected[2] {
		t.Fatal("windows base should remain unselected")
	}
	if len(plan.Warnings) == 0 || !strings.Contains(strings.Join(plan.Warnings, "\n"), "no local key/manifest") {
		t.Fatalf("expected missing-native warning, got %v", plan.Warnings)
	}
}

func TestBuildRespectsDisabledProtonBase(t *testing.T) {
	catalog := []metadata.AppDepot{
		baseDepot(1, "linux"),
		baseDepot(2, "windows"),
	}
	plan := Build(100, catalog, "linux",
		map[int]Value{2: readyValue()},
		map[int]Value{2: readyValue()},
		map[int]bool{2: true},
	)

	if !plan.Selected[1] {
		t.Fatal("expected native base to stay selected when the proton alternative is disabled")
	}
	if plan.Selected[2] {
		t.Fatal("disabled windows base must not be selected")
	}
	joined := strings.Join(plan.Warnings, "\n")
	if !strings.Contains(joined, "disabled in DepotBlacklist") {
		t.Fatalf("expected disabled-alternative warning, got %v", plan.Warnings)
	}
}

func TestBuildSelectsWindowsOnlyAppOnLinux(t *testing.T) {
	catalog := []metadata.AppDepot{baseDepot(2, "windows")}
	plan := Build(100, catalog, "linux", nil, nil, nil)

	if !plan.Selected[2] {
		t.Fatal("expected windows-only app to select its base depot on linux via proton")
	}
}

func TestBuildDoesNotSelectMacOSOnLinux(t *testing.T) {
	catalog := []metadata.AppDepot{baseDepot(3, "macos")}
	plan := Build(100, catalog, "linux", nil, nil, nil)

	if plan.Selected[3] {
		t.Fatal("macos base must not be selected on linux")
	}
}

func TestBuildKeepsMultipleSamePlatformBases(t *testing.T) {
	catalog := []metadata.AppDepot{
		baseDepot(1, "linux"),
		baseDepot(2, "linux"),
	}
	plan := Build(100, catalog, "linux", nil, nil, nil)

	if !plan.Selected[1] || !plan.Selected[2] {
		t.Fatalf("expected both linux base depots selected, got %+v", plan.Selected)
	}
}

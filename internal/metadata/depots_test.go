package metadata

import "testing"

func TestParseDepotNodeRolesAndSizes(t *testing.T) {
	node := &binaryVDFNode{children: map[string]*binaryVDFNode{
		"dlcappid": {number: 2109300},
		"config":   {children: map[string]*binaryVDFNode{"oslist": {value: "windows,linux"}}},
		"manifests": {children: map[string]*binaryVDFNode{
			"public": {children: map[string]*binaryVDFNode{
				"size":     {value: "10733473822"},
				"download": {value: "10027244512"},
			}},
		}},
	}}
	depot := parseDepotNode(2050655, node)
	if depot.Role != "dlc" || depot.DLCAppID != 2109300 {
		t.Fatalf("unexpected DLC depot: %+v", depot)
	}
	if depot.Size != 10733473822 || depot.Download != 10027244512 {
		t.Fatalf("unexpected sizes: %+v", depot)
	}
	if len(depot.OSList) != 2 || depot.OSList[0] != "windows" || depot.OSList[1] != "linux" {
		t.Fatalf("unexpected oslist: %+v", depot.OSList)
	}

	shared := parseDepotNode(228988, &binaryVDFNode{children: map[string]*binaryVDFNode{
		"sharedinstall": {number: 1},
		"depotfromapp":  {value: "228980"},
	}})
	if shared.Role != "shared" || !shared.Shared || shared.DepotFromApp != 228980 {
		t.Fatalf("unexpected shared depot: %+v", shared)
	}
}

func TestAppDepotRunsOn(t *testing.T) {
	cases := []struct {
		name     string
		osList   []string
		platform string
		want     bool
	}{
		{"unknown os", nil, "linux", true},
		{"windows on linux via proton", []string{"windows"}, "linux", true},
		{"windows on windows", []string{"windows"}, "windows", true},
		{"macos on linux", []string{"macos"}, "linux", false},
		{"macos on darwin", []string{"macosx"}, "darwin", true},
		{"linux on windows", []string{"linux"}, "windows", false},
		{"mixed compatible", []string{"windows", "linux"}, "linux", true},
		{"android on desktop", []string{"android"}, "linux", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			depot := AppDepot{OSList: tc.osList}
			if got := depot.RunsOn(tc.platform); got != tc.want {
				t.Fatalf("RunsOn(%q) = %v, want %v", tc.platform, got, tc.want)
			}
		})
	}
}

func TestAppDepotNativeOn(t *testing.T) {
	cases := []struct {
		osList   []string
		platform string
		want     bool
	}{
		{[]string{"linux"}, "linux", true},
		{[]string{"windows"}, "linux", false},
		{[]string{"windows", "linux"}, "linux", true},
		{[]string{"macosx"}, "darwin", true},
		{nil, "linux", false},
	}
	for _, tc := range cases {
		depot := AppDepot{OSList: tc.osList}
		if got := depot.NativeOn(tc.platform); got != tc.want {
			t.Fatalf("NativeOn(%q) for %v = %v, want %v", tc.platform, tc.osList, got, tc.want)
		}
	}
}

func TestHasNativeBase(t *testing.T) {
	catalog := []AppDepot{
		{ID: 1, Role: "base", OSList: []string{"windows"}},
		{ID: 2, Role: "base", OSList: []string{"linux"}},
	}
	if !HasNativeBase(catalog, "linux") {
		t.Fatal("expected native Linux base")
	}
	if HasNativeBase(catalog, "darwin") {
		t.Fatal("unexpected native macOS base")
	}
	if HasNativeBase([]AppDepot{{ID: 3, Role: "dlc", OSList: []string{"linux"}}}, "linux") {
		t.Fatal("DLC depot must not count as native base")
	}
}

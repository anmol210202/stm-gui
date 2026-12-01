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

package metadata

import (
	"strings"
	"testing"
)

func TestParseSteamCMDDepots(t *testing.T) {
	data := []byte(`AppID : 620, change number : 1/0, last change : now
 "620" {
 "common" { "name" "Portal 2" }
 "depots" {
  "621" {
   "config" { "oslist" "windows" }
   "manifests" { "public" { "gid" "111" "size" "100" "download" "90" } }
  }
  "622" {
   "config" { "oslist" "linux" }
   "dlcappid" "900"
   "manifests" { "public" { "gid" "222" "size" "200" "download" "180" } }
  }
  "623" {
   "sharedinstall" "1"
   "manifests" { "public" { "gid" "333" "size" "300" } }
  }
 }
}
`)
	depots, err := parseSteamCMDDepots(620, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(depots) != 3 {
		t.Fatalf("expected 3 depots, got %+v", depots)
	}
	byID := make(map[int]AppDepot)
	for _, depot := range depots {
		byID[depot.ID] = depot
	}
	if got := byID[621]; got.Role != "base" || got.Size != 100 || got.Download != 90 || len(got.OSList) != 1 || got.OSList[0] != "windows" {
		t.Fatalf("unexpected base depot: %+v", got)
	}
	if got := byID[622]; got.Role != "dlc" || got.DLCAppID != 900 || got.Size != 200 {
		t.Fatalf("unexpected DLC depot: %+v", got)
	}
	if got := byID[623]; got.Role != "shared" || !got.Shared || got.Size != 300 {
		t.Fatalf("unexpected shared depot: %+v", got)
	}
}

func TestParseSteamCMDDepotsRequiresAppInfo(t *testing.T) {
	if _, err := parseSteamCMDDepots(620, []byte("no app info here")); err == nil || !strings.Contains(err.Error(), "did not contain") {
		t.Fatalf("expected missing appinfo error, got %v", err)
	}
}

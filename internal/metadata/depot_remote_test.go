package metadata

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFetchAppDepotsCachesSteamCMDAPIResponse(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("STM_DEPOT_METADATA", "auto")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/info/2050650" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"2050650":{"depots":{
			"baselanguages":"english",
			"2050651":{"config":{"oslist":"windows"},"manifests":{"public":{"gid":"1","size":"61570727500","download":"56757068784"}}},
			"2050652":{"config":{"oslist":"windows"},"manifests":{"public":{"gid":"2","size":"67437524207","download":"56898088896"}}},
			"2050655":{"dlcappid":"2109300","manifests":{"public":{"gid":"3","size":"10733473822","download":"10027244512"}}}
		}}}}`)
	}))
	defer server.Close()

	oldURL := steamCMDInfoURL
	steamCMDInfoURL = server.URL + "/info/%d"
	t.Cleanup(func() { steamCMDInfoURL = oldURL })

	meta, err := FetchAppDepots(2050650)
	if err != nil {
		t.Fatalf("FetchAppDepots failed: %v", err)
	}
	if meta.Source != "steamcmd-api" || len(meta.Depots) != 3 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	if meta.Depots[0].Role != "base" || meta.Depots[1].Role != "base" {
		t.Fatalf("unexpected base depots: %+v", meta.Depots)
	}
	if meta.Depots[2].Role != "dlc" || meta.Depots[2].DLCAppID != 2109300 {
		t.Fatalf("unexpected DLC depot: %+v", meta.Depots[2])
	}
	if _, err := os.Stat(filepath.Join(home, "state", "stm", "appinfo", "2050650.json")); err != nil {
		t.Fatalf("expected depot cache file: %v", err)
	}

	cached := ResolveAppDepotsMeta(2050650)
	if cached.Source != "cache" || len(cached.Depots) != 3 {
		t.Fatalf("expected cached metadata, got %+v", cached)
	}
}

func TestFetchAppDepotsHonorsDisable(t *testing.T) {
	t.Setenv("STM_DEPOT_METADATA", "off")
	if _, err := FetchAppDepots(2050650); err == nil {
		t.Fatal("expected disabled metadata fetch to fail")
	}
}

func TestDepotMetadataStale(t *testing.T) {
	if DepotMetadataStale(DepotMetadata{Source: "local"}) {
		t.Fatal("local metadata should not be stale")
	}
	if DepotMetadataStale(DepotMetadata{Source: "cache", FetchedAt: time.Now()}) {
		t.Fatal("fresh cache should not be stale")
	}
	if !DepotMetadataStale(DepotMetadata{Source: "cache", FetchedAt: time.Now().Add(-25 * time.Hour)}) {
		t.Fatal("old cache should be stale")
	}
}

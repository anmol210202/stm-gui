package metadata

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckHubcapUpdatesDetectsChangedManifest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", home+"/state")
	t.Setenv("XDG_DATA_HOME", home+"/data")
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("HUBCAP_API_KEY", "test-key")

	updated := "2026-12-01T00:00:00"
	manifestID := "111"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library":
			fmt.Fprintf(w, `{"games":[{"game_id":"620","game_name":"Portal 2","manifest_available":true,"manifest_updated":%q}]}`, updated)
		case "/manifest/620/contents":
			fmt.Fprintf(w, `{"app_id":"620","zip_exists":true,"manifest_count":1,"last_modified":%q,"manifests":[{"depot_id":"621","manifest_id":%q}]}`, updated, manifestID)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	origBase := HubcapBaseURL
	origClient := httpClient
	t.Cleanup(func() {
		HubcapBaseURL = origBase
		httpClient = origClient
		hubcapAPICacheMu.Lock()
		hubcapAPICache = map[string]hubcapAPICacheEntry{}
		hubcapAPICacheMu.Unlock()
		_ = loadHubcapSnapshots()
	})
	HubcapBaseURL = server.URL
	httpClient = server.Client()
	hubcapAPICacheMu.Lock()
	hubcapAPICache = map[string]hubcapAPICacheEntry{}
	hubcapAPICacheMu.Unlock()

	first := CheckHubcapUpdate(620)
	if first.Status != "new" {
		t.Fatalf("first status = %q, want new", first.Status)
	}

	second := CheckHubcapUpdate(620)
	if second.Status != "same" {
		t.Fatalf("second status = %q, want same", second.Status)
	}

	updated = "2026-12-05T00:00:00"
	manifestID = "222"
	hubcapAPICacheMu.Lock()
	hubcapAPICache = map[string]hubcapAPICacheEntry{}
	hubcapAPICacheMu.Unlock()
	third := CheckHubcapUpdate(620)
	if third.Status != "changed" {
		t.Fatalf("third status = %q, want changed", third.Status)
	}
	if len(third.ChangedDepots) != 0 {
		t.Fatalf("first change should only report the timestamp, got depots %+v", third.ChangedDepots)
	}

	updated = "2026-12-06T00:00:00"
	manifestID = "333"
	hubcapAPICacheMu.Lock()
	hubcapAPICache = map[string]hubcapAPICacheEntry{}
	hubcapAPICacheMu.Unlock()
	fourth := CheckHubcapUpdate(620)
	if fourth.Status != "changed" {
		t.Fatalf("fourth status = %q, want changed", fourth.Status)
	}
	if len(fourth.ChangedDepots) != 1 || fourth.ChangedDepots[0] != 621 {
		t.Fatalf("expected changed depot 621, got %+v", fourth.ChangedDepots)
	}
}

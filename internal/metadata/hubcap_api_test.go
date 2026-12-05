package metadata

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHubcapFreeEndpoints(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUBCAP_API_KEY", "test-key")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/health":
			fmt.Fprint(w, `{"status":"healthy","api_version":"v1","components":{"manifest_storage":{"status":"healthy","exists":true}}}`)
		case "/user/stats":
			fmt.Fprint(w, `{"daily_usage":3,"daily_limit":50,"can_make_requests":true}`)
		case "/status/620":
			fmt.Fprint(w, `{"app_id":"620","status":"available","manifest_file_exists":true}`)
		case "/manifest/620/contents":
			fmt.Fprint(w, `{"app_id":"620","zip_exists":true,"manifest_count":1,"manifests":[{"depot_id":"621","manifest_id":"123","filename":"621_123.manifest"}]}`)
		case "/generate/usage":
			fmt.Fprint(w, `{"single":{"usage":1,"limit":20,"remaining":19},"steam_service_ready":true}`)
		case "/library":
			fmt.Fprint(w, `{"games":[{"game_id":"620","game_name":"Portal 2","manifest_available":true}]}`)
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
	})
	HubcapBaseURL = server.URL
	httpClient = server.Client()

	health, err := FetchHubcapHealth()
	if err != nil || health.Status != "healthy" {
		t.Fatalf("health: %+v, %v", health, err)
	}
	stats, err := FetchHubcapAccountStats()
	if err != nil || stats.DailyUsage != 3 || !stats.CanMakeRequests {
		t.Fatalf("stats: %+v, %v", stats, err)
	}
	status, err := FetchHubcapAppStatus(620)
	if err != nil || !status.ManifestFileExists {
		t.Fatalf("status: %+v, %v", status, err)
	}
	contents, err := FetchHubcapManifestContents(620)
	if err != nil || len(contents.Manifests) != 1 || contents.Manifests[0].DepotID != "621" {
		t.Fatalf("contents: %+v, %v", contents, err)
	}
	usage, err := FetchHubcapGenerationUsage()
	if err != nil || usage.Single.Remaining != 19 || !usage.SteamServiceReady {
		t.Fatalf("usage: %+v, %v", usage, err)
	}
	games, err := FetchHubcapLibraryApps([]int{620})
	if err != nil || len(games) != 1 || games[0].GameID != "620" {
		t.Fatalf("library: %+v, %v", games, err)
	}
}

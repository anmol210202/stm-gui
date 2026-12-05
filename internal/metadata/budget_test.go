package metadata

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeRefreshBudget(t *testing.T, counts map[string]int) {
	t.Helper()
	path := refreshBudgetPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(refreshBudget{
		Date:   time.Now().Format("2006-01-02"),
		Counts: counts,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshBudgetCapsAndResetsDaily(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("HUBCAP_API_KEY", "")
	t.Setenv("STM_HUBCAP_BUDGET_MODE", "local")

	path := refreshBudgetPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	data, err := json.Marshal(refreshBudget{
		Date:   yesterday,
		Counts: map[string]int{providerLuaTools: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	if counts := RefreshBudgetCounts(); counts[providerLuaTools] != 0 {
		t.Fatalf("stale budget should reset: %+v", counts)
	}

	for i := 0; i < DailyRefreshLimit; i++ {
		if !allowRefresh(providerHubcap) {
			t.Fatalf("refresh %d should be allowed", i+1)
		}
	}
	if allowRefresh(providerHubcap) {
		t.Fatal("budget should be exhausted")
	}
	if counts := RefreshBudgetCounts(); counts[providerHubcap] != DailyRefreshLimit {
		t.Fatalf("unexpected budget counts: %+v", counts)
	}

	if !allowRefresh(providerLuaTools) {
		t.Fatal("separate provider budgets should not share a cap")
	}
}

func TestRyuuBudgetUsesProviderLimit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("HUBCAP_API_KEY", "")
	limit := DailyRefreshLimitFor(providerRyuu)
	if limit != 40 {
		t.Fatalf("expected Ryuu limit 40, got %d", limit)
	}
	writeRefreshBudget(t, map[string]int{providerRyuu: limit - 1})

	if !allowRefresh(providerRyuu) {
		t.Fatal("expected final Ryuu refresh to be allowed")
	}
	if allowRefresh(providerRyuu) {
		t.Fatal("expected Ryuu budget to be exhausted at its provider limit")
	}
	if counts := RefreshBudgetCounts(); counts[providerRyuu] != limit {
		t.Fatalf("unexpected Ryuu budget counts: %+v", counts)
	}
}

func TestHubcapBudgetModes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("HUBCAP_API_KEY", "test-key")
	writeRefreshBudget(t, map[string]int{})

	oldStats := fetchHubcapBudgetStats
	oldBase := HubcapBaseURL
	t.Cleanup(func() {
		fetchHubcapBudgetStats = oldStats
		HubcapBaseURL = oldBase
	})
	HubcapBaseURL = "https://hubcapmanifest.com/api/v1"
	usage := 22
	calls := 0
	fetchHubcapBudgetStats = func() (*HubcapAccountStats, error) {
		calls++
		return &HubcapAccountStats{DailyUsage: usage, DailyLimit: 25, CanMakeRequests: true}, nil
	}

	t.Setenv("STM_HUBCAP_BUDGET_MODE", "local")
	if !allowRefresh(providerHubcap) || calls != 0 {
		t.Fatalf("local mode should not query server, calls=%d", calls)
	}

	usage = 22
	t.Setenv("STM_HUBCAP_BUDGET_MODE", "server")
	if !allowRefresh(providerHubcap) {
		t.Fatal("server mode should allow usage below limit minus reserve")
	}
	usage = 23
	if allowRefresh(providerHubcap) {
		t.Fatal("server mode should reserve the final two requests")
	}

	t.Setenv("STM_HUBCAP_BUDGET_MODE", "server")
	fetchHubcapBudgetStats = func() (*HubcapAccountStats, error) {
		return nil, fmt.Errorf("unavailable")
	}
	if allowRefresh(providerHubcap) {
		t.Fatal("server mode should fail closed when stats are unavailable")
	}

	t.Setenv("STM_HUBCAP_BUDGET_MODE", "hybrid")
	if !allowRefresh(providerHubcap) {
		t.Fatal("hybrid mode should fall back to the local budget")
	}
}

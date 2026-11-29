package metadata

import (
	"encoding/json"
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
	t.Setenv("HOME", t.TempDir())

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

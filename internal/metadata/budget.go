package metadata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// DailyRefreshLimit leaves headroom below the providers' 25/day limit.
	DailyRefreshLimit = 20

	providerHubcap   = "hubcap"
	providerLuaTools = "luatools"
)

type refreshBudget struct {
	Date   string         `json:"date"`
	Counts map[string]int `json:"counts"`
}

var refreshBudgetMu sync.Mutex

func refreshBudgetPath() string {
	return filepath.Join(cacheRoot(), "refresh_budget.json")
}

func loadRefreshBudget() refreshBudget {
	budget := refreshBudget{Date: time.Now().Format("2006-01-02"), Counts: make(map[string]int)}
	data, err := os.ReadFile(refreshBudgetPath())
	if err == nil {
		if err := json.Unmarshal(data, &budget); err != nil {
			budget = refreshBudget{Date: time.Now().Format("2006-01-02"), Counts: make(map[string]int)}
		}
	}
	if budget.Counts == nil {
		budget.Counts = make(map[string]int)
	}
	if budget.Date != time.Now().Format("2006-01-02") {
		budget = refreshBudget{Date: time.Now().Format("2006-01-02"), Counts: make(map[string]int)}
	}
	return budget
}

func saveRefreshBudget(budget refreshBudget) {
	data, err := json.MarshalIndent(budget, "", "  ")
	if err != nil {
		return
	}
	path := refreshBudgetPath()
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	_ = os.WriteFile(path, data, 0600)
}

func allowRefresh(provider string) bool {
	refreshBudgetMu.Lock()
	defer refreshBudgetMu.Unlock()

	budget := loadRefreshBudget()
	if budget.Counts[provider] >= DailyRefreshLimit {
		return false
	}
	budget.Counts[provider]++
	saveRefreshBudget(budget)
	return true
}

// RefreshBudgetCounts returns today's revalidation counts by provider.
func RefreshBudgetCounts() map[string]int {
	refreshBudgetMu.Lock()
	defer refreshBudgetMu.Unlock()

	budget := loadRefreshBudget()
	return map[string]int{
		providerHubcap:   budget.Counts[providerHubcap],
		providerLuaTools: budget.Counts[providerLuaTools],
	}
}

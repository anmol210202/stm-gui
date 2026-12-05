package metadata

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"stm/internal/config"
)

const (
	// DailyRefreshLimit is the default local budget for providers with a 25/day limit.
	DailyRefreshLimit = 20

	providerHubcap   = "hubcap"
	providerLuaTools = "luatools"
	providerRyuu     = "ryuu"
)

const hubcapBudgetReserve = 2

var fetchHubcapBudgetStats = FetchHubcapAccountStats

var dailyRefreshLimits = map[string]int{
	providerHubcap:   20,
	providerLuaTools: 20,
	providerRyuu:     40,
}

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
	if provider != providerHubcap {
		return allowLocalRefresh(provider)
	}
	switch config.GetHubcapBudgetMode() {
	case config.HubcapBudgetLocal:
		return allowLocalRefresh(provider)
	case config.HubcapBudgetServer:
		allowed, err := hubcapServerAllows()
		if err != nil || !allowed {
			return false
		}
		recordRefresh(provider)
		return true
	default: // hybrid
		allowed, err := hubcapServerAllows()
		if err != nil {
			return allowLocalRefresh(provider)
		}
		if !allowed {
			return false
		}
		recordRefresh(provider)
		return true
	}
}

func hubcapServerAllows() (bool, error) {
	if HubcapBaseURL != "https://hubcapmanifest.com/api/v1" {
		return false, fmt.Errorf("Hubcap server budget requires the official endpoint")
	}
	stats, err := fetchHubcapBudgetStats()
	if err != nil {
		return false, err
	}
	if !stats.CanMakeRequests {
		return false, nil
	}
	if stats.DailyLimit <= 0 {
		return true, nil
	}
	reserve := hubcapBudgetReserve
	if stats.DailyLimit <= reserve {
		reserve = 0
	}
	return stats.DailyUsage < stats.DailyLimit-reserve, nil
}

func allowLocalRefresh(provider string) bool {
	refreshBudgetMu.Lock()
	defer refreshBudgetMu.Unlock()

	limit := DailyRefreshLimitFor(provider)
	budget := loadRefreshBudget()
	if budget.Counts[provider] >= limit {
		return false
	}
	budget.Counts[provider]++
	saveRefreshBudget(budget)
	return true
}

func recordRefresh(provider string) {
	refreshBudgetMu.Lock()
	defer refreshBudgetMu.Unlock()
	budget := loadRefreshBudget()
	budget.Counts[provider]++
	saveRefreshBudget(budget)
}

// RefreshBudgetCounts returns today's revalidation counts by provider.
func RefreshBudgetCounts() map[string]int {
	refreshBudgetMu.Lock()
	defer refreshBudgetMu.Unlock()

	budget := loadRefreshBudget()
	return map[string]int{
		providerHubcap:   budget.Counts[providerHubcap],
		providerLuaTools: budget.Counts[providerLuaTools],
		providerRyuu:     budget.Counts[providerRyuu],
	}
}

// DailyRefreshLimitFor returns the local daily refresh budget for a provider.
func DailyRefreshLimitFor(provider string) int {
	if limit, ok := dailyRefreshLimits[strings.ToLower(strings.TrimSpace(provider))]; ok {
		return limit
	}
	return DailyRefreshLimit
}

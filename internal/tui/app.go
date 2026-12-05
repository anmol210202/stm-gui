package tui

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"stm/internal/appstate"
	"stm/internal/assurance"
	"stm/internal/cheevo"
	"stm/internal/cloud"
	"stm/internal/config"
	"stm/internal/depotplan"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/postinstall"
	"stm/internal/preflight"
	"stm/internal/slsapi"
	"stm/internal/steam"
)

const (
	defaultSeparatorWidth    = 72
	settingsInputPlaceholder = "Paste API key..."
	luaToolsLumenSession     = "available via Lumen session"
)

type tabIndex int

type librarySortMode int

const (
	sortByAppID librarySortMode = iota
	sortByName
	sortByStatus
)

const (
	tabLibrary tabIndex = iota
	tabSearch
	tabStatus
	tabSettings
	tabCloud
)

const fixedPanelHeight = 24

const (
	listAppIDWidth   = 10
	listNameWidth    = 32
	listNameMaxRunes = 30
)

type model struct {
	activeTab tabIndex
	version   string
	width     int
	height    int
	spinner   spinner.Model
	loading   bool
	statusMsg string

	libraryViewport  viewport.Model
	searchViewport   viewport.Model
	statusViewport   viewport.Model
	settingsViewport viewport.Model
	cloudViewport    viewport.Model
	detailsViewport  viewport.Model

	// Library View
	installedApps   []int
	installedNames  map[int]string
	appStates       map[int]appstate.Record
	librarySort     librarySortMode
	selectedLibIdx  int
	libScrollOffset int
	libSearchInput  textinput.Model

	// Search View
	searchInput         textinput.Model
	searchResults       []metadata.SearchItem
	selectedSrcIdx      int
	srcScrollOffset     int
	detailsScrollOffset int
	searchPending       bool
	searchSeq           uint64
	activeDetails       *metadata.GameInfo
	selectedDLCs        map[int]bool
	selectedDepots      map[int]bool
	depotCatalog        []metadata.AppDepot
	depotKeyReady       map[int]bool
	depotManifestReady  map[int]bool
	depotKeySource      map[int]depotplan.Source
	depotManifestSource map[int]depotplan.Source
	depotPlan           depotplan.Plan
	depotCatalogPending bool
	detailsDLCIdx       int
	depotCursor         int
	depotScrollOffset   int
	inDepotView         bool
	inDetailsView       bool

	// System Status
	systemStatus slsapi.SystemStatus

	cloudStatus       *cloud.CloudStatus
	selectedCloudIdx  int
	cloudScrollOffset int
	cloudScanPending  bool

	// Settings & Key Cache
	hubcapKey                string
	ryuuKey                  string
	steamAPIKey              string
	luaToolsToken            string
	luaToolsLogin            *metadata.LuaToolsOAuthLogin
	luaToolsLoginCancel      context.CancelFunc
	luaToolsLoginURL         string
	luaToolsCodeLoginPending bool
	cachedKeys               int
	settingsInput            textinput.Model
	inputtingKey             string
	ignoreMetadataBudget     bool
	metadataPriority         string
	lastMetadataFallback     string
	hubcapUpdates            []metadata.HubcapUpdate
	hubcapUpdatesPending     bool
	hubcapUpdatesChecked     bool
	hubcapUpdatesApplying    bool
	updatesApplyAllConfirm   bool
	inUpdatesView            bool
	updatesShowAll           bool
	updateCursor             int
	hubcapBudget             int
	luaToolsBudget           int
	ryuuBudget               int
}

// Msg types
type searchDoneMsg struct {
	items []metadata.SearchItem
	query string
	seq   uint64
	err   error
}

type detailsDoneMsg struct {
	info *metadata.GameInfo
	err  error
}

type depotCatalogMsg struct {
	appID  int
	depots []metadata.AppDepot
	err    error
}

type packageDoneMsg struct {
	info *metadata.PackageInfo
	err  error
}

type handoffDoneMsg struct {
	res *handoff.HandoffResult
	err error
}

type namesResolvedMsg map[int]string

type hubcapUpdatesDoneMsg struct {
	updates []metadata.HubcapUpdate
	err     error
}

type hubcapUpdatesAppliedMsg struct {
	applied int
	failed  int
	err     error
}

type refreshDoneMsg struct {
	apps          []int
	names         map[int]string
	states        map[int]appstate.Record
	status        slsapi.SystemStatus
	hubcapKey     string
	ryuuKey       string
	steamAPIKey   string
	luaToolsToken string
	cachedKeys    int
	full          bool
	err           error
}

type cloudStatusDoneMsg struct {
	status *cloud.CloudStatus
	err    error
}

type cloudScanDoneMsg struct {
	result *cloud.CloudScanResult
	err    error
}

type cloudSyncDoneMsg struct {
	results []*cloud.SyncResult
	err     error
}

type achievementSchemasDoneMsg struct {
	written int
	err     error
}

type luaToolsBrowserLoginDoneMsg struct {
	login   *metadata.LuaToolsOAuthLogin
	session *metadata.LuaToolsSession
	err     error
}

type luaToolsCodeLoginDoneMsg struct {
	session *metadata.LuaToolsSession
	err     error
}

type appVerifyDoneMsg struct {
	record       appstate.Record
	saves        assurance.SaveStatus
	achievements assurance.AchievementStatus
	err          error
}

type appRepairDoneMsg struct {
	record appstate.Record
	result *handoff.HandoffResult
	err    error
}

type appPostDoneMsg struct {
	appID  int
	result *postinstall.Result
	err    error
}

func (m *model) updateDepotReadiness() {
	appID := 0
	if m.activeDetails != nil {
		appID = m.activeDetails.AppID
	}
	m.depotPlan = depotplan.Load(appID, m.depotCatalog, runtime.GOOS)
	m.depotKeyReady = make(map[int]bool, len(m.depotPlan.Depots))
	m.depotManifestReady = make(map[int]bool, len(m.depotPlan.Depots))
	m.depotKeySource = make(map[int]depotplan.Source, len(m.depotPlan.Depots))
	m.depotManifestSource = make(map[int]depotplan.Source, len(m.depotPlan.Depots))
	for _, depot := range m.depotPlan.Depots {
		m.depotKeyReady[depot.ID] = depot.Key.Available()
		m.depotManifestReady[depot.ID] = depot.Manifest.Available()
		if depot.Key.Available() {
			m.depotKeySource[depot.ID] = depot.Key.Source
		}
		if depot.Manifest.Available() {
			m.depotManifestSource[depot.ID] = depot.Manifest.Source
		}
	}
}

func (m *model) applyDepotCatalog(catalog []metadata.AppDepot) {
	m.depotCatalog = catalog
	m.depotCatalogPending = false
	m.updateDepotReadiness()
	m.selectedDepots = m.depotPlan.SelectedIDs()
	if m.selectedDLCs == nil {
		m.selectedDLCs = make(map[int]bool)
	}
	for _, depot := range m.depotPlan.Depots {
		if depot.Selected && depot.DLCAppID > 0 {
			if _, exists := m.selectedDLCs[depot.DLCAppID]; !exists {
				m.selectedDLCs[depot.DLCAppID] = true
			}
		}
	}
}

func initialModel() model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(ColorNeonCyan)

	ti := textinput.New()
	ti.Prompt = "❯ "
	ti.PromptStyle = lipgloss.NewStyle().Foreground(ColorNeonCyan).Bold(true)
	ti.TextStyle = lipgloss.NewStyle().Foreground(ColorText)
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(ColorOverlay)
	ti.Placeholder = "Search Steam game title or paste AppID..."
	ti.CharLimit = 100
	ti.Width = 44

	si := textinput.New()
	si.Prompt = "❯ "
	si.PromptStyle = lipgloss.NewStyle().Foreground(ColorNeonViolet).Bold(true)
	si.TextStyle = lipgloss.NewStyle().Foreground(ColorText)
	si.PlaceholderStyle = lipgloss.NewStyle().Foreground(ColorOverlay)
	si.Placeholder = settingsInputPlaceholder
	si.CharLimit = 128
	si.Width = 55

	li := textinput.New()
	li.Prompt = "🔍 "
	li.PromptStyle = lipgloss.NewStyle().Foreground(ColorNeonCyan).Bold(true)
	li.TextStyle = lipgloss.NewStyle().Foreground(ColorText)
	li.PlaceholderStyle = lipgloss.NewStyle().Foreground(ColorOverlay)
	li.Placeholder = "Type to search / filter library... (Esc to clear)"
	li.CharLimit = 80
	li.Width = 46

	cachedKeys := 0
	if ks, err := metadata.LoadKeyStore(); err == nil {
		cachedKeys = len(ks.DepotKeys)
	}

	m := model{
		activeTab:            tabLibrary,
		version:              "dev",
		spinner:              s,
		searchInput:          ti,
		settingsInput:        si,
		libSearchInput:       li,
		installedNames:       make(map[int]string),
		appStates:            make(map[int]appstate.Record),
		librarySort:          sortByAppID,
		selectedDLCs:         make(map[int]bool),
		selectedDepots:       make(map[int]bool),
		systemStatus:         slsapi.GetSystemStatus(),
		hubcapKey:            config.GetHubcapKey(),
		ryuuKey:              config.GetRyuuKey(),
		steamAPIKey:          config.GetSteamAPIKey(),
		luaToolsToken:        luaToolsSessionValue(),
		cachedKeys:           cachedKeys,
		ignoreMetadataBudget: handoff.IgnoreMetadataBudgetFromEnv(),
		metadataPriority:     config.GetMetadataPriority(),
		libraryViewport:      viewport.New(0, 13),
		searchViewport:       viewport.New(0, 20),
		statusViewport:       viewport.New(0, fixedPanelHeight),
		settingsViewport:     viewport.New(0, fixedPanelHeight),
		cloudViewport:        viewport.New(0, 20),
		detailsViewport:      viewport.New(0, fixedPanelHeight),
	}
	if state, err := config.LoadState(); err == nil {
		m.lastMetadataFallback = state.LastMetadataFallback
	}
	budget := metadata.RefreshBudgetCounts()
	m.hubcapBudget = budget["hubcap"]
	m.luaToolsBudget = budget["luatools"]
	m.ryuuBudget = budget["ryuu"]
	m.syncViewports()
	return m
}

func (m model) sortedLibraryApps() []int {
	apps := append([]int(nil), m.installedApps...)
	switch m.librarySort {
	case sortByName:
		sort.SliceStable(apps, func(i, j int) bool {
			left := m.installedNames[apps[i]]
			right := m.installedNames[apps[j]]
			if left == "" {
				left = fmt.Sprintf("Steam App %d", apps[i])
			}
			if right == "" {
				right = fmt.Sprintf("Steam App %d", apps[j])
			}
			if strings.EqualFold(left, right) {
				return apps[i] < apps[j]
			}
			return strings.ToLower(left) < strings.ToLower(right)
		})
	case sortByStatus:
		sort.SliceStable(apps, func(i, j int) bool {
			leftRank, rightRank := libraryStatusRank(m.appStates[apps[i]]), libraryStatusRank(m.appStates[apps[j]])
			if leftRank == rightRank {
				return apps[i] < apps[j]
			}
			return leftRank < rightRank
		})
	default:
		sort.Ints(apps)
	}
	return apps
}

func libraryStatusRank(record appstate.Record) int {
	if record.Installed || record.Download.State == "installed" {
		return 0
	}
	switch record.Download.State {
	case "downloading":
		return 1
	case "queued":
		return 2
	case "failed":
		return 4
	}
	return 3
}

func (m model) filteredLibraryApps() []int {
	query := strings.ToLower(strings.TrimSpace(m.libSearchInput.Value()))
	apps := m.sortedLibraryApps()
	if query == "" {
		return apps
	}
	var res []int
	for _, appID := range apps {
		idStr := strconv.Itoa(appID)
		name := strings.ToLower(m.installedNames[appID])
		if strings.Contains(idStr, query) || strings.Contains(name, query) {
			res = append(res, appID)
		}
	}
	return res
}

func (m model) listHeight() int {
	if m.height > 26 {
		return 12
	}
	return 10
}

func (m model) cloudViewportHeight() int {
	return 13 + m.listHeight()
}

func (m model) contentWidth(fallback int) int {
	if m.width <= 4 {
		return fallback
	}
	return max(20, m.width-4)
}

func (m model) panelWidth() int {
	return min(68, m.contentWidth(120))
}

func fixedLines(content string, height int) string {
	lines := strings.Split(content, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, " ")
	}
	return strings.Join(lines, "\n")
}

func scrollOffsetForSelection(offset, selected, total, visible int) int {
	if visible <= 0 || total <= visible {
		return 0
	}
	if selected < offset {
		return selected
	}
	if selected >= offset+visible {
		return selected - visible + 1
	}
	return offset
}

func clampIndex(index, total int) int {
	if total <= 0 {
		return 0
	}
	if index < 0 {
		return 0
	}
	if index >= total {
		return total - 1
	}
	return index
}

func clampScrollOffset(offset, total, visible int) int {
	if visible <= 0 || total <= visible {
		return 0
	}
	return max(0, min(offset, total-visible))
}

func truncateRunes(value string, maxRunes int) string {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}

func maskSecret(value string) string {
	runes := []rune(value)
	if len(runes) <= 8 {
		return value
	}
	return string(runes[:4]) + "..." + string(runes[len(runes)-4:])
}

func displayAppName(name string, appID int) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Sprintf("Steam App %d", appID)
	}
	return name
}

func itemCountLabel(count int) string {
	if count == 1 {
		return "item"
	}
	return "items"
}

func (m model) listSeparatorWidth() int {
	if m.width > 0 {
		return max(20, min(65, m.width-8))
	}
	return 65
}

func listTableHeader(withStatus bool, width int) string {
	if width <= 0 {
		width = 65
	}
	header := fmt.Sprintf("  %-*s %-*s", listAppIDWidth, "AppID", listNameWidth, "Name")
	if withStatus {
		header += " Status"
	}
	return lipgloss.NewStyle().Bold(true).Foreground(ColorNeonViolet).Render(header) + "\n" +
		"  " + lipgloss.NewStyle().Foreground(ColorBorder).Render(strings.Repeat("─", width)) + "\n"
}

func formatSize(bytes int64) string {
	if bytes <= 0 {
		return "-"
	}
	const unit = 1024
	value := float64(bytes)
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	for _, label := range units {
		if value < unit || label == "TiB" {
			if label == "B" {
				return fmt.Sprintf("%.0f %s", value, label)
			}
			return fmt.Sprintf("%.1f %s", value, label)
		}
		value /= unit
	}
	return fmt.Sprintf("%.1f TiB", value)
}

type depotRow struct {
	header string
	depot  metadata.AppDepot
}

func (m model) depotRows() []depotRow {
	if len(m.depotCatalog) == 0 {
		return nil
	}
	groups := []struct {
		role  string
		label string
	}{
		{"base", "Base Content"},
		{"dlc", "DLC Content"},
		{"shared", "Shared / Runtime"},
		{"unknown", "Optional / Unknown"},
	}
	rows := make([]depotRow, 0, len(m.depotCatalog)+len(groups))
	for _, group := range groups {
		headerAdded := false
		for _, depot := range m.depotCatalog {
			role := depot.Role
			if role == "" {
				role = "unknown"
			}
			if role != group.role {
				continue
			}
			if !headerAdded {
				rows = append(rows, depotRow{header: group.label})
				headerAdded = true
			}
			rows = append(rows, depotRow{depot: depot})
		}
	}
	return rows
}

func (m model) depotLabel(depot metadata.AppDepot) string {
	label := fmt.Sprintf("Depot %d", depot.ID)
	if depot.DLCAppID > 0 && m.activeDetails != nil {
		name := strings.TrimSpace(m.activeDetails.DLCNames[depot.DLCAppID])
		if name != "" {
			label += "  " + truncateRunes(name, 28)
		}
	}
	if depot.Language != "" {
		label += "  [" + depot.Language + "]"
	}
	if len(depot.OSList) > 0 {
		label += "  [" + strings.Join(depot.OSList, ",") + "]"
		switch {
		case depot.NativeOn(runtime.GOOS):
			label += " [native]"
		case depot.RunsOn(runtime.GOOS):
			label += " [proton]"
		default:
			label += " [other OS]"
		}
	}
	return label
}

func (m model) depotReadiness(depot metadata.AppDepot) string {
	if depot.Shared {
		return ""
	}
	var parts []string
	keyReady := m.depotKeyReady != nil && m.depotKeyReady[depot.ID]
	manifestReady := m.depotManifestReady != nil && m.depotManifestReady[depot.ID]
	keySource := m.depotKeySource[depot.ID]
	manifestSource := m.depotManifestSource[depot.ID]

	if !keyReady {
		parts = append(parts, "no key")
	} else if keySource != "" && keySource != depotplan.SourceConfig {
		parts = append(parts, "key: "+string(keySource))
	}
	if !manifestReady {
		parts = append(parts, "no manifest")
	} else if manifestSource != "" && manifestSource != depotplan.SourceConfig {
		parts = append(parts, "manifest: "+string(manifestSource))
	}
	if depot.Blacklisted {
		parts = append(parts, "disabled")
	} else if len(m.depotPlan.Depots) > 0 {
		for _, planned := range m.depotPlan.Depots {
			if planned.ID == depot.ID && planned.Disabled {
				parts = append(parts, "disabled")
				break
			}
		}
	}
	return strings.Join(parts, ", ")
}

func (m *model) focusFirstDepot() {
	m.depotCursor = 0
	for i, row := range m.depotRows() {
		if row.header == "" {
			m.depotCursor = i
			return
		}
	}
}

func (m *model) moveDepotCursor(delta int) {
	rows := m.depotRows()
	if len(rows) == 0 {
		return
	}
	if m.depotCursor < 0 || m.depotCursor >= len(rows) {
		m.depotCursor = 0
	}
	for i := 0; i < len(rows); i++ {
		next := m.depotCursor + delta
		if next < 0 || next >= len(rows) {
			return
		}
		m.depotCursor = next
		if rows[next].header == "" {
			return
		}
	}
}

func (m *model) toggleDepotRow() {
	rows := m.depotRows()
	if m.depotCursor < 0 || m.depotCursor >= len(rows) || rows[m.depotCursor].header != "" {
		return
	}
	depot := rows[m.depotCursor].depot
	if depot.Shared || depot.Blacklisted {
		return
	}
	selected := !m.selectedDepots[depot.ID]
	m.selectedDepots[depot.ID] = selected
	if selected && depot.Role == "base" && len(depot.OSList) > 0 {
		for _, candidate := range m.depotCatalog {
			if candidate.ID == depot.ID || candidate.Role != "base" || len(candidate.OSList) == 0 {
				continue
			}
			if !sameOSList(candidate.OSList, depot.OSList) {
				m.selectedDepots[candidate.ID] = false
			}
		}
	}
	if depot.DLCAppID > 0 {
		anySelected := false
		for _, candidate := range m.depotCatalog {
			if candidate.DLCAppID == depot.DLCAppID && m.selectedDepots[candidate.ID] {
				anySelected = true
				break
			}
		}
		m.selectedDLCs[depot.DLCAppID] = anySelected
	}
}

func sameOSList(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	seen := make(map[string]int, len(left))
	for _, value := range left {
		seen[strings.ToLower(strings.TrimSpace(value))]++
	}
	for _, value := range right {
		key := strings.ToLower(strings.TrimSpace(value))
		seen[key]--
		if seen[key] < 0 {
			return false
		}
	}
	return true
}

func (m model) prefersNativeBase() bool {
	if len(m.depotPlan.Depots) > 0 {
		for _, depot := range m.depotPlan.Depots {
			if depot.Selected && depot.Role == "base" && depot.Native && len(depot.OSList) > 0 {
				return true
			}
		}
		return false
	}
	return metadata.HasNativeBase(m.depotCatalog, runtime.GOOS)
}

func (m *model) toggleAllDepots() {
	allSelected := true
	preferNative := m.prefersNativeBase()
	hasPlan := len(m.depotPlan.Depots) > 0
	selectable := func(depot metadata.AppDepot) bool {
		if depot.Shared || depot.Blacklisted || !depot.RunsOn(runtime.GOOS) {
			return false
		}
		if hasPlan {
			for _, planned := range m.depotPlan.Depots {
				if planned.ID == depot.ID && planned.Disabled {
					return false
				}
			}
			return !m.depotPlan.Alternatives[depot.ID]
		}
		if preferNative && depot.Role == "base" && len(depot.OSList) > 0 && !depot.NativeOn(runtime.GOOS) {
			return false
		}
		return true
	}
	for _, depot := range m.depotCatalog {
		if !selectable(depot) {
			continue
		}
		if !m.selectedDepots[depot.ID] {
			allSelected = false
			break
		}
	}
	for _, depot := range m.depotCatalog {
		if depot.Shared {
			m.selectedDepots[depot.ID] = true
			continue
		}
		if !selectable(depot) {
			m.selectedDepots[depot.ID] = false
			continue
		}
		m.selectedDepots[depot.ID] = !allSelected
		if depot.DLCAppID > 0 {
			m.selectedDLCs[depot.DLCAppID] = !allSelected
		}
	}
	if m.activeDetails != nil {
		for _, dlcID := range m.activeDetails.DLCAppIDs {
			hasDepot := false
			for _, depot := range m.depotCatalog {
				if depot.DLCAppID == dlcID {
					hasDepot = true
					break
				}
			}
			if !hasDepot {
				m.selectedDLCs[dlcID] = !allSelected
			}
		}
	}
}

func (m *model) toggleDLC(dlcID int) {
	if dlcID <= 0 {
		return
	}
	selected := !m.selectedDLCs[dlcID]
	m.selectedDLCs[dlcID] = selected
	for _, depot := range m.depotCatalog {
		if depot.DLCAppID == dlcID && !depot.Blacklisted && depot.RunsOn(runtime.GOOS) {
			m.selectedDepots[depot.ID] = selected
		}
	}
}

func (m *model) toggleAllDLCs() {
	allSelected := true
	if m.activeDetails != nil {
		for _, dlcID := range m.activeDetails.DLCAppIDs {
			if !m.selectedDLCs[dlcID] {
				allSelected = false
				break
			}
		}
	}
	if m.activeDetails == nil {
		return
	}
	for _, dlcID := range m.activeDetails.DLCAppIDs {
		m.selectedDLCs[dlcID] = !allSelected
		for _, depot := range m.depotCatalog {
			if depot.DLCAppID == dlcID && !depot.Blacklisted && depot.RunsOn(runtime.GOOS) {
				m.selectedDepots[depot.ID] = !allSelected
			}
		}
	}
}

func luaToolsSessionValue() string {
	token, _, _ := config.GetLuaToolsSession()
	if token == "" && metadata.LuaToolsSessionAvailable() {
		return luaToolsLumenSession
	}
	return token
}

var openBrowserURL = func(rawURL string) error {
	for _, candidate := range [][]string{
		{"xdg-open", rawURL},
		{"gio", "open", rawURL},
		{"open", rawURL},
	} {
		if _, err := exec.LookPath(candidate[0]); err != nil {
			continue
		}
		cmd := exec.Command(candidate[0], candidate[1:]...)
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return fmt.Errorf("no browser opener available")
}

func cancelLuaToolsLogin(m *model) {
	if m.luaToolsLoginCancel != nil {
		m.luaToolsLoginCancel()
		m.luaToolsLoginCancel = nil
	}
	if m.luaToolsLogin != nil {
		_ = m.luaToolsLogin.Close()
	}
	m.luaToolsLogin = nil
	m.luaToolsLoginURL = ""
	m.luaToolsCodeLoginPending = false
}

var startLuaToolsOAuthLogin = metadata.StartLuaToolsOAuthLogin

func beginLuaToolsBrowserLogin(m *model) tea.Cmd {
	cancelLuaToolsLogin(m)
	login, err := startLuaToolsOAuthLogin()
	if err != nil {
		m.statusMsg = fmt.Sprintf("Could not start lua.tools Discord login: %v", err)
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	m.luaToolsLogin = login
	m.luaToolsLoginCancel = cancel
	m.luaToolsLoginURL = login.AuthorizeURL
	if err := openBrowserURL(login.AuthorizeURL); err != nil {
		m.statusMsg = "Discord login ready; open the URL shown below"
	} else {
		m.statusMsg = "Open Discord in your browser to finish lua.tools login"
	}
	return luaToolsBrowserLoginCmd(ctx, login)
}

func luaToolsBrowserLoginCmd(ctx context.Context, login *metadata.LuaToolsOAuthLogin) tea.Cmd {
	return func() tea.Msg {
		session, err := login.Wait(ctx)
		if err != nil {
			return luaToolsBrowserLoginDoneMsg{login: login, err: err}
		}
		if err := metadata.SaveLuaToolsSession(session); err != nil {
			return luaToolsBrowserLoginDoneMsg{login: login, err: err}
		}
		return luaToolsBrowserLoginDoneMsg{login: login, session: session}
	}
}

func luaToolsCodeLoginCmd(code string) tea.Cmd {
	return func() tea.Msg {
		session, err := metadata.SignInLuaToolsWithCode(code)
		if err != nil {
			return luaToolsCodeLoginDoneMsg{err: err}
		}
		if err := metadata.SaveLuaToolsSession(session); err != nil {
			return luaToolsCodeLoginDoneMsg{err: err}
		}
		return luaToolsCodeLoginDoneMsg{session: session}
	}
}

func systemStatusSet(st slsapi.SystemStatus) bool {
	return st.SteamRunning || st.SLSsteamInjected || st.PipeAvailable || st.FileWatcherHealthy ||
		len(st.SteamPIDs) > 0 || st.ConfigDir != "" || st.LogPath != ""
}

func exitDetails(m *model) {
	m.inDetailsView = false
	m.inDepotView = false
	m.activeDetails = nil
	m.detailsScrollOffset = 0
	m.detailsDLCIdx = 0
	m.depotCursor = 0
	m.depotScrollOffset = 0
	m.depotCatalog = nil
	m.depotCatalogPending = false
	m.selectedDepots = make(map[int]bool)
}

func clearSettingsInput(m *model) {
	m.inputtingKey = ""
	m.settingsInput.SetValue("")
	m.settingsInput.Blur()
	m.settingsInput.EchoMode = textinput.EchoNormal
	m.settingsInput.Placeholder = settingsInputPlaceholder
}

func switchTab(m *model, tab tabIndex) {
	exitDetails(m)
	clearSettingsInput(m)
	cancelLuaToolsLogin(m)
	m.libSearchInput.Blur()
	m.activeTab = tab
	if tab == tabSearch {
		m.searchInput.Focus()
	} else {
		m.searchInput.Blur()
	}
}

func beginLoading(m *model) tea.Cmd {
	m.loading = true
	return m.spinner.Tick
}

func stateBadge(label string, ready bool, known bool) string {
	switch {
	case !known:
		return StyleBadgeInactive.Render(label + "?")
	case ready:
		return StyleBadgeSuccess.Render(label + "✓")
	default:
		return StyleBadgeDanger.Render(label + "!")
	}
}

func (m model) libraryBadges(appID int) string {
	record, ok := m.appStates[appID]
	if !ok {
		return lipgloss.JoinHorizontal(lipgloss.Top,
			stateBadge("S", false, false), " ", stateBadge("A", false, false), " ", stateBadge("D", false, false))
	}

	downloadBadge := stateBadge("D", false, false)
	switch record.Download.State {
	case "installed", "downloading":
		downloadBadge = stateBadge("D", true, true)
	case "queued":
		downloadBadge = StyleBadgeWarning.Render("D…")
	case "failed":
		downloadBadge = StyleBadgeDanger.Render("D!")
	}

	return lipgloss.JoinHorizontal(lipgloss.Top,
		stateBadge("S", record.Saves.Ready, true), " ",
		stateBadge("A", record.Achievements.Ready, true), " ",
		downloadBadge)
}

func (m model) actionApp() (int, string, []int, bool) {
	if m.inDetailsView && m.activeDetails != nil {
		return m.activeDetails.AppID, m.activeDetails.Name, append([]int(nil), m.activeDetails.DLCAppIDs...), true
	}
	if m.activeTab != tabLibrary || m.libSearchInput.Focused() {
		return 0, "", nil, false
	}
	apps := m.filteredLibraryApps()
	if m.selectedLibIdx < 0 || m.selectedLibIdx >= len(apps) {
		return 0, "", nil, false
	}
	appID := apps[m.selectedLibIdx]
	name := m.installedNames[appID]
	if name == "" {
		name = fmt.Sprintf("Steam App %d", appID)
	}
	record := m.appStates[appID]
	dlcIDs := make([]int, 0, len(record.Achievements.CheckedAppIDs))
	for _, id := range record.Achievements.CheckedAppIDs {
		if id != appID {
			dlcIDs = append(dlcIDs, id)
		}
	}
	return appID, name, dlcIDs, true
}

func appstateFromStatus(status *handoff.NativeInstallStatus, err error) (appstate.DownloadState, bool) {
	state := appstate.DownloadState{
		State:       "unknown",
		LastChecked: time.Now().Format(time.RFC3339),
	}
	if status == nil {
		if err != nil {
			state.State = "failed"
			state.Detail = err.Error()
		}
		return state, false
	}
	state.BytesToDownload = status.BytesToDownload
	state.SizeOnDisk = status.SizeOnDisk
	state.Detail = status.Detail
	switch {
	case status.Complete:
		state.State = "installed"
	case status.Started:
		state.State = "downloading"
	default:
		state.State = "queued"
	}
	if err != nil {
		state.State = "failed"
		state.Detail = err.Error()
	}
	return state, status.Complete && err == nil
}

func makeAppRecord(appID int, name string, dlcIDs []int, skips ...map[int]string) (appstate.Record, assurance.SaveStatus, assurance.AchievementStatus) {
	installStatus, installErr := handoff.InstallStatus(appID)
	download, installed := appstateFromStatus(installStatus, installErr)
	saves := assurance.CheckSaves()
	achievements := assurance.CheckAchievements(appID, dlcIDs)
	if len(skips) > 0 {
		achievements = assurance.CheckAchievementsWithSkips(appID, dlcIDs, skips[0])
	}
	if name == "" {
		name = metadata.ResolveAppName(appID)
	}
	if name == "" {
		name = fmt.Sprintf("App %d", appID)
	}
	checked := time.Now().Format(time.RFC3339)
	record := appstate.Record{
		AppID:     appID,
		Name:      name,
		Installed: installed,
		Download:  download,
		Saves: appstate.SaveState{
			Ready:       saves.Ready,
			Provider:    saves.Provider,
			AccountID:   saves.AccountID,
			Issues:      saves.Issues,
			Warnings:    saves.Warnings,
			LastChecked: checked,
		},
		Achievements: appstate.AchievementState{
			Ready:         achievements.Ready,
			CheckedAppIDs: achievements.CheckedAppIDs,
			SchemaPresent: achievements.SchemaPresent,
			Skipped:       achievements.Skipped,
			Issues:        achievements.Issues,
			LastChecked:   checked,
		},
	}
	return record, saves, achievements
}

func (m *model) syncSelectedCloudCmd() (tea.Cmd, bool) {
	if m.cloudStatus == nil {
		return nil, false
	}
	if len(m.cloudStatus.Apps) == 0 {
		return syncAllCloudCmd(m.cloudStatus.AccountID), true
	}
	if m.selectedCloudIdx < 0 || m.selectedCloudIdx >= len(m.cloudStatus.Apps) {
		m.selectedCloudIdx = 0
	}
	app := m.cloudStatus.Apps[m.selectedCloudIdx]
	return syncCloudAppCmd(app.AppID, m.cloudStatus.AccountID), true
}

func (m *model) syncViewports() {
	width := 0
	if m.width > 8 {
		width = m.width - 8
	}

	listHeight := m.listHeight()
	m.libraryViewport.Width = width
	m.libraryViewport.Height = listHeight + 4
	m.libraryViewport.SetContent(fixedLines(m.libraryListContent(), listHeight+4))

	m.searchViewport.Width = width
	m.searchViewport.Height = listHeight + 5
	m.searchViewport.SetContent(fixedLines(m.searchListContent(), listHeight+5))

	panelWidth := m.panelWidth()
	panelContentWidth := max(20, panelWidth-4)
	m.statusViewport.Width = panelContentWidth
	m.statusViewport.Height = fixedPanelHeight
	statusContent := ansi.Wrap(m.statusContent(), panelContentWidth, " -/")
	m.statusViewport.SetContent(fixedLines(statusContent, fixedPanelHeight))

	m.settingsViewport.Width = panelContentWidth
	m.settingsViewport.Height = fixedPanelHeight
	settingsContent := ansi.Wrap(m.settingsContent(), panelContentWidth, " -/")
	m.settingsViewport.SetContent(fixedLines(settingsContent, fixedPanelHeight))

	cloudHeight := m.cloudViewportHeight()
	m.cloudViewport.Width = width
	m.cloudViewport.Height = cloudHeight
	m.cloudViewport.SetContent(fixedLines(m.cloudListContent(), cloudHeight))

	m.detailsViewport.Width = width
	m.detailsViewport.Height = fixedPanelHeight
	m.detailsViewport.SetContent(fixedLines(m.detailsContent(), fixedPanelHeight))
}

func (m model) Init() tea.Cmd {
	return refreshLibraryCmd()
}

func managedLibraryApps() ([]int, error) {
	unlocked, err := appstate.UnlockedApps()
	if err != nil {
		return nil, err
	}
	registered, err := handoff.ListUnlockedApps()
	if err != nil {
		return unlocked, nil
	}

	registeredSet := make(map[int]bool, len(registered))
	for _, appID := range registered {
		registeredSet[appID] = true
	}
	result := make([]int, 0, len(unlocked))
	for _, appID := range unlocked {
		if registeredSet[appID] {
			result = append(result, appID)
		}
	}
	return result, nil
}

func refreshLibraryCmd() tea.Cmd {
	return func() tea.Msg {
		apps, err := managedLibraryApps()
		status := slsapi.GetSystemStatus()
		keys := 0
		if ks, err := metadata.LoadKeyStore(); err == nil {
			keys = len(ks.DepotKeys)
		}
		names := make(map[int]string)
		for _, appID := range apps {
			if n := metadata.ResolveAppName(appID); n != "" {
				names[appID] = n
			}
		}
		states := make(map[int]appstate.Record)
		if store, loadErr := appstate.Load(); loadErr == nil {
			for _, record := range store.Apps {
				states[record.AppID] = record
				if names[record.AppID] == "" && record.Name != "" {
					names[record.AppID] = record.Name
				}
			}
		}
		return refreshDoneMsg{
			apps:          apps,
			names:         names,
			states:        states,
			status:        status,
			hubcapKey:     config.GetHubcapKey(),
			ryuuKey:       config.GetRyuuKey(),
			steamAPIKey:   config.GetSteamAPIKey(),
			luaToolsToken: luaToolsSessionValue(),
			cachedKeys:    keys,
			full:          true,
			err:           err,
		}
	}
}

func fetchHubcapUpdatesCmd() tea.Cmd {
	return func() tea.Msg {
		if config.GetHubcapKey() == "" {
			return hubcapUpdatesDoneMsg{err: fmt.Errorf("Hubcap API key is not configured")}
		}
		apps, err := handoff.ListUnlockedApps()
		if err != nil {
			return hubcapUpdatesDoneMsg{err: err}
		}
		return hubcapUpdatesDoneMsg{updates: metadata.CheckHubcapUpdates(apps)}
	}
}

func applyHubcapUpdatesCmd(updates []metadata.HubcapUpdate, priority string) tea.Cmd {
	return func() tea.Msg {
		applied, failed := 0, 0
		for _, update := range updates {
			if update.Status != "changed" {
				continue
			}
			_, err := handoff.PerformHandoff(handoff.HandoffOptions{
				AppID:                update.AppID,
				AppName:              update.Name,
				AutoInstall:          false,
				IgnoreMetadataBudget: handoff.IgnoreMetadataBudgetFromEnv(),
				MetadataPriority:     priority,
			})
			if err != nil {
				failed++
				continue
			}
			applied++
			_ = metadata.CheckHubcapUpdate(update.AppID)
		}
		return hubcapUpdatesAppliedMsg{applied: applied, failed: failed}
	}
}

func generateAchievementSchemasCmd(apiKey string) tea.Cmd {
	return func() tea.Msg {
		steamDir, err := steam.FindSteamDir()
		if err != nil || steamDir == "" {
			return achievementSchemasDoneMsg{err: fmt.Errorf("could not locate Steam installation directory")}
		}
		results, err := cheevo.GenerateForAllInstalled(nil, steamDir, apiKey, "english", false)
		if err != nil {
			return achievementSchemasDoneMsg{err: err}
		}
		written := 0
		for _, res := range results {
			if res.SchemaWritten {
				written++
			}
		}
		return achievementSchemasDoneMsg{written: written}
	}
}

func generateAppAchievementSchemaCmd(appID int, apiKey string) tea.Cmd {
	return func() tea.Msg {
		if apiKey == "" {
			apiKey = config.GetSteamAPIKey()
		}
		if apiKey == "" {
			return achievementSchemasDoneMsg{err: fmt.Errorf("Steam Web API key not set (press [w] in Settings to configure)")}
		}
		steamDir, err := steam.FindSteamDir()
		if err != nil || steamDir == "" {
			return achievementSchemasDoneMsg{err: fmt.Errorf("could not locate Steam installation directory")}
		}
		res, err := cheevo.GenerateForApp(nil, steamDir, apiKey, appID, "english", true)
		if err != nil {
			return achievementSchemasDoneMsg{err: err}
		}
		written := 0
		if res.SchemaWritten || res.StatsWrittenCount > 0 {
			written = 1
		}
		return achievementSchemasDoneMsg{written: written}
	}
}

func verifyAppCmd(appID int, name string, dlcIDs []int) tea.Cmd {
	return func() tea.Msg {
		record, saves, achievements := makeAppRecord(appID, name, dlcIDs)
		if err := appstate.Upsert(record); err != nil {
			return appVerifyDoneMsg{record: record, saves: saves, achievements: achievements, err: err}
		}
		return appVerifyDoneMsg{record: record, saves: saves, achievements: achievements}
	}
}

func repairAppCmd(appID int, name string, dlcIDs []int, ignoreBudget bool, metadataPriority string) tea.Cmd {
	return func() tea.Msg {
		cloudErr := install.EnsureCloudRedirectConfig()
		ownedApps := make(map[int]bool)
		for id := range config.FamilyOwnedAppIDs() {
			ownedApps[id] = true
		}
		res, err := handoff.PerformHandoff(handoff.HandoffOptions{
			AppID:                appID,
			AppName:              name,
			DLCAppIDs:            dlcIDs,
			IgnoreMetadataBudget: ignoreBudget,
			MetadataPriority:     metadataPriority,
			OwnedAppIDs:          ownedApps,
		})
		if err == nil && cloudErr != nil {
			err = cloudErr
		}
		if err != nil {
			return appRepairDoneMsg{result: res, err: err}
		}
		record, _, _ := makeAppRecord(appID, name, res.DLCAppIDs, res.AchievementSkips)
		persistErr := appstate.Upsert(record)
		return appRepairDoneMsg{record: record, result: res, err: persistErr}
	}
}

func postInstallAppCmd(appID int) tea.Cmd {
	return func() tea.Msg {
		result, err := postinstall.Run(postinstall.Options{
			AppID:            appID,
			RefreshShortcuts: true,
		})
		return appPostDoneMsg{appID: appID, result: result, err: err}
	}
}

func validSteamAPIKey(key string) bool {
	if len(key) != 32 {
		return false
	}
	_, err := hex.DecodeString(key)
	return err == nil
}

func refreshCloudCmd() tea.Cmd {
	return func() tea.Msg {
		status, err := cloud.GetCloudStatus()
		return cloudStatusDoneMsg{status: status, err: err}
	}
}

func scanCloudCmd() tea.Cmd {
	return func() tea.Msg {
		result, err := cloud.ScanCloudApps()
		return cloudScanDoneMsg{result: result, err: err}
	}
}

func syncCloudAppCmd(appID int, accountID string) tea.Cmd {
	return func() tea.Msg {
		res, err := cloud.SyncRemoteApp(appID, accountID)
		return cloudSyncDoneMsg{results: []*cloud.SyncResult{res}, err: err}
	}
}

func syncAllCloudCmd(accountID string) tea.Cmd {
	return func() tea.Msg {
		results, err := cloud.SyncAllRemoteApps(accountID)
		return cloudSyncDoneMsg{results: results, err: err}
	}
}

func resolveMissingNamesCmd(appIDs []int) tea.Cmd {
	return func() tea.Msg {
		resolved := make(map[int]string)
		ks, _ := metadata.LoadKeyStore()
		for _, id := range appIDs {
			name := ""
			if info, err := metadata.FetchAppDetails(id); err == nil && info.Name != "" {
				name = info.Name
			}
			if name == "" {
				name = metadata.ResolveAppName(id)
			}
			if name != "" {
				resolved[id] = name
				if ks != nil {
					ks.SetAppName(id, name)
				}
			}
		}
		if ks != nil {
			_ = ks.Save()
		}
		return namesResolvedMsg(resolved)
	}
}

func searchStoreCmd(query string, seq uint64) tea.Cmd {
	trimmed := strings.TrimSpace(query)
	if appID, err := strconv.Atoi(trimmed); err == nil && appID > 0 {
		return func() tea.Msg {
			item, err := metadata.ResolveStoreApp(appID)
			if err != nil {
				return searchDoneMsg{query: trimmed, seq: seq, err: err}
			}
			if item == nil {
				return searchDoneMsg{query: trimmed, seq: seq, err: fmt.Errorf("no app details returned")}
			}
			return searchDoneMsg{
				query: trimmed,
				seq:   seq,
				items: []metadata.SearchItem{*item},
			}
		}
	}
	return func() tea.Msg {
		items, err := metadata.SearchStore(trimmed)
		return searchDoneMsg{items: items, query: trimmed, seq: seq, err: err}
	}
}

func fetchDetailsCmd(appID int) tea.Cmd {
	return func() tea.Msg {
		info, err := metadata.FetchAppDetails(appID)
		return detailsDoneMsg{info: info, err: err}
	}
}

func fetchPackageCmd(packageID int) tea.Cmd {
	return func() tea.Msg {
		info, err := metadata.FetchPackageDetails(packageID)
		return packageDoneMsg{info: info, err: err}
	}
}

func fetchSteamCMDCatalogCmd(appID int) tea.Cmd {
	return func() tea.Msg {
		depots, err := metadata.ResolveSteamCMDDepots(appID, false)
		return depotCatalogMsg{appID: appID, depots: depots, err: err}
	}
}

func (m model) preserveUnlistedDLCs() bool {
	return m.activeDetails == nil || len(m.activeDetails.DLCAppIDs) == 0
}

func performHandoffCmd(info *metadata.GameInfo, selectedDLCs, selectedDepots map[int]bool, authoritative, preserveUnlistedDLCs, ignoreBudget bool, metadataPriority string, autoInstall ...bool) tea.Cmd {
	install := false
	if len(autoInstall) > 0 {
		install = autoInstall[0]
	}
	if info == nil {
		return func() tea.Msg {
			return handoffDoneMsg{err: fmt.Errorf("no game selected for handoff")}
		}
	}

	ownedApps := make(map[int]bool)
	for id := range config.FamilyOwnedAppIDs() {
		ownedApps[id] = true
	}

	if install {
		report := preflight.Evaluate(preflight.Options{
			AppID:            info.AppID,
			AutoInstall:      true,
			MetadataPriority: metadataPriority,
			SelectedDepots:   selectedDepots,
		})
		if report.HasBlocking() {
			return func() tea.Msg {
				return handoffDoneMsg{err: fmt.Errorf("setup incomplete: %s (open Settings [4] to configure providers)", report.Summary())}
			}
		}
	}

	dlcList := make([]int, 0, len(selectedDLCs))
	for dlcID, selected := range selectedDLCs {
		if selected {
			dlcList = append(dlcList, dlcID)
		}
	}
	sort.Ints(dlcList)

	return func() tea.Msg {
		res, err := handoff.PerformHandoff(handoff.HandoffOptions{
			AppID:                  info.AppID,
			AppName:                info.Name,
			DLCAppIDs:              dlcList,
			DLCDetails:             info.DLCNames,
			SelectedDepots:         selectedDepots,
			SelectionAuthoritative: authoritative,
			PreserveUnlistedDLCs:   preserveUnlistedDLCs,
			LibraryIndex:           0,
			AutoInstall:            install,
			IgnoreMetadataBudget:   ignoreBudget,
			MetadataPriority:       metadataPriority,
			OwnedAppIDs:            ownedApps,
		})
		return handoffDoneMsg{res: res, err: err}
	}
}

func removeAppCmd(appID int) tea.Cmd {
	return func() tea.Msg {
		err := handoff.RemoveApp(appID)
		apps, listErr := managedLibraryApps()
		if err == nil {
			err = listErr
		}
		status := slsapi.GetSystemStatus()
		return refreshDoneMsg{apps: apps, status: status, err: err}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case spinner.TickMsg:
		if m.loading {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			cmds = append(cmds, cmd)
		}

	case refreshDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Library refresh failed: %v", msg.err)
		} else {
			m.installedApps = msg.apps
			if m.installedNames == nil {
				m.installedNames = make(map[int]string)
			}
			for k, v := range msg.names {
				m.installedNames[k] = v
			}
			if msg.states != nil {
				m.appStates = msg.states
			} else if m.appStates == nil {
				m.appStates = make(map[int]appstate.Record)
			}
		}
		if msg.full || msg.hubcapKey != "" {
			m.hubcapKey = msg.hubcapKey
		}
		if msg.full || msg.ryuuKey != "" {
			m.ryuuKey = msg.ryuuKey
		}
		if msg.full || msg.steamAPIKey != "" {
			m.steamAPIKey = msg.steamAPIKey
		}
		if msg.full || msg.luaToolsToken != "" {
			m.luaToolsToken = msg.luaToolsToken
		}
		if msg.full || msg.cachedKeys > 0 {
			m.cachedKeys = msg.cachedKeys
		}
		if msg.full || systemStatusSet(msg.status) {
			m.systemStatus = msg.status
		}
		budget := metadata.RefreshBudgetCounts()
		m.hubcapBudget = budget["hubcap"]
		m.luaToolsBudget = budget["luatools"]
		m.ryuuBudget = budget["ryuu"]
		m.updateDepotReadiness()
		if m.selectedLibIdx >= len(m.installedApps) {
			m.selectedLibIdx = max(0, len(m.installedApps)-1)
		}
		var missing []int
		for _, appID := range m.installedApps {
			if m.installedNames[appID] == "" {
				missing = append(missing, appID)
			}
		}
		if len(missing) > 0 {
			cmds = append(cmds, resolveMissingNamesCmd(missing))
		}

	case hubcapUpdatesDoneMsg:
		m.hubcapUpdatesPending = false
		m.hubcapUpdatesApplying = false
		m.hubcapUpdatesChecked = true
		m.updateCursor = clampIndex(m.updateCursor, len(m.visibleHubcapUpdates()))
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Hubcap update check failed: %v", msg.err)
			break
		}
		m.hubcapUpdates = msg.updates
		changed := 0
		for _, update := range msg.updates {
			if update.Status == "changed" || update.Status == "new" {
				changed++
			}
		}
		m.statusMsg = fmt.Sprintf("Hubcap update check complete: %d changed/new", changed)

	case hubcapUpdatesAppliedMsg:
		m.hubcapUpdatesApplying = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Hubcap update apply failed: %v", msg.err)
		} else {
			m.statusMsg = fmt.Sprintf("Hubcap update applied: %d succeeded, %d failed", msg.applied, msg.failed)
		}
		m.hubcapUpdatesPending = true
		return m, fetchHubcapUpdatesCmd()

	case achievementSchemasDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Achievement schema generation failed: %s", config.RedactSecrets(msg.err.Error()))
		} else if msg.written > 0 {
			m.statusMsg = fmt.Sprintf("✓ Generated %d achievement schema(s)", msg.written)
		} else {
			m.statusMsg = "No achievement schemas were generated"
		}

	case appVerifyDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Verify failed: %v", msg.err)
			break
		}
		if m.appStates == nil {
			m.appStates = make(map[int]appstate.Record)
		}
		m.appStates[msg.record.AppID] = msg.record
		if msg.record.Name != "" {
			m.installedNames[msg.record.AppID] = msg.record.Name
		}
		issues := append(append([]string(nil), msg.saves.Issues...), msg.achievements.Issues...)
		if len(issues) > 0 {
			m.statusMsg = fmt.Sprintf("Verified AppID %d: %s", msg.record.AppID, issues[0])
		} else {
			m.statusMsg = fmt.Sprintf("✓ Verified AppID %d: saves and achievements ready", msg.record.AppID)
		}

	case appRepairDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Repair failed: %v", msg.err)
			break
		}
		if m.appStates == nil {
			m.appStates = make(map[int]appstate.Record)
		}
		m.appStates[msg.record.AppID] = msg.record
		if msg.record.Name != "" {
			m.installedNames[msg.record.AppID] = msg.record.Name
		}
		issues := []string{}
		if msg.result != nil {
			issues = append(issues, msg.result.AssuranceIssues...)
			if msg.result.MetadataPriority != "" {
				m.metadataPriority = msg.result.MetadataPriority
			}
			m.lastMetadataFallback = msg.result.MetadataFallback
		}
		issues = append(issues, msg.record.Saves.Issues...)
		issues = append(issues, msg.record.Achievements.Issues...)
		if len(issues) > 0 {
			m.statusMsg = fmt.Sprintf("Repaired AppID %d: %s", msg.record.AppID, issues[0])
		} else {
			m.statusMsg = fmt.Sprintf("✓ Repaired AppID %d: saves and achievements ready", msg.record.AppID)
		}
		cmds = append(cmds, refreshLibraryCmd())

	case appPostDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Post-install tasks failed: %v", msg.err)
			break
		}
		if msg.result != nil && len(msg.result.Tasks) > 0 {
			m.statusMsg = fmt.Sprintf("✓ %s", strings.Join(msg.result.Tasks, "; "))
		} else {
			m.statusMsg = fmt.Sprintf("✓ Post-install tasks completed for AppID %d", msg.appID)
		}

	case cloudStatusDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Cloud error: %v", msg.err)
			break
		}
		m.cloudStatus = msg.status
		if m.cloudStatus == nil || m.selectedCloudIdx < 0 || m.selectedCloudIdx >= len(m.cloudStatus.Apps) {
			m.selectedCloudIdx = 0
		}
		m.cloudScrollOffset = 0
		if m.cloudStatus != nil && m.cloudStatus.ScanState == "cached" && len(m.cloudStatus.Apps) == 0 {
			m.statusMsg = "No cloud save entries found"
		}
		if m.activeTab == tabCloud && m.cloudStatus != nil && m.cloudStatus.CLIInstalled && m.cloudStatus.Authenticated && !m.cloudScanPending {
			m.cloudScanPending = true
			m.cloudStatus.ScanState = "scanning"
			cmds = append(cmds, scanCloudCmd())
		}

	case cloudScanDoneMsg:
		m.cloudScanPending = false
		if msg.err == cloud.ErrScanInProgress {
			if m.cloudStatus != nil && m.cloudStatus.ScanState == "scanning" {
				if len(m.cloudStatus.Apps) > 0 {
					m.cloudStatus.ScanState = "cached"
				} else {
					m.cloudStatus.ScanState = "missing"
				}
			}
			break
		}
		if msg.err != nil {
			if m.cloudStatus != nil {
				m.cloudStatus.ScanState = "error"
				m.cloudStatus.ScanError = msg.err.Error()
			}
			m.statusMsg = fmt.Sprintf("Cloud scan failed: %v", msg.err)
			break
		}
		if msg.result == nil {
			break
		}
		if m.cloudStatus == nil {
			m.cloudStatus = &cloud.CloudStatus{}
		}
		m.cloudStatus.Apps = msg.result.Apps
		m.cloudStatus.AccountID = msg.result.AccountID
		m.cloudStatus.ScannedAt = msg.result.ScannedAt
		m.cloudStatus.ScanState = "fresh"
		m.cloudStatus.ScanError = ""
		if m.selectedCloudIdx < 0 || m.selectedCloudIdx >= len(m.cloudStatus.Apps) {
			m.selectedCloudIdx = 0
		}
		m.statusMsg = fmt.Sprintf("✓ Cloud scan updated: %d app(s)", len(msg.result.Apps))

	case cloudSyncDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Cloud sync error: %v", msg.err)
			break
		}
		synced := 0
		failed := 0
		for _, res := range msg.results {
			if res == nil {
				continue
			}
			if res.Success {
				synced++
			} else {
				failed++
			}
		}
		if failed > 0 {
			m.statusMsg = fmt.Sprintf("Cloud sync finished: %d succeeded, %d failed", synced, failed)
		} else if synced > 0 {
			m.statusMsg = fmt.Sprintf("✓ Synced %d cloud save app(s)", synced)
		} else {
			m.statusMsg = "No cloud saves were synced"
		}
		cmds = append(cmds, refreshCloudCmd())

	case namesResolvedMsg:
		m.loading = false
		if m.installedNames == nil {
			m.installedNames = make(map[int]string)
		}
		for k, v := range msg {
			m.installedNames[k] = v
		}

	case searchDoneMsg:
		if msg.seq != m.searchSeq || !m.searchPending {
			break
		}
		m.searchPending = false
		m.loading = false
		m.searchResults = nil
		m.selectedSrcIdx = 0
		m.srcScrollOffset = 0
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Search error: %v", msg.err)
			break
		}
		m.searchResults = msg.items
		if len(m.searchResults) == 0 {
			m.statusMsg = "No matching games found"
		}

	case packageDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Package lookup failed: %v", msg.err)
			break
		}
		if msg.info == nil || len(msg.info.Apps) == 0 {
			m.statusMsg = "Package contains no selectable apps"
			break
		}
		results := make([]metadata.SearchItem, 0, len(msg.info.Apps))
		for _, app := range msg.info.Apps {
			name := app.Name
			if name == "" {
				name = fmt.Sprintf("App %d", app.AppID)
			}
			results = append(results, metadata.SearchItem{AppID: app.AppID, Name: name, Type: "app"})
		}
		m.searchResults = results
		m.selectedSrcIdx = 0
		m.srcScrollOffset = 0
		m.statusMsg = fmt.Sprintf("%s: %d app(s); select one", msg.info.Name, len(results))

	case depotCatalogMsg:
		m.depotCatalogPending = false
		if m.activeDetails == nil || m.activeDetails.AppID != msg.appID {
			break
		}
		if len(msg.depots) == 0 {
			if msg.err != nil {
				m.statusMsg = fmt.Sprintf("Depot metadata unavailable: %v", msg.err)
			}
			break
		}
		m.applyDepotCatalog(msg.depots)
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Depot metadata: %d depot(s) from SteamCMD cache (%v)", len(msg.depots), msg.err)
		} else {
			m.statusMsg = fmt.Sprintf("Depot metadata: %d depot(s) from SteamCMD", len(msg.depots))
		}

	case detailsDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Error fetching details: %v", msg.err)
			exitDetails(&m)
			break
		}
		if msg.info == nil {
			m.statusMsg = "Error fetching details: no details returned"
			exitDetails(&m)
			break
		}
		m.activeDetails = msg.info
		m.inDetailsView = true
		m.inDepotView = false
		m.detailsScrollOffset = 0
		m.detailsDLCIdx = 0
		m.depotCursor = 0
		m.depotScrollOffset = 0
		m.selectedDLCs = make(map[int]bool)
		for _, dlcID := range msg.info.DLCAppIDs {
			m.selectedDLCs[dlcID] = true
		}
		m.applyDepotCatalog(metadata.ResolveDepotCatalog(msg.info.AppID))
		if len(m.depotCatalog) == 0 {
			m.depotCatalogPending = true
			m.statusMsg = "Depot metadata unavailable; checking SteamCMD..."
			cmds = append(cmds, fetchSteamCMDCatalogCmd(msg.info.AppID))
		}

	case handoffDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Error: %v", msg.err)
			break
		}
		if msg.res == nil {
			m.statusMsg = "Error: no handoff result returned"
			break
		}
		if msg.res.MetadataPriority != "" {
			m.metadataPriority = msg.res.MetadataPriority
		}
		m.lastMetadataFallback = msg.res.MetadataFallback
		budget := metadata.RefreshBudgetCounts()
		m.hubcapBudget = budget["hubcap"]
		m.luaToolsBudget = budget["luatools"]
		m.ryuuBudget = budget["ryuu"]
		m.updateDepotReadiness()
		if m.activeDetails != nil {
			if m.installedNames == nil {
				m.installedNames = make(map[int]string)
			}
			m.installedNames[m.activeDetails.AppID] = m.activeDetails.Name
			if ks, err := metadata.LoadKeyStore(); err == nil {
				ks.SetAppName(m.activeDetails.AppID, m.activeDetails.Name)
				_ = ks.Save()
			}
		}
		action := "Added to Steam Library"
		if msg.res.AutoInstall && msg.res.PipeSent {
			action = "Queued for native download in Steam"
		} else if msg.res.AutoInstall {
			action = "Added to Steam Library (native download not signaled)"
		}
		m.statusMsg = fmt.Sprintf("✓ %s (%d): %s!", msg.res.AppName, msg.res.AppID, action)
		if msg.res.KeysAdded > 0 || msg.res.ManifestsAdded > 0 || msg.res.ManifestsSeeded > 0 {
			m.statusMsg = fmt.Sprintf(
				"✓ %s (%d): %s (%d key(s), %d manifest ID(s), %d manifest(s) pre-seeded)",
				msg.res.AppName, msg.res.AppID, action, msg.res.KeysAdded, msg.res.ManifestsAdded, msg.res.ManifestsSeeded,
			)
		}
		if msg.res.MetadataWarning != "" {
			m.statusMsg = fmt.Sprintf("⚠ %s (%d): %s — %s", msg.res.AppName, msg.res.AppID, action, msg.res.MetadataWarning)
		}
		if len(msg.res.MissingDepots) > 0 {
			m.statusMsg = fmt.Sprintf("⚠ %s (%d): %s — %d depot(s) missing key/manifest", msg.res.AppName, msg.res.AppID, action, len(msg.res.MissingDepots))
		}
		cmds = append(cmds, refreshLibraryCmd())
		exitDetails(&m)
		clearSettingsInput(&m)
		m.activeTab = tabLibrary

	case luaToolsBrowserLoginDoneMsg:
		if msg.login != m.luaToolsLogin {
			break
		}
		cancelLuaToolsLogin(&m)
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("lua.tools Discord login failed: %v", msg.err)
			break
		}
		if msg.session == nil {
			m.statusMsg = "lua.tools Discord login returned no session"
			break
		}
		m.luaToolsToken = luaToolsSessionValue()
		m.statusMsg = "✓ Logged in to lua.tools with Discord"

	case luaToolsCodeLoginDoneMsg:
		if !m.luaToolsCodeLoginPending {
			break
		}
		m.luaToolsCodeLoginPending = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("lua.tools connect code failed: %v", msg.err)
			break
		}
		if msg.session == nil {
			m.statusMsg = "lua.tools connect code returned no session"
			break
		}
		m.luaToolsToken = luaToolsSessionValue()
		m.statusMsg = "✓ Connected lua.tools with Discord code"

	case tea.KeyMsg:
		if m.activeTab == tabSettings && m.inputtingKey != "" {
			switch msg.String() {
			case "ctrl+c":
				return m, tea.Quit
			case "esc":
				clearSettingsInput(&m)
				cancelLuaToolsLogin(&m)
				return m, nil
			case "enter":
				val := strings.TrimSpace(m.settingsInput.Value())
				var cmd tea.Cmd
				switch m.inputtingKey {
				case "hubcap":
					if val != "" {
						_ = config.SetHubcapKey(val)
						m.hubcapKey = val
						m.statusMsg = "✓ Hubcap API Key saved successfully!"
					}
				case "ryuu":
					if val != "" {
						if err := config.SetRyuuKey(val); err != nil {
							m.statusMsg = fmt.Sprintf("Failed to save Ryuu auth key: %v", err)
							return m, nil
						}
						m.ryuuKey = val
						m.statusMsg = "✓ Ryuu auth key saved successfully!"
					}
				case "steamapi":
					if !validSteamAPIKey(val) {
						m.statusMsg = "Steam Web API key must be 32 hexadecimal characters"
						return m, nil
					}
					if err := config.SetSteamAPIKey(val); err != nil {
						m.statusMsg = fmt.Sprintf("Failed to save Steam Web API key: %v", err)
						return m, nil
					}
					m.steamAPIKey = val
					m.statusMsg = "✓ Steam Web API key saved; generating achievement schemas..."
					cmd = generateAchievementSchemasCmd(val)
				case "luatoolscode":
					if len(val) != 6 {
						m.statusMsg = "lua.tools connect code must be six characters"
						return m, nil
					}
					m.luaToolsCodeLoginPending = true
					m.statusMsg = "Redeeming lua.tools connect code..."
					cmd = luaToolsCodeLoginCmd(val)
				case "luatools_token":
					if val != "" {
						if err := config.SetLuaToolsSession(val, "", 0); err != nil {
							m.statusMsg = fmt.Sprintf("Failed to save lua.tools access token: %v", err)
							return m, nil
						}
						m.luaToolsToken = val
						m.statusMsg = "✓ lua.tools access token saved successfully!"
					}
				}
				clearSettingsInput(&m)
				return m, cmd
			case "tab", "shift+tab":
				clearSettingsInput(&m)
			default:
				var cmd tea.Cmd
				m.settingsInput, cmd = m.settingsInput.Update(msg)
				return m, cmd
			}
		}

		if m.inUpdatesView {
			switch msg.String() {
			case "ctrl+c":
				return m, tea.Quit
			case "esc":
				m.inUpdatesView = false
				m.updatesApplyAllConfirm = false
				return m, nil
			case "up", "k":
				if m.updateCursor > 0 {
					m.updateCursor--
				}
				return m, nil
			case "down", "j":
				if m.updateCursor+1 < len(m.visibleHubcapUpdates()) {
					m.updateCursor++
				}
				return m, nil
			case "f":
				m.updatesShowAll = !m.updatesShowAll
				m.updateCursor = 0
				return m, nil
			case "r":
				if !m.hubcapUpdatesPending && !m.hubcapUpdatesApplying {
					m.hubcapUpdatesPending = true
					m.statusMsg = "Checking Hubcap manifest updates..."
					return m, fetchHubcapUpdatesCmd()
				}
				return m, nil
			case "enter":
				visible := m.visibleHubcapUpdates()
				if m.hubcapUpdatesPending || m.hubcapUpdatesApplying || m.updateCursor < 0 || m.updateCursor >= len(visible) {
					return m, nil
				}
				update := visible[m.updateCursor]
				if update.Status != "changed" && update.Status != "new" {
					m.statusMsg = "Only changed or new Hubcap entries can be applied"
					return m, nil
				}
				m.hubcapUpdatesApplying = true
				m.statusMsg = fmt.Sprintf("Applying Hubcap metadata for AppID %d...", update.AppID)
				return m, applyHubcapUpdatesCmd([]metadata.HubcapUpdate{update}, m.metadataPriority)
			case "A", "a":
				if m.hubcapUpdatesPending || m.hubcapUpdatesApplying {
					return m, nil
				}
				if !m.updatesApplyAllConfirm {
					m.updatesApplyAllConfirm = true
					m.statusMsg = "Press A again to apply every changed Hubcap entry"
					return m, nil
				}
				m.updatesApplyAllConfirm = false
				selected := make([]metadata.HubcapUpdate, 0, len(m.hubcapUpdates))
				for _, update := range m.hubcapUpdates {
					if update.Status == "changed" {
						selected = append(selected, update)
					}
				}
				if len(selected) == 0 {
					m.statusMsg = "No changed Hubcap entries to apply"
					return m, nil
				}
				m.hubcapUpdatesApplying = true
				m.statusMsg = fmt.Sprintf("Applying %d changed Hubcap metadata update(s)...", len(selected))
				return m, applyHubcapUpdatesCmd(selected, m.metadataPriority)
			}
			return m, nil
		}

		if m.activeTab == tabLibrary && m.libSearchInput.Focused() && !m.inDetailsView {
			switch msg.String() {
			case "ctrl+c":
				return m, tea.Quit
			case "esc":
				m.libSearchInput.Blur()
				m.libSearchInput.Reset()
				m.selectedLibIdx = 0
				m.libScrollOffset = 0
				return m, nil
			case "enter", "down":
				m.libSearchInput.Blur()
				return m, nil
			case "tab", "shift+tab":
				m.libSearchInput.Blur()
			default:
				var cmd tea.Cmd
				m.libSearchInput, cmd = m.libSearchInput.Update(msg)
				apps := m.filteredLibraryApps()
				if m.selectedLibIdx >= len(apps) {
					if len(apps) > 0 {
						m.selectedLibIdx = len(apps) - 1
					} else {
						m.selectedLibIdx = 0
					}
				}
				m.libScrollOffset = 0
				return m, cmd
			}
		}

		switch msg.String() {
		case "ctrl+c":
			if m.inDetailsView {
				exitDetails(&m)
				return m, nil
			}
			return m, tea.Quit

		case "q":
			if m.searchInput.Focused() || m.libSearchInput.Focused() || m.settingsInput.Focused() {
				break
			}
			if m.inDetailsView {
				exitDetails(&m)
				return m, nil
			}
			return m, tea.Quit

		case "tab":
			next := m.activeTab + 1
			if next > tabCloud {
				next = tabLibrary
			}
			switchTab(&m, next)
			if next == tabCloud {
				cmds = append(cmds, refreshCloudCmd())
			}
			return m, tea.Batch(cmds...)

		case "shift+tab":
			next := m.activeTab - 1
			if next < tabLibrary {
				next = tabCloud
			}
			switchTab(&m, next)
			if next == tabCloud {
				cmds = append(cmds, refreshCloudCmd())
			}
			return m, tea.Batch(cmds...)

		case "1":
			if !m.searchInput.Focused() && !m.libSearchInput.Focused() {
				switchTab(&m, tabLibrary)
				return m, nil
			}

		case "2":
			if !m.searchInput.Focused() && !m.libSearchInput.Focused() {
				switchTab(&m, tabSearch)
				return m, nil
			}

		case "3":
			if !m.searchInput.Focused() && !m.libSearchInput.Focused() {
				switchTab(&m, tabStatus)
				return m, nil
			}

		case "4":
			if !m.searchInput.Focused() && !m.libSearchInput.Focused() {
				switchTab(&m, tabSettings)
				return m, nil
			}

		case "5":
			if !m.searchInput.Focused() && !m.libSearchInput.Focused() {
				switchTab(&m, tabCloud)
				return m, tea.Batch(refreshCloudCmd())
			}

		case "h":
			if m.activeTab == tabSettings && !m.searchInput.Focused() {
				m.inputtingKey = "hubcap"
				m.settingsInput.SetValue("")
				m.settingsInput.EchoMode = textinput.EchoNormal
				m.settingsInput.Placeholder = "Paste Hubcap API key..."
				m.settingsInput.Focus()
				return m, nil
			}

		case "y":
			if m.activeTab == tabSettings && !m.searchInput.Focused() {
				m.inputtingKey = "ryuu"
				m.settingsInput.SetValue("")
				m.settingsInput.EchoMode = textinput.EchoPassword
				m.settingsInput.Placeholder = "Paste Ryuu auth key..."
				m.settingsInput.Focus()
				return m, nil
			}

		case "l":
			if m.activeTab == tabSettings && !m.searchInput.Focused() {
				return m, beginLuaToolsBrowserLogin(&m)
			}

		case "c":
			if m.activeTab == tabSettings && !m.searchInput.Focused() {
				cancelLuaToolsLogin(&m)
				m.inputtingKey = "luatoolscode"
				m.settingsInput.SetValue("")
				m.settingsInput.EchoMode = textinput.EchoPassword
				m.settingsInput.Placeholder = "Paste 6-character Discord login code..."
				m.settingsInput.Focus()
				return m, nil
			}

		case "t":
			if m.activeTab == tabSettings && !m.searchInput.Focused() {
				cancelLuaToolsLogin(&m)
				m.inputtingKey = "luatools_token"
				m.settingsInput.SetValue("")
				m.settingsInput.EchoMode = textinput.EchoPassword
				m.settingsInput.Placeholder = "Paste lua.tools access token..."
				m.settingsInput.Focus()
				return m, nil
			}

		case "w":
			if m.activeTab == tabSettings && !m.searchInput.Focused() {
				m.inputtingKey = "steamapi"
				m.settingsInput.SetValue("")
				m.settingsInput.EchoMode = textinput.EchoPassword
				m.settingsInput.Placeholder = "Paste Steam Web API key (32 hex chars)..."
				m.settingsInput.Focus()
				return m, nil
			}

		case "P":
			if m.activeTab == tabSettings && !m.loading && !m.searchInput.Focused() && !m.libSearchInput.Focused() && m.inputtingKey == "" {
				next := config.NextMetadataPriority(m.metadataPriority)
				if err := config.SetMetadataPriority(next); err != nil {
					m.statusMsg = fmt.Sprintf("Metadata priority update failed: %v", err)
				} else {
					m.metadataPriority = next
					m.statusMsg = fmt.Sprintf("✓ Metadata priority set to %s", next)
				}
			}

		case "U":
			if m.activeTab == tabStatus && !m.loading && !m.searchInput.Focused() && m.inputtingKey == "" {
				m.activeTab = tabStatus
				m.inUpdatesView = true
				m.updatesApplyAllConfirm = false
				m.hubcapUpdatesPending = true
				m.statusMsg = "Checking Hubcap manifest updates..."
				return m, fetchHubcapUpdatesCmd()
			}

		case "B":
			if m.activeTab == tabSettings && !m.loading && !m.searchInput.Focused() && !m.libSearchInput.Focused() && m.inputtingKey == "" {
				m.ignoreMetadataBudget = !m.ignoreMetadataBudget
				if m.ignoreMetadataBudget {
					m.statusMsg = "✓ Local metadata budget bypass enabled for add/repair"
				} else {
					m.statusMsg = "Local metadata budget bypass disabled"
				}
			}

		case "r":
			if !m.searchInput.Focused() && !m.libSearchInput.Focused() && m.inputtingKey == "" {
				cmds = append(cmds, beginLoading(&m))
				if m.activeTab == tabCloud {
					cmds = append(cmds, refreshCloudCmd())
				} else {
					cmds = append(cmds, refreshLibraryCmd())
				}
			}

		case "o":
			if m.inDetailsView && m.activeDetails != nil {
				url := fmt.Sprintf("https://steamdb.info/app/%d/subs", m.activeDetails.AppID)
				if m.inDepotView {
					rows := m.depotRows()
					if m.depotCursor >= 0 && m.depotCursor < len(rows) && rows[m.depotCursor].header == "" {
						url = fmt.Sprintf("https://steamdb.info/depot/%d/", rows[m.depotCursor].depot.ID)
					}
				}
				if err := openBrowserURL(url); err != nil {
					m.statusMsg = "SteamDB: " + url
				} else {
					m.statusMsg = "Opened " + url
				}
				break
			}
			if m.activeTab == tabLibrary && !m.inDetailsView && !m.libSearchInput.Focused() {
				m.librarySort = (m.librarySort + 1) % 3
				switch m.librarySort {
				case sortByName:
					m.statusMsg = "Library sorted by title"
				case sortByStatus:
					m.statusMsg = "Library sorted by install state"
				default:
					m.statusMsg = "Library sorted by AppID"
				}
				m.selectedLibIdx = 0
				m.libScrollOffset = 0
			}

		case "v":
			if appID, name, dlcIDs, ok := m.actionApp(); ok {
				cmds = append(cmds, beginLoading(&m), verifyAppCmd(appID, name, dlcIDs))
			}

		case "R":
			if appID, name, dlcIDs, ok := m.actionApp(); ok {
				cmds = append(cmds, beginLoading(&m), repairAppCmd(appID, name, dlcIDs, m.ignoreMetadataBudget, m.metadataPriority))
			}

		case "p":
			if appID, _, _, ok := m.actionApp(); ok {
				cmds = append(cmds, beginLoading(&m), postInstallAppCmd(appID))
			}

		case "up", "k":
			if m.searchInput.Focused() {
				break
			}
			if m.inDetailsView && m.activeDetails != nil {
				if m.inDepotView {
					m.moveDepotCursor(-1)
					rows := m.depotRows()
					m.depotScrollOffset = scrollOffsetForSelection(m.depotScrollOffset, m.depotCursor, len(rows), m.listHeight())
				} else {
					total := len(m.activeDetails.DLCAppIDs)
					m.detailsDLCIdx = clampIndex(m.detailsDLCIdx-1, total)
					m.detailsScrollOffset = scrollOffsetForSelection(m.detailsScrollOffset, m.detailsDLCIdx, total, m.listHeight())
				}
				break
			}
			if m.activeTab == tabLibrary && !m.inDetailsView {
				if m.selectedLibIdx > 0 {
					m.selectedLibIdx--
				}
				if m.selectedLibIdx < m.libScrollOffset {
					m.libScrollOffset = m.selectedLibIdx
				}
			} else if m.activeTab == tabSearch && !m.inDetailsView && len(m.searchResults) > 0 {
				if m.selectedSrcIdx > 0 {
					m.selectedSrcIdx--
				}
				if m.selectedSrcIdx < m.srcScrollOffset {
					m.srcScrollOffset = m.selectedSrcIdx
				}
			} else if m.activeTab == tabCloud && m.cloudStatus != nil && len(m.cloudStatus.Apps) > 0 {
				if m.selectedCloudIdx > 0 {
					m.selectedCloudIdx--
				}
				m.cloudScrollOffset = scrollOffsetForSelection(m.cloudScrollOffset, m.selectedCloudIdx, len(m.cloudStatus.Apps), m.listHeight())
			}

		case "down", "j":
			if m.searchInput.Focused() {
				break
			}
			if m.inDetailsView && m.activeDetails != nil {
				if m.inDepotView {
					m.moveDepotCursor(1)
					rows := m.depotRows()
					m.depotScrollOffset = scrollOffsetForSelection(m.depotScrollOffset, m.depotCursor, len(rows), m.listHeight())
				} else {
					total := len(m.activeDetails.DLCAppIDs)
					m.detailsDLCIdx = clampIndex(m.detailsDLCIdx+1, total)
					m.detailsScrollOffset = scrollOffsetForSelection(m.detailsScrollOffset, m.detailsDLCIdx, total, m.listHeight())
				}
				break
			}
			if m.activeTab == tabLibrary && !m.inDetailsView {
				apps := m.filteredLibraryApps()
				if m.selectedLibIdx < len(apps)-1 {
					m.selectedLibIdx++
				}
				maxVisible := m.listHeight()
				if m.selectedLibIdx >= m.libScrollOffset+maxVisible {
					m.libScrollOffset = m.selectedLibIdx - maxVisible + 1
				}
			} else if m.activeTab == tabSearch && !m.inDetailsView && len(m.searchResults) > 0 {
				if m.selectedSrcIdx < len(m.searchResults)-1 {
					m.selectedSrcIdx++
				}
				maxVisible := m.listHeight()
				if m.selectedSrcIdx >= m.srcScrollOffset+maxVisible {
					m.srcScrollOffset = m.selectedSrcIdx - maxVisible + 1
				}
			} else if m.activeTab == tabCloud && m.cloudStatus != nil && len(m.cloudStatus.Apps) > 0 {
				if m.selectedCloudIdx < len(m.cloudStatus.Apps)-1 {
					m.selectedCloudIdx++
				}
				m.cloudScrollOffset = scrollOffsetForSelection(m.cloudScrollOffset, m.selectedCloudIdx, len(m.cloudStatus.Apps), m.listHeight())
			}

		case "/":
			if m.activeTab == tabLibrary && !m.inDetailsView {
				m.libSearchInput.Focus()
				return m, textinput.Blink
			}

		case "enter":
			if m.loading || m.searchPending {
				break
			}
			switch m.activeTab {
			case tabLibrary:
				if m.inDetailsView {
					if m.activeDetails != nil {
						cmds = append(cmds, beginLoading(&m), performHandoffCmd(m.activeDetails, m.selectedDLCs, m.selectedDepots, true, m.preserveUnlistedDLCs(), m.ignoreMetadataBudget, m.metadataPriority, true))
					}
				} else if m.libSearchInput.Focused() {
					m.libSearchInput.Blur()
				} else {
					apps := m.filteredLibraryApps()
					if len(apps) > 0 && m.selectedLibIdx >= 0 && m.selectedLibIdx < len(apps) {
						cmds = append(cmds, beginLoading(&m), fetchDetailsCmd(apps[m.selectedLibIdx]))
					}
				}
			case tabSearch:
				if m.inDetailsView {
					if m.activeDetails != nil {
						cmds = append(cmds, beginLoading(&m), performHandoffCmd(m.activeDetails, m.selectedDLCs, m.selectedDepots, true, m.preserveUnlistedDLCs(), m.ignoreMetadataBudget, m.metadataPriority, true))
					}
				} else if m.searchInput.Focused() {
					query := strings.TrimSpace(m.searchInput.Value())
					if query != "" {
						m.searchSeq++
						m.searchPending = true
						m.searchResults = nil
						m.selectedSrcIdx = 0
						m.srcScrollOffset = 0
						m.searchInput.Blur()
						cmds = append(cmds, beginLoading(&m), searchStoreCmd(query, m.searchSeq))
					}
				} else if m.selectedSrcIdx >= 0 && m.selectedSrcIdx < len(m.searchResults) {
					item := m.searchResults[m.selectedSrcIdx]
					if item.Type == "sub" {
						cmds = append(cmds, beginLoading(&m), fetchPackageCmd(item.AppID))
					} else {
						cmds = append(cmds, beginLoading(&m), fetchDetailsCmd(item.AppID))
					}
				}
			case tabCloud:
				if !m.inDetailsView {
					if cmd, ok := m.syncSelectedCloudCmd(); ok {
						cmds = append(cmds, beginLoading(&m), cmd)
					}
				}
			}

		case "i":
			if m.inDetailsView && m.activeDetails != nil {
				cmds = append(cmds, beginLoading(&m), performHandoffCmd(m.activeDetails, m.selectedDLCs, m.selectedDepots, true, m.preserveUnlistedDLCs(), m.ignoreMetadataBudget, m.metadataPriority, true))
			}

		case "s":
			if m.activeTab == tabCloud && !m.inDetailsView {
				if cmd, ok := m.syncSelectedCloudCmd(); ok {
					cmds = append(cmds, beginLoading(&m), cmd)
				}
			}

		case "a":
			if m.inDetailsView && m.activeDetails != nil {
				cmds = append(cmds, beginLoading(&m), performHandoffCmd(m.activeDetails, m.selectedDLCs, m.selectedDepots, true, m.preserveUnlistedDLCs(), m.ignoreMetadataBudget, m.metadataPriority, false))
			}

		case "g":
			if m.inDetailsView && m.activeDetails != nil {
				cmds = append(cmds, beginLoading(&m), generateAppAchievementSchemaCmd(m.activeDetails.AppID, m.steamAPIKey))
			} else if m.activeTab == tabLibrary && !m.libSearchInput.Focused() {
				apps := m.filteredLibraryApps()
				if len(apps) > 0 && m.selectedLibIdx >= 0 && m.selectedLibIdx < len(apps) {
					cmds = append(cmds, beginLoading(&m), generateAppAchievementSchemaCmd(apps[m.selectedLibIdx], m.steamAPIKey))
				}
			}

		case "d", "delete":
			if m.activeTab == tabLibrary && !m.libSearchInput.Focused() {
				apps := m.filteredLibraryApps()
				if len(apps) > 0 && m.selectedLibIdx >= 0 && m.selectedLibIdx < len(apps) {
					appID := apps[m.selectedLibIdx]
					m.statusMsg = fmt.Sprintf("✓ Removed AppID %d from SLSsteam", appID)
					cmds = append(cmds, beginLoading(&m), removeAppCmd(appID))
				}
			}

		case "D":
			if m.inDetailsView && m.activeDetails != nil {
				if m.inDepotView {
					m.inDepotView = false
				} else if len(m.depotCatalog) > 0 {
					m.inDepotView = true
					m.depotScrollOffset = 0
					m.focusFirstDepot()
				}
			}

		case " ":
			if m.inDetailsView && m.activeDetails != nil {
				if m.inDepotView {
					m.toggleDepotRow()
				} else if len(m.activeDetails.DLCAppIDs) > 0 {
					idx := clampIndex(m.detailsDLCIdx, len(m.activeDetails.DLCAppIDs))
					m.toggleDLC(m.activeDetails.DLCAppIDs[idx])
				}
			}

		case "A":
			if m.inDetailsView && m.activeDetails != nil {
				if m.inDepotView {
					m.toggleAllDepots()
				} else {
					m.toggleAllDLCs()
				}
			}

		case "esc":
			cancelLuaToolsLogin(&m)
			if m.inDepotView {
				m.inDepotView = false
			} else if m.inDetailsView {
				exitDetails(&m)
			} else if m.libSearchInput.Focused() || m.libSearchInput.Value() != "" {
				m.libSearchInput.Blur()
				m.libSearchInput.Reset()
				m.selectedLibIdx = 0
				m.libScrollOffset = 0
			} else if m.searchInput.Focused() {
				m.searchInput.Blur()
			} else if m.activeTab == tabSearch && !m.inDetailsView {
				m.searchInput.Focus()
				cmds = append(cmds, textinput.Blink)
			}
		}

		if m.activeTab == tabSearch && m.searchInput.Focused() && !m.inDetailsView {
			var cmd tea.Cmd
			m.searchInput, cmd = m.searchInput.Update(msg)
			cmds = append(cmds, cmd)
		}
	}

	m.syncViewports()
	return m, tea.Batch(cmds...)
}

func (m model) renderBanner() string {
	version := m.version
	if version == "" {
		version = "dev"
	}

	banner := strings.Join([]string{
		"   ╭──────────────────────────────────────────────╮",
		"   │   ███████╗████████╗███╗   ███╗               │",
		"   │   ██╔════╝╚══██╔══╝████╗ ████║   Steam Tool  │",
		"   │   ███████╗   ██║   ██╔████╔██║   Manager     │",
		fmt.Sprintf("   │   ╚════██║   ██║   ██║╚██╔╝██║   v%-11s│", version),
		"   │   ███████║   ██║   ██║ ╚═╝ ██║               │",
		"   │   ╚══════╝   ╚═╝   ╚═╝     ╚═╝               │",
		"   ╰──────────────────────────────────────────────╯",
	}, "\n")

	return lipgloss.NewStyle().Foreground(ColorNeonCyan).Render(banner) + "\n\n"
}

func statusStyle(text string) lipgloss.Style {
	lower := strings.ToLower(text)
	switch {
	case strings.HasPrefix(text, "✓"):
		return StyleBadgeSuccess
	case strings.Contains(lower, "error"), strings.Contains(lower, "failed"), strings.Contains(lower, "must be"):
		return StyleBadgeDanger
	default:
		return StyleBadgeWarning
	}
}

func (m model) renderStatusMessage(text string) string {
	return statusStyle(text).Render(text)
}

func (m model) View() string {
	m.syncViewports()
	var b strings.Builder

	b.WriteString(m.renderBanner())

	tabLib := StyleTabInactive.Render("1: Library")
	tabSrc := StyleTabInactive.Render("2: Search / Add")
	tabSts := StyleTabInactive.Render("3: System Status")
	tabSet := StyleTabInactive.Render("4: Settings")
	tabCloudLabel := StyleTabInactive.Render("5: Cloud Saves")

	switch m.activeTab {
	case tabLibrary:
		tabLib = StyleTabActive.Render("1: Library")
	case tabSearch:
		tabSrc = StyleTabActive.Render("2: Search / Add")
	case tabStatus:
		tabSts = StyleTabActive.Render("3: System Status")
	case tabSettings:
		tabSet = StyleTabActive.Render("4: Settings")
	case tabCloud:
		tabCloudLabel = StyleTabActive.Render("5: Cloud Saves")
	}

	tabs := lipgloss.JoinHorizontal(lipgloss.Top, tabLib, "  ", tabSrc, "  ", tabSts, "  ", tabSet, "  ", tabCloudLabel)
	b.WriteString(tabs + "\n")
	b.WriteString(StyleHeader.Render(strings.Repeat("━", m.contentWidth(defaultSeparatorWidth))) + "\n")

	switch m.activeTab {
	case tabLibrary:
		b.WriteString(m.renderLibraryView())
	case tabSearch:
		b.WriteString(m.renderSearchView())
	case tabStatus:
		b.WriteString(m.renderStatusView())
	case tabSettings:
		b.WriteString(m.renderSettingsView())
	case tabCloud:
		b.WriteString(m.renderCloudView())
	}

	if m.loading {
		b.WriteString(fmt.Sprintf("\n%s Loading...\n", m.spinner.View()))
	} else if m.statusMsg != "" {
		b.WriteString("\n" + m.renderStatusMessage(m.statusMsg) + "\n")
	} else {
		b.WriteString("\n\n")
	}

	b.WriteString(m.renderFooter())

	return b.String()
}

func listBoxStyle() lipgloss.Style {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorderGlow).
		Padding(0, 1).
		Width(68)
}

func panelBoxStyle(width int) lipgloss.Style {
	style := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorderGlow).
		Padding(0, 1)
	if width > 0 {
		style = style.Width(width)
	}
	return style
}

func (m model) librarySelectionWindow() (selIdx, scrollOffset int) {
	filtered := m.filteredLibraryApps()
	maxVisible := m.listHeight()

	selIdx = m.selectedLibIdx
	if selIdx >= len(filtered) {
		if len(filtered) > 0 {
			selIdx = len(filtered) - 1
		} else {
			selIdx = 0
		}
	}

	scrollOffset = m.libScrollOffset
	if selIdx < scrollOffset {
		scrollOffset = selIdx
	}
	if selIdx >= scrollOffset+maxVisible {
		scrollOffset = selIdx - maxVisible + 1
	}
	if scrollOffset < 0 {
		scrollOffset = 0
	}
	if len(filtered) > 0 && scrollOffset >= len(filtered) {
		scrollOffset = max(0, len(filtered)-maxVisible)
	}
	return selIdx, scrollOffset
}

func (m model) libraryListContent() string {
	var b strings.Builder
	filtered := m.filteredLibraryApps()
	maxVisible := m.listHeight()
	selIdx, scrollOffset := m.librarySelectionWindow()

	if len(filtered) == 0 {
		if len(m.installedApps) == 0 {
			b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("No items currently registered in SLSsteam.") + "\n")
			b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorNeonCyan).Render("Press [2] to search and add games to your library!") + "\n")
		} else {
			b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("No items match your search query.") + "\n")
			b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorNeonCyan).Render("Press [Esc] to clear the filter.") + "\n")
		}
		for i := 0; i < maxVisible; i++ {
			b.WriteString(" \n")
		}
		return b.String()
	}

	b.WriteString(listTableHeader(true, m.listSeparatorWidth()))

	end := scrollOffset + maxVisible
	if end > len(filtered) {
		end = len(filtered)
	}

	if scrollOffset > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▲ %d more above", scrollOffset)) + "\n")
	} else {
		b.WriteString(" \n")
	}

	for i := scrollOffset; i < end; i++ {
		appID := filtered[i]
		prefix := "  "
		style := StyleNormalRow
		if i == selIdx {
			prefix = lipgloss.NewStyle().Foreground(ColorNeonCyan).Bold(true).Render("▶ ")
			style = StyleSelectedRow
		}
		name := truncateRunes(displayAppName(m.installedNames[appID], appID), listNameMaxRunes)
		badges := m.libraryBadges(appID)
		b.WriteString(style.Render(fmt.Sprintf("%s%-*d %-*s %s", prefix, listAppIDWidth, appID, listNameWidth, name, badges)) + "\n")
	}

	for i := end - scrollOffset; i < maxVisible; i++ {
		b.WriteString(" \n")
	}

	remaining := len(filtered) - end
	if remaining > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▼ %d more below", remaining)) + "\n")
	} else {
		b.WriteString(" \n")
	}
	return b.String()
}

func (m model) renderLibraryView() string {
	if m.inDetailsView && m.activeDetails != nil {
		return m.renderDetailsPane()
	}

	var b strings.Builder
	filtered := m.filteredLibraryApps()
	total := len(m.installedApps)

	countStr := fmt.Sprintf("%d %s", total, itemCountLabel(total))
	if len(filtered) != total {
		countStr = fmt.Sprintf("%d matched / %d total", len(filtered), total)
	}
	title := fmt.Sprintf("✦ Unlocked Content (%s)", countStr)
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonViolet).Render(title) + "\n\n")
	b.WriteString("  " + m.libSearchInput.View() + "\n\n")

	b.WriteString(listBoxStyle().Render(m.libraryViewport.View()) + "\n\n")
	return b.String()
}

func (m model) searchSelectionWindow() (selIdx, scrollOffset int) {
	maxVisible := m.listHeight()

	selIdx = m.selectedSrcIdx
	if selIdx >= len(m.searchResults) {
		if len(m.searchResults) > 0 {
			selIdx = len(m.searchResults) - 1
		} else {
			selIdx = 0
		}
	}

	scrollOffset = m.srcScrollOffset
	if selIdx < scrollOffset {
		scrollOffset = selIdx
	}
	if selIdx >= scrollOffset+maxVisible {
		scrollOffset = selIdx - maxVisible + 1
	}
	if scrollOffset < 0 {
		scrollOffset = 0
	}
	if len(m.searchResults) > 0 && scrollOffset >= len(m.searchResults) {
		scrollOffset = max(0, len(m.searchResults)-maxVisible)
	}
	return selIdx, scrollOffset
}

func (m model) searchListContent() string {
	var b strings.Builder
	maxVisible := m.listHeight()

	if len(m.searchResults) == 0 {
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("Type a game name or AppID, then press [Enter].") + "\n")
		for i := 0; i < maxVisible+1; i++ {
			b.WriteString(" \n")
		}
		return b.String()
	}

	b.WriteString(listTableHeader(false, m.listSeparatorWidth()))

	selIdx, scrollOffset := m.searchSelectionWindow()
	end := scrollOffset + maxVisible
	if end > len(m.searchResults) {
		end = len(m.searchResults)
	}
	if scrollOffset > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▲ %d more above", scrollOffset)) + "\n")
	} else {
		b.WriteString(" \n")
	}

	for i := scrollOffset; i < end; i++ {
		item := m.searchResults[i]
		prefix := "  "
		style := StyleNormalRow
		if i == selIdx {
			prefix = lipgloss.NewStyle().Foreground(ColorNeonCyan).Bold(true).Render("▶ ")
			style = StyleSelectedRow
		}
		label := displayAppName(item.Name, item.AppID)
		if item.Type == "sub" {
			label += " [bundle]"
		}
		name := truncateRunes(label, listNameMaxRunes)
		row := fmt.Sprintf("%s%-*d %-*s", prefix, listAppIDWidth, item.AppID, listNameWidth, name)
		b.WriteString(style.Render(row) + "\n")
	}

	for i := end - scrollOffset; i < maxVisible; i++ {
		b.WriteString(" \n")
	}

	remaining := len(m.searchResults) - end
	if remaining > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▼ %d more below", remaining)) + "\n")
	} else {
		b.WriteString(" \n")
	}
	return b.String()
}

func (m model) renderSearchView() string {
	if m.inDetailsView && m.activeDetails != nil {
		return m.renderDetailsPane()
	}

	var b strings.Builder
	b.WriteString("  " + m.searchInput.View() + "\n\n")
	b.WriteString(listBoxStyle().Render(m.searchViewport.View()) + "\n\n")
	b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("Enter: search / open selected result   ↑/↓: select   Esc: edit query") + "\n")
	return b.String()
}

func (m model) detailsContent() string {
	info := m.activeDetails
	if info == nil {
		return ""
	}
	if m.inDepotView {
		return m.depotContent()
	}

	var b strings.Builder
	title := lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("✦ " + displayAppName(info.Name, info.AppID))
	meta := []string{fmt.Sprintf("AppID: %d", info.AppID)}
	if infoType := strings.TrimSpace(info.Type); infoType != "" {
		meta = append(meta, "Type: "+infoType)
	}
	if release := strings.TrimSpace(info.ReleaseDate); release != "" {
		meta = append(meta, "Release: "+release)
	}
	appInfo := strings.Join(meta, "  │  ")

	b.WriteString(title + "\n")
	b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(appInfo) + "\n")
	b.WriteString("  " + m.libraryBadges(info.AppID) + "\n")
	if m.hubcapKey == "" && m.luaToolsToken == "" && m.ryuuKey == "" {
		b.WriteString("  " + StyleBadgeWarning.Render("No metadata provider configured; press [4] then [h] Hubcap, [y] Ryuu, or [l] lua.tools login") + "\n")
	}
	b.WriteString("\n")

	if info.ShortDescription != "" {
		b.WriteString(lipgloss.NewStyle().Italic(true).Foreground(ColorText).Render(truncateRunes(info.ShortDescription, 160)) + "\n\n")
	}

	if len(m.depotCatalog) > 0 {
		selectedSize := int64(0)
		largeBaseDepots := 0
		preferNative := m.prefersNativeBase()
		for _, depot := range m.depotCatalog {
			if !m.selectedDepots[depot.ID] || !depot.RunsOn(runtime.GOOS) {
				continue
			}
			selectedSize += depot.Size
			if depot.Role != "base" || depot.Size <= 10*1024*1024*1024 {
				continue
			}
			if preferNative && len(depot.OSList) > 0 && !depot.NativeOn(runtime.GOOS) {
				continue
			}
			largeBaseDepots++
		}
		b.WriteString(lipgloss.NewStyle().Foreground(ColorSubtext).Render(
			fmt.Sprintf("Selected content: %s   [D] Depots", formatSize(selectedSize))) + "\n")
		for _, warning := range m.depotPlan.Warnings {
			b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonYellow).Render("Warning: "+warning) + "\n")
		}
		if largeBaseDepots > 1 {
			b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonYellow).Render(
				fmt.Sprintf("Warning: %d large base depots selected; check [D] and [o] SteamDB before installing.", largeBaseDepots)) + "\n")
		}
		b.WriteString("\n")
	} else if m.depotCatalogPending {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorSubtext).Render(
			"Checking SteamCMD for depot metadata...") + "\n\n")
	} else {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorSubtext).Render(
			"Depot metadata unavailable; use [o] to inspect SteamDB.") + "\n\n")
	}

	if len(info.DLCAppIDs) > 0 {
		selectedCount := 0
		for _, dlcID := range info.DLCAppIDs {
			if m.selectedDLCs[dlcID] {
				selectedCount++
			}
		}
		b.WriteString(fmt.Sprintf("DLCs (%d/%d selected) [Space] toggle  [A] all:\n", selectedCount, len(info.DLCAppIDs)))

		visible := min(m.listHeight(), 6)
		cursor := clampIndex(m.detailsDLCIdx, len(info.DLCAppIDs))
		offset := scrollOffsetForSelection(m.detailsScrollOffset, cursor, len(info.DLCAppIDs), visible)
		end := min(len(info.DLCAppIDs), offset+visible)
		if offset > 0 {
			b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▲ %d more above", offset)) + "\n")
		} else {
			b.WriteString(" \n")
		}
		for i := offset; i < end; i++ {
			dlcID := info.DLCAppIDs[i]
			box := lipgloss.NewStyle().Foreground(ColorOverlay).Render("[ ]")
			if m.selectedDLCs[dlcID] {
				box = lipgloss.NewStyle().Foreground(ColorNeonGreen).Bold(true).Render("[✓]")
			}
			prefix := "  "
			if i == cursor {
				prefix = lipgloss.NewStyle().Foreground(ColorNeonCyan).Bold(true).Render("▶ ")
			}
			name := strings.TrimSpace(info.DLCNames[dlcID])
			if name == "" || name == fmt.Sprintf("App %d", dlcID) {
				b.WriteString(fmt.Sprintf("%s%s AppID %d\n", prefix, box, dlcID))
				continue
			}
			b.WriteString(fmt.Sprintf("%s%s AppID %-8d %s\n", prefix, box, dlcID, truncateRunes(name, 38)))
		}
		remaining := len(info.DLCAppIDs) - end
		if remaining > 0 {
			b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▼ %d more below", remaining)) + "\n")
		} else {
			b.WriteString(" \n")
		}
		b.WriteString("\n")
	}

	btnInstall := StyleBadgeSuccess.Render(" [i / Enter] Install in Steam ")
	btnUnlock := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#052238")).Background(ColorNeonCyan).Padding(0, 1).Render(" [a] Unlock in Library Only ")
	btnCheevo := StyleBadgeWarning.Render(" [g] Generate Achievements ")
	btnDepots := StyleTabInactive.Render(" [D] Depots ")
	btnBack := StyleTabInactive.Render(" [Esc] Back ")

	buttons := []string{btnInstall, btnUnlock, btnCheevo}
	if len(m.depotCatalog) > 0 {
		buttons = append(buttons, btnDepots)
	}
	buttons = append(buttons, btnBack)
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Center, buttons...) + "\n")
	return b.String()
}

func (m model) depotContent() string {
	info := m.activeDetails
	if info == nil {
		return ""
	}
	rows := m.depotRows()
	var b strings.Builder
	title := lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("✦ " + displayAppName(info.Name, info.AppID))
	b.WriteString(title + "\n")
	b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(
		fmt.Sprintf("AppID: %d  │  Depot Selection  │  [o] SteamDB", info.AppID)) + "\n\n")

	selectedSize := int64(0)
	for _, depot := range m.depotCatalog {
		if m.selectedDepots[depot.ID] && depot.RunsOn(runtime.GOOS) {
			selectedSize += depot.Size
		}
	}
	selectedLine := fmt.Sprintf("Selected size: %s   [Space] toggle  [A] all  [Esc] back", formatSize(selectedSize))
	b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(ColorNeonViolet).Render(selectedLine) + "\n\n")

	visible := m.listHeight()
	cursor := clampIndex(m.depotCursor, len(rows))
	offset := scrollOffsetForSelection(m.depotScrollOffset, cursor, len(rows), visible)
	end := min(len(rows), offset+visible)
	if offset > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▲ %d more above", offset)) + "\n")
	} else {
		b.WriteString(" \n")
	}
	for i := offset; i < end; i++ {
		row := rows[i]
		if row.header != "" {
			b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(ColorNeonViolet).Render("  "+row.header) + "\n")
			continue
		}
		depot := row.depot
		box := lipgloss.NewStyle().Foreground(ColorOverlay).Render("[ ]")
		if depot.Blacklisted {
			box = lipgloss.NewStyle().Foreground(ColorNeonYellow).Render("[✖]")
		} else if depot.Shared {
			box = lipgloss.NewStyle().Foreground(ColorSubtext).Render("[🔒]")
		} else if m.selectedDepots[depot.ID] {
			box = lipgloss.NewStyle().Foreground(ColorNeonGreen).Bold(true).Render("[✓]")
		}
		prefix := "  "
		if i == cursor {
			prefix = lipgloss.NewStyle().Foreground(ColorNeonCyan).Bold(true).Render("▶ ")
		}
		readiness := m.depotReadiness(depot)
		if readiness != "" {
			readiness = StyleBadgeWarning.Render("[" + readiness + "]")
		}
		b.WriteString(fmt.Sprintf("%s%s %-*d %-34s %10s %s\n", prefix, box, listAppIDWidth, depot.ID,
			truncateRunes(m.depotLabel(depot), 32), formatSize(depot.Size), readiness))
	}
	remaining := len(rows) - end
	if remaining > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▼ %d more below", remaining)) + "\n")
	} else {
		b.WriteString(" \n")
	}
	b.WriteString("\n")
	b.WriteString(StyleTabInactive.Render(" [D/Esc] Back to DLCs ") + "\n")
	return b.String()
}

func (m model) renderDetailsPane() string {
	if m.activeDetails == nil {
		return ""
	}
	return listBoxStyle().Render(m.detailsViewport.View()) + "\n"
}

func (m model) cloudSelectionWindow() (selIdx, scrollOffset int) {
	if m.cloudStatus == nil {
		return 0, 0
	}
	visible := m.listHeight()
	selIdx = m.selectedCloudIdx
	if selIdx >= len(m.cloudStatus.Apps) {
		if len(m.cloudStatus.Apps) > 0 {
			selIdx = len(m.cloudStatus.Apps) - 1
		} else {
			selIdx = 0
		}
	}
	scrollOffset = scrollOffsetForSelection(m.cloudScrollOffset, selIdx, len(m.cloudStatus.Apps), visible)
	if scrollOffset < 0 {
		scrollOffset = 0
	}
	return selIdx, scrollOffset
}

func (m model) cloudListContent() string {
	if m.cloudStatus == nil {
		return ""
	}

	var b strings.Builder
	st := m.cloudStatus
	authBadge := StyleBadgeDanger.Render("NOT AUTHENTICATED")
	if st.Authenticated {
		authBadge = StyleBadgeSuccess.Render("AUTHENTICATED")
	}
	cliBadge := StyleBadgeDanger.Render("NOT INSTALLED")
	if st.CLIInstalled {
		cliBadge = StyleBadgeSuccess.Render("INSTALLED")
	}

	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Remote Provider:"), st.Provider))
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Authentication:"), authBadge))
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("CloudRedirect CLI:"), cliBadge))
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Storage Root:"), lipgloss.NewStyle().Foreground(ColorText).Render(st.StorageRoot)))
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Account ID:"), lipgloss.NewStyle().Foreground(ColorText).Render(st.AccountID)))
	lastChecked := st.LastChecked
	if st.ScanState != "" {
		lastChecked += "  (" + st.ScanState + ")"
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Last Checked:"), lipgloss.NewStyle().Foreground(ColorText).Render(lastChecked)))

	b.WriteString(fmt.Sprintf("  %s (%d total):\n\n", lipgloss.NewStyle().Bold(true).Foreground(ColorNeonViolet).Render("✦ Cloud Apps"), len(st.Apps)))
	if len(st.Apps) == 0 {
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("No cloud save entries found for the current provider.") + "\n")
		return b.String()
	}

	b.WriteString(listTableHeader(false, m.listSeparatorWidth()))

	selIdx, scrollOffset := m.cloudSelectionWindow()
	visible := m.listHeight()
	end := min(len(st.Apps), scrollOffset+visible)
	if scrollOffset > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▲ %d more above", scrollOffset)) + "\n")
	} else {
		b.WriteString(" \n")
	}
	for i := scrollOffset; i < end; i++ {
		app := st.Apps[i]
		prefix := "  "
		style := StyleNormalRow
		if i == selIdx {
			prefix = lipgloss.NewStyle().Foreground(ColorNeonCyan).Bold(true).Render("▶ ")
			style = StyleSelectedRow
		}
		name := truncateRunes(displayAppName(app.Name, app.AppID), listNameMaxRunes)
		b.WriteString(style.Render(fmt.Sprintf("%s%-*d %-*s", prefix, listAppIDWidth, app.AppID, listNameWidth, name)) + "\n")
	}
	remaining := len(st.Apps) - end
	if remaining > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(ColorNeonViolet).Render(fmt.Sprintf("    ▼ %d more below", remaining)) + "\n")
	} else {
		b.WriteString(" \n")
	}
	return b.String()
}

func (m model) renderCloudView() string {
	var b strings.Builder
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Cloud Saves (CloudRedirect)") + "\n\n")

	if m.cloudStatus == nil {
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("Press [r] to load cloud save status.") + "\n")
		return b.String()
	}
	b.WriteString(listBoxStyle().Render(m.cloudViewport.View()) + "\n\n")
	b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("↑/↓: navigate   [Enter/s] sync selected app   [r] refresh") + "\n")
	return b.String()
}

func (m model) statusContent() string {
	var b strings.Builder
	st := m.systemStatus

	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Diagnostics & System Health") + "\n\n")

	steamBadge := StyleBadgeDanger.Render("STOPPED")
	if st.SteamRunning {
		steamBadge = StyleBadgeSuccess.Render(fmt.Sprintf("RUNNING (PID %v)", st.SteamPIDs))
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Steam Client:"), steamBadge))

	slsBadge := StyleBadgeDanger.Render("NOT LOADED")
	if st.SLSsteamInjected {
		slsBadge = StyleBadgeSuccess.Render("ACTIVE (LD_AUDIT 64-bit)")
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("SLSsteam Hook:"), slsBadge))

	pipeBadge := StyleBadgeInactive.Render("CLOSED (Steam not running)")
	if st.PipeAvailable {
		pipeBadge = StyleBadgeSuccess.Render(fmt.Sprintf("LISTENING (%s)", slsapi.GetPipePath()))
	} else if st.SteamRunning {
		pipeBadge = StyleBadgeWarning.Render("CLOSED (Restart Steam to activate)")
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("IPC API Pipe:"), pipeBadge))

	fwBadge := StyleBadgeSuccess.Render("HEALTHY")
	if !st.FileWatcherHealthy {
		fwBadge = StyleBadgeDanger.Render("CRASHED (Restart Steam)")
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("FileWatcher Thread:"), fwBadge))

	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("SLS Config Directory:"), lipgloss.NewStyle().Foreground(ColorText).Render(st.ConfigDir)))
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("SLSsteam Log File:"), lipgloss.NewStyle().Foreground(ColorText).Render(st.LogPath)))

	if m.hubcapUpdatesPending {
		b.WriteString("\n  " + StyleBadgeWarning.Render("Checking Hubcap manifest updates...") + "\n")
	} else if m.hubcapUpdatesChecked {
		b.WriteString("\n  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Hubcap Manifest Updates") + "\n")
		printed := 0
		for _, update := range m.hubcapUpdates {
			if update.Status != "changed" && update.Status != "new" && update.Status != "error" {
				continue
			}
			printed++
			b.WriteString(fmt.Sprintf("  %-12d %-8s %s\n", update.AppID, update.Status, metadata.HubcapUpdateSummary(update)))
		}
		if printed == 0 {
			b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("No new Hubcap manifests.") + "\n")
		}
	}

	return b.String()
}

func (m model) settingsContent() string {
	var b strings.Builder
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("⚙ API Integrations & Local Cache") + "\n\n")

	steamAPIStatus := StyleBadgeInactive.Render("OPTIONAL (SLSsteam fetches at launch)")
	if m.steamAPIKey != "" {
		steamAPIStatus = StyleBadgeSuccess.Render("ACTIVE (" + maskSecret(m.steamAPIKey) + ")")
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Steam Web API Key:"), steamAPIStatus))

	hubcapStatus := StyleBadgeDanger.Render("NOT CONFIGURED")
	if m.hubcapKey != "" {
		hubcapStatus = StyleBadgeSuccess.Render("ACTIVE (" + maskSecret(m.hubcapKey) + ")")
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Hubcap Manifest API:"), hubcapStatus))

	ryuuStatus := StyleBadgeDanger.Render("NOT CONFIGURED")
	if m.ryuuKey != "" {
		ryuuStatus = StyleBadgeSuccess.Render("ACTIVE (" + maskSecret(m.ryuuKey) + ")")
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Ryuu Manifests API:"), ryuuStatus))

	luaToolsStatus := StyleBadgeDanger.Render("NOT CONFIGURED")
	if m.luaToolsLogin != nil {
		luaToolsStatus = StyleBadgeWarning.Render("AWAITING DISCORD")
	} else if m.luaToolsCodeLoginPending {
		luaToolsStatus = StyleBadgeWarning.Render("CONNECTING")
	} else if m.luaToolsToken != "" {
		if m.luaToolsToken == luaToolsLumenSession {
			luaToolsStatus = StyleBadgeSuccess.Render("ACTIVE (Lumen session)")
		} else {
			luaToolsStatus = StyleBadgeSuccess.Render("ACTIVE (" + maskSecret(m.luaToolsToken) + ")")
		}
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("lua.tools Session:"), luaToolsStatus))

	if m.hubcapKey == "" && m.luaToolsToken == "" && m.ryuuKey == "" {
		b.WriteString("  " + StyleBadgeWarning.Render("SETUP NEEDED: press [h] for Hubcap, [y] for Ryuu, or [l] to log in to lua.tools") + "\n")
	}
	b.WriteString("\n")

	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Local KeyStore Cache:"), lipgloss.NewStyle().Foreground(ColorText).Render(fmt.Sprintf("%d keys", m.cachedKeys))))
	b.WriteString(fmt.Sprintf("  %-25s %s\n\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Metadata Budget:"), lipgloss.NewStyle().Foreground(ColorText).Render(fmt.Sprintf("Hubcap %d/%d, lua.tools %d/%d, Ryuu %d/%d",
		m.hubcapBudget, metadata.DailyRefreshLimitFor(config.MetadataPriorityHubcap),
		m.luaToolsBudget, metadata.DailyRefreshLimitFor(config.MetadataPriorityLuaTools),
		m.ryuuBudget, metadata.DailyRefreshLimitFor(config.MetadataPriorityRyuu)))))

	priority := m.metadataPriority
	if priority == "" {
		priority = config.GetMetadataPriority()
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Metadata Priority:"), lipgloss.NewStyle().Foreground(ColorText).Render(priority+" first  [P] toggle")))
	b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Hubcap Budget Mode:"), lipgloss.NewStyle().Foreground(ColorText).Render(config.GetHubcapBudgetMode())))
	if m.lastMetadataFallback != "" {
		b.WriteString(fmt.Sprintf("  %-25s %s\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Last Fallback:"), lipgloss.NewStyle().Foreground(ColorOverlay).Render(m.lastMetadataFallback)))
	}
	b.WriteString("\n")

	budgetStatus := "off (per-provider daily limits)"
	if m.ignoreMetadataBudget {
		budgetStatus = "ON (add/repair ignores the local budget)"
	}
	b.WriteString(fmt.Sprintf("  %-25s %s\n\n", lipgloss.NewStyle().Foreground(ColorSubtext).Render("Budget Bypass:"), lipgloss.NewStyle().Foreground(ColorText).Render(budgetStatus)))

	if m.luaToolsLogin != nil && m.luaToolsLoginURL != "" {
		b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Discord Login:") + "\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("Approve in your browser, or open:") + "\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorText).Render(m.luaToolsLoginURL) + "\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("[Esc] Cancel login") + "\n\n")
	}

	if m.inputtingKey == "steamapi" {
		b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Enter Steam Web API Key:") + "\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("Get a free key at https://steamcommunity.com/dev/apikey") + "\n\n")
		b.WriteString("  " + m.settingsInput.View() + "\n\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("[Enter] Save and generate schemas   [Esc] Cancel") + "\n")
		return b.String()
	}

	if m.inputtingKey == "hubcap" {
		b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Enter Hubcap API Key:") + "\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("Get your key from https://hubcapmanifest.com/api-keys") + "\n\n")
		b.WriteString("  " + m.settingsInput.View() + "\n\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("[Enter] Save key   [Esc] Cancel") + "\n")
		return b.String()
	}

	if m.inputtingKey == "ryuu" {
		b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Enter Ryuu Auth Key:") + "\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("Get your auth key from https://generator.ryuu.lol") + "\n\n")
		b.WriteString("  " + m.settingsInput.View() + "\n\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("[Enter] Save key   [Esc] Cancel") + "\n")
		return b.String()
	}

	if m.inputtingKey == "luatoolscode" {
		b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Enter Discord Connect Code:") + "\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("Use the 6-character code from the lua.tools Discord bot /login.") + "\n\n")
		b.WriteString("  " + m.settingsInput.View() + "\n\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("[Enter] Connect   [Esc] Cancel") + "\n")
		return b.String()
	}

	if m.inputtingKey == "luatools_token" {
		b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Enter lua.tools Access Token:") + "\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("Advanced: paste an existing lua.tools access token.") + "\n\n")
		b.WriteString("  " + m.settingsInput.View() + "\n\n")
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("[Enter] Save token   [Esc] Cancel") + "\n")
		return b.String()
	}

	return b.String()
}

func (m model) renderStatusView() string {
	if m.inUpdatesView {
		return panelBoxStyle(m.panelWidth()).Render(m.updatesContent()) + "\n"
	}
	return panelBoxStyle(m.panelWidth()).Render(m.statusViewport.View()) + "\n"
}

func (m model) visibleHubcapUpdates() []metadata.HubcapUpdate {
	if m.updatesShowAll {
		return m.hubcapUpdates
	}
	result := make([]metadata.HubcapUpdate, 0, len(m.hubcapUpdates))
	for _, update := range m.hubcapUpdates {
		if update.Status == "changed" || update.Status == "error" {
			result = append(result, update)
		}
	}
	return result
}

func (m model) updatesContent() string {
	var b strings.Builder
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(ColorNeonCyan).Render("Hubcap Updates") + "\n\n")
	if m.hubcapUpdatesPending {
		b.WriteString("  " + StyleBadgeWarning.Render("Checking Hubcap for newer manifests...") + "\n")
		return b.String()
	}
	if m.hubcapUpdatesApplying {
		b.WriteString("  " + StyleBadgeWarning.Render("Updating selected app(s)...") + "\n")
		return b.String()
	}
	changed, newCount, same, missing, errors := 0, 0, 0, 0, 0
	for _, update := range m.hubcapUpdates {
		switch update.Status {
		case "changed":
			changed++
		case "new":
			newCount++
		case "same":
			same++
		case "missing":
			missing++
		case "error":
			errors++
		}
	}
	b.WriteString(fmt.Sprintf("  %d changed · %d new baseline · %d unchanged · %d missing · %d error\n", changed, newCount, same, missing, errors))
	if changed == 0 {
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("No newer Hubcap manifests for your managed apps.") + "\n")
	}
	b.WriteString("\n")

	visible := m.visibleHubcapUpdates()
	if len(visible) == 0 {
		b.WriteString("  " + lipgloss.NewStyle().Foreground(ColorSubtext).Render("Nothing to update. Press [f] to show all checked apps.") + "\n")
		return b.String()
	}
	for i, update := range visible {
		cursor := "  "
		if i == m.updateCursor {
			cursor = "▶ "
		}
		name := update.Name
		if name == "" {
			name = fmt.Sprintf("AppID %d", update.AppID)
		}
		switch update.Status {
		case "changed":
			b.WriteString(fmt.Sprintf("%s%d  %s  [UPDATE]\n", cursor, update.AppID, truncateRunes(name, 48)))
			b.WriteString(fmt.Sprintf("    %s\n", metadata.HubcapUpdateSummary(update)))
		case "error":
			b.WriteString(fmt.Sprintf("%s%d  %s  [ERROR]\n", cursor, update.AppID, truncateRunes(name, 48)))
			b.WriteString(fmt.Sprintf("    %s\n", metadata.HubcapUpdateSummary(update)))
		case "new":
			b.WriteString(fmt.Sprintf("%s%d  %s  [baseline, not an update]\n", cursor, update.AppID, truncateRunes(name, 48)))
		case "same":
			b.WriteString(fmt.Sprintf("%s%d  %s  [unchanged]\n", cursor, update.AppID, truncateRunes(name, 48)))
		case "missing":
			b.WriteString(fmt.Sprintf("%s%d  %s  [Hubcap has no manifest]\n", cursor, update.AppID, truncateRunes(name, 48)))
		}
	}
	b.WriteString("\n  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("[Enter] update selected   [A] update all changed   [f] show all   [r] re-check   [Esc] back") + "\n")
	return b.String()
}

func (m model) renderSettingsView() string {
	return panelBoxStyle(m.panelWidth()).Render(m.settingsViewport.View()) + "\n"
}

func wrapHelp(text string, width int) string {
	if width <= 0 {
		width = 72
	}
	parts := strings.Split(text, "   ")
	lines := make([]string, 0, 3)
	current := ""
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if ansi.StringWidth(part) > width {
			part = ansi.Truncate(part, width, "")
		}
		if current == "" {
			current = part
			continue
		}
		if ansi.StringWidth(current)+3+ansi.StringWidth(part) <= width {
			current += "   " + part
			continue
		}
		lines = append(lines, current)
		current = part
	}
	if current != "" {
		lines = append(lines, current)
	}
	return strings.Join(lines, "\n")
}

func (m model) renderFooter() string {
	keys := "[Tab] Switch Tabs   [↑/↓] Navigate   [Enter] Select   [r] Refresh   [q] Quit"
	switch {
	case m.inUpdatesView:
		keys = "[↑/↓] Updates   [Enter] Update   [A] Update all changed   [f] Show all   [r] Re-check   [Esc] Back   [q] Quit"
	case m.inDepotView:
		keys = "[↑/↓] Depots   [Space] Toggle   [A] All   [o] SteamDB   [D/Esc] Back   [q] Quit"
	case m.inDetailsView:
		keys = "[↑/↓] DLCs   [Space] Toggle   [A] All"
		if len(m.depotCatalog) > 0 {
			keys += "   [D] Depots"
		}
		keys += "   [o] SteamDB   [i/Enter] Install   [a] Unlock Only   [g] Achievements   [v] Verify   [R] Repair   [p] Post   [Esc] Back   [q] Quit"
	case m.activeTab == tabLibrary:
		if m.libSearchInput.Focused() {
			keys = "[Enter] Select List   [Esc] Clear Filter   [Tab] Switch Tabs"
		} else {
			keys = "[Tab] Switch Tabs   [↑/↓] Navigate   [/] Filter   [o] Sort   [Enter] Details   [v] Verify   [R] Repair   [p] Post   [g] Achievements   [d] Remove   [q] Quit"
		}
	case m.activeTab == tabSearch:
		if m.searchInput.Focused() {
			keys = "[Enter] Search   [Esc] Leave Input   [Tab] Switch Tabs"
		} else {
			keys = "[Tab] Switch Tabs   [↑/↓] Navigate   [Enter] Details   [Esc] Edit Query   [r] Refresh   [q] Quit"
		}
	case m.activeTab == tabStatus:
		keys = "[Tab] Switch Tabs   [r] Refresh   [U] Hubcap updates   [q] Quit"
	case m.activeTab == tabCloud:
		keys = "[Tab] Switch Tabs   [↑/↓] Navigate   [Enter/s] Sync   [r] Refresh   [q] Quit"
	case m.activeTab == tabSettings:
		if m.inputtingKey != "" {
			keys = "[Enter] Save   [Esc] Cancel"
		} else {
			budgetLabel := "[B] Budget: off"
			if m.ignoreMetadataBudget {
				budgetLabel = "[B] Budget: ON"
			}
			keys = "[Tab] Switch Tabs   [w] Steam API   [h] Hubcap   [y] Ryuu   [l] Discord Login   [c] Connect Code   [t] Access Token   [P] Priority   " + budgetLabel + "   [r] Refresh   [q] Quit"
		}
	}
	return StyleHelp.Render(wrapHelp(keys, m.contentWidth(defaultSeparatorWidth)))
}

// RunTUI launches the interactive terminal interface.
func RunTUI(version string) error {
	m := initialModel()
	if version != "" {
		m.version = version
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

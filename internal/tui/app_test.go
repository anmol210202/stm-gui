package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"stm/internal/appstate"
	"stm/internal/assurance"
	"stm/internal/cloud"
	"stm/internal/config"
	"stm/internal/depotplan"
	"stm/internal/handoff"
	"stm/internal/install"
	"stm/internal/metadata"
	"stm/internal/slsapi"
)

func setupTUITestEnv(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, ".local/share"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmp, "runtime"))
	t.Setenv("STEAM_API_KEY", "")
	t.Setenv("HUBCAP_API_KEY", "")
	t.Setenv("LUATOOLS_TOKEN", "")
	t.Setenv("RYUU_AUTH_KEY", "")
	t.Setenv("STM_RYUU_AUTH_KEY", "")
	return tmp
}

func TestManagedLibraryAppsShowsOnlyUnlockedAndRegisteredApps(t *testing.T) {
	setupTUITestEnv(t)

	cfgPath, err := handoff.ResolveConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig("")
	mgr.EnsureStandardSchema()
	for _, appID := range []int{4348910, 999, 10} {
		mgr.AddAppID("AdditionalApps", appID)
	}
	mgr.SyncUnlockedAppIDs()
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		t.Fatal(err)
	}

	if err := appstate.MarkUnlocked(4348910, 5113870, 999); err != nil {
		t.Fatal(err)
	}

	apps, err := managedLibraryApps()
	if err != nil {
		t.Fatal(err)
	}
	want := []int{999, 4348910}
	if len(apps) != len(want) {
		t.Fatalf("managedLibraryApps() = %v, want %v", apps, want)
	}
	for i := range want {
		if apps[i] != want[i] {
			t.Fatalf("managedLibraryApps() = %v, want %v", apps, want)
		}
	}
}

func runeKey(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func TestTUIInitialStateAndTabs(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	if m.activeTab != tabLibrary {
		t.Fatalf("expected initial tab to be tabLibrary, got %v", m.activeTab)
	}

	newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	modelAfterTab := newM.(model)
	if modelAfterTab.activeTab != tabSearch {
		t.Fatalf("expected tabSearch after Tab, got %v", modelAfterTab.activeTab)
	}

	newM2, _ := modelAfterTab.Update(tea.KeyMsg{Type: tea.KeyTab})
	modelAfterTab2 := newM2.(model)
	if modelAfterTab2.activeTab != tabStatus {
		t.Fatalf("expected tabStatus after second Tab, got %v", modelAfterTab2.activeTab)
	}

	newM3, _ := modelAfterTab2.Update(tea.KeyMsg{Type: tea.KeyTab})
	modelAfterTab3 := newM3.(model)
	if modelAfterTab3.activeTab != tabSettings {
		t.Fatalf("expected tabSettings after third Tab, got %v", modelAfterTab3.activeTab)
	}

	newM4, _ := modelAfterTab3.Update(tea.KeyMsg{Type: tea.KeyTab})
	modelAfterTab4 := newM4.(model)
	if modelAfterTab4.activeTab != tabCloud {
		t.Fatalf("expected tabCloud after fourth Tab, got %v", modelAfterTab4.activeTab)
	}

	newM5, _ := modelAfterTab4.Update(tea.KeyMsg{Type: tea.KeyTab})
	modelAfterTab5 := newM5.(model)
	if modelAfterTab5.activeTab != tabLibrary {
		t.Fatalf("expected tabLibrary after wrapping Tab, got %v", modelAfterTab5.activeTab)
	}

	newM6, _ := modelAfterTab5.Update(runeKey('4'))
	modelAfterSettings := newM6.(model)
	if modelAfterSettings.activeTab != tabSettings {
		t.Fatalf("expected tabSettings after pressing 4, got %v", modelAfterSettings.activeTab)
	}

	view := modelAfterSettings.View()
	if !strings.Contains(view, "Hubcap Manifest API") || !strings.Contains(view, "Steam Web API Key") {
		t.Fatalf("expected settings view to contain integration status, got:\n%s", view)
	}
	for _, token := range []string{"Lumen", "CEF", "slsteam-moon"} {
		if strings.Contains(view, token) {
			t.Fatalf("settings view must not contain removed integration %s, got:\n%s", token, view)
		}
	}

	newM7, _ := modelAfterSettings.Update(runeKey('h'))
	hubcapInput := newM7.(model)
	if hubcapInput.inputtingKey != "hubcap" {
		t.Fatalf("expected inputtingKey to be hubcap, got %s", hubcapInput.inputtingKey)
	}

	hubcapInput.settingsInput.SetValue("hubcap_test_key")
	newM8, cmd := hubcapInput.Update(tea.KeyMsg{Type: tea.KeyEnter})
	hubcapSaved := newM8.(model)
	if cmd != nil {
		t.Fatalf("expected no command after saving Hubcap key")
	}
	if hubcapSaved.inputtingKey != "" {
		t.Fatalf("expected inputtingKey to be cleared after enter, got %s", hubcapSaved.inputtingKey)
	}
	if got := config.GetHubcapKey(); got != "hubcap_test_key" {
		t.Fatalf("expected Hubcap key to persist, got %q", got)
	}
	if !strings.Contains(hubcapSaved.View(), "ACTIVE (") {
		t.Fatalf("expected Hubcap key to be shown as configured")
	}
}

func TestTUILuaToolsDiscordLogin(t *testing.T) {
	setupTUITestEnv(t)

	originalOpen := openBrowserURL
	var opened string
	openBrowserURL = func(rawURL string) error {
		opened = rawURL
		return nil
	}
	t.Cleanup(func() { openBrowserURL = originalOpen })

	originalStart := startLuaToolsOAuthLogin
	const authorizeURL = "https://db.lua.tools/auth/v1/authorize?provider=discord&redirect_to=http%3A%2F%2Flocalhost%3A53789%2Fcallback&code_challenge=test&code_challenge_method=s256"
	startLuaToolsOAuthLogin = func() (*metadata.LuaToolsOAuthLogin, error) {
		return &metadata.LuaToolsOAuthLogin{AuthorizeURL: authorizeURL}, nil
	}
	t.Cleanup(func() { startLuaToolsOAuthLogin = originalStart })

	m := initialModel()
	m.activeTab = tabSettings
	view := m.View()
	for _, token := range []string{
		"[l] Discord Login",
		"[c] Connect Code",
		"[t] Access Token",
	} {
		if !strings.Contains(view, token) {
			t.Fatalf("expected settings view to offer %q", token)
		}
	}

	newM, cmd := m.Update(runeKey('l'))
	loginModel := newM.(model)
	t.Cleanup(func() { cancelLuaToolsLogin(&loginModel) })
	if cmd == nil {
		t.Fatalf("expected a command to wait for the Discord callback")
	}
	if loginModel.luaToolsLogin == nil {
		t.Fatalf("expected a lua.tools Discord login to start")
	}
	if opened != authorizeURL {
		t.Fatalf("expected Discord URL to be opened, got %q", opened)
	}
	if loginModel.luaToolsLoginURL != authorizeURL {
		t.Fatalf("expected Discord URL to be displayed, got %q", loginModel.luaToolsLoginURL)
	}
	if !strings.Contains(opened, "provider=discord") || !strings.Contains(opened, "code_challenge_method=s256") {
		t.Fatalf("expected Discord PKCE authorization URL, got %q", opened)
	}
	if !strings.Contains(loginModel.View(), "AWAITING DISCORD") {
		t.Fatalf("expected settings view to show pending Discord login")
	}
}

func TestTUILuaToolsConnectCodeInput(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSettings
	newM, _ := m.Update(runeKey('c'))
	input := newM.(model)
	if input.inputtingKey != "luatoolscode" {
		t.Fatalf("expected inputtingKey to be luatoolscode, got %s", input.inputtingKey)
	}
	if input.settingsInput.EchoMode != textinput.EchoPassword {
		t.Fatalf("expected lua.tools connect code input to be masked")
	}
}

func TestTUILuaToolsTokenInput(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSettings
	if !strings.Contains(m.View(), "lua.tools Session") {
		t.Fatalf("expected settings view to show lua.tools session status")
	}
	if !strings.Contains(m.View(), "[t] Access Token") {
		t.Fatalf("expected settings view to offer lua.tools token setup")
	}

	newM, _ := m.Update(runeKey('t'))
	input := newM.(model)
	if input.inputtingKey != "luatools_token" {
		t.Fatalf("expected inputtingKey to be luatools_token, got %s", input.inputtingKey)
	}
	if input.settingsInput.EchoMode != textinput.EchoPassword {
		t.Fatalf("expected lua.tools token input to be masked")
	}

	token := "luatools-access-token"
	input.settingsInput.SetValue(token)
	newSaved, cmd := input.Update(tea.KeyMsg{Type: tea.KeyEnter})
	saved := newSaved.(model)
	if cmd != nil {
		t.Fatalf("expected no command after saving lua.tools token")
	}
	if saved.inputtingKey != "" {
		t.Fatalf("expected inputtingKey to be cleared after saving lua.tools token, got %s", saved.inputtingKey)
	}
	if got, _, _ := config.GetLuaToolsSession(); got != token {
		t.Fatalf("expected lua.tools token to persist, got %q", got)
	}
	if strings.Contains(saved.View(), token) {
		t.Fatalf("expected saved lua.tools token to be masked in settings view")
	}
	if !strings.Contains(saved.View(), "ACTIVE (") {
		t.Fatalf("expected lua.tools session to be shown as configured")
	}
}

func TestTUISteamWebAPIKeyInput(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSettings
	if !strings.Contains(m.View(), "Steam Web API Key") {
		t.Fatalf("expected settings view to show Steam Web API key status")
	}

	newM, _ := m.Update(runeKey('w'))
	input := newM.(model)
	if input.inputtingKey != "steamapi" {
		t.Fatalf("expected inputtingKey to be steamapi, got %s", input.inputtingKey)
	}
	if input.settingsInput.EchoMode != textinput.EchoPassword {
		t.Fatalf("expected Steam API key input to be masked")
	}

	invalid := input
	invalid.settingsInput.SetValue("not-a-key")
	newInvalid, cmd := invalid.Update(tea.KeyMsg{Type: tea.KeyEnter})
	invalidModel := newInvalid.(model)
	if cmd != nil {
		t.Fatalf("expected no schema command for invalid key")
	}
	if invalidModel.inputtingKey != "steamapi" {
		t.Fatalf("expected invalid key input to stay active, got %s", invalidModel.inputtingKey)
	}
	if !strings.Contains(invalidModel.statusMsg, "32 hexadecimal characters") {
		t.Fatalf("expected invalid key status, got %q", invalidModel.statusMsg)
	}

	valid := input
	key := strings.Repeat("a", 32)
	valid.settingsInput.SetValue(key)
	newValid, cmd := valid.Update(tea.KeyMsg{Type: tea.KeyEnter})
	validModel := newValid.(model)
	if cmd == nil {
		t.Fatalf("expected schema generation command after saving key")
	}
	if validModel.steamAPIKey != key {
		t.Fatalf("expected steamAPIKey to be set, got %s", validModel.steamAPIKey)
	}
	if validModel.inputtingKey != "" {
		t.Fatalf("expected inputtingKey to be cleared after saving key, got %s", validModel.inputtingKey)
	}
	if validModel.settingsInput.EchoMode != textinput.EchoNormal {
		t.Fatalf("expected settings input to return to normal echo")
	}
	if got := config.GetSteamAPIKey(); got != key {
		t.Fatalf("expected saved key to persist, got %q", got)
	}
	if strings.Contains(validModel.View(), key) {
		t.Fatalf("expected saved key to be masked in settings view")
	}

	newDone, _ := validModel.Update(achievementSchemasDoneMsg{written: 3})
	done := newDone.(model)
	if !strings.Contains(done.statusMsg, "Generated 3 achievement schema(s)") {
		t.Fatalf("expected schema generation status, got %q", done.statusMsg)
	}
}

func TestTUICloudStatusAndSyncMessages(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabCloud

	newM, _ := m.Update(cloudStatusDoneMsg{
		status: &cloud.CloudStatus{
			Provider:      "gdrive",
			Authenticated: true,
			CLIInstalled:  true,
			AccountID:     "999",
			Apps: []cloud.CloudApp{
				{AccountID: "999", AppID: 200900, Name: "Portal 2", Synced: true},
			},
		},
	})
	updated := newM.(model)

	view := updated.View()
	if !strings.Contains(view, "Cloud Saves (CloudRedirect)") || !strings.Contains(view, "Portal 2") {
		t.Fatalf("expected cloud view to contain status and app, got:\n%s", view)
	}

	newM2, _ := updated.Update(cloudSyncDoneMsg{
		results: []*cloud.SyncResult{
			{Success: true, AppID: 200900, AppName: "Portal 2", Message: "Already up to date"},
		},
	})
	synced := newM2.(model)
	if !strings.Contains(synced.statusMsg, "Synced 1 cloud save app(s)") {
		t.Fatalf("expected sync success status, got %q", synced.statusMsg)
	}
}

func TestTUICloudFixedViewportAndScrolling(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabCloud
	apps := make([]cloud.CloudApp, 0, 30)
	for i := 1; i <= 30; i++ {
		apps = append(apps, cloud.CloudApp{
			AccountID: "999",
			AppID:     1000 + i,
			Name:      fmt.Sprintf("Cloud Game %02d", i),
		})
	}
	status, _ := m.Update(cloudStatusDoneMsg{status: &cloud.CloudStatus{
		AccountID: "999",
		Apps:      apps,
	}})
	m = status.(model)

	view := m.View()
	if !strings.Contains(view, "▼") || !strings.Contains(view, "more below") {
		t.Fatalf("expected down indicator in cloud viewport, got:\n%s", view)
	}
	if !strings.Contains(view, "Cloud Game 01") {
		t.Fatalf("expected first cloud app in visible window, got:\n%s", view)
	}
	if strings.Contains(view, "Cloud Game 30") {
		t.Fatalf("expected last cloud app outside initial window, got:\n%s", view)
	}

	for i := 0; i < 15; i++ {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = next.(model)
	}
	if m.selectedCloudIdx != 15 {
		t.Fatalf("expected selectedCloudIdx to be 15, got %d", m.selectedCloudIdx)
	}
	if m.cloudScrollOffset == 0 {
		t.Fatal("expected cloudScrollOffset to advance beyond 0")
	}

	scrolled := m.View()
	if !strings.Contains(scrolled, "▲") || !strings.Contains(scrolled, "more above") {
		t.Fatalf("expected up indicator in scrolled cloud viewport, got:\n%s", scrolled)
	}
	if strings.Contains(scrolled, "Cloud Game 01") {
		t.Fatalf("expected first cloud app to scroll out of view, got:\n%s", scrolled)
	}
}

func TestTUIDetailsFixedViewportAndScrolling(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	dlcs := make([]int, 0, 30)
	for i := 1; i <= 30; i++ {
		dlcs = append(dlcs, 2000+i)
	}
	m.activeDetails = &metadata.GameInfo{AppID: 100, Name: "Test Game", DLCAppIDs: dlcs}
	m.inDetailsView = true
	m.selectedDLCs = make(map[int]bool)

	view := m.View()
	if !strings.Contains(view, "▼") || !strings.Contains(view, "more below") {
		t.Fatalf("expected down indicator in details viewport, got:\n%s", view)
	}
	if strings.Contains(view, "AppID 2030") {
		t.Fatalf("expected last DLC outside initial window, got:\n%s", view)
	}

	for i := 0; i < 15; i++ {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = next.(model)
	}
	if m.detailsScrollOffset == 0 {
		t.Fatal("expected detailsScrollOffset to advance beyond 0")
	}
	if !strings.Contains(m.View(), "▲") || !strings.Contains(m.View(), "more above") {
		t.Fatal("expected up indicator in scrolled details viewport")
	}
}

func TestTUIPageViewportHeightsStayFixed(t *testing.T) {
	setupTUITestEnv(t)

	one := initialModel()
	one.activeTab = tabCloud
	oneStatus, _ := one.Update(cloudStatusDoneMsg{status: &cloud.CloudStatus{
		AccountID: "999",
		Apps:      []cloud.CloudApp{{AccountID: "999", AppID: 620, Name: "Portal 2"}},
	}})
	one = oneStatus.(model)

	many := initialModel()
	many.activeTab = tabCloud
	apps := make([]cloud.CloudApp, 0, 40)
	for i := 1; i <= 40; i++ {
		apps = append(apps, cloud.CloudApp{AccountID: "999", AppID: 1000 + i, Name: fmt.Sprintf("Cloud Game %02d", i)})
	}
	manyStatus, _ := many.Update(cloudStatusDoneMsg{status: &cloud.CloudStatus{AccountID: "999", Apps: apps}})
	many = manyStatus.(model)

	if lines(one.View()) != lines(many.View()) {
		t.Fatalf("cloud page height changed with content: %d vs %d", lines(one.View()), lines(many.View()))
	}
}

func lines(value string) int {
	return strings.Count(value, "\n") + 1
}

func TestTUINumberTwoDoesNotEnterSearchText(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	newM, _ := m.Update(runeKey('2'))
	updated := newM.(model)

	if updated.activeTab != tabSearch {
		t.Fatalf("expected tabSearch after pressing 2, got %v", updated.activeTab)
	}
	if !updated.searchInput.Focused() {
		t.Fatalf("expected search input to be focused after pressing 2")
	}
	if updated.searchInput.Value() != "" {
		t.Fatalf("expected search input to stay empty, got %q", updated.searchInput.Value())
	}
}

func TestTUISearchDoneMsg(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	m.searchPending = true
	m.searchSeq = 1

	msg := searchDoneMsg{
		seq: 1,
		items: []metadata.SearchItem{
			{AppID: 620, Name: "Portal 2", Price: "$9.99"},
			{AppID: 440, Name: "Team Fortress 2", Price: "Free"},
		},
	}

	newM, _ := m.Update(msg)
	updated := newM.(model)
	if len(updated.searchResults) != 2 {
		t.Fatalf("expected 2 search results, got %d", len(updated.searchResults))
	}

	view := updated.View()
	if !strings.Contains(view, "Portal 2") || !strings.Contains(view, "Team Fortress 2") {
		t.Fatalf("expected view to contain search results, got:\n%s", view)
	}
	if updated.searchPending {
		t.Fatal("expected search pending flag to clear")
	}
}

func TestTUISearchFixedViewportAndScrolling(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	m.searchPending = true
	m.searchSeq = 1

	items := make([]metadata.SearchItem, 0, 30)
	for i := 1; i <= 30; i++ {
		items = append(items, metadata.SearchItem{AppID: 1000 + i, Name: fmt.Sprintf("Test Game %d", i)})
	}
	refreshed, _ := m.Update(searchDoneMsg{seq: 1, items: items})
	m = refreshed.(model)

	view := m.View()
	if !strings.Contains(view, "▼") || !strings.Contains(view, "more below") {
		t.Fatalf("expected down indicator in search box, got:\n%s", view)
	}
	if !strings.Contains(view, "1001") {
		t.Fatal("expected first search result in visible window")
	}
	if strings.Contains(view, "1030") {
		t.Fatal("expected last search result NOT to be rendered in initial window")
	}

	for i := 0; i < 15; i++ {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = next.(model)
	}
	if m.selectedSrcIdx != 15 {
		t.Fatalf("expected selectedSrcIdx 15, got %d", m.selectedSrcIdx)
	}
	if m.srcScrollOffset == 0 {
		t.Fatal("expected search scroll offset to advance")
	}
	viewScrolled := m.View()
	if !strings.Contains(viewScrolled, "▲") || !strings.Contains(viewScrolled, "more above") {
		t.Fatalf("expected up indicator after scrolling search results, got:\n%s", viewScrolled)
	}
}

func TestTUISearchDoubleEnterIgnoredWhilePending(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	m.searchInput.Focus()
	m.searchInput.SetValue("Portal 2")

	first, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = first.(model)
	if cmd == nil || !m.searchPending || !m.loading {
		t.Fatal("expected first Enter to start a search")
	}

	second, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := second.(model)
	if cmd != nil {
		t.Fatal("expected second Enter to be ignored while search is pending")
	}
	if updated.searchSeq != m.searchSeq || !updated.searchPending {
		t.Fatalf("second Enter changed search state: seq=%d pending=%v", updated.searchSeq, updated.searchPending)
	}
}

func TestTUIDetailsViewAndDLCToggle(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch

	detailsMsg := detailsDoneMsg{
		info: &metadata.GameInfo{
			AppID:            620,
			Name:             "Portal 2",
			Type:             "game",
			ShortDescription: "Mind-bending physics puzzle",
			DLCAppIDs:        []int{621, 622},
			ReleaseDate:      "Apr 18, 2011",
		},
	}

	newM, _ := m.Update(detailsMsg)
	updated := newM.(model)
	if !updated.inDetailsView {
		t.Fatalf("expected inDetailsView=true")
	}
	if !updated.selectedDLCs[621] || !updated.selectedDLCs[622] {
		t.Fatalf("expected DLCs 621 and 622 to be selected by default")
	}

	newM2, _ := updated.Update(runeKey(' '))
	toggled := newM2.(model)
	if toggled.selectedDLCs[621] || !toggled.selectedDLCs[622] {
		t.Fatalf("expected space to toggle only the first DLC, got %+v", toggled.selectedDLCs)
	}

	newM3, _ := toggled.Update(runeKey('A'))
	allOn := newM3.(model)
	if !allOn.selectedDLCs[621] || !allOn.selectedDLCs[622] {
		t.Fatalf("expected A to toggle all DLCs on, got %+v", allOn.selectedDLCs)
	}

	newM4, _ := allOn.Update(runeKey('A'))
	allOff := newM4.(model)
	if allOff.selectedDLCs[621] || allOff.selectedDLCs[622] {
		t.Fatalf("expected A to toggle all DLCs off, got %+v", allOff.selectedDLCs)
	}

	view := allOff.View()
	if !strings.Contains(view, "Portal 2") || !strings.Contains(view, "Install in Steam") {
		t.Fatalf("expected details view to contain title and action buttons, got:\n%s", view)
	}
}

func TestTUIDetailsDLCCountUsesListedIDs(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	details, _ := m.Update(detailsDoneMsg{info: &metadata.GameInfo{
		AppID:     620,
		Name:      "Portal 2",
		DLCAppIDs: []int{621, 622},
	}})
	m = details.(model)
	m.selectedDLCs = map[int]bool{621: true, 999: true}

	view := m.View()
	if !strings.Contains(view, "DLCs (1/2 selected)") {
		t.Fatalf("expected DLC count to include only listed DLCs, got:\n%s", view)
	}
}

func TestTUINeonTitleAndLibraryNameResolution(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	view := m.View()
	if strings.Contains(view, "NEON COMPANION") {
		t.Fatalf("expected view NOT to contain 'NEON COMPANION', got:\n%s", view)
	}
	if strings.Contains(view, "⚡") {
		t.Fatalf("expected view NOT to contain lightning emoji '⚡', got:\n%s", view)
	}
	if !strings.Contains(view, "Steam Tool") || !strings.Contains(view, "Manager") {
		t.Fatalf("expected view to contain the STM banner, got:\n%s", view)
	}

	refreshMsg := refreshDoneMsg{
		apps:  []int{517630},
		names: map[int]string{517630: "Just Cause 4"},
	}
	newM, _ := m.Update(refreshMsg)
	updated := newM.(model)

	libView := updated.View()
	if !strings.Contains(libView, "517630") || !strings.Contains(libView, "Just Cause 4") {
		t.Fatalf("expected library view to render 'Just Cause 4', got:\n%s", libView)
	}
	if strings.Contains(libView, "Steam App 517630") {
		t.Fatalf("expected library view NOT to have generic fallback when name is known")
	}
}

func TestTUIDetailsAndLibraryAchievementKey(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	details, _ := m.Update(detailsDoneMsg{info: &metadata.GameInfo{AppID: 620, Name: "Portal 2"}})
	m = details.(model)

	if view := m.View(); !strings.Contains(view, "[g] Generate Achievements") {
		t.Fatalf("expected details view to have [g] Generate Achievements button, got:\n%s", view)
	}

	next, cmd := m.Update(runeKey('g'))
	updated := next.(model)
	if !updated.loading || cmd == nil {
		t.Fatal("expected generateAppAchievementSchemaCmd from g key in details view")
	}
}

func TestTUILibraryFixedViewportAndScrolling(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	var apps []int
	names := make(map[int]string)
	for i := 1; i <= 30; i++ {
		appID := 1000 + i
		apps = append(apps, appID)
		names[appID] = "Test Game " + strings.Repeat("A", i)
	}
	refreshed, _ := m.Update(refreshDoneMsg{apps: apps, names: names})
	m = refreshed.(model)

	view := m.View()
	if !strings.Contains(view, "▼") || !strings.Contains(view, "more below") {
		t.Fatalf("expected down arrow indicator in fixed box view, got:\n%s", view)
	}
	if !strings.Contains(view, "1001") {
		t.Fatalf("expected first item 1001 in visible window")
	}
	if strings.Contains(view, "1030") {
		t.Fatalf("expected item 1030 NOT to be rendered in initial window")
	}

	for i := 0; i < 15; i++ {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = next.(model)
	}

	if m.selectedLibIdx != 15 {
		t.Fatalf("expected selectedLibIdx to be 15, got %d", m.selectedLibIdx)
	}
	if m.libScrollOffset == 0 {
		t.Fatalf("expected scrollOffset to advance beyond 0, got %d", m.libScrollOffset)
	}

	viewScrolled := m.View()
	if !strings.Contains(viewScrolled, "▲") || !strings.Contains(viewScrolled, "more above") {
		t.Fatalf("expected up arrow indicator when scrolled, got:\n%s", viewScrolled)
	}
}

func TestTUILibraryFilterSearch(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	apps := []int{200900, 570940, 1091500}
	names := map[int]string{
		200900:  "Cave Story+",
		570940:  "DARK SOULS: REMASTERED",
		1091500: "Cyberpunk 2077",
	}
	refreshed, _ := m.Update(refreshDoneMsg{apps: apps, names: names})
	m = refreshed.(model)

	nextSlash, _ := m.Update(runeKey('/'))
	m = nextSlash.(model)
	if !m.libSearchInput.Focused() {
		t.Fatalf("expected libSearchInput to be focused after '/'")
	}

	for _, r := range "dark" {
		nextChar, _ := m.Update(runeKey(r))
		m = nextChar.(model)
	}

	filtered := m.filteredLibraryApps()
	if len(filtered) != 1 || filtered[0] != 570940 {
		t.Fatalf("expected 1 filtered app (570940), got %v", filtered)
	}
	view := m.View()
	if !strings.Contains(view, "DARK SOULS") {
		t.Fatalf("expected DARK SOULS in filtered view")
	}
	if strings.Contains(view, "Cyberpunk") {
		t.Fatalf("expected Cyberpunk NOT to be visible in filtered view")
	}

	nextEsc, _ := m.Update(tea.KeyMsg{Type: tea.KeyEscape})
	m = nextEsc.(model)
	if m.libSearchInput.Focused() {
		t.Fatalf("expected libSearchInput to be blurred after esc")
	}
	if len(m.filteredLibraryApps()) != 3 {
		t.Fatalf("expected all 3 apps after clearing filter, got %d", len(m.filteredLibraryApps()))
	}
}

func TestTUIHandoffStatusIncludesDepotMetadata(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	m.inDetailsView = true
	m.activeDetails = &metadata.GameInfo{AppID: 620, Name: "Portal 2"}

	next, _ := m.Update(handoffDoneMsg{res: &handoff.HandoffResult{
		AppID:           620,
		AppName:         "Portal 2",
		KeysAdded:       3,
		ManifestsAdded:  3,
		ManifestsSeeded: 3,
		ConfigSaved:     true,
	}})
	updated := next.(model)
	for _, want := range []string{"3 key(s)", "3 manifest ID(s)", "3 manifest(s) pre-seeded"} {
		if !strings.Contains(updated.statusMsg, want) {
			t.Fatalf("expected status to contain %q, got %q", want, updated.statusMsg)
		}
	}
}

func TestTUIHandoffAutoInstallReportsPipeState(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeDetails = &metadata.GameInfo{AppID: 620, Name: "Portal 2"}

	notSent, _ := m.Update(handoffDoneMsg{res: &handoff.HandoffResult{
		AppID: 620, AppName: "Portal 2", AutoInstall: true, PipeSent: false,
	}})
	notSentModel := notSent.(model)
	if strings.Contains(notSentModel.statusMsg, "Queued for native download") {
		t.Fatalf("must not claim a queued download when the pipe was not signaled: %q", notSentModel.statusMsg)
	}
	if !strings.Contains(notSentModel.statusMsg, "Added to Steam Library") {
		t.Fatalf("expected handoff success status, got %q", notSentModel.statusMsg)
	}

	sent, _ := m.Update(handoffDoneMsg{res: &handoff.HandoffResult{
		AppID: 620, AppName: "Portal 2", AutoInstall: true, PipeSent: true,
	}})
	sentModel := sent.(model)
	if !strings.Contains(sentModel.statusMsg, "Queued for native download in Steam") {
		t.Fatalf("expected queued download status when pipe was signaled, got %q", sentModel.statusMsg)
	}
}

func TestTUIDetailsDoneMsgNilInfoDoesNotPanic(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	next, _ := m.Update(detailsDoneMsg{})
	updated := next.(model)

	if updated.inDetailsView || updated.activeDetails != nil {
		t.Fatalf("expected details view to stay closed for nil info")
	}
	if !strings.Contains(updated.statusMsg, "no details returned") {
		t.Fatalf("expected missing details status, got %q", updated.statusMsg)
	}
}

func TestTUIHandoffDoneMsgNilResultDoesNotPanic(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.inDetailsView = true
	m.activeDetails = &metadata.GameInfo{AppID: 620, Name: "Portal 2"}
	m.loading = true

	next, _ := m.Update(handoffDoneMsg{})
	updated := next.(model)
	if updated.loading {
		t.Fatalf("expected loading to be cleared")
	}
	if !strings.Contains(updated.statusMsg, "no handoff result") {
		t.Fatalf("expected missing result status, got %q", updated.statusMsg)
	}
}

func TestTUISearchSelectionOutOfRangeDoesNotPanic(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	m.searchPending = true
	m.searchSeq = 1
	results, _ := m.Update(searchDoneMsg{seq: 1, items: []metadata.SearchItem{{AppID: 620, Name: "Portal 2"}}})
	m = results.(model)
	m.selectedSrcIdx = 10

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := next.(model)
	if cmd != nil {
		t.Fatalf("expected no command for out-of-range search selection")
	}
	if updated.loading {
		t.Fatalf("expected no loading state for out-of-range search selection")
	}
}

func TestTUICloudSelectionOutOfRangeDoesNotPanic(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabCloud
	status, _ := m.Update(cloudStatusDoneMsg{status: &cloud.CloudStatus{
		AccountID: "999",
		Apps:      []cloud.CloudApp{{AccountID: "999", AppID: 620, Name: "Portal 2"}},
	}})
	m = status.(model)
	m.selectedCloudIdx = 10

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := next.(model)
	if cmd == nil {
		t.Fatalf("expected a sync command after clamping the cloud selection")
	}
	if updated.selectedCloudIdx != 0 {
		t.Fatalf("expected cloud selection to be clamped to 0, got %d", updated.selectedCloudIdx)
	}
}

func TestTUISettingsInputFocusDoesNotLeakAcrossTabs(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSettings
	input, _ := m.Update(runeKey('h'))
	m = input.(model)
	for _, r := range "abc" {
		typed, _ := m.Update(runeKey(r))
		m = typed.(model)
	}
	if !m.settingsInput.Focused() || m.settingsInput.Value() != "abc" {
		t.Fatalf("expected Hubcap input to be active before switching tabs")
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	updated := next.(model)
	if updated.activeTab != tabCloud {
		t.Fatalf("expected tabCloud after Tab, got %v", updated.activeTab)
	}
	if updated.inputtingKey != "" {
		t.Fatalf("expected settings input mode to be cleared, got %q", updated.inputtingKey)
	}
	if updated.settingsInput.Focused() {
		t.Fatalf("expected settings input to be blurred after leaving Settings")
	}
	if updated.settingsInput.Value() != "" {
		t.Fatalf("expected settings input to be reset, got %q", updated.settingsInput.Value())
	}
	if strings.Contains(updated.View(), "Paste Hubcap API key") {
		t.Fatalf("settings input prompt must not leak into another tab")
	}
}

func TestTUIHasNoCacheRefreshKeys(t *testing.T) {
	setupTUITestEnv(t)

	for _, key := range []rune{'C', 'H'} {
		m := initialModel()
		m.activeTab = tabSettings
		m.hubcapKey = "test_key"

		next, _ := m.Update(runeKey(key))
		updated := next.(model)
		if updated.loading {
			t.Fatalf("%c must not start a cache refresh", key)
		}
		if strings.Contains(strings.ToLower(updated.statusMsg), "cache") {
			t.Fatalf("%c must not report a cache refresh, got %q", key, updated.statusMsg)
		}
	}
}

func TestTUIQDoesNotQuitWhileTypingInSearch(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	search, _ := m.Update(runeKey('2'))
	m = search.(model)
	if !m.searchInput.Focused() {
		t.Fatalf("expected search input to be focused")
	}

	next, _ := m.Update(runeKey('q'))
	updated := next.(model)
	if updated.activeTab != tabSearch {
		t.Fatalf("expected to stay on search tab while typing, got %v", updated.activeTab)
	}
	if updated.searchInput.Value() != "q" {
		t.Fatalf("expected 'q' to be typed into search input, got %q", updated.searchInput.Value())
	}
}

func TestTUIDetailsClearedOnQuitAndEscape(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	details, _ := m.Update(detailsDoneMsg{info: &metadata.GameInfo{AppID: 620, Name: "Portal 2"}})
	m = details.(model)

	quit, _ := m.Update(runeKey('q'))
	afterQuit := quit.(model)
	if afterQuit.inDetailsView || afterQuit.activeDetails != nil {
		t.Fatalf("expected details state to be cleared after q")
	}

	detailsAgain, _ := afterQuit.Update(detailsDoneMsg{info: &metadata.GameInfo{AppID: 620, Name: "Portal 2"}})
	m = detailsAgain.(model)
	escape, _ := m.Update(tea.KeyMsg{Type: tea.KeyEscape})
	afterEscape := escape.(model)
	if afterEscape.inDetailsView || afterEscape.activeDetails != nil {
		t.Fatalf("expected details state to be cleared after Esc")
	}
}

func TestTUIAchievementSchemasClearsLoading(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.loading = true
	next, _ := m.Update(achievementSchemasDoneMsg{written: 1})
	updated := next.(model)
	if updated.loading {
		t.Fatalf("expected loading to be cleared after schema generation")
	}
}

func TestTUIRefreshDoneMsgPartialKeepsConfig(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.hubcapKey = "hubcap-value"
	m.steamAPIKey = strings.Repeat("a", 32)
	m.cachedKeys = 7
	m.systemStatus.PipeAvailable = true

	next, _ := m.Update(refreshDoneMsg{apps: []int{480}, names: map[int]string{480: "Portal 2"}})
	updated := next.(model)
	if updated.hubcapKey != "hubcap-value" || updated.steamAPIKey != strings.Repeat("a", 32) {
		t.Fatalf("partial refresh clobbered configured keys: %q / %q", updated.hubcapKey, updated.steamAPIKey)
	}
	if updated.cachedKeys != 7 || !updated.systemStatus.PipeAvailable {
		t.Fatalf("partial refresh clobbered cached state")
	}
	if updated.loading {
		t.Fatalf("expected loading to be cleared after refresh")
	}
}

func TestTUIStatusMessageStylesSuccess(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	message := "✓ Saved"
	if got, want := m.renderStatusMessage(message), StyleBadgeSuccess.Render(message); got != want {
		t.Fatalf("expected success badge, got %q", got)
	}
	if got, want := statusStyle(message).GetBackground(), StyleBadgeSuccess.GetBackground(); got != want {
		t.Fatalf("success must use the success background, got %v want %v", got, want)
	}
	if got, unwanted := statusStyle(message).GetBackground(), StyleBadgeWarning.GetBackground(); got == unwanted {
		t.Fatal("success must not use the warning background")
	}
}

func TestTUISpinnerTickIgnoredWhenIdle(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	_, cmd := m.Update(spinner.TickMsg{})
	if cmd != nil {
		t.Fatalf("expected no follow-up spinner tick while idle")
	}
}

func TestTUIPipePathDisplayedInStatus(t *testing.T) {
	tmp := setupTUITestEnv(t)
	pipePath := filepath.Join(tmp, "custom.SLSsteam.API")
	slsapi.SetCustomPipePath(pipePath)
	t.Cleanup(func() { slsapi.SetCustomPipePath("") })

	m := initialModel()
	m.activeTab = tabStatus
	m.systemStatus.PipeAvailable = true

	view := m.View()
	if !strings.Contains(view, "custom.SLSsteam.API") {
		t.Fatalf("expected status view to show configured pipe path %q, got:\n%s", pipePath, view)
	}
}

func TestTUILibraryShowsSaveAchievementAndInstallBadges(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.installedApps = []int{620}
	m.installedNames[620] = "Portal 2"
	m.appStates[620] = appstate.Record{
		AppID:     620,
		Name:      "Portal 2",
		Installed: true,
		Download:  appstate.DownloadState{State: "installed"},
		Saves:     appstate.SaveState{Ready: true},
		Achievements: appstate.AchievementState{
			Ready: true,
		},
	}

	view := m.View()
	for _, badge := range []string{"S✓", "A✓", "D✓"} {
		if !strings.Contains(view, badge) {
			t.Fatalf("expected library badge %q, got:\n%s", badge, view)
		}
	}
}

func TestTUILibrarySortModes(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.installedApps = []int{100, 200, 300}
	m.installedNames = map[int]string{100: "Zulu", 200: "Alpha", 300: "Mike"}
	m.appStates[300] = appstate.Record{
		AppID:    300,
		Download: appstate.DownloadState{State: "installed"},
	}

	if got := m.filteredLibraryApps()[0]; got != 100 {
		t.Fatalf("expected AppID sort by default, got %d", got)
	}
	next, _ := m.Update(runeKey('o'))
	m = next.(model)
	if got := m.filteredLibraryApps()[0]; got != 200 {
		t.Fatalf("expected title sort after first 'o', got %d", got)
	}
	next, _ = m.Update(runeKey('o'))
	m = next.(model)
	if got := m.filteredLibraryApps()[0]; got != 300 {
		t.Fatalf("expected status sort after second 'o', got %d", got)
	}
}

func TestTUIAppActionKeys(t *testing.T) {
	setupTUITestEnv(t)

	for _, key := range []rune{'v', 'R', 'p'} {
		m := initialModel()
		m.installedApps = []int{620}
		m.installedNames[620] = "Portal 2"

		next, cmd := m.Update(runeKey(key))
		updated := next.(model)
		if !updated.loading {
			t.Fatalf("expected loading state after pressing %c", key)
		}
		if cmd == nil {
			t.Fatalf("expected command after pressing %c", key)
		}
	}
}

func TestTUIAppVerifyDoneUpdatesState(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.loading = true
	record := appstate.Record{
		AppID:        620,
		Name:         "Portal 2",
		Installed:    true,
		Download:     appstate.DownloadState{State: "installed"},
		Saves:        appstate.SaveState{Ready: true},
		Achievements: appstate.AchievementState{Ready: true},
	}

	next, _ := m.Update(appVerifyDoneMsg{
		record:       record,
		saves:        assurance.SaveStatus{Status: assurance.Status{Ready: true}},
		achievements: assurance.AchievementStatus{Status: assurance.Status{Ready: true}},
	})
	updated := next.(model)
	if updated.loading {
		t.Fatal("expected loading to clear after verify")
	}
	if got, ok := updated.appStates[620]; !ok || !got.Saves.Ready || !got.Achievements.Ready {
		t.Fatalf("expected verified state to be cached, got %+v (ok=%v)", got, ok)
	}
	if !strings.Contains(updated.statusMsg, "saves and achievements ready") {
		t.Fatalf("unexpected verify status: %q", updated.statusMsg)
	}
}

func TestTUIInitialBudgetBypassFromEnv(t *testing.T) {
	setupTUITestEnv(t)
	t.Setenv("STM_METADATA_IGNORE_BUDGET", "1")

	m := initialModel()
	if !m.ignoreMetadataBudget {
		t.Fatal("expected STM_METADATA_IGNORE_BUDGET to initialize the TUI toggle")
	}
}

func TestTUIBudgetBypassToggle(t *testing.T) {
	setupTUITestEnv(t)
	t.Setenv("STM_METADATA_IGNORE_BUDGET", "")

	m := initialModel()
	m.activeTab = tabSettings
	if m.ignoreMetadataBudget {
		t.Fatal("expected budget bypass to start disabled")
	}

	next, _ := m.Update(runeKey('B'))
	updated := next.(model)
	if !updated.ignoreMetadataBudget {
		t.Fatal("expected B to enable budget bypass")
	}
	if !strings.Contains(updated.statusMsg, "enabled") {
		t.Fatalf("unexpected toggle status: %q", updated.statusMsg)
	}
	if !strings.Contains(updated.settingsContent(), "Budget Bypass:") {
		t.Fatal("expected settings view to show budget bypass state")
	}

	next, _ = updated.Update(runeKey('B'))
	updated = next.(model)
	if updated.ignoreMetadataBudget {
		t.Fatal("expected B to disable budget bypass")
	}
	if !strings.Contains(updated.statusMsg, "disabled") {
		t.Fatalf("unexpected toggle status: %q", updated.statusMsg)
	}
}

func TestTUIMetadataPriorityToggle(t *testing.T) {
	setupTUITestEnv(t)
	t.Setenv("STM_METADATA_PRIORITY", "")

	m := initialModel()
	m.activeTab = tabSettings
	if m.metadataPriority != config.MetadataPriorityHubcap {
		t.Fatalf("expected default priority %q, got %q", config.MetadataPriorityHubcap, m.metadataPriority)
	}

	next, _ := m.Update(runeKey('P'))
	updated := next.(model)
	if updated.metadataPriority != config.MetadataPriorityLuaTools {
		t.Fatalf("expected P to prefer lua.tools, got %q", updated.metadataPriority)
	}
	if !strings.Contains(updated.settingsContent(), "Metadata Priority:") {
		t.Fatal("expected settings view to show metadata priority")
	}
	if got := config.GetMetadataPriority(); got != config.MetadataPriorityLuaTools {
		t.Fatalf("expected priority to persist, got %q", got)
	}

	next, _ = updated.Update(runeKey('P'))
	updated = next.(model)
	if updated.metadataPriority != config.MetadataPriorityRyuu {
		t.Fatalf("expected P to prefer Ryuu, got %q", updated.metadataPriority)
	}
	if got := config.GetMetadataPriority(); got != config.MetadataPriorityRyuu {
		t.Fatalf("expected Ryuu priority to persist, got %q", got)
	}

	next, _ = updated.Update(runeKey('P'))
	updated = next.(model)
	if updated.metadataPriority != config.MetadataPriorityHubcap {
		t.Fatalf("expected P to restore Hubcap priority, got %q", updated.metadataPriority)
	}
}

func TestTUISettingsShowsProviderSetup(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSettings
	if !strings.Contains(m.settingsContent(), "SETUP NEEDED") {
		t.Fatal("expected settings to prompt for a metadata provider")
	}
	if !strings.Contains(m.settingsContent(), "Metadata Budget:") {
		t.Fatal("expected settings to show metadata budget usage")
	}
	if !strings.Contains(m.settingsContent(), "Ryuu") {
		t.Fatal("expected settings to show Ryuu provider status")
	}
}

func TestTUIDepotReadinessMarksMissingKeyAndManifest(t *testing.T) {
	m := model{
		depotKeyReady:      map[int]bool{621: true},
		depotManifestReady: map[int]bool{},
	}
	if got := m.depotReadiness(metadata.AppDepot{ID: 621}); !strings.Contains(got, "no manifest") || strings.Contains(got, "no key") {
		t.Fatalf("unexpected readiness: %q", got)
	}
	if got := m.depotReadiness(metadata.AppDepot{ID: 622}); !strings.Contains(got, "no key") || !strings.Contains(got, "no manifest") {
		t.Fatalf("unexpected readiness: %q", got)
	}
}

func TestTUIDepotReadinessMarksCachedMetadata(t *testing.T) {
	m := model{
		depotKeyReady:       map[int]bool{4329262: true},
		depotManifestReady:  map[int]bool{4329262: true},
		depotKeySource:      map[int]depotplan.Source{4329262: "lua.tools cache"},
		depotManifestSource: map[int]depotplan.Source{4329262: "lua.tools cache"},
	}
	got := m.depotReadiness(metadata.AppDepot{ID: 4329262})
	if !strings.Contains(got, "key: lua.tools cache") || !strings.Contains(got, "manifest: lua.tools cache") {
		t.Fatalf("expected cached source labels, got %q", got)
	}
}

func TestTUIDepotReadinessMarksDisabledPlanDepot(t *testing.T) {
	m := model{
		depotKeyReady:      map[int]bool{4329262: true},
		depotManifestReady: map[int]bool{4329262: true},
		depotPlan: depotplan.Plan{Depots: []depotplan.Depot{{
			AppDepot: metadata.AppDepot{ID: 4329262},
			Disabled: true,
		}}},
	}
	if got := m.depotReadiness(metadata.AppDepot{ID: 4329262}); !strings.Contains(got, "disabled") {
		t.Fatalf("expected disabled label, got %q", got)
	}
}

func TestTUIApplyDepotCatalogFallsBackToCachedProtonBase(t *testing.T) {
	home := setupTUITestEnv(t)

	cacheDir := filepath.Join(home, ".local", "state", "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	lua := fmt.Sprintf(`addappid(4329262, 1, "%s")
setManifestid(4329262, "4898220326903704656")
-- Missing Depots: 4329263, 4329264
`, key)
	if err := os.WriteFile(filepath.Join(cacheDir, "4329260.lua"), []byte(lua), 0644); err != nil {
		t.Fatal(err)
	}

	cfgPath, err := handoff.ResolveConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	mgr := install.ParseSLSConfig("")
	mgr.EnsureStandardSchema()
	mgr.AddAppID("AdditionalApps", 4329260)
	if err := mgr.SaveWithBackup(cfgPath); err != nil {
		t.Fatal(err)
	}

	m := initialModel()
	m.activeDetails = &metadata.GameInfo{AppID: 4329260}
	m.applyDepotCatalog([]metadata.AppDepot{
		{ID: 4329262, Role: "base", OSList: []string{"windows"}, Size: 5262199282},
		{ID: 4329263, Role: "base", OSList: []string{"macos"}, Size: 4939212390},
		{ID: 4329264, Role: "base", OSList: []string{"linux"}, Size: 4939212390},
	})

	if m.selectedDepots[4329264] {
		t.Fatal("unready native linux base should not stay selected when cached windows metadata exists")
	}
	if !m.selectedDepots[4329262] {
		t.Fatal("expected cached windows base to be selected via proton")
	}
	if m.selectedDepots[4329263] {
		t.Fatal("macos base must not be selected on linux")
	}
	if got := m.depotReadiness(metadata.AppDepot{ID: 4329262}); !strings.Contains(got, "lua.tools cache") {
		t.Fatalf("expected cached source in readiness, got %q", got)
	}
}

func TestTUIDepotToggleKeepsPlatformBasesExclusive(t *testing.T) {
	m := model{
		depotCatalog: []metadata.AppDepot{
			{ID: 4329264, Role: "base", OSList: []string{"linux"}},
			{ID: 4329262, Role: "base", OSList: []string{"windows"}},
		},
		selectedDepots: map[int]bool{4329264: true},
		selectedDLCs:   map[int]bool{},
	}
	for i, row := range m.depotRows() {
		if row.header == "" && row.depot.ID == 4329262 {
			m.depotCursor = i
			break
		}
	}
	m.toggleDepotRow()
	if m.selectedDepots[4329264] {
		t.Fatal("selecting the windows base should unselect the linux base")
	}
	if !m.selectedDepots[4329262] {
		t.Fatal("expected windows base to be selected")
	}
}

func TestTUISearchShowsNamesWithoutPrice(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	m.searchPending = true
	m.searchSeq = 1
	next, _ := m.Update(searchDoneMsg{
		seq: 1,
		items: []metadata.SearchItem{
			{AppID: 620, Name: "Portal 2", Price: "$9.99"},
			{AppID: 440, Price: "Free"},
		},
	})
	m = next.(model)

	view := m.View()
	if strings.Contains(view, "Price") || strings.Contains(view, "$9.99") {
		t.Fatalf("search view should not render price, got:\n%s", view)
	}
	for _, want := range []string{"AppID", "Name", "Portal 2", "Steam App 440"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected search view to contain %q, got:\n%s", want, view)
		}
	}
}

func TestTUIDetailsShowsDLCNames(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeDetails = &metadata.GameInfo{
		AppID:     620,
		Name:      "Portal 2",
		DLCAppIDs: []int{621, 622},
		DLCNames:  map[int]string{621: "Portal 2 - DLC One"},
	}
	m.inDetailsView = true
	m.selectedDLCs = map[int]bool{621: true, 622: true}

	view := m.View()
	if !strings.Contains(view, "Portal 2 - DLC One") {
		t.Fatalf("expected details view to show DLC name, got:\n%s", view)
	}
	if !strings.Contains(view, "AppID 622") {
		t.Fatalf("expected unnamed DLC to fall back to AppID, got:\n%s", view)
	}
}

func TestTUIFooterOnlyOffersRemoveInLibrary(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	if !strings.Contains(m.View(), "[d] Remove") {
		t.Fatal("expected library footer to offer remove")
	}

	m.activeTab = tabSearch
	m.searchInput.Blur()
	if strings.Contains(m.View(), "[d] Remove") {
		t.Fatal("search footer should not offer remove")
	}
	if !strings.Contains(m.View(), "[Esc] Edit Query") {
		t.Fatal("expected search footer to describe editing the query")
	}

	m.activeTab = tabStatus
	if strings.Contains(m.View(), "[d] Remove") {
		t.Fatal("status footer should not offer remove")
	}
}

func TestTUILibraryCountUsesItemLabel(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.installedApps = []int{620}
	m.installedNames = map[int]string{620: "Portal 2"}
	if !strings.Contains(m.View(), "Unlocked Content (1 item)") {
		t.Fatalf("expected singular item count, got:\n%s", m.View())
	}

	m.installedApps = []int{620, 440}
	if !strings.Contains(m.View(), "Unlocked Content (2 items)") {
		t.Fatalf("expected plural item count, got:\n%s", m.View())
	}
}

func TestTUICloudScanUpdatesCachedStatus(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabCloud
	m.cloudStatus = &cloud.CloudStatus{
		Provider:      "gdrive",
		Authenticated: true,
		CLIInstalled:  true,
		ScanState:     "scanning",
		Apps:          []cloud.CloudApp{{AccountID: "999", AppID: 200900, Name: "Portal 2"}},
	}
	m.cloudScanPending = true

	next, _ := m.Update(cloudScanDoneMsg{result: &cloud.CloudScanResult{
		Provider:  "gdrive",
		AccountID: "999",
		Apps: []cloud.CloudApp{
			{AccountID: "999", AppID: 200900, Name: "Portal 2"},
			{AccountID: "999", AppID: 570940, Name: "Dark Souls"},
		},
		ScannedAt: "2026-12-01T12:00:00Z",
	}})
	updated := next.(model)

	if updated.cloudScanPending {
		t.Fatal("expected cloud scan pending flag to clear")
	}
	if updated.cloudStatus == nil || updated.cloudStatus.ScanState != "fresh" {
		t.Fatalf("expected fresh scan state, got %+v", updated.cloudStatus)
	}
	if len(updated.cloudStatus.Apps) != 2 {
		t.Fatalf("expected 2 cloud apps, got %+v", updated.cloudStatus.Apps)
	}
	if !strings.Contains(updated.statusMsg, "Cloud scan updated") {
		t.Fatalf("unexpected status message: %q", updated.statusMsg)
	}
}

func TestTUICloudScanFailureKeepsCachedApps(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabCloud
	m.cloudStatus = &cloud.CloudStatus{
		Provider:  "gdrive",
		ScanState: "cached",
		Apps:      []cloud.CloudApp{{AccountID: "999", AppID: 200900, Name: "Portal 2"}},
		ScannedAt: "2026-12-01T12:00:00Z",
	}
	m.cloudScanPending = true

	next, _ := m.Update(cloudScanDoneMsg{err: fmt.Errorf("scan timed out")})
	updated := next.(model)

	if updated.cloudScanPending {
		t.Fatal("expected cloud scan pending flag to clear")
	}
	if len(updated.cloudStatus.Apps) != 1 {
		t.Fatalf("expected cached app to remain, got %+v", updated.cloudStatus.Apps)
	}
	if updated.cloudStatus.ScanState != "error" {
		t.Fatalf("expected error scan state, got %q", updated.cloudStatus.ScanState)
	}
}

func TestCloudScanDue(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	status := func(scanned string, installed, authenticated bool) *cloud.CloudStatus {
		return &cloud.CloudStatus{CLIInstalled: installed, Authenticated: authenticated, ScannedAt: scanned}
	}

	cases := []struct {
		name        string
		status      *cloud.CloudStatus
		lastAttempt time.Time
		want        bool
	}{
		{name: "nil status", status: nil, want: false},
		{name: "not installed", status: status("", false, true), want: false},
		{name: "not authenticated", status: status("", true, false), want: false},
		{name: "fresh scan", status: status(now.Add(-4*time.Minute).Format(time.RFC3339), true, true), want: false},
		{name: "stale scan", status: status(now.Add(-6*time.Minute).Format(time.RFC3339), true, true), want: true},
		{name: "no scan", status: status("", true, true), want: true},
		{name: "recent attempt", status: status("", true, true), lastAttempt: now.Add(-time.Minute), want: false},
		{name: "stale scan recent attempt", status: status(now.Add(-6*time.Minute).Format(time.RFC3339), true, true), lastAttempt: now.Add(-time.Minute), want: false},
		{name: "invalid scan old attempt", status: status("invalid", true, true), lastAttempt: now.Add(-6 * time.Minute), want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cloudScanDue(tc.status, tc.lastAttempt, now); got != tc.want {
				t.Fatalf("cloudScanDue() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTUICloudScanHonorsTTL(t *testing.T) {
	setupTUITestEnv(t)

	fresh := &cloud.CloudStatus{
		Provider:      "gdrive",
		Authenticated: true,
		CLIInstalled:  true,
		ScannedAt:     time.Now().Add(-time.Minute).Format(time.RFC3339),
		Apps:          []cloud.CloudApp{{AccountID: "999", AppID: 200900, Name: "Portal 2"}},
	}
	m := initialModel()
	m.activeTab = tabCloud
	next, _ := m.Update(cloudStatusDoneMsg{status: fresh})
	if updated := next.(model); updated.cloudScanPending {
		t.Fatal("expected fresh cloud cache to skip automatic scan")
	}

	stale := *fresh
	stale.ScannedAt = time.Now().Add(-6 * time.Minute).Format(time.RFC3339)
	m = initialModel()
	m.activeTab = tabCloud
	next, cmd := m.Update(cloudStatusDoneMsg{status: &stale})
	updated := next.(model)
	if !updated.cloudScanPending {
		t.Fatal("expected stale cloud cache to start automatic scan")
	}
	if cmd == nil {
		t.Fatal("expected scan command for stale cloud cache")
	}
}

func TestTUICloudRefreshForcesScan(t *testing.T) {
	setupTUITestEnv(t)

	fresh := &cloud.CloudStatus{
		Provider:      "gdrive",
		Authenticated: true,
		CLIInstalled:  true,
		ScannedAt:     time.Now().Add(-time.Minute).Format(time.RFC3339),
		Apps:          []cloud.CloudApp{{AccountID: "999", AppID: 200900, Name: "Portal 2"}},
	}
	m := initialModel()
	m.activeTab = tabCloud
	m.cloudStatus = fresh

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	updated := next.(model)
	if !updated.cloudForceScan {
		t.Fatal("expected refresh to force the next cloud scan")
	}

	next, cmd := updated.Update(cloudStatusDoneMsg{status: fresh})
	updated = next.(model)
	if !updated.cloudScanPending {
		t.Fatal("expected forced refresh to start a cloud scan")
	}
	if cmd == nil {
		t.Fatal("expected scan command for forced refresh")
	}
}

func TestTUIDepotViewTogglesAndSizes(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeDetails = &metadata.GameInfo{AppID: 2050650, Name: "Resident Evil 4"}
	m.inDetailsView = true
	m.depotCatalog = []metadata.AppDepot{
		{ID: 2050651, Role: "base", Size: 61570727500, Branch: "public"},
		{ID: 2050652, Role: "base", Size: 67437524207, Branch: "public"},
		{ID: 228988, Role: "shared", Shared: true},
	}
	m.selectedDepots = map[int]bool{2050651: true, 2050652: true, 228988: true}

	next, _ := m.Update(runeKey('D'))
	m = next.(model)
	if !m.inDepotView {
		t.Fatal("expected D to open depot view")
	}
	view := m.View()
	for _, want := range []string{"Base Content", "57.3 GiB", "62.8 GiB", "Selected size:", "Shared / Runtime"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected depot view to contain %q, got:\n%s", want, view)
		}
	}

	next, _ = m.Update(runeKey(' '))
	m = next.(model)
	if m.selectedDepots[2050651] || !m.selectedDepots[2050652] {
		t.Fatalf("expected space to toggle only the first base depot, got %+v", m.selectedDepots)
	}

	next, _ = m.Update(runeKey('A'))
	m = next.(model)
	if !m.selectedDepots[2050651] || !m.selectedDepots[2050652] || !m.selectedDepots[228988] {
		t.Fatalf("expected A to select all depots, got %+v", m.selectedDepots)
	}

	next, _ = m.Update(runeKey('A'))
	m = next.(model)
	if m.selectedDepots[2050651] || m.selectedDepots[2050652] || !m.selectedDepots[228988] {
		t.Fatalf("expected A to deselect selectable depots but keep shared, got %+v", m.selectedDepots)
	}
}

func TestTUIDetailsOpensSteamDBLinks(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeDetails = &metadata.GameInfo{AppID: 2050650, Name: "Resident Evil 4"}
	m.inDetailsView = true

	var opened string
	original := openBrowserURL
	openBrowserURL = func(url string) error {
		opened = url
		return nil
	}
	t.Cleanup(func() { openBrowserURL = original })

	next, _ := m.Update(runeKey('o'))
	m = next.(model)
	if opened != "https://steamdb.info/app/2050650/subs" {
		t.Fatalf("unexpected app URL: %q", opened)
	}

	m.depotCatalog = []metadata.AppDepot{{ID: 2050651, Role: "base"}}
	m.selectedDepots = map[int]bool{2050651: true}
	m.inDepotView = true
	m.depotCursor = 1
	next, _ = m.Update(runeKey('o'))
	m = next.(model)
	if opened != "https://steamdb.info/depot/2050651/" {
		t.Fatalf("unexpected depot URL: %q", opened)
	}
}

func TestTUIDetailsUsesLuaDepotCatalogFallback(t *testing.T) {
	home := setupTUITestEnv(t)
	stateHome := filepath.Join(home, "state")
	t.Setenv("XDG_STATE_HOME", stateHome)

	key := strings.Repeat("c", 64)
	lua := `-- 2050650 - Resident Evil 4
-- MAIN APP DEPOTS
addappid(2050651, 1, "` + key + `") -- (windows)
setManifestid(2050651, "1", 61570727500)
`
	cacheDir := filepath.Join(stateHome, "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "2050650.lua"), []byte(lua), 0644); err != nil {
		t.Fatal(err)
	}

	m := initialModel()
	next, _ := m.Update(detailsDoneMsg{info: &metadata.GameInfo{AppID: 2050650, Name: "Resident Evil 4"}})
	m = next.(model)
	if len(m.depotCatalog) != 1 || m.depotCatalog[0].ID != 2050651 {
		t.Fatalf("expected Lua-derived depot catalog, got %+v", m.depotCatalog)
	}
	if !m.selectedDepots[2050651] {
		t.Fatalf("expected Lua depot selected by default: %+v", m.selectedDepots)
	}
}

func TestWrapHelpWrapsToWidth(t *testing.T) {
	text := "[Tab] Switch Tabs   [↑/↓] Navigate   [Enter] Details   [Space] Toggle   [A] All   [o] SteamDB   [q] Quit"
	wrapped := wrapHelp(text, 40)
	lines := strings.Split(wrapped, "\n")
	if len(lines) < 2 {
		t.Fatalf("expected multiple footer lines, got %q", wrapped)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > 40 {
			t.Fatalf("footer line exceeds width: %q", line)
		}
	}
}

func TestWrapHelpCountsDisplayWidth(t *testing.T) {
	wrapped := wrapHelp("[↑/↓] Navigate   [界] Wide   [q] Quit", 20)
	for _, line := range strings.Split(wrapped, "\n") {
		if ansi.StringWidth(line) > 20 {
			t.Fatalf("footer line exceeds display width: %q", line)
		}
	}
}

func TestDetailsFooterShowsDepotsOnlyWithCatalog(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.inDetailsView = true
	if strings.Contains(m.renderFooter(), "[D] Depots") {
		t.Fatal("expected no depot hint without a catalog")
	}
	m.depotCatalog = []metadata.AppDepot{{ID: 2050651}}
	if !strings.Contains(m.renderFooter(), "[D] Depots") {
		t.Fatal("expected depot hint with a catalog")
	}
}

func TestStatusAndSettingsViewportsStayWithinWidth(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.width = 50
	m.height = 30
	for _, tab := range []tabIndex{tabStatus, tabSettings} {
		m.activeTab = tab
		m.syncViewports()
		var viewport string
		if tab == tabStatus {
			viewport = m.statusViewport.View()
		} else {
			viewport = m.settingsViewport.View()
		}
		maxWidth := m.statusViewport.Width
		for _, line := range strings.Split(viewport, "\n") {
			if lipgloss.Width(line) > maxWidth {
				t.Fatalf("tab %d line exceeds width %d: %q", tab, maxWidth, line)
			}
		}
	}
}

func TestTUIPackageResultExpandsToApps(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeTab = tabSearch
	m.searchResults = []metadata.SearchItem{{AppID: 132479, Name: "MGS V Definitive", Type: "sub"}}
	next, _ := m.Update(packageDoneMsg{info: &metadata.PackageInfo{
		PackageID: 132479,
		Name:      "METAL GEAR SOLID V: The Definitive Experience",
		Apps: []metadata.PackageApp{
			{AppID: 287700, Name: "METAL GEAR SOLID V: THE PHANTOM PAIN"},
			{AppID: 311340, Name: "METAL GEAR SOLID V: GROUND ZEROES"},
		},
	}})
	m = next.(model)
	if len(m.searchResults) != 2 {
		t.Fatalf("expected package apps in search results, got %+v", m.searchResults)
	}
	if m.searchResults[0].AppID != 287700 || m.searchResults[0].Type != "app" {
		t.Fatalf("unexpected package app: %+v", m.searchResults[0])
	}
	if !strings.Contains(m.statusMsg, "2 app(s)") {
		t.Fatalf("unexpected status: %q", m.statusMsg)
	}
}

func TestTUIDetailsDeselectsBlacklistedDepots(t *testing.T) {
	home := setupTUITestEnv(t)
	stateHome := filepath.Join(home, "state")
	t.Setenv("XDG_STATE_HOME", stateHome)

	key := strings.Repeat("d", 64)
	lua := `-- 2050650's Lua and Manifest Created by Hubcap Manifest
-- Blacklisted Depots: 1
--   Depot 2050652: Blacklisted
-- MAIN APP DEPOTS
addappid(2050651, 1, "` + key + `")
setManifestid(2050651, "1", 100)
addappid(2050652, 1, "` + key + `")
setManifestid(2050652, "2", 200)
addappid(2050653, 1, "` + key + `") -- (macos)
setManifestid(2050653, "3", 300)
`
	cacheDir := filepath.Join(stateHome, "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "2050650.lua"), []byte(lua), 0644); err != nil {
		t.Fatal(err)
	}

	m := initialModel()
	next, _ := m.Update(detailsDoneMsg{info: &metadata.GameInfo{AppID: 2050650, Name: "Resident Evil 4"}})
	m = next.(model)
	if !m.selectedDepots[2050651] {
		t.Fatalf("expected normal depot selected: %+v", m.selectedDepots)
	}
	if m.selectedDepots[2050652] {
		t.Fatalf("expected blacklisted depot deselected: %+v", m.selectedDepots)
	}
	if got, want := m.selectedDepots[2050653], runtime.GOOS == "darwin"; got != want {
		t.Fatalf("expected OS compatibility %v for macOS depot, got %v: %+v", want, got, m.selectedDepots)
	}

	m.toggleAllDepots()
	if m.selectedDepots[2050652] {
		t.Fatalf("toggle-all selected a blacklisted depot: %+v", m.selectedDepots)
	}
}

func TestDepotToggleAllUsesCapitalA(t *testing.T) {
	m := initialModel()
	m.activeDetails = &metadata.GameInfo{AppID: 1}
	m.inDetailsView = true
	m.inDepotView = true
	m.depotCatalog = []metadata.AppDepot{{ID: 10, Role: "base"}}
	m.selectedDepots = map[int]bool{10: true}

	next, _ := m.Update(runeKey('A'))
	m = next.(model)
	if m.selectedDepots[10] {
		t.Fatalf("capital A did not toggle all depots: %+v", m.selectedDepots)
	}
}

func TestTUIDetailsPrefersNativeBaseDepot(t *testing.T) {
	home := setupTUITestEnv(t)
	stateHome := filepath.Join(home, "state")
	t.Setenv("XDG_STATE_HOME", stateHome)

	key := strings.Repeat("e", 64)
	lua := `-- 2050650 - Test Game
-- MAIN APP DEPOTS
addappid(2050651, 1, "` + key + `") -- (linux)
setManifestid(2050651, "1", 100)
addappid(2050652, 1, "` + key + `") -- (windows)
setManifestid(2050652, "2", 200)
`
	cacheDir := filepath.Join(stateHome, "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "2050650.lua"), []byte(lua), 0644); err != nil {
		t.Fatal(err)
	}

	m := initialModel()
	next, _ := m.Update(detailsDoneMsg{info: &metadata.GameInfo{AppID: 2050650, Name: "Test Game"}})
	m = next.(model)

	linuxSelected := m.selectedDepots[2050651]
	windowsSelected := m.selectedDepots[2050652]
	switch runtime.GOOS {
	case "linux":
		if !linuxSelected || windowsSelected {
			t.Fatalf("expected Linux base preferred, got %+v", m.selectedDepots)
		}
	case "windows":
		if linuxSelected || !windowsSelected {
			t.Fatalf("expected Windows base preferred, got %+v", m.selectedDepots)
		}
	default:
		if linuxSelected || windowsSelected {
			t.Fatalf("expected no incompatible base selected, got %+v", m.selectedDepots)
		}
	}
}

func TestTUIDetailsLoadsConfiguredDepotBlacklist(t *testing.T) {
	home := setupTUITestEnv(t)
	stateHome := filepath.Join(home, "state")
	t.Setenv("XDG_STATE_HOME", stateHome)

	configDir := filepath.Join(home, ".config", "SLSsteam")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte("DepotBlacklist:\n- 2050651\n"), 0644); err != nil {
		t.Fatal(err)
	}

	key := strings.Repeat("f", 64)
	lua := `-- 2050650 - Test Game
-- MAIN APP DEPOTS
addappid(2050651, 1, "` + key + `") -- (windows)
setManifestid(2050651, "1", 100)
addappid(2050652, 1, "` + key + `") -- (windows)
setManifestid(2050652, "2", 200)
`
	cacheDir := filepath.Join(stateHome, "stm", "cache", "luatools")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "2050650.lua"), []byte(lua), 0644); err != nil {
		t.Fatal(err)
	}

	m := initialModel()
	next, _ := m.Update(detailsDoneMsg{info: &metadata.GameInfo{AppID: 2050650, Name: "Test Game"}})
	m = next.(model)
	if m.selectedDepots[2050651] {
		t.Fatalf("expected configured blacklist depot unselected: %+v", m.selectedDepots)
	}
	if !m.selectedDepots[2050652] {
		t.Fatalf("expected other depot selected: %+v", m.selectedDepots)
	}
}

func TestTUIDepotCatalogMsgAppliesSteamCMDFallback(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	m.activeDetails = &metadata.GameInfo{AppID: 620, Name: "Portal 2"}
	m.inDetailsView = true
	m.selectedDLCs = map[int]bool{900: true}
	m.depotCatalogPending = true

	next, _ := m.Update(depotCatalogMsg{
		appID: 620,
		depots: []metadata.AppDepot{
			{ID: 621, Role: "base", Size: 100, OSList: []string{"linux"}},
			{ID: 622, Role: "dlc", Size: 200, DLCAppID: 901},
		},
	})
	m = next.(model)
	if m.depotCatalogPending {
		t.Fatal("expected pending state to clear")
	}
	if len(m.depotCatalog) != 2 {
		t.Fatalf("expected fallback catalog, got %+v", m.depotCatalog)
	}
	if !m.selectedDepots[621] || !m.selectedDepots[622] {
		t.Fatalf("expected fallback depots selected: %+v", m.selectedDepots)
	}
	if !m.selectedDLCs[901] {
		t.Fatalf("expected DLC mapping from fallback catalog: %+v", m.selectedDLCs)
	}
}

func TestTUIDetailsMarksMissingDepotCatalogPending(t *testing.T) {
	setupTUITestEnv(t)

	m := initialModel()
	next, _ := m.Update(detailsDoneMsg{info: &metadata.GameInfo{AppID: 620, Name: "Portal 2"}})
	m = next.(model)
	if !m.depotCatalogPending {
		t.Fatal("expected missing local depot catalog to start SteamCMD fallback")
	}
	if !strings.Contains(m.statusMsg, "SteamCMD") {
		t.Fatalf("expected SteamCMD status, got %q", m.statusMsg)
	}
}

func TestTUIUpdatesViewRendersChangedEntries(t *testing.T) {
	m := model{
		inUpdatesView: true,
		hubcapUpdates: []metadata.HubcapUpdate{
			{
				AppID:           4329260,
				Name:            "Substance 3D Painter 2026",
				Status:          "changed",
				PreviousUpdated: "2026-10-21",
				CurrentUpdated:  "2026-12-03",
				ChangedDepots:   []int{4329264},
			},
			{
				AppID:  620,
				Name:   "Portal 2",
				Status: "same",
			},
		},
	}
	view := m.updatesContent()
	for _, want := range []string{"Hubcap Updates", "[UPDATE]", "4329264", "1 unchanged"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected updates view to contain %q, got:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Portal 2") {
		t.Fatalf("unchanged app should be hidden by default:\n%s", view)
	}
	m.updatesShowAll = true
	if all := m.updatesContent(); !strings.Contains(all, "Portal 2") {
		t.Fatalf("expected show-all view to include unchanged app:\n%s", all)
	}
}

func TestTUIHubcapUpdatesOnlyFromStatusTab(t *testing.T) {
	setupTUITestEnv(t)
	m := initialModel()

	m.activeTab = tabSettings
	next, _ := m.Update(runeKey('U'))
	if next.(model).inUpdatesView {
		t.Fatal("U must not open Hubcap updates from Settings")
	}

	m.activeTab = tabStatus
	next, _ = m.Update(runeKey('U'))
	if !next.(model).inUpdatesView {
		t.Fatal("U should open Hubcap updates from System Status")
	}
}

func TestTUISelectedFullNameAcrossLists(t *testing.T) {
	setupTUITestEnv(t)
	longName := "If Letters Had Pants, Would They Wear Them Like This? What About Numbers? What If They Had Small Shovels And They Dug Stuff Up To Put In A Museum?"

	m := initialModel()
	m.width = 80
	m.installedApps = []int{620}
	m.installedNames[620] = longName
	m.selectedLibIdx = 0
	if view := m.View(); !strings.Contains(view, "Selected:") || !strings.Contains(view, "Small Shovels") {
		t.Fatalf("library missing selected full name:\n%s", view)
	}

	m.activeTab = tabCloud
	m.cloudStatus = &cloud.CloudStatus{Apps: []cloud.CloudApp{{AppID: 620, Name: longName}}}
	m.selectedCloudIdx = 0
	if view := m.View(); !strings.Contains(view, "Selected:") || !strings.Contains(view, "Small Shovels") {
		t.Fatalf("cloud missing selected full name:\n%s", view)
	}

	m.activeTab = tabSearch
	m.searchResults = []metadata.SearchItem{{AppID: 620, Name: longName, Type: "app"}}
	m.selectedSrcIdx = 0
	if view := m.View(); !strings.Contains(view, "Selected:") || !strings.Contains(view, "Small Shovels") {
		t.Fatalf("search missing selected full name:\n%s", view)
	}
}

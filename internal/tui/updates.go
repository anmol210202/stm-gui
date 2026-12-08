package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"stm/internal/config"
	"stm/internal/handoff"
	"stm/internal/metadata"
)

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

func (m model) handleUpdatesViewKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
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
		if update.Status != "changed" {
			m.statusMsg = "Only changed Hubcap entries can be applied; new entries are baselines"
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
	if len(visible) > 0 {
		cursor := clampIndex(m.updateCursor, len(visible))
		selected := visible[cursor]
		name := selected.Name
		if name == "" {
			name = fmt.Sprintf("AppID %d", selected.AppID)
		}
		b.WriteString(m.selectedDetailLine("Selected update", fmt.Sprintf("%s (%d) — %s", name, selected.AppID, metadata.HubcapUpdateSummary(selected))))
	}
	b.WriteString("\n  " + lipgloss.NewStyle().Foreground(ColorOverlay).Render("[Enter] update selected   [A] update all changed   [f] show all   [r] re-check   [Esc] back") + "\n")
	return b.String()
}

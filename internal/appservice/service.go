// Package appservice provides a unified, stdout-free orchestration layer over
// stm's internal domain packages for the GUI, CLI, and integration tests.
package appservice

import (
	"time"

	"stm/internal/appstate"
	"stm/internal/assurance"
	"stm/internal/preflight"
)

// Service exposes structured operations across games, metadata, cloud saves,
// system lifecycle, configuration, and diagnostics.
type Service struct {
	Version string
}

// New creates a Service bound to the given stm application version.
func New(version string) *Service {
	return &Service{Version: version}
}

// PreflightActionDTO mirrors preflight.Action with JSON tags.
type PreflightActionDTO struct {
	Label   string `json:"label"`
	Command string `json:"command,omitempty"`
	URL     string `json:"url,omitempty"`
	TUIKey  string `json:"tui_key,omitempty"`
}

// PreflightCheckDTO mirrors preflight.Check with string severity and JSON tags.
type PreflightCheckDTO struct {
	ID       string               `json:"id"`
	Area     string               `json:"area"`
	Severity string               `json:"severity"`
	Title    string               `json:"title"`
	Detail   string               `json:"detail"`
	Actions  []PreflightActionDTO `json:"actions,omitempty"`
}

// PreflightReportDTO mirrors preflight.Report for UI consumers.
type PreflightReportDTO struct {
	Checks      []PreflightCheckDTO `json:"checks"`
	HasBlocking bool                `json:"has_blocking"`
	HasWarnings bool                `json:"has_warnings"`
}

func toPreflightReportDTO(rep preflight.Report) PreflightReportDTO {
	out := PreflightReportDTO{
		Checks:      make([]PreflightCheckDTO, 0, len(rep.Checks)),
		HasBlocking: rep.HasBlocking(),
	}
	for _, check := range rep.Checks {
		if check.Severity == preflight.Warning {
			out.HasWarnings = true
		}
		actions := make([]PreflightActionDTO, 0, len(check.Actions))
		for _, a := range check.Actions {
			actions = append(actions, PreflightActionDTO{
				Label:   a.Label,
				Command: a.Command,
				URL:     a.URL,
				TUIKey:  a.TUIKey,
			})
		}
		out.Checks = append(out.Checks, PreflightCheckDTO{
			ID:       check.ID,
			Area:     check.Area,
			Severity: check.Severity.String(),
			Title:    check.Title,
			Detail:   check.Detail,
			Actions:  actions,
		})
	}
	return out
}

func downloadStateFromInstallStatus(state string, detail string, bytesToDownload, sizeOnDisk int64, complete, started bool, err error) (appstate.DownloadState, bool) {
	ds := appstate.DownloadState{
		State:           "unknown",
		Detail:          detail,
		BytesToDownload: bytesToDownload,
		SizeOnDisk:      sizeOnDisk,
		LastChecked:     time.Now().Format(time.RFC3339),
	}
	if state != "" {
		ds.State = state
	}
	switch {
	case err != nil:
		ds.State = "failed"
		ds.Detail = err.Error()
		return ds, false
	case complete:
		ds.State = "installed"
		return ds, true
	case started:
		ds.State = "downloading"
		return ds, false
	default:
		if ds.State == "unknown" {
			ds.State = "queued"
		}
		return ds, false
	}
}

func buildAppRecord(appID int, name string, dl appstate.DownloadState, installed bool, saves assurance.SaveStatus, achievements assurance.AchievementStatus) appstate.Record {
	return appstate.Record{
		AppID:     appID,
		Name:      name,
		Installed: installed,
		Download:  dl,
		Saves: appstate.SaveState{
			Ready:       saves.Ready,
			Provider:    saves.Provider,
			AccountID:   saves.AccountID,
			Issues:      saves.Issues,
			Warnings:    saves.Warnings,
			LastChecked: time.Now().Format(time.RFC3339),
		},
		Achievements: appstate.AchievementState{
			Ready:         achievements.Ready,
			CheckedAppIDs: achievements.CheckedAppIDs,
			SchemaPresent: achievements.SchemaPresent,
			Skipped:       achievements.Skipped,
			Issues:        achievements.Issues,
			LastChecked:   time.Now().Format(time.RFC3339),
		},
	}
}

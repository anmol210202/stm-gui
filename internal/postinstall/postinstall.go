package postinstall

import (
	"fmt"
	"strconv"

	"stm/internal/drm"
	"stm/internal/wrapper"
)

type Options struct {
	AppID            int
	UnpackDRM        bool
	RefreshShortcuts bool
}

type Result struct {
	AppID              int      `json:"app_id"`
	DRMUnpacked        int      `json:"drm_unpacked"`
	ShortcutsRefreshed bool     `json:"shortcuts_refreshed"`
	Tasks              []string `json:"tasks,omitempty"`
	Errors             []string `json:"errors,omitempty"`
}

var (
	unpackDRM       = drm.Unpack
	deployLaunchers = wrapper.DeployUserLauncher
)

func Run(opts Options) (*Result, error) {
	result := &Result{AppID: opts.AppID, Tasks: []string{}, Errors: []string{}}
	if opts.AppID <= 0 {
		result.addError("invalid AppID")
		return result, result.err()
	}
	if !opts.UnpackDRM && !opts.RefreshShortcuts {
		result.addError("no post-install task requested")
		return result, result.err()
	}

	if opts.UnpackDRM {
		items, err := unpackDRM(strconv.Itoa(opts.AppID))
		if err != nil {
			result.addError(fmt.Sprintf("DRM unpack failed: %v", err))
		} else {
			result.DRMUnpacked = len(items)
			result.Tasks = append(result.Tasks, fmt.Sprintf("unpacked %d SteamStub executable(s)", len(items)))
		}
	}

	if opts.RefreshShortcuts {
		if err := deployLaunchers(); err != nil {
			result.addError(fmt.Sprintf("shortcut refresh failed: %v", err))
		} else {
			result.ShortcutsRefreshed = true
			result.Tasks = append(result.Tasks, "refreshed managed Steam launcher and desktop shortcuts")
		}
	}

	return result, result.err()
}

func (r *Result) addError(message string) {
	for _, existing := range r.Errors {
		if existing == message {
			return
		}
	}
	r.Errors = append(r.Errors, message)
}

func (r *Result) err() error {
	if len(r.Errors) == 0 {
		return nil
	}
	return fmt.Errorf("%s", joinErrors(r.Errors))
}

func joinErrors(errors []string) string {
	out := ""
	for _, message := range errors {
		if out == "" {
			out = message
			continue
		}
		out += "; " + message
	}
	return out
}

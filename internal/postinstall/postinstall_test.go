package postinstall

import (
	"errors"
	"strings"
	"testing"
)

func TestRunSuccess(t *testing.T) {
	oldDeploy := deployLaunchers
	defer func() { deployLaunchers = oldDeploy }()

	deployCalls := 0
	deployLaunchers = func() error {
		deployCalls++
		return nil
	}

	result, err := Run(Options{AppID: 620, RefreshShortcuts: true})
	if err != nil {
		t.Fatal(err)
	}
	if deployCalls != 1 {
		t.Fatalf("unexpected shortcut refresh calls: %d", deployCalls)
	}
	if !result.ShortcutsRefreshed || len(result.Tasks) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestRunReportsShortcutErrors(t *testing.T) {
	oldDeploy := deployLaunchers
	defer func() { deployLaunchers = oldDeploy }()

	deployLaunchers = func() error { return errors.New("permission denied") }

	result, err := Run(Options{AppID: 620, RefreshShortcuts: true})
	if err == nil {
		t.Fatal("expected shortcut refresh error")
	}
	if !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ShortcutsRefreshed {
		t.Fatalf("shortcut refresh should not be reported as successful: %+v", result)
	}
}

func TestRunRejectsMissingTasks(t *testing.T) {
	result, err := Run(Options{AppID: 620})
	if err == nil || result == nil {
		t.Fatalf("expected rejection, got result=%+v err=%v", result, err)
	}
}

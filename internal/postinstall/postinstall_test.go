package postinstall

import (
	"errors"
	"strings"
	"testing"

	"stm/internal/drm"
)

func TestRunSuccess(t *testing.T) {
	oldUnpack := unpackDRM
	oldDeploy := deployLaunchers
	defer func() {
		unpackDRM = oldUnpack
		deployLaunchers = oldDeploy
	}()

	unpackCalls := 0
	unpackDRM = func(target string) ([]drm.Result, error) {
		if target != "620" {
			t.Fatalf("unexpected DRM target: %q", target)
		}
		unpackCalls++
		return []drm.Result{{Path: "game.exe"}}, nil
	}
	deployCalls := 0
	deployLaunchers = func() error {
		deployCalls++
		return nil
	}

	result, err := Run(Options{AppID: 620, UnpackDRM: true, RefreshShortcuts: true})
	if err != nil {
		t.Fatal(err)
	}
	if unpackCalls != 1 || deployCalls != 1 {
		t.Fatalf("unexpected task calls: unpack=%d deploy=%d", unpackCalls, deployCalls)
	}
	if result.DRMUnpacked != 1 || !result.ShortcutsRefreshed {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestRunCollectsTaskErrors(t *testing.T) {
	oldUnpack := unpackDRM
	oldDeploy := deployLaunchers
	defer func() {
		unpackDRM = oldUnpack
		deployLaunchers = oldDeploy
	}()

	unpackDRM = func(string) ([]drm.Result, error) {
		return nil, errors.New("resolve game dir failed")
	}
	deployLaunchers = func() error { return nil }

	result, err := Run(Options{AppID: 620, UnpackDRM: true, RefreshShortcuts: true})
	if err == nil {
		t.Fatal("expected aggregated error")
	}
	if !strings.Contains(err.Error(), "resolve game dir failed") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.ShortcutsRefreshed {
		t.Fatalf("shortcut task should still run: %+v", result)
	}
}

func TestRunRejectsMissingTasks(t *testing.T) {
	result, err := Run(Options{AppID: 620})
	if err == nil || result == nil {
		t.Fatalf("expected rejection, got result=%+v err=%v", result, err)
	}
}

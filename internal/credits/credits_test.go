package credits

import (
	"strings"
	"testing"
)

func TestCreditsData(t *testing.T) {
	if len(UpstreamAuthors) == 0 {
		t.Fatal("expected UpstreamAuthors to be populated")
	}
	if len(CommunityTesters) < 5 {
		t.Fatalf("expected at least 5 testers, got %d", len(CommunityTesters))
	}

	foundOrbit := false
	for _, tester := range CommunityTesters {
		if tester == "@orbit" {
			foundOrbit = true
			break
		}
	}
	if !foundOrbit {
		t.Errorf("expected @orbit in CommunityTesters")
	}

	text := CreditsText()
	if !strings.Contains(text, "Swwapys") {
		t.Errorf("expected CreditsText to contain Swwapys")
	}
	if !strings.Contains(text, "AceSLS") {
		t.Errorf("expected CreditsText to contain AceSLS")
	}
	if !strings.Contains(text, "SLS-AH") {
		t.Errorf("expected CreditsText to contain SLS-AH")
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "lumen") {
		t.Errorf("CreditsText must not contain Lumen")
	}
	if strings.Contains(lower, "luatools") {
		t.Errorf("CreditsText must not contain LuaTools")
	}
	if strings.Contains(lower, "moon") {
		t.Errorf("CreditsText must not contain slsteam-moon")
	}
	if strings.Contains(lower, "cef") {
		t.Errorf("CreditsText must not contain CEF wording")
	}
	if !strings.Contains(text, "@nightmare") {
		t.Errorf("expected CreditsText to contain @nightmare")
	}
	if strings.Contains(strings.ToLower(text), "greenvapor") {
		t.Errorf("CreditsText must not contain GreenVapor")
	}
	if strings.Contains(strings.ToLower(text), "proton") {
		t.Errorf("CreditsText must not contain proton")
	}
}

func TestPrintCreditsRuns(t *testing.T) {
	// Ensure PrintCredits does not panic
	PrintCredits()
}

package ui

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var testANSI = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

func stripANSI(s string) string {
	return testANSI.ReplaceAllString(s, "")
}

func visibleRunes(s string) int {
	return utf8.RuneCountInString(stripANSI(s))
}

func captureUI(f func()) string {
	r, w, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = w

	f()

	_ = w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	return buf.String()
}

func TestUIElements(t *testing.T) {
	out := captureUI(func() {
		PrintBanner("1.0.0")
		Header("Test Header")
		Row("Key", "Value")
		Pass("All good")
		Warn("Warning message")
		Fail("Failure message")
		Info("Informational notice")
		Step(1, 5, "First step")
		Footer()
	})

	for _, token := range []string{"Steam Tool", "Manager", "Test Header", "Key", "Value", "All good", "Warning message", "Failure message", "Informational notice", "[1/5]"} {
		if !strings.Contains(out, token) {
			t.Errorf("UI output missing expected token: %s", token)
		}
	}
	if !strings.Contains(out, Mauve+"╭─ "+Bold+Cyan+"Test Header"+Reset) {
		t.Error("Header must reset title colors before drawing the border")
	}
}

func TestHeaderWithLongUnicodeAndANSITitles(t *testing.T) {
	longTitle := strings.Repeat("long-title ", 20)
	unicodeTitle := strings.Repeat("游戏标题", 20)
	coloredTitle := Cyan + "Colored" + Reset + " title"

	for _, title := range []string{longTitle, unicodeTitle, coloredTitle} {
		out := captureUI(func() { Header(title) })
		if !strings.Contains(out, title) {
			t.Errorf("Header output missing title: %s", title)
		}
		if !strings.Contains(out, Reset) {
			t.Error("Header output missing color reset")
		}
	}

	short := captureUI(func() { Header("Short") })
	long := captureUI(func() { Header(strings.Repeat("x", 80)) })
	if strings.Count(strings.Split(short, "\n")[0], "─") != headerWidth {
		t.Error("Header must pad short titles to the standard width")
	}
	if strings.Count(strings.Split(long, "\n")[0], "─") != 1 {
		t.Error("Header must not pad long titles with a negative repeat")
	}
}

func TestBannerWithLongVersion(t *testing.T) {
	out := captureUI(func() { PrintBanner("2.3.4-beta.1+build.12345") })
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatal("banner output too short")
	}

	width := visibleRunes(lines[0]) - len("   ")
	if got := visibleRunes(lines[len(lines)-1]) - len("   "); got != width {
		t.Errorf("banner borders have different widths: %d vs %d", width, got)
	}
	for _, line := range lines[1 : len(lines)-1] {
		if got := visibleRunes(line); got != visibleRunes(lines[0]) {
			t.Errorf("banner line breaks the border: %q", line)
		}
	}
}

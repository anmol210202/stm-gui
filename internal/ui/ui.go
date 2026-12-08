package ui

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"stm/internal/progress"
)

// Catppuccin Mocha / Tokyo Night inspired ANSI color palette
const (
	Reset  = "\033[0m"
	Bold   = "\033[1m"
	Dim    = "\033[2m"
	Italic = "\033[3m"

	Mauve    = "\033[38;5;141m"
	Pink     = "\033[38;5;212m"
	Sky      = "\033[38;5;117m"
	Cyan     = "\033[38;5;123m"
	Green    = "\033[38;5;120m"
	Yellow   = "\033[38;5;222m"
	Peach    = "\033[38;5;215m"
	Red      = "\033[38;5;203m"
	Lavender = "\033[38;5;189m"
	Muted    = "\033[38;5;244m"
	Subtext  = "\033[38;5;103m"
)

const (
	bannerInnerWidth = 46
	bannerPrefix     = 3
	headerWidth      = 54
)

var ansiSequence = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

func visibleWidth(s string) int {
	return utf8.RuneCountInString(ansiSequence.ReplaceAllString(s, ""))
}

func padVisible(s string, width int) string {
	if padding := width - visibleWidth(s); padding > 0 {
		return s + strings.Repeat(" ", padding)
	}
	return s
}

func PrintBanner(version string) {
	art := []string{
		`███████╗████████╗███╗   ███╗`,
		`██╔════╝╚══██╔══╝████╗ ████║   Steam Tool`,
		`███████╗   ██║   ██╔████╔██║   Manager`,
		`╚════██║   ██║   ██║╚██╔╝██║   v` + version,
		`███████║   ██║   ██║ ╚═╝ ██║`,
		`╚══════╝   ╚═╝   ╚═╝     ╚═╝`,
	}

	width := bannerInnerWidth
	for _, line := range art {
		if lineWidth := bannerPrefix + visibleWidth(line); lineWidth > width {
			width = lineWidth
		}
	}
	border := strings.Repeat("─", width)

	fmt.Printf("   %s╭%s╮%s\n", Mauve, border, Reset)
	for _, line := range art {
		padding := strings.Repeat(" ", width-bannerPrefix-visibleWidth(line))
		fmt.Printf("   │   %s%s%s%s%s│%s\n", Sky, line, Reset, Mauve, padding, Reset)
	}
	fmt.Printf("   %s╰%s╯%s\n\n", Mauve, border, Reset)
}

func Header(title string) {
	padding := headerWidth + 4 - visibleWidth(title)
	if padding < 0 {
		padding = 0
	}
	fmt.Printf(" %s╭─ %s%s%s%s %s%s%s\n", Mauve, Bold, Cyan, title, Reset, Mauve, strings.Repeat("─", padding), Reset)
}

func Footer() {
	fmt.Printf(" %s╰────────────────────────────────────────────────────────╯%s\n\n", Mauve, Reset)
}

func Row(label, value string) {
	fmt.Printf(" %s│%s  %s %s%s%s\n", Mauve, Reset, padVisible(label, 20), Bold, value, Reset)
}

func Pass(msg string) {
	fmt.Printf("  %s✔%s  %s\n", Green, Reset, msg)
}

func Warn(msg string) {
	fmt.Printf("  %s!%s  %s%s%s\n", Yellow, Reset, Yellow, msg, Reset)
}

func Fail(msg string) {
	fmt.Printf("  %s✖%s  %s%s%s\n", Red, Reset, Red, msg, Reset)
}

func Info(msg string) {
	fmt.Printf("  %s●%s  %s%s%s\n", Sky, Reset, Subtext, msg, Reset)
}

func Step(num, total int, msg string) {
	fmt.Printf("  %s[%d/%d]%s %s%s%s\n", Mauve, num, total, Reset, Bold, msg, Reset)
}

// NewProgressSink adapts progress events to terminal UI output.
func NewProgressSink() progress.Sink {
	return progress.SinkFunc(func(event progress.Event) {
		switch event.Level {
		case progress.LevelPass:
			Pass(event.Message)
		case progress.LevelWarn:
			Warn(event.Message)
		case progress.LevelFail:
			Fail(event.Message)
		case progress.LevelStep:
			Step(event.Step, event.Total, event.Message)
		default:
			Info(event.Message)
		}
	})
}

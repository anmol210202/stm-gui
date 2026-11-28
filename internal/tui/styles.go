package tui

import (
	"github.com/charmbracelet/lipgloss"
)

var (
	ColorNeonCyan   = lipgloss.Color("#00f5ff")
	ColorNeonViolet = lipgloss.Color("#c084fc")
	ColorNeonPurple = lipgloss.Color("#a855f7")
	ColorNeonGreen  = lipgloss.Color("#00ff9d")
	ColorNeonYellow = lipgloss.Color("#ffd60a")
	ColorNeonRed    = lipgloss.Color("#ff2a6d")

	ColorBorder     = lipgloss.Color("#3b3267")
	ColorBorderGlow = lipgloss.Color("#7c3aed")
	ColorText       = lipgloss.Color("#f8fafc")
	ColorSubtext    = lipgloss.Color("#c7d2fe")
	ColorOverlay    = lipgloss.Color("#818cf8")

	StyleTabActive = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#ffffff")).
			Background(ColorNeonPurple).
			Padding(0, 2)

	StyleTabInactive = lipgloss.NewStyle().
				Foreground(ColorOverlay).
				Padding(0, 2)

	StyleHeader = lipgloss.NewStyle().
			BorderStyle(lipgloss.NormalBorder()).
			BorderBottom(true).
			BorderForeground(ColorBorderGlow).
			MarginBottom(1)

	StyleHelp = lipgloss.NewStyle().
			Foreground(ColorOverlay).
			MarginTop(1)

	StyleSelectedRow = lipgloss.NewStyle().
				Bold(true).
				Foreground(ColorNeonCyan).
				Padding(0, 1)

	StyleNormalRow = lipgloss.NewStyle().
			Foreground(ColorSubtext).
			Padding(0, 1)

	StyleBadgeSuccess = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("#002b1b")).
				Background(ColorNeonGreen).
				Padding(0, 1)

	StyleBadgeWarning = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("#2a1f00")).
				Background(ColorNeonYellow).
				Padding(0, 1)

	StyleBadgeDanger = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("#2b000d")).
				Background(ColorNeonRed).
				Padding(0, 1)

	StyleBadgeInactive = lipgloss.NewStyle().
				Foreground(ColorOverlay).
				Padding(0, 1)
)

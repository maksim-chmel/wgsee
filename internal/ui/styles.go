package ui

import "github.com/charmbracelet/lipgloss"

var (
	colAccent = lipgloss.AdaptiveColor{Light: "#5A3FD0", Dark: "#A78BFA"}
	colGood   = lipgloss.AdaptiveColor{Light: "#0B8A4D", Dark: "#4ADE80"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#B26A00", Dark: "#FBBF24"}
	colBad    = lipgloss.AdaptiveColor{Light: "#C02636", Dark: "#F87171"}
	colDim    = lipgloss.AdaptiveColor{Light: "#7A7A8C", Dark: "#7C7C8A"}
	colSelBg  = lipgloss.AdaptiveColor{Light: "#E6E1FA", Dark: "#2B2745"}
	colBorder = lipgloss.AdaptiveColor{Light: "#B8B0E0", Dark: "#4B4378"}

	styleTitle  = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styleDim    = lipgloss.NewStyle().Foreground(colDim)
	styleErr    = lipgloss.NewStyle().Foreground(colBad)
	styleGood   = lipgloss.NewStyle().Foreground(colGood)
	styleWarn   = lipgloss.NewStyle().Foreground(colWarn)
	styleAccent = lipgloss.NewStyle().Foreground(colAccent)
	styleText   = lipgloss.NewStyle()
	styleBold   = lipgloss.NewStyle().Bold(true)
)

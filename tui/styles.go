package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

type styles struct {
	colorCursorBg      color.Color
	dimStyle           lipgloss.Style
	selectedStyle      lipgloss.Style
	excludedStyle      lipgloss.Style
	plainStyle         lipgloss.Style
	statusBarStyle     lipgloss.Style
	headerBarStyle     lipgloss.Style
	activeTabStyle     lipgloss.Style
	inactiveTabStyle   lipgloss.Style
	contentBorderStyle lipgloss.Style
	cursorAccentStyle  lipgloss.Style
	helpKeyStyle       lipgloss.Style
	helpDescStyle      lipgloss.Style
	sectionHeaderStyle lipgloss.Style
	nepentheTagStyle   lipgloss.Style
	otherTagStyle      lipgloss.Style
	progressFillStyle  lipgloss.Style
	progressBgStyle    lipgloss.Style
	progressPulse      lipgloss.Style
}

func newStyles(dark bool) *styles {
	s := &styles{}
	lightDark := lipgloss.LightDark(dark)
	colorPrimary := lightDark(lipgloss.Color("#6D28D9"), lipgloss.Color("#7C3AED"))  // violet
	colorSelected := lightDark(lipgloss.Color("#D97706"), lipgloss.Color("#FBBF24")) // amber
	colorExcluded := lightDark(lipgloss.Color("#059669"), lipgloss.Color("#34D399")) // emerald
	colorDim := lightDark(lipgloss.Color("#9CA3AF"), lipgloss.Color("#6B7280"))
	s.colorCursorBg = lightDark(lipgloss.Color("#DCDCDC"), lipgloss.Color("#3A3A3A"))
	colorBorder := lightDark(lipgloss.Color("#D0D0D0"), lipgloss.Color("#383838"))
	colorHeaderBg := colorPrimary
	colorHeaderFg := lipgloss.Color("#FFFFFF")
	colorBody := lightDark(lipgloss.Color("#1F2937"), lipgloss.Color("#E5E7EB"))
	colorHelpKey := lightDark(lipgloss.Color("#D4D4D4"), lipgloss.Color("#404040"))
	s.dimStyle = lipgloss.NewStyle().Foreground(colorDim)
	s.selectedStyle = lipgloss.NewStyle().Foreground(colorSelected)
	s.excludedStyle = lipgloss.NewStyle().Foreground(colorExcluded)
	s.plainStyle = lipgloss.NewStyle()
	s.statusBarStyle = lipgloss.NewStyle().Foreground(colorBody)
	s.headerBarStyle = lipgloss.NewStyle().
		Background(colorHeaderBg).
		Foreground(colorHeaderFg).
		Bold(true).
		Padding(0, 1)
	s.activeTabStyle = lipgloss.NewStyle().
		Background(colorHeaderFg).
		Foreground(colorPrimary).
		Bold(true).
		Padding(0, 1)
	s.inactiveTabStyle = lipgloss.NewStyle().
		Foreground(lightDark(lipgloss.Color("#C4B5FD"), lipgloss.Color("#A78BFA"))).
		Padding(0, 1)
	s.contentBorderStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorBorder)
	s.cursorAccentStyle = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	s.helpKeyStyle = lipgloss.NewStyle().Background(colorHelpKey).Foreground(colorHeaderFg).Bold(true).Padding(0, 1)
	s.helpDescStyle = lipgloss.NewStyle().Foreground(colorDim)
	s.sectionHeaderStyle = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	s.nepentheTagStyle = lipgloss.NewStyle().
		Background(colorExcluded).
		Foreground(lightDark(lipgloss.Color("#FFFFFF"), lipgloss.Color("#000000"))).
		Bold(true).
		Padding(0, 1)
	s.otherTagStyle = lipgloss.NewStyle().
		Background(colorPrimary).
		Foreground(lipgloss.Color("#FFFFFF")).
		Bold(true).
		Padding(0, 1)
	s.progressFillStyle = lipgloss.NewStyle().Foreground(colorPrimary)
	s.progressBgStyle = lipgloss.NewStyle().Foreground(colorDim)
	s.progressPulse = lipgloss.NewStyle().Foreground(colorPrimary)

	return s
}

func (theme *styles) padRow(content string, width int, isCursor bool) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(content) > width {
		content = theme.plainStyle.MaxWidth(width).Render(content)
	}
	if isCursor {
		if pad := width - lipgloss.Width(content); pad > 0 {
			content += theme.plainStyle.Background(theme.colorCursorBg).Render(strings.Repeat(" ", pad))
		}
	}
	return content
}

// renderProgressBar renders a determinate progress bar: ████████░░░░
func (theme *styles) renderProgressBar(width, current, total int) string {
	if width <= 0 {
		return ""
	}
	if total <= 0 || current <= 0 {
		return theme.progressBgStyle.Render(strings.Repeat("░", width))
	}
	filled := int(float64(width) * float64(min(current, total)) / float64(total))
	empty := width - filled
	return theme.progressFillStyle.Render(strings.Repeat("█", filled)) +
		theme.progressBgStyle.Render(strings.Repeat("░", empty))
}

// renderIndeterminateBar renders a pulsing bar that bounces back and forth.
func (theme *styles) renderIndeterminateBar(width, tick int) string {
	if width <= 0 {
		return ""
	}
	pulseWidth := min(4, width)
	// Bounce: tick moves from 0..range, then back
	span := width - pulseWidth
	if span <= 0 {
		return theme.progressPulse.Render(strings.Repeat("━", width))
	}
	pos := max(tick, 0) % (span * 2)
	if pos >= span {
		pos = span*2 - pos
	}

	var b strings.Builder
	b.WriteString(theme.progressBgStyle.Render(strings.Repeat("─", pos)))
	b.WriteString(theme.progressPulse.Render(strings.Repeat("━", pulseWidth)))
	b.WriteString(theme.progressBgStyle.Render(strings.Repeat("─", span-pos)))
	return b.String()
}

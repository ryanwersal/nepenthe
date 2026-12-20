package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/ryanwersal/nepenthe/internal/format"
)

type listRow struct {
	theme  *styles
	width  int
	cursor bool
}

// The model already reserves space for the header, status, border and help.
func (theme *styles) renderList(count, cursor, width, height int, empty string, render func(int, listRow) string) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	if count == 0 {
		return theme.dimStyle.MaxWidth(width).Render(empty)
	}

	cursor = min(max(cursor, 0), count-1)
	start := max(0, cursor+1-height)
	end := min(count, start+height)
	var b strings.Builder
	for i := start; i < end; i++ {
		if i > start {
			b.WriteByte('\n')
		}
		row := listRow{theme: theme, width: width, cursor: i == cursor}
		b.WriteString(theme.padRow(render(i, row), width, row.cursor))
	}
	return b.String()
}

func (r listRow) render(style lipgloss.Style, text string) string {
	if r.cursor {
		style = style.Background(r.theme.colorCursorBg)
	}
	return style.Render(text)
}

func (r listRow) marker() string {
	if r.cursor {
		return " " + r.render(r.theme.cursorAccentStyle, "▎") + " "
	}
	return "   "
}

// Keep the end of the path visible. Measure the discarded prefix in cells
// before applying any styling. A double-width character can straddle the cut.
func pathTail(path string, width int) string {
	if width <= 0 {
		return ""
	}
	path = format.TerminalText(path)
	overflow := lipgloss.Width(path) - width
	if overflow <= 0 {
		return path
	}
	cut := overflow + 1
	prefix := lipgloss.NewStyle().MaxWidth(cut).Render(path)
	if lipgloss.Width(prefix) < cut {
		prefix = lipgloss.NewStyle().MaxWidth(cut + 1).Render(path)
	}
	return "…" + strings.TrimPrefix(path, prefix)
}

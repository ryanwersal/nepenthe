package tui

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/ryanwersal/nepenthe/internal/format"
	"github.com/ryanwersal/nepenthe/internal/scanner"
)

func (theme *styles) renderScanView(results []scanner.ScanResult, selected map[int]bool, cursor int, width, height int) string {
	return theme.renderList(len(results), cursor, width, height, "  No results yet...", func(i int, row listRow) string {
		return theme.renderResult(row, row.marker(), results[i], selected[i])
	})
}

func (theme *styles) renderTreeView(flatRows []FlatRow, results []scanner.ScanResult, selected map[int]bool, cursor int, width, height int) string {
	return theme.renderList(len(flatRows), cursor, width, height, "  No results...", func(i int, row listRow) string {
		flat := flatRows[i]
		node := flat.Node
		if node == nil || (flat.IsLeaf && (node.ResultIdx < 0 || node.ResultIdx >= len(results))) {
			return row.render(theme.dimStyle, "  Unavailable")
		}

		prefix := row.marker()
		if lipgloss.Width(flat.Prefix)+6 < width {
			prefix += row.render(theme.dimStyle, flat.Prefix)
		}
		if flat.IsLeaf {
			return theme.renderResult(row, prefix, results[node.ResultIdx], selected[node.ResultIdx])
		}

		if node.Expanded {
			prefix += row.render(theme.cursorAccentStyle, "▾ ")
		} else {
			prefix += row.render(theme.dimStyle, "▸ ")
		}

		rollup := fmt.Sprintf(" (%d items)", node.leaves)
		if node.SizeBytes > 0 {
			rollup = fmt.Sprintf(" (%s, %d items)", format.Bytes(node.SizeBytes), node.leaves)
		}
		return theme.renderLabel(row, prefix, node.Label, rollup)
	})
}

func (theme *styles) renderResult(row listRow, prefix string, result scanner.ScanResult, selected bool) string {
	switch {
	case result.IsExcluded && selected:
		prefix += row.render(theme.excludedStyle, "✓") + row.render(theme.selectedStyle, "●")
	case result.IsExcluded:
		prefix += row.render(theme.excludedStyle, "✓ ")
	case selected:
		prefix += row.render(theme.selectedStyle, "● ")
	default:
		prefix += row.render(theme.dimStyle, "○ ")
	}

	var suffix string
	if result.SizeBytes > 0 {
		suffix = " (" + format.Bytes(result.SizeBytes)
		if result.FileCount > 0 {
			suffix += ", " + format.Count(result.FileCount) + " files"
		}
		suffix += ")"
	}

	const ecosystemWidth = 24
	if row.width-lipgloss.Width(prefix)-lipgloss.Width(suffix) >= ecosystemWidth+1+minLabelWidth {
		eco := theme.plainStyle.MaxWidth(ecosystemWidth).Render(format.TerminalText(result.Ecosystem))
		prefix += row.render(theme.dimStyle.Width(ecosystemWidth), eco) + " "
	}
	return theme.renderLabel(row, prefix, result.Path, suffix)
}

const minLabelWidth = 16

func (theme *styles) renderLabel(row listRow, prefix, label, suffix string) string {
	space := row.width - lipgloss.Width(prefix)
	if space-lipgloss.Width(suffix) < minLabelWidth {
		suffix = ""
	}
	text := pathTail(label, space-lipgloss.Width(suffix))
	return prefix + row.render(theme.plainStyle, text) + row.render(theme.dimStyle, suffix)
}

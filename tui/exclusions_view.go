package tui

import (
	"charm.land/lipgloss/v2"
	"github.com/ryanwersal/nepenthe/internal/state"
)

type SystemExclusion struct {
	Path   string
	Source string // "nepenthe" or "other"
}

func categorizeExclusions(allPaths []string, st *state.State) []SystemExclusion {
	var result []SystemExclusion
	for _, p := range allPaths {
		source := "other"
		if st != nil && state.IsTracked(st, p) {
			source = "nepenthe"
		}
		result = append(result, SystemExclusion{Path: p, Source: source})
	}
	return result
}

func (theme *styles) renderExclusionsView(exclusions []SystemExclusion, cursor int, width, height int) string {
	return theme.renderList(len(exclusions), cursor, width, height, "  No exclusions found...", func(i int, row listRow) string {
		e := exclusions[i]
		source := theme.otherTagStyle.Render("other")
		if e.Source == "nepenthe" {
			source = theme.nepentheTagStyle.Render("nepenthe")
		}
		prefix := row.marker()
		if lipgloss.Width(prefix)+lipgloss.Width(source)+1 < width {
			prefix += source + " "
		}
		return prefix + row.render(theme.plainStyle, pathTail(e.Path, width-lipgloss.Width(prefix)))
	})
}

package tui

import (
	"strings"

	"github.com/ryanwersal/nepenthe/internal/config"
	"github.com/ryanwersal/nepenthe/internal/format"
	"github.com/ryanwersal/nepenthe/internal/scanner"
)

type settingsItemKind int

const (
	settingsHeader settingsItemKind = iota
	settingsToggle
	settingsPath
	settingsAddButton
	settingsValue
)

type settingsEditField int

const (
	editNone settingsEditField = iota
	editRoot
	editCustomPath
	editCustomEcosystem
)

type settingsItem struct {
	Kind      settingsItemKind
	Label     string
	Value     string // category name, path, or formatted value
	Enabled   bool   // for toggle items
	Deletable bool   // for path items
	EditField settingsEditField
}

func buildSettingsItems(cfg config.Config) []settingsItem {
	var items []settingsItem

	// Categories section
	items = append(items, settingsItem{Kind: settingsHeader, Label: "Categories"})
	for _, cat := range scanner.AllCategories {
		if cat == scanner.CategoryCustom {
			continue
		}
		enabled := config.CategoryEnabled(cfg, string(cat))
		items = append(items, settingsItem{
			Kind:    settingsToggle,
			Label:   scanner.CategoryLabel[cat],
			Value:   string(cat),
			Enabled: enabled,
		})
	}

	// Scan Roots section
	items = append(items, settingsItem{Kind: settingsHeader, Label: "Scan Roots"})
	for _, root := range cfg.Roots {
		items = append(items, settingsItem{
			Kind:      settingsPath,
			Label:     root,
			Value:     root,
			Deletable: len(cfg.Roots) > 1,
		})
	}
	items = append(items, settingsItem{
		Kind:      settingsAddButton,
		Label:     "+ add root",
		EditField: editRoot,
	})

	// Custom Paths section
	items = append(items, settingsItem{Kind: settingsHeader, Label: "Custom Paths"})
	if len(cfg.CustomFixedPaths) == 0 {
		items = append(items, settingsItem{Kind: settingsHeader, Label: "(none)"})
	} else {
		for _, cf := range cfg.CustomFixedPaths {
			label := cf.Path
			if cf.Ecosystem != "" {
				label += " (" + cf.Ecosystem + ")"
			}
			items = append(items, settingsItem{
				Kind:      settingsPath,
				Label:     label,
				Value:     cf.Path,
				Deletable: true,
			})
		}
	}
	items = append(items, settingsItem{
		Kind:      settingsAddButton,
		Label:     "+ add custom path",
		EditField: editCustomPath,
	})

	return items
}

// firstSelectableIndex returns the index of the first non-header item.
func firstSelectableIndex(items []settingsItem) int {
	for i, item := range items {
		if item.Kind != settingsHeader {
			return i
		}
	}
	return 0
}

func (theme *styles) renderSettingsView(items []settingsItem, cursor int, width, height int) string {
	return theme.renderList(len(items), cursor, width, height, "  No settings...", func(i int, row listRow) string {
		item := items[i]
		label := format.TerminalText(item.Label)
		if item.Kind == settingsHeader {
			return "  " + theme.sectionHeaderStyle.Render(label)
		}

		prefix := row.marker() + "  "
		switch item.Kind {
		case settingsToggle:
			if item.Enabled {
				prefix += row.render(theme.excludedStyle, "◉ ")
			} else {
				prefix += row.render(theme.dimStyle, "○ ")
			}
			label = format.TerminalText(item.Value) + " — " + label
		case settingsPath:
			label = pathTail(item.Label, width-len("     "))
		case settingsAddButton:
			return prefix + row.render(theme.cursorAccentStyle, "+") + row.render(theme.dimStyle, " "+strings.TrimPrefix(label, "+ "))
		case settingsValue:
			label += ": " + format.TerminalText(item.Value)
		}
		return prefix + row.render(theme.plainStyle, label)
	})
}

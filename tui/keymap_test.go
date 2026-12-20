package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
)

func TestViewHelp(t *testing.T) {
	h := help.New()
	for _, tt := range []struct {
		name string
		keys help.KeyMap
		want []string
	}{
		{"editor", settingsEditKeyMap{}, []string{"enter", "confirm", "esc", "cancel"}},
		{"settings", settingsKeyMap{keys}, []string{"edit", "delete", "s/esc", "scan"}},
		{"exclusions", exclusionsKeyMap{keys}, []string{"scan", "settings"}},
		{"scan", scanKeyMap{keys}, []string{"apply", "remove", "group", "exclusions", "settings"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, full := range []bool{false, true} {
				h.ShowAll = full
				got := h.View(tt.keys)
				for _, want := range tt.want {
					if !strings.Contains(got, want) {
						t.Errorf("missing %q in help %q", want, got)
					}
				}
			}
		})
	}
}

func TestViewBindingsAreUnambiguous(t *testing.T) {
	for _, view := range []help.KeyMap{scanKeyMap{keys}, exclusionsKeyMap{keys}, settingsKeyMap{keys}, settingsEditKeyMap{}} {
		actions := map[string]key.Help{}
		for _, group := range view.FullHelp() {
			for _, binding := range group {
				if !binding.Enabled() {
					t.Errorf("%T: binding %+v is disabled", view, binding.Help())
				}
				for _, k := range binding.Keys() {
					if prev, ok := actions[k]; ok {
						t.Errorf("%T: %q bound to both %s and %s", view, k, prev.Desc, binding.Help().Desc)
					}
					actions[k] = binding.Help()
				}
			}
		}
	}
}

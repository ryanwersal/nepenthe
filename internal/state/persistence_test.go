package state

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestStateRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s, err := Load()
	if err != nil || s.Version != 1 || len(s.Exclusions) != 0 {
		t.Fatalf("initial state: %+v, %v", s, err)
	}
	AddExclusion(&s, "/cache", "custom", "fixed", "")
	AddExclusion(&s, "/project/node_modules", "dependencies", "sticky", "Node.js")
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || got.Version != s.Version || !slices.Equal(got.Exclusions, s.Exclusions) {
		t.Fatalf("reloaded state: %+v, %v", got, err)
	}
	got.Exclusions = nil
	if err := Save(got); err != nil {
		t.Fatal(err)
	}
	if cleared, err := Load(); err != nil || len(cleared.Exclusions) != 0 {
		t.Fatalf("cleared state: %+v, %v", cleared, err)
	}
}

func TestInvalidStateIsNotLoaded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := Save(State{Version: 1}); err != nil {
		t.Fatal(err)
	}
	path, err := statePath()
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		`{`, `null`, `{}`, `{"version":2}`, `{"version":1,"exclusions":[{"path":"relative"}]}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load()
		if err == nil || !strings.Contains(err.Error(), path) || len(s.Exclusions) != 0 {
			t.Errorf("loading %s: %+v, %v", data, s, err)
		}
	}
}

func TestInvalidSavePreservesState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	original := State{Version: 1}
	AddExclusion(&original, "/cache", "dev-caches", "sticky", "Xcode")
	if err := Save(original); err != nil {
		t.Fatal(err)
	}

	for name, change := range map[string]func(*State){
		"version":   func(s *State) { s.Version = 2 },
		"relative":  func(s *State) { s.Exclusions[0].Path = "relative" },
		"nul":       func(s *State) { s.Exclusions[0].Path = "/a\x00b" },
		"type":      func(s *State) { s.Exclusions[0].Type = "typo" },
		"category":  func(s *State) { s.Exclusions[0].Category = "" },
		"timestamp": func(s *State) { s.Exclusions[0].ExcludedAt = "yesterday" },
		"duplicate": func(s *State) { s.Exclusions = append(s.Exclusions, s.Exclusions[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			s := State{Version: 1, Exclusions: slices.Clone(original.Exclusions)}
			change(&s)
			if err := Save(s); err == nil {
				t.Error("invalid save succeeded")
			}
			got, err := Load()
			if err != nil || !slices.Equal(got.Exclusions, original.Exclusions) {
				t.Fatalf("lost original state: %+v, %v", got, err)
			}
		})
	}
}

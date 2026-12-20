package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ryanwersal/nepenthe/internal/config/files"
)

const currentVersion = 1

type State struct {
	Version    int                `json:"version"`
	Exclusions []TrackedExclusion `json:"exclusions"`
}

type TrackedExclusion struct {
	Path       string `json:"path"`
	Category   string `json:"category"`
	Type       string `json:"type"` // "sticky" or "fixed"
	ExcludedAt string `json:"excludedAt"`
	Ecosystem  string `json:"ecosystem"`
}

func statePath() (string, error) {
	return files.Path("state.json")
}

// Lock reserves a state update without waiting. Hold it from before Load
// through the corresponding exclusion changes and Save.
func Lock() (unlock func(), err error) {
	path, err := statePath()
	if err != nil {
		return nil, err
	}
	return files.Lock(path, true)
}

func Load() (State, error) {
	path, err := statePath()
	if err != nil {
		return State{}, err
	}
	data, err := files.Read(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return State{Version: currentVersion}, nil
		}
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}, fmt.Errorf("decoding %s: %w", path, err)
	}
	if err := s.validate(); err != nil {
		return State{}, fmt.Errorf("invalid %s: %w", path, err)
	}
	return s, nil
}

func (s State) validate() error {
	if s.Version != currentVersion {
		return fmt.Errorf("unsupported state version %d", s.Version)
	}
	seen := make(map[string]bool, len(s.Exclusions))
	for i, e := range s.Exclusions {
		if !filepath.IsAbs(e.Path) || strings.ContainsRune(e.Path, 0) || !utf8.ValidString(e.Path) {
			return fmt.Errorf("exclusions[%d] has invalid path %q", i, e.Path)
		}
		path := filepath.Clean(e.Path)
		if seen[path] {
			return fmt.Errorf("duplicate exclusion %q", e.Path)
		}
		seen[path] = true
		if e.Type != "sticky" && e.Type != "fixed" {
			return fmt.Errorf("exclusions[%d] has invalid type %q", i, e.Type)
		}
		if strings.TrimSpace(e.Category) == "" {
			return fmt.Errorf("exclusions[%d] has no category", i)
		}
		if _, err := time.Parse(time.RFC3339, e.ExcludedAt); err != nil {
			return fmt.Errorf("exclusions[%d] has invalid excludedAt: %w", i, err)
		}
	}
	return nil
}

func Save(s State) error {
	path, err := statePath()
	if err != nil {
		return err
	}
	if err := s.validate(); err != nil {
		return fmt.Errorf("invalid %s: %w", path, err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding %s: %w", path, err)
	}
	return files.WriteAtomic(path, data)
}

func AddExclusion(s *State, path string, category string, typ string, ecosystem string) {
	if IsTracked(s, path) {
		return
	}
	s.Exclusions = append(s.Exclusions, TrackedExclusion{
		Path:       path,
		Category:   category,
		Type:       typ,
		ExcludedAt: time.Now().UTC().Format(time.RFC3339),
		Ecosystem:  ecosystem,
	})
}

func RemoveExclusion(s *State, path string) {
	s.Exclusions = slices.DeleteFunc(s.Exclusions, func(e TrackedExclusion) bool {
		return e.Path == path
	})
}

func IsTracked(s *State, path string) bool {
	return slices.ContainsFunc(s.Exclusions, func(e TrackedExclusion) bool {
		return e.Path == path
	})
}

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/BurntSushi/toml"

	"github.com/ryanwersal/nepenthe/internal/config/files"
	"github.com/ryanwersal/nepenthe/internal/scanner"
)

type Config struct {
	Roots             []string          `toml:"roots"`
	EnabledCategories []string          `toml:"enabledCategories"`
	CustomFixedPaths  []CustomFixedPath `toml:"customFixedPaths"`
	Consent           Consent           `toml:"consent"`
}

type CustomFixedPath struct {
	Path        string `toml:"path"`
	Ecosystem   string `toml:"ecosystem"`
	Description string `toml:"description"`
}

type Consent struct {
	Categories map[string]bool `toml:"categories"`
}

func ConfigPath() (string, error) {
	return files.Path("config.toml")
}

func DefaultConfig() (Config, error) {
	home, err := files.HomeDir()
	if err != nil {
		return Config{}, err
	}
	return Config{
		Roots:             []string{home},
		EnabledCategories: []string{"dependencies", "dev-caches", "containers"},
	}, nil
}

func Load() (Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return Config{}, err
	}
	return load(path)
}

func load(path string) (Config, error) {
	cfg, err := DefaultConfig()
	if err != nil {
		return Config{}, err
	}
	data, err := files.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return Config{}, err
	}

	// Decode over defaults so an explicit enabledCategories = [] stays empty.
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("decoding %s: %w", path, err)
	}
	if err := cfg.normalize(); err != nil {
		return Config{}, fmt.Errorf("invalid %s: %w", path, err)
	}
	return cfg, nil
}

func normalizePath(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := files.HomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) || !utf8.ValidString(path) {
		return "", fmt.Errorf("expected an absolute or home-relative path, got %q", path)
	}
	return filepath.Clean(path), nil
}

func (cfg *Config) normalize() error {
	if len(cfg.Roots) == 0 {
		return errors.New("at least one scan root is required")
	}
	for i, root := range cfg.Roots {
		path, err := normalizePath(root)
		if err != nil {
			return fmt.Errorf("roots[%d]: %w", i, err)
		}
		cfg.Roots[i] = path
	}
	for i, custom := range cfg.CustomFixedPaths {
		path, err := normalizePath(custom.Path)
		if err != nil {
			return fmt.Errorf("customFixedPaths[%d]: %w", i, err)
		}
		if path == "/" {
			return errors.New("cannot exclude the filesystem root")
		}
		cfg.CustomFixedPaths[i].Path = path
	}
	for _, category := range cfg.EnabledCategories {
		if !slices.Contains(scanner.AllCategories, scanner.Category(category)) {
			return fmt.Errorf("unknown category %q", category)
		}
	}
	for category := range cfg.Consent.Categories {
		if !slices.Contains(scanner.AllCategories, scanner.Category(category)) {
			return fmt.Errorf("unknown consent category %q", category)
		}
	}
	return nil
}

func update(change func(*Config) bool) (Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return Config{}, err
	}
	unlock, err := files.Lock(path, false)
	if err != nil {
		return Config{}, err
	}
	defer unlock()

	cfg, err := load(path)
	if err != nil {
		return Config{}, err
	}
	if !change(&cfg) {
		return cfg, nil
	}
	if err := cfg.normalize(); err != nil {
		return Config{}, err
	}
	data, err := toml.Marshal(cfg)
	if err != nil {
		return Config{}, fmt.Errorf("encoding %s: %w", path, err)
	}
	if err := files.WriteAtomic(path, data); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func SaveConsent(category string, value bool) error {
	_, err := update(func(cfg *Config) bool {
		if old, ok := cfg.Consent.Categories[category]; ok && old == value {
			return false
		}
		if cfg.Consent.Categories == nil {
			cfg.Consent.Categories = make(map[string]bool)
		}
		cfg.Consent.Categories[category] = value
		return true
	})
	return err
}

func CategoryEnabled(cfg Config, category string) bool {
	return slices.Contains(cfg.EnabledCategories, category)
}

func ToggleCategory(category string) (Config, error) {
	return update(func(cfg *Config) bool {
		if CategoryEnabled(*cfg, category) {
			cfg.EnabledCategories = slices.DeleteFunc(cfg.EnabledCategories, func(c string) bool { return c == category })
		} else {
			cfg.EnabledCategories = append(cfg.EnabledCategories, category)
		}
		return true
	})
}

func AddRoot(root string) (Config, error) {
	path, err := normalizePath(root)
	if err != nil {
		return Config{}, err
	}
	return update(func(cfg *Config) bool {
		if slices.Contains(cfg.Roots, path) {
			return false
		}
		cfg.Roots = append(cfg.Roots, path)
		return true
	})
}

func RemoveRoot(root string) (Config, error) {
	path, err := normalizePath(root)
	if err != nil {
		return Config{}, err
	}
	return update(func(cfg *Config) bool {
		n := len(cfg.Roots)
		cfg.Roots = slices.DeleteFunc(cfg.Roots, func(r string) bool { return r == path })
		return len(cfg.Roots) != n
	})
}

func AddCustomFixedPath(path, ecosystem string) (Config, error) {
	path, err := normalizePath(path)
	if err != nil {
		return Config{}, err
	}
	return update(func(cfg *Config) bool {
		if slices.ContainsFunc(cfg.CustomFixedPaths, func(p CustomFixedPath) bool { return p.Path == path }) {
			return false
		}
		cfg.CustomFixedPaths = append(cfg.CustomFixedPaths, CustomFixedPath{Path: path, Ecosystem: ecosystem})
		return true
	})
}

func RemoveCustomFixedPath(path string) (Config, error) {
	path, err := normalizePath(path)
	if err != nil {
		return Config{}, err
	}
	return update(func(cfg *Config) bool {
		n := len(cfg.CustomFixedPaths)
		cfg.CustomFixedPaths = slices.DeleteFunc(cfg.CustomFixedPaths, func(p CustomFixedPath) bool { return p.Path == path })
		return len(cfg.CustomFixedPaths) != n
	})
}

func (cfg Config) ScanOptions() scanner.Options {
	opts := scanner.Options{Roots: cfg.Roots}
	for _, cat := range cfg.EnabledCategories {
		opts.Categories = append(opts.Categories, scanner.Category(cat))
	}
	for _, custom := range cfg.CustomFixedPaths {
		opts.CustomPaths = append(opts.CustomPaths, scanner.FixedPath{Path: custom.Path, Ecosystem: custom.Ecosystem})
	}
	return opts
}

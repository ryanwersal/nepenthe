package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func writeConfig(t *testing.T, data string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	path, err := ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDisableLastCategoryAndSaveConsent(t *testing.T) {
	path := writeConfig(t, `enabledCategories = ["containers"]
[[customFixedPaths]]
path = "~/cache"
description = "local build files"
[schedule]
intervalSeconds = 86400
`)
	if _, err := ToggleCategory("containers"); err != nil {
		t.Fatal(err)
	}
	if err := SaveConsent("containers", false); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "schedule") {
		t.Errorf("expected current config schema, got %s, %v", data, err)
	}
	if len(cfg.EnabledCategories) != 0 {
		t.Errorf("disabled categories were re-enabled: %v", cfg.EnabledCategories)
	}
	if answer, ok := cfg.Consent.Categories["containers"]; !ok || answer {
		t.Errorf("missing saved refusal: %v", cfg.Consent)
	}
	home := os.Getenv("HOME")
	if !slices.Equal(cfg.Roots, []string{home}) {
		t.Errorf("missing default root: %v", cfg.Roots)
	}
	want := CustomFixedPath{Path: filepath.Join(home, "cache"), Description: "local build files"}
	if !slices.Equal(cfg.CustomFixedPaths, []CustomFixedPath{want}) {
		t.Errorf("custom paths = %v", cfg.CustomFixedPaths)
	}
}

func TestPathUpdates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := AddRoot("~/src/"); err != nil {
		t.Fatal(err)
	}
	cfg, err := AddRoot(filepath.Join(home, "src"))
	if err != nil || !slices.Equal(cfg.Roots, []string{home, filepath.Join(home, "src")}) {
		t.Fatalf("adding equivalent roots: %v, %v", cfg.Roots, err)
	}
	if _, err := RemoveRoot("~"); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveRoot("~/src"); err == nil {
		t.Fatal("removed the last root")
	}
	if _, err := AddCustomFixedPath("~/cache", "Node.js"); err != nil {
		t.Fatal(err)
	}
	cfg, err = AddCustomFixedPath(filepath.Join(home, "cache"), "other")
	if err != nil || len(cfg.CustomFixedPaths) != 1 || cfg.CustomFixedPaths[0].Ecosystem != "Node.js" {
		t.Fatalf("adding equivalent custom paths: %v, %v", cfg.CustomFixedPaths, err)
	}
	if _, err := RemoveCustomFixedPath("~/cache/"); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load()
	if err != nil || len(cfg.CustomFixedPaths) != 0 || !slices.Equal(cfg.Roots, []string{filepath.Join(home, "src")}) {
		t.Fatalf("after removals: %+v, %v", cfg, err)
	}
}

func TestInvalidConfigIsNotOverwritten(t *testing.T) {
	for _, data := range []string{
		`roots = [`, `roots = []`, `roots = ["relative"]`, `roots = ["/a\u0000b"]`,
		`enabledCategories = ["typo"]`, `consent.categories.typo = true`,
		`customFixedPaths = [{path = ""}]`, `customFixedPaths = [{path = "/"}]`,
	} {
		t.Run(data, func(t *testing.T) {
			path := writeConfig(t, data)
			if err := SaveConsent("containers", true); err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("wanted error identifying %s, got %v", path, err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != data {
				t.Fatalf("config changed: %q, %v", got, err)
			}
		})
	}
}

func TestConcurrentUpdatesPreserveEveryRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const n = 8
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if _, err := AddRoot(fmt.Sprintf("~/project-%d", i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	cfg, err := Load()
	if err != nil || len(cfg.Roots) != n+1 {
		t.Fatalf("expected %d roots, got %v, %v", n+1, cfg.Roots, err)
	}
}

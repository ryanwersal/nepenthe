package scanner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func makeDir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func makeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func makeLink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func fakeTMUtil(t *testing.T) func(...string) {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const script = `#!/bin/sh
[ "$#" -eq 2 ] && [ "$1" = isexcluded ] || exit 2
printf '%s\n' "$2" >> "$CALLS"
case "$2" in
    */unknown/*) exit 1 ;;
    */excluded/*) printf '[Excluded] %s\n' "$2" ;;
    *) printf '[Included] %s\n' "$2" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "tmutil"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("CALLS", log)
	return func(want ...string) {
		t.Helper()
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for line := range strings.Lines(string(data)) {
			got = append(got, strings.TrimSuffix(line, "\n"))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("isexcluded paths = %q, want %q", got, want)
		}
	}
}

func TestScanSentinelRulesDeduplicatesBeforeCheckingStatus(t *testing.T) {
	checkCalls := fakeTMUtil(t)
	root := t.TempDir()
	project := makeDir(t, filepath.Join(root, "excluded", "my project"))
	makeFile(t, filepath.Join(project, "Gemfile"))
	makeFile(t, filepath.Join(project, "go.mod"))
	vendor := makeDir(t, filepath.Join(project, "vendor"))
	makeFile(t, filepath.Join(root, "pyproject.toml"))
	makeFile(t, filepath.Join(root, "requirements.txt"))
	venv := makeDir(t, filepath.Join(root, ".venv"))
	makeFile(t, filepath.Join(venv, "package.json"))
	makeDir(t, filepath.Join(venv, "node_modules"))

	var found []ScanResult
	got, err := Scan(t.Context(), Options{
		Roots:      []string{root, project, root + "/.", project + "/"},
		Categories: []Category{CategoryDependencies},
		OnFound: func(r ScanResult) {
			found = append(found, r)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []ScanResult{
		{Path: venv, Ecosystem: "Python", Category: CategoryDependencies, Type: "sticky"},
		{Path: vendor, Ecosystem: "Ruby (Bundler)", Category: CategoryDependencies, Type: "sticky", IsExcluded: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("results = %+v, want %+v", got, want)
	}
	if len(found) != len(want) || !slices.Contains(found, want[0]) || !slices.Contains(found, want[1]) {
		t.Errorf("callbacks = %+v, want %+v in either order", found, want)
	}
	checkCalls(vendor, venv)
}

func TestScanSentinelRulesRequiresRealSiblingsAndKnownStatus(t *testing.T) {
	checkCalls := fakeTMUtil(t)
	root, other := t.TempDir(), t.TempDir()
	manifest := filepath.Join(other, "package.json")
	makeFile(t, manifest)
	makeDir(t, filepath.Join(other, "node_modules"))
	link := filepath.Join(root, "alias")
	makeLink(t, other, link)
	makeLink(t, other, filepath.Join(root, "node_modules"))
	makeFile(t, filepath.Join(root, "package.json"))

	for _, name := range []string{"unknown", "linked manifest", "missing manifest", ".git", ".jj"} {
		dir := makeDir(t, filepath.Join(root, name))
		makeDir(t, filepath.Join(dir, "node_modules"))
		switch name {
		case "linked manifest":
			makeLink(t, manifest, filepath.Join(dir, "package.json"))
		case "missing manifest":
		default:
			makeFile(t, filepath.Join(dir, "package.json"))
		}
	}
	got, err := Scan(t.Context(), Options{
		Roots:      []string{root, link + "/", "", filepath.Join(root, "missing")},
		Categories: []Category{CategoryDependencies},
		OnFound:    func(r ScanResult) { t.Errorf("unexpected callback for %+v", r) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("unexpected results: %+v", got)
	}
	checkCalls(filepath.Join(root, "unknown", "node_modules"))
}

func TestScanFixedPaths(t *testing.T) {
	checkCalls := fakeTMUtil(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	docker := makeDir(t, filepath.Join(home, ".docker"))
	project := makeDir(t, filepath.Join(home, "excluded"))
	makeFile(t, filepath.Join(project, "package.json"))
	custom := makeDir(t, filepath.Join(project, "node_modules"))
	unknown := makeDir(t, filepath.Join(home, "unknown", "cache"))
	link := filepath.Join(home, "link")
	makeLink(t, custom, link)
	file := filepath.Join(home, "file")
	makeFile(t, file)
	got, err := Scan(t.Context(), Options{
		Roots:      []string{project},
		Categories: []Category{CategoryCustom, CategoryDependencies, CategoryContainers},
		CustomPaths: []FixedPath{
			{Path: docker + "/."},
			{Path: custom, Ecosystem: "Local"},
			{Path: custom + "/"},
			{Path: unknown},
			{Path: link + "/"},
			{Path: file},
			{Path: ""},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []ScanResult{
		{Path: docker, Ecosystem: "Docker", Category: CategoryContainers, Type: "sticky"},
		{Path: custom, Ecosystem: "Local", Category: CategoryCustom, Type: "sticky", IsExcluded: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("results = %+v, want %+v", got, want)
	}
	checkCalls(docker, custom, unknown)
}

func TestScanCancellation(t *testing.T) {
	fakeTMUtil(t)
	root := t.TempDir()
	makeFile(t, filepath.Join(root, "package.json"))
	makeDir(t, filepath.Join(root, "node_modules"))
	makeDir(t, filepath.Join(root, ".parcel-cache"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var found []ScanResult
	opts := Options{
		Roots:      []string{root},
		Categories: []Category{CategoryDependencies},
		OnFound: func(r ScanResult) {
			found = append(found, r)
			cancel()
		},
	}
	if got, err := Scan(ctx, opts); !errors.Is(err, context.Canceled) || len(found) != 1 || !slices.Equal(got, found) {
		t.Fatalf("results = %+v, callbacks = %+v, want one completed match", got, found)
	}
	if got, err := Scan(ctx, opts); !errors.Is(err, context.Canceled) || len(got) != 0 || len(found) != 1 {
		t.Errorf("canceled scan produced results: %+v, callbacks: %+v", got, found)
	}
}

func TestScanStopsAtDependencyDirectories(t *testing.T) {
	checkCalls := fakeTMUtil(t)
	root := t.TempDir()
	makeFile(t, filepath.Join(root, "package.json"))
	makeFile(t, filepath.Join(root, "build.gradle"))
	makeFile(t, filepath.Join(root, "setup.py"))
	nested := makeDir(t, filepath.Join(t.TempDir(), "node_modules", "pkg"))
	makeFile(t, filepath.Join(nested, "package.json"))
	makeDir(t, filepath.Join(nested, "node_modules"))
	roots := []string{nested, root}
	var want []string
	for _, name := range []string{"node_modules", "build", "dist"} {
		parent := filepath.Join(root, name)
		want = append(want, parent)
		pkg := makeDir(t, filepath.Join(parent, "pkg"))
		makeFile(t, filepath.Join(pkg, "package.json"))
		makeDir(t, filepath.Join(pkg, "node_modules"))
		roots = append(roots, pkg)
	}
	for _, name := range []string{"node_modules-backup", "build", "dist"} {
		project := makeDir(t, filepath.Join(root, "source", name))
		makeFile(t, filepath.Join(project, "package.json"))
		want = append(want, makeDir(t, filepath.Join(project, "node_modules")))
	}
	_, err := Scan(t.Context(), Options{
		Roots:      roots,
		Categories: []Category{CategoryDependencies},
	})
	if err != nil {
		t.Fatal(err)
	}
	checkCalls(want...)
}

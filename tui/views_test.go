package tui

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/ryanwersal/nepenthe/internal/config"
	"github.com/ryanwersal/nepenthe/internal/state"
)

func TestPathTail(t *testing.T) {
	for _, tt := range []struct {
		path  string
		width int
		want  string
	}{
		{"/abc", 0, ""},
		{"/abc", 1, "…"},
		{"/abc", 4, "/abc"},
		{"/abc", 3, "…bc"},
		{"/目录/文件", 6, "…/文件"},
		{"/目录/文件", 5, "…文件"},
		{"/目录/文件", 4, "…件"},
		{"/abc/e\u0301", 2, "…e\u0301"},
		{"/abc/👩‍💻", 3, "…👩‍💻"},
		{"/abc/👩‍💻", 2, "…"},
	} {
		if got := pathTail(tt.path, tt.width); got != tt.want {
			t.Errorf("pathTail(%q, %d) = %q, want %q", tt.path, tt.width, got, tt.want)
		}
	}
}

func TestViewsFitViewport(t *testing.T) {
	const unsafe = "\x1b[2J\r\n\t\x1b]52;c;abc\a\u009b\u202e\xff"
	path := "/dir/" + unsafe + "/文件"
	results := makeResults(path, path)
	results[0].Ecosystem = unsafe + strings.Repeat("项目", 30)
	results[0].SizeBytes = 1 << 40
	results[0].FileCount = 100000
	root, _ := buildEcosystemTree(results)
	for _, group := range root.Children {
		group.Expanded = true
	}
	rows := flattenTree(root)
	exclusions := []SystemExclusion{{Path: path, Source: "nepenthe"}, {Path: path, Source: "other"}}
	items := []settingsItem{
		{Kind: settingsPath, Label: path},
		{Kind: settingsToggle, Label: unsafe, Value: unsafe},
		{Kind: settingsAddButton, Label: "+"},
		{Kind: settingsValue, Label: unsafe, Value: unsafe},
		{Kind: settingsHeader, Label: unsafe},
	}
	tests := []struct {
		name   string
		count  int
		render func(width, height int) string
	}{
		{"scan", len(results), func(w, h int) string { return newStyles(true).renderScanView(results, nil, 0, w, h) }},
		{"tree", len(rows), func(w, h int) string { return newStyles(true).renderTreeView(rows, results, nil, 1, w, h) }},
		{"exclusions", len(exclusions), func(w, h int) string { return newStyles(true).renderExclusionsView(exclusions, 0, w, h) }},
		{"settings", len(items), func(w, h int) string { return newStyles(true).renderSettingsView(items, 0, w, h) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.render(0, 1) != "" || test.render(20, 0) != "" {
				t.Fatal("expected empty output without drawable space")
			}
			for _, width := range []int{1, 4, 10, 17, 30, 80, 180} {
				got := test.render(width, test.count)
				if !utf8.ValidString(got) || strings.ContainsAny(got, "\r\t\a\u009b\u202e") ||
					strings.Contains(got, "\x1b[2J") || strings.Contains(got, "\x1b]") {
					t.Errorf("unsafe output at width %d: %q", width, got)
				}
				if w, h := lipgloss.Size(got); w > width || h != test.count {
					t.Errorf("got %dx%d, want at most %d columns and %d rows: %q", w, h, width, test.count, got)
				}
				if width >= 30 && !strings.Contains(got, "文件") {
					t.Errorf("missing path suffix at width %d: %q", width, got)
				}
			}
		})
	}
	if results[0].Path != path || items[0].Label != path || exclusions[0].Path != path {
		t.Fatal("rendering changed a source path")
	}
}

func TestScanWindowAndSelection(t *testing.T) {
	results := makeResults("/one", "/two", "/three", "/four")
	results[3].IsExcluded = true
	results[3].SizeBytes, results[3].FileCount = 1<<20, 1500
	selected := map[int]bool{3: true}
	view := newStyles(true).renderScanView(results, selected, 3, 80, 2)
	lines := strings.Split(view, "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "/three") || !strings.Contains(lines[1], "/four") {
		t.Fatalf("expected last two rows, got %q", view)
	}
	for _, s := range []string{"▎", "✓", "●", "1.0 MB", "1.5K files"} {
		if !strings.Contains(lines[1], s) {
			t.Errorf("missing %q from selected exclusion %q", s, lines[1])
		}
	}
	if lipgloss.Width(lines[1]) != 80 {
		t.Errorf("cursor highlight does not span the available width: %q", lines[1])
	}
}

func TestTreeViewStaleRows(t *testing.T) {
	rows := []FlatRow{{}, {IsLeaf: true, Node: &TreeNode{ResultIdx: -1}}, {IsLeaf: true, Node: &TreeNode{ResultIdx: 3}}}
	view := newStyles(true).renderTreeView(rows, nil, nil, math.MaxInt, 32, 2)
	if lipgloss.Height(view) != 2 || strings.Count(view, "Unavailable") != 2 {
		t.Errorf("expected two unavailable rows, got %q", view)
	}
}

func TestSettingsAndExclusionsKeepOriginalPaths(t *testing.T) {
	const path = "/test\nroot"
	cfg := config.Config{
		Roots:            []string{path},
		CustomFixedPaths: []config.CustomFixedPath{{Path: path, Ecosystem: "工具"}},
	}
	var paths []settingsItem
	for _, item := range buildSettingsItems(cfg) {
		if item.Kind == settingsPath {
			paths = append(paths, item)
		}
	}
	if len(paths) != 2 || paths[0].Deletable || !paths[1].Deletable || paths[0].Value != path || paths[1].Value != path {
		t.Errorf("incorrect settings actions: %+v", paths)
	}

	st := state.State{Exclusions: []state.TrackedExclusion{{Path: path}}}
	exclusions := categorizeExclusions([]string{"/test�root", path}, &st)
	if exclusions[0].Source != "other" || exclusions[1].Source != "nepenthe" || exclusions[1].Path != path {
		t.Errorf("incorrect source attribution: %+v", exclusions)
	}
}

func TestProgressBounds(t *testing.T) {
	for _, width := range []int{-1, 0, 1, 4, 25} {
		for _, n := range []int{-1, 0, 1, 3, math.MaxInt} {
			for _, bar := range []string{newStyles(true).renderIndeterminateBar(width, n), newStyles(true).renderProgressBar(width, n, 2), newStyles(true).renderProgressBar(width, n, 0)} {
				if lipgloss.Width(bar) != max(0, width) {
					t.Errorf("width %d, progress %d: %q", width, n, bar)
				}
			}
		}
	}
	if bar := newStyles(true).renderProgressBar(8, 1, 4); strings.Count(bar, "█") != 2 || strings.Count(bar, "░") != 6 {
		t.Errorf("expected quarter progress, got %q", bar)
	}
}

package tui

import (
	"slices"
	"testing"

	"github.com/ryanwersal/nepenthe/internal/scanner"
)

func makeResults(paths ...string) []scanner.ScanResult {
	results := make([]scanner.ScanResult, len(paths))
	for i, p := range paths {
		results[i] = scanner.ScanResult{
			Path: p, Type: "sticky",
			Ecosystem: "Test",
			Category:  scanner.CategoryDependencies,
		}
	}
	return results
}

func TestDirectoryTreeRows(t *testing.T) {
	results := makeResults(
		"/home/z/leaf",
		"/home/a/b/c/y",
		"/home/a/b/c/x/leaf",
	)
	root, nodes := buildDirectoryTree(results)
	rows := flattenTree(root)
	if len(rows) != 2 || rows[0].Node.Label != "a/b/c" || rows[1].Node.Label != "z" {
		t.Fatalf("expected two collapsed groups a/b/c and z, got %+v", rows)
	}
	group := rows[0].Node
	if group.FullPath != "/home/a/b/c" || group.Parent != root || group.Expanded {
		t.Fatalf("invalid compressed group: %+v", group)
	}
	group.Expanded = true
	nodes[2].Parent.Expanded = true
	rows = flattenTree(root)
	want := []struct {
		label, prefix string
		index, depth  int
	}{
		{"a/b/c", "", -1, 0},
		{"x", "├── ", -1, 1},
		{"leaf", "│   └── ", 2, 2},
		{"y", "└── ", 1, 1},
		{"z", "", -1, 0},
	}
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d", len(rows), len(want))
	}
	for i, w := range want {
		row := rows[i]
		if row.Node.Label != w.label || row.Prefix != w.prefix || row.Node.ResultIdx != w.index ||
			row.IsLeaf != (w.index >= 0) || row.Depth != w.depth || row.Node.Depth != w.depth+1 {
			t.Errorf("row %d: %+v node %+v, want %+v", i, row, row.Node, w)
		}
	}
	if got := leafIndices(group); !slices.Equal(got, []int{2, 1}) {
		t.Errorf("selection indices = %v, want [2 1]", got)
	}
}

func TestDirectoryTreeSinglePath(t *testing.T) {
	root, nodes := buildDirectoryTree(makeResults("/a/b/c/d/leaf"))
	rows := flattenTree(root)
	if len(rows) != 1 || !rows[0].IsLeaf || rows[0].Node != nodes[0] || nodes[0].Parent != root {
		t.Fatalf("expected a single visible leaf, got %+v", rows)
	}
}

func TestEcosystemTreeOrdering(t *testing.T) {
	results := []scanner.ScanResult{
		{Path: "/c/target", Ecosystem: "Rust"},
		{Path: "/b/node_modules", Ecosystem: "Node.js"},
		{Path: "/unknown"},
		{Path: "/a/node_modules", Ecosystem: "Node.js"},
	}
	root, _ := buildEcosystemTree(results)
	rows := flattenTree(root)
	if len(rows) != 3 || rows[0].Node.Label != "Node.js" || rows[1].Node.Label != "Other" || rows[2].Node.Label != "Rust" {
		t.Fatalf("expected sorted groups Node.js, Other, Rust, got %+v", rows)
	}
	if got := leafIndices(root); !slices.Equal(got, []int{3, 1, 2, 0}) {
		t.Errorf("indices in group and path order = %v, want [3 1 2 0]", got)
	}
}

func TestTreeResultIdentityAndRollups(t *testing.T) {
	for name, build := range map[string]func([]scanner.ScanResult) (*TreeNode, map[int]*TreeNode){
		"directory": buildDirectoryTree,
		"ecosystem": buildEcosystemTree,
	} {
		t.Run(name, func(t *testing.T) {
			empty, _ := build(nil)
			if empty.leaves != 0 || len(leafIndices(empty)) != 0 || len(flattenTree(empty)) != 0 {
				t.Fatal("empty tree contains results")
			}

			results := makeResults("/cache/sub/leaf", "/cache", "/cache", "/", "/cache/sub/")
			results[0].SizeBytes, results[0].FileCount = 100, 10
			results[1].SizeBytes, results[1].FileCount = 30, 3
			root, nodes := build(results)
			if root.leaves != len(results) || root.SizeBytes != 130 || root.FileCount != 13 {
				t.Fatalf("incorrect initial totals: %+v", root)
			}
			indices := leafIndices(root)
			slices.Sort(indices)
			if !slices.Equal(indices, []int{0, 1, 2, 3, 4}) {
				t.Fatalf("expected each index once, got %v", indices)
			}
			for i := range results {
				n := nodes[i]
				if n == nil || n.ResultIdx != i || n.Result != &results[i] || n.FullPath != results[i].Path || len(n.Children) != 0 {
					t.Fatalf("result %d has invalid leaf %+v", i, n)
				}
			}

			updateNodeSize(nodes, 0, 200, 20)
			updateNodeSize(nodes, 0, 50, 5)
			updateNodeSize(nodes, 2, 10, 1)
			updateNodeSize(nodes, 99, 1, 1)
			if root.SizeBytes != 90 || root.FileCount != 9 || nodes[1].SizeBytes != 30 || nodes[2].FileCount != 1 {
				t.Errorf("incorrect updated totals: %+v", root)
			}
		})
	}
}

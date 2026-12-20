package tui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ryanwersal/nepenthe/internal/scanner"
)

// GroupMode determines how scan results are grouped in the tree view.
type GroupMode int

const (
	GroupByDirectory GroupMode = iota
	GroupByEcosystem
)

// TreeNode represents a node in the tree hierarchy.
type TreeNode struct {
	Label     string
	FullPath  string
	Result    *scanner.ScanResult
	ResultIdx int // -1 for internal nodes
	Children  []*TreeNode
	Parent    *TreeNode
	SizeBytes int64
	FileCount int64
	Expanded  bool
	Depth     int
	leaves    int
}

// FlatRow is a flattened tree node for virtual scrolling.
type FlatRow struct {
	Node   *TreeNode
	Depth  int
	IsLeaf bool
	Prefix string // box-drawing prefix (e.g. "├── ", "│   └── ")
}

func addResult(parent *TreeNode, r *scanner.ScanResult, idx int) *TreeNode {
	leaf := &TreeNode{
		Label:     filepath.Base(r.Path),
		FullPath:  r.Path,
		Result:    r,
		ResultIdx: idx,
		Parent:    parent,
		SizeBytes: r.SizeBytes,
		FileCount: r.FileCount,
		leaves:    1,
	}
	parent.Children = append(parent.Children, leaf)
	return leaf
}

func buildDirectoryTree(results []scanner.ScanResult) (*TreeNode, map[int]*TreeNode) {
	root := &TreeNode{Label: "/", FullPath: "/", ResultIdx: -1, Expanded: true}
	resultToNode := make(map[int]*TreeNode, len(results))

	// Only index directories. A result can also be an ancestor of other
	// results, and each result needs its own selectable leaf.
	dirs := map[string]*TreeNode{"/": root, ".": root}
	var directory func(string) *TreeNode
	directory = func(path string) *TreeNode {
		if dir := dirs[path]; dir != nil {
			return dir
		}
		parent := directory(filepath.Dir(path))
		dir := &TreeNode{
			Label: filepath.Base(path), FullPath: path, ResultIdx: -1, Parent: parent,
		}
		dirs[path] = dir
		parent.Children = append(parent.Children, dir)
		return dir
	}

	for i := range results {
		parent := directory(filepath.Dir(filepath.Clean(results[i].Path)))
		resultToNode[i] = addResult(parent, &results[i], i)
	}

	compressTree(root)
	computeRollups(root)
	return root, resultToNode
}

func buildEcosystemTree(results []scanner.ScanResult) (*TreeNode, map[int]*TreeNode) {
	root := &TreeNode{Label: "All", ResultIdx: -1, Expanded: true}
	resultToNode := make(map[int]*TreeNode, len(results))
	groups := make(map[string]*TreeNode)
	for i := range results {
		r := &results[i]
		eco := r.Ecosystem
		if eco == "" {
			eco = "Other"
		}

		group := groups[eco]
		if group == nil {
			group = &TreeNode{Label: eco, FullPath: eco, ResultIdx: -1, Parent: root}
			groups[eco] = group
			root.Children = append(root.Children, group)
		}
		resultToNode[i] = addResult(group, r, i)
	}

	slices.SortFunc(root.Children, func(a, b *TreeNode) int {
		return strings.Compare(a.Label, b.Label)
	})
	for _, group := range root.Children {
		slices.SortStableFunc(group.Children, func(a, b *TreeNode) int {
			return strings.Compare(a.FullPath, b.FullPath)
		})
	}

	computeRollups(root)
	return root, resultToNode
}

func compressTree(node *TreeNode) {
	for len(node.Children) == 1 && node.Children[0].ResultIdx < 0 {
		child := node.Children[0]
		if node.Parent != nil {
			node.Label += "/" + child.Label
			node.FullPath = child.FullPath
		}
		node.Children = child.Children
	}
	slices.SortFunc(node.Children, func(a, b *TreeNode) int {
		return cmp.Or(strings.Compare(a.Label, b.Label), cmp.Compare(a.ResultIdx, b.ResultIdx))
	})
	for _, child := range node.Children {
		child.Parent = node
		if child.ResultIdx < 0 {
			compressTree(child)
		}
	}
}

// flattenTree walks expanded nodes depth-first, omitting the virtual root.
func flattenTree(root *TreeNode) []FlatRow {
	if root == nil || !root.Expanded {
		return nil
	}
	var rows []FlatRow
	for _, child := range root.Children {
		flattenNode(child, nil, &rows)
	}
	return rows
}

func flattenNode(node *TreeNode, last []bool, rows *[]FlatRow) {
	*rows = append(*rows, FlatRow{
		Node:   node,
		Depth:  len(last),
		IsLeaf: node.ResultIdx >= 0,
		Prefix: buildPrefix(last),
	})

	if node.Expanded {
		for i, child := range node.Children {
			flattenNode(child, append(last, i == len(node.Children)-1), rows)
		}
	}
}

func buildPrefix(last []bool) string {
	if len(last) == 0 {
		return ""
	}
	var b strings.Builder
	for _, isLast := range last[:len(last)-1] {
		if isLast {
			b.WriteString("    ")
		} else {
			b.WriteString("│   ")
		}
	}
	if last[len(last)-1] {
		b.WriteString("└── ")
	} else {
		b.WriteString("├── ")
	}
	return b.String()
}

func computeRollups(node *TreeNode) {
	if node.ResultIdx >= 0 {
		return
	}
	node.SizeBytes, node.FileCount, node.leaves = 0, 0, 0
	for _, child := range node.Children {
		child.Depth = node.Depth + 1
		computeRollups(child)
		node.SizeBytes += child.SizeBytes
		node.FileCount += child.FileCount
		node.leaves += child.leaves
	}
}

func updateNodeSize(resultToNode map[int]*TreeNode, idx int, sizeBytes, fileCount int64) {
	node := resultToNode[idx]
	if node == nil {
		return
	}

	diffSize := sizeBytes - node.SizeBytes
	diffCount := fileCount - node.FileCount
	for p := node; p != nil; p = p.Parent {
		p.SizeBytes += diffSize
		p.FileCount += diffCount
	}
}

func leafIndices(node *TreeNode) []int {
	indices := make([]int, 0, node.leaves)
	collectLeafIndices(node, &indices)
	return indices
}

func collectLeafIndices(node *TreeNode, indices *[]int) {
	if node.ResultIdx >= 0 {
		*indices = append(*indices, node.ResultIdx)
		return
	}
	for _, child := range node.Children {
		collectLeafIndices(child, indices)
	}
}

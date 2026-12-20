package scanner

import "testing"

func TestFixedPaths(t *testing.T) {
	cats, err := fixedPaths()
	if err != nil {
		t.Fatal(err)
	}

	expectedCategories := []Category{CategoryDevCaches, CategoryContainers, CategoryVMs, CategoryOptional}
	for _, cat := range expectedCategories {
		if _, ok := cats[cat]; !ok {
			t.Errorf("expected category %q in fixedPaths", cat)
		}
	}

	// Should not contain dependencies or custom
	if _, ok := cats[CategoryDependencies]; ok {
		t.Error("fixedPaths should not contain dependencies")
	}
	if _, ok := cats[CategoryCustom]; ok {
		t.Error("fixedPaths should not contain custom")
	}
}

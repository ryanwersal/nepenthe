package scanner

type Category string

const (
	CategoryCustom       Category = "custom"
	CategoryDependencies Category = "dependencies"
	CategoryDevCaches    Category = "dev-caches"
	CategoryContainers   Category = "containers"
	CategoryVMs          Category = "vms"
	CategoryOptional     Category = "optional"
)

var AllCategories = []Category{
	CategoryDependencies,
	CategoryDevCaches,
	CategoryContainers,
	CategoryVMs,
	CategoryOptional,
	CategoryCustom, // Check built-in paths first to preserve category consent.
}

var CategoryLabel = map[Category]string{
	CategoryCustom:       "Custom paths",
	CategoryDependencies: "Build dependencies",
	CategoryDevCaches:    "Developer caches",
	CategoryContainers:   "Containers",
	CategoryVMs:          "Virtual machines",
	CategoryOptional:     "Optional",
}

type ScanResult struct {
	Path       string
	Ecosystem  string
	Category   Category
	Type       string // "sticky" or "fixed"
	IsExcluded bool
	SizeBytes  int64
	FileCount  int64
}

type sentinelRule struct {
	Directory string
	Sentinels []string
	Ecosystem string
}

type FixedPath struct {
	Path      string
	Ecosystem string
}

type Options struct {
	Roots       []string
	Categories  []Category
	CustomPaths []FixedPath
	OnFound     func(ScanResult)
}

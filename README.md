# Nepenthe

Selective forgetfulness for macOS Time Machine.

Nepenthe finds high-churn and regenerable directories — `node_modules`, `.build`, `DerivedData`, and more — and excludes them from Time Machine backups. The result: faster backups and less wasted storage.

## Install

### Homebrew

```sh
brew install ryanwersal/tools/nepenthe
```

### From source

Requires [mise](https://mise.jdx.dev) for toolchain management.

```sh
git clone https://github.com/ryanwersal/nepenthe.git
cd nepenthe
mise install
mise run build
mise run install   # copies binary to /usr/local/bin
```

## Quick start

Launch the interactive TUI:

```sh
nepenthe
```

Preview matches and their sizes without changing Time Machine settings:

```sh
nepenthe scan --dry-run
```

Apply exclusions from the command line:

```sh
nepenthe scan
```

Run `nepenthe --help` for the full command reference.

Nepenthe reads settings from `~/.config/nepenthe/config.toml`. Older keys such as `[schedule]` are ignored. Saving settings or a consent decision rewrites the file with only the current settings.

## Development

```sh
mise install        # set up Go + tooling
mise run build      # build to dist/
mise run test       # run tests
go test -race -cover ./...  # check concurrency and statement coverage
mise run lint       # run golangci-lint
mise run clean      # remove dist/
```

## License

[Apache-2.0](LICENSE)

package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"golang.org/x/sync/errgroup"

	"github.com/ryanwersal/nepenthe/internal/config"
	"github.com/ryanwersal/nepenthe/internal/format"
	"github.com/ryanwersal/nepenthe/internal/scanner"
	"github.com/ryanwersal/nepenthe/internal/state"
	"github.com/ryanwersal/nepenthe/internal/tmutil"
)

type view int

const (
	viewScan view = iota
	viewAllExclusions
	viewSettings
)

type session struct {
	ctx      context.Context
	cancel   context.CancelFunc
	writes   sync.Mutex
	writeErr error
}

type exclusionOps struct {
	check  func(context.Context, string) (bool, error)
	add    func(context.Context, string) error
	remove func(context.Context, string) error
	list   func(context.Context) ([]string, error)
}

type Model struct {
	styles          *styles
	session         *session
	ops             exclusionOps
	view            view
	cfg             config.Config
	scan            *job[scanner.ScanResult]
	seen            map[string]bool
	results         []scanner.ScanResult
	selected        map[int]bool
	cursor          int
	message         string
	measure         *job[scanner.SizeMeasurement]
	measured        map[int]bool
	mutation        *job[changeResult]
	removing        bool
	applyTotal      int
	applyDone       int
	failed          int
	skipped         int
	firstFailure    error
	groupMode       GroupMode
	treeRoot        *TreeNode
	flatRows        []FlatRow
	resultToNode    map[int]*TreeNode
	listing         *job[[]SystemExclusion]
	exclusions      []SystemExclusion
	excCursor       int
	saving          *job[config.Config]
	rescan          bool
	settingsMessage string
	settingsCursor  int
	settingsItems   []settingsItem
	settingsInput   textinput.Model
	settingsField   settingsEditField
	settingsTmpVal  string
	spinner         spinner.Model
	help            help.Model
	tick            int
	width           int
	height          int
	err             error
}

func (m Model) Err() error {
	if m.err != nil || m.session == nil || m.session.ctx.Err() == nil {
		return m.err
	}
	return m.session.waitForWrites()
}

func (s *session) waitForWrites() error {
	s.writes.Lock()
	defer s.writes.Unlock()
	return s.writeErr
}

// Close cancels work started by any copy of the model and waits for in-flight
// writes, including tracking changes that succeeded just before cancellation.
func (m Model) Close() {
	if m.session != nil {
		m.session.cancel()
		_ = m.session.waitForWrites()
	}
}

func (m Model) quit(err error) (Model, tea.Cmd) {
	m.err = err
	m.session.cancel()
	return m, func() tea.Msg {
		m.Close()
		return tea.Quit()
	}
}

func New(parent context.Context) (Model, error) {
	cfg, err := config.Load()
	if err != nil {
		return Model{}, err
	}

	ctx, cancel := context.WithCancel(parent)
	theme := newStyles(true)

	m := Model{
		styles:  theme,
		session: &session{ctx: ctx, cancel: cancel},
		ops: exclusionOps{
			check:  tmutil.IsExcluded,
			add:    tmutil.AddExclusion,
			remove: tmutil.RemoveExclusion,
			list:   tmutil.ListAllExclusions,
		},
		cfg:       cfg,
		groupMode: GroupByEcosystem,
		spinner:   spinner.New(spinner.WithSpinner(spinner.Dot)),
		help:      theme.help(),
		width:     80,
		height:    24,
	}
	m.resetScan()
	return m, nil
}

func (m *Model) resetScan() {
	if m.scan != nil {
		m.scan.cancel()
	}
	if m.measure != nil {
		m.measure.cancel()
		m.measure = nil
	}
	m.scan = newJob[scanner.ScanResult](m.session.ctx)
	m.seen = make(map[string]bool)
	m.results = nil
	m.selected = make(map[int]bool)
	m.measured = nil
	m.cursor = 0
	m.message = ""
	m.treeRoot, m.flatRows, m.resultToNode = nil, nil, nil
}

func (m *Model) rebuildTree() {
	var focus *TreeNode
	if m.cursor >= 0 && m.cursor < len(m.flatRows) {
		focus = m.flatRows[m.cursor].Node
		for len(focus.Children) > 0 {
			focus = focus.Children[0]
		}
	}

	switch m.groupMode {
	case GroupByDirectory:
		m.treeRoot, m.resultToNode = buildDirectoryTree(m.results)
	case GroupByEcosystem:
		m.treeRoot, m.resultToNode = buildEcosystemTree(m.results)
	}

	if focus != nil {
		focus = m.resultToNode[focus.ResultIdx]
		for n := focus; n != nil; n = n.Parent {
			if n.Parent != nil {
				n.Parent.Expanded = true
			}
		}
	}
	m.flattenAt(focus)
}

func (m *Model) flattenAt(focus *TreeNode) {
	m.flatRows = flattenTree(m.treeRoot)
	m.cursor = 0
	for i, row := range m.flatRows {
		if row.Node == focus {
			m.cursor = i
			break
		}
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor,
		m.spinner.Tick, m.startScan())
}

func (m Model) startScan() tea.Cmd {
	cfg := m.cfg
	return m.scan.stream(func(ctx context.Context, emit func(scanner.ScanResult)) error {
		scanner.ScanSentinelRules(ctx, scanner.WalkOptions{
			Roots:   cfg.Roots,
			Rules:   scanner.BuildSentinelRules(),
			OnFound: emit,
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}

		var custom []scanner.FixedPathRule
		for _, cf := range cfg.CustomFixedPaths {
			custom = append(custom, scanner.FixedPathRule{
				Path: cf.Path, Ecosystem: cf.Ecosystem, Category: scanner.CategoryCustom,
			})
		}
		fixed, err := scanner.ScanFixedPaths(ctx, scanner.AllCategories, custom)
		if err != nil {
			return fmt.Errorf("scanning fixed paths: %w", err)
		}
		for _, r := range fixed {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			emit(r)
		}
		return nil
	})
}

func (m Model) busy() bool {
	return m.scan != nil || m.measure != nil || m.mutation != nil || m.listing != nil || m.saving != nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.session.ctx.Err() != nil {
		return m, nil
	}
	next, cmd := m.update(msg)
	if !m.busy() && next.busy() {
		cmd = tea.Batch(next.spinner.Tick, cmd)
	}
	return next, cmd
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.styles = newStyles(msg.IsDark())
		m.help.Styles = m.styles.help().Styles
		return m, nil
	case tea.WindowSizeMsg:
		m.width = max(1, msg.Width)
		m.height = max(1, msg.Height)
		m.help.SetWidth(m.width)
		if m.settingsField != editNone {
			m.settingsInput.SetWidth(max(1, m.contentWidth()-lipgloss.Width(m.settingsInput.Prompt)-1))
		}

	case spinner.TickMsg:
		if m.busy() {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			if cmd != nil {
				m.tick++
			}
			return m, cmd
		}

	case jobMsg[scanner.ScanResult]:
		if !msg.current(m.scan) {
			return m, nil
		}
		if msg.next != nil {
			r := msg.value
			path := filepath.Clean(r.Path)
			if r.Path != "" && !m.seen[path] {
				m.seen[path] = true
				idx := len(m.results)
				m.results = append(m.results, r)
				enabled := r.Category == scanner.CategoryCustom || config.CategoryEnabled(m.cfg, string(r.Category))
				consent, answered := m.cfg.Consent.Categories[string(r.Category)]
				if !r.IsExcluded && enabled && (!answered || consent) {
					m.selected[idx] = true
				}
			}
			return m, msg.next
		}
		m.scan.cancel()
		m.scan = nil
		m.seen = nil
		if msg.err != nil {
			return m.quit(msg.err)
		}
		if len(m.results) == 0 {
			m.message = "Scan complete — 0 directories found"
		} else {
			m.rebuildTree()
			m.measure = newJob[scanner.SizeMeasurement](m.session.ctx)
			m.measured = make(map[int]bool)
			results := slices.Clone(m.results)
			cmd := m.measure.stream(func(ctx context.Context, emit func(scanner.SizeMeasurement)) error {
				scanner.MeasureSizesStream(ctx, results, emit)
				return nil
			})
			return m, cmd
		}

	case jobMsg[scanner.SizeMeasurement]:
		if !msg.current(m.measure) {
			return m, nil
		}
		if msg.next != nil {
			v := msg.value
			if v.Index >= 0 && v.Index < len(m.results) && !m.measured[v.Index] {
				m.measured[v.Index] = true
				m.results[v.Index].SizeBytes = v.SizeBytes
				m.results[v.Index].FileCount = v.FileCount
				updateNodeSize(m.resultToNode, v.Index, v.SizeBytes, v.FileCount)
			}
			return m, msg.next
		}
		m.measure.cancel()
		m.measure = nil
		m.measured = nil
		if m.mutation == nil && m.message == "" {
			m.message = fmt.Sprintf("Sizes measured — %s total", format.Bytes(m.treeRoot.SizeBytes))
		}

	case jobMsg[changeResult]:
		return m.updateMutation(msg)

	case jobMsg[[]SystemExclusion]:
		if !msg.current(m.listing) {
			return m, nil
		}
		m.listing.cancel()
		m.listing = nil
		if msg.err != nil {
			m.message = "Loading exclusions failed: " + msg.err.Error()
			return m, nil
		}
		m.exclusions = msg.value
		m.view = viewAllExclusions
		m.excCursor = 0

	case jobMsg[config.Config]:
		if !msg.current(m.saving) {
			return m, nil
		}
		m.saving.cancel()
		m.saving = nil
		if msg.err != nil {
			m.settingsMessage = "Config save error: " + msg.err.Error()
			return m, nil
		}
		m.cfg = msg.value
		m.settingsItems = buildSettingsItems(m.cfg)
		m.settingsCursor = min(m.settingsCursor, len(m.settingsItems)-1)
		if m.settingsItems[m.settingsCursor].Kind == settingsHeader {
			m.settingsCursor = m.nextSelectableCursor(1)
		}
		m.rescan = true
		m.settingsMessage = "Settings saved — return to scan to refresh results"

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	default:
		if m.settingsField != editNone {
			var cmd tea.Cmd
			m.settingsInput, cmd = m.settingsInput.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if msg.String() == "ctrl+c" || (m.settingsField == editNone && key.Matches(msg, keys.Quit)) {
		return m.quit(nil)
	}
	if m.scan != nil || m.mutation != nil || m.saving != nil {
		return m, nil
	}
	if m.listing != nil {
		if msg.Code == tea.KeyEsc || key.Matches(msg, keys.SwitchV) {
			m.listing.cancel()
			m.listing = nil
		}
		return m, nil
	}
	if m.view == viewSettings {
		return m.handleSettingsKey(msg)
	}
	if key.Matches(msg, keys.Settings) {
		m.settingsItems = buildSettingsItems(m.cfg)
		m.settingsCursor = firstSelectableIndex(m.settingsItems)
		m.settingsMessage = ""
		m.view = viewSettings
		return m, nil
	}
	if m.view == viewAllExclusions {
		switch {
		case key.Matches(msg, keys.Down):
			if m.excCursor < len(m.exclusions)-1 {
				m.excCursor++
			}
		case key.Matches(msg, keys.Up):
			m.excCursor = max(0, m.excCursor-1)
		case msg.Code == tea.KeyEsc || key.Matches(msg, keys.SwitchV):
			m.view = viewScan
		}
		return m, nil
	}

	switch {
	case key.Matches(msg, keys.SwitchV):
		m.listing = newJob[[]SystemExclusion](m.session.ctx)
		list := m.ops.list
		return m, m.listing.run(func(ctx context.Context) ([]SystemExclusion, error) {
			paths, err := list(ctx)
			if err != nil {
				return nil, err
			}
			st, err := state.Load()
			if err != nil {
				return nil, fmt.Errorf("loading state: %w", err)
			}
			return categorizeExclusions(paths, &st), nil
		})
	case key.Matches(msg, keys.Apply):
		return m.startMutation(false)
	case key.Matches(msg, keys.Remove):
		return m.startMutation(true)
	}
	if m.cursor < 0 || m.cursor >= len(m.flatRows) {
		return m, nil
	}

	row := m.flatRows[m.cursor]
	switch {
	case key.Matches(msg, keys.Down):
		m.cursor = min(m.cursor+1, len(m.flatRows)-1)
	case key.Matches(msg, keys.Up):
		m.cursor = max(0, m.cursor-1)
	case key.Matches(msg, keys.Expand):
		if !row.IsLeaf && !row.Node.Expanded {
			row.Node.Expanded = true
			m.flattenAt(row.Node)
		}
	case key.Matches(msg, keys.Collapse):
		if !row.IsLeaf && row.Node.Expanded {
			row.Node.Expanded = false
			m.flattenAt(row.Node)
		} else if row.Node.Parent != m.treeRoot {
			m.flattenAt(row.Node.Parent)
		}
	case key.Matches(msg, keys.Toggle):
		if row.IsLeaf {
			idx := row.Node.ResultIdx
			if m.selected[idx] {
				delete(m.selected, idx)
			} else {
				m.selected[idx] = true
			}
			break
		}
		indices := leafIndices(row.Node)
		selectGroup := slices.ContainsFunc(indices, func(idx int) bool {
			return !m.results[idx].IsExcluded && !m.selected[idx]
		})
		for _, idx := range indices {
			if m.results[idx].IsExcluded {
				continue
			}
			if selectGroup {
				m.selected[idx] = true
			} else {
				delete(m.selected, idx)
			}
		}
	case key.Matches(msg, keys.Group):
		if m.groupMode == GroupByDirectory {
			m.groupMode = GroupByEcosystem
		} else {
			m.groupMode = GroupByDirectory
		}
		m.rebuildTree()
	case key.Matches(msg, keys.All):
		for i, r := range m.results {
			if !r.IsExcluded {
				m.selected[i] = true
			}
		}
	case key.Matches(msg, keys.None):
		clear(m.selected)
	}
	return m, nil
}

func (m Model) handleSettingsKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.settingsField != editNone {
		return m.handleSettingsEditKey(msg)
	}
	switch {
	case key.Matches(msg, keys.Settings) || msg.Code == tea.KeyEsc:
		m.view = viewScan
		if m.rescan {
			m.rescan = false
			m.resetScan()
			return m, m.startScan()
		}
	case key.Matches(msg, keys.Down):
		m.settingsCursor = m.nextSelectableCursor(1)
	case key.Matches(msg, keys.Up):
		m.settingsCursor = m.nextSelectableCursor(-1)
	}

	if m.settingsCursor < 0 || m.settingsCursor >= len(m.settingsItems) {
		return m, nil
	}
	item := m.settingsItems[m.settingsCursor]
	switch {
	case key.Matches(msg, keys.Toggle) && item.Kind == settingsToggle:
		return m.saveSettings(func() (config.Config, error) {
			return config.ToggleCategory(item.Value)
		})
	case key.Matches(msg, keys.Apply):
		switch item.Kind {
		case settingsAddButton:
			return m.startSettingsEdit(item.EditField, "")
		case settingsValue:
			return m.startSettingsEdit(item.EditField, item.Value)
		}
	case key.Matches(msg, keys.Delete) && item.Kind == settingsPath && item.Deletable:
		for i := m.settingsCursor - 1; i >= 0; i-- {
			if m.settingsItems[i].Kind != settingsHeader {
				continue
			}
			switch m.settingsItems[i].Label {
			case "Scan Roots":
				return m.saveSettings(func() (config.Config, error) {
					return config.RemoveRoot(item.Value)
				})
			case "Custom Paths":
				return m.saveSettings(func() (config.Config, error) {
					return config.RemoveCustomFixedPath(item.Value)
				})
			}
			break
		}
	}
	return m, nil
}

func (m Model) handleSettingsEditKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if msg.Code != tea.KeyEsc && msg.Code != tea.KeyEnter {
		var cmd tea.Cmd
		m.settingsInput, cmd = m.settingsInput.Update(msg)
		return m, cmd
	}

	field, path := m.settingsField, m.settingsTmpVal
	val := strings.TrimSpace(m.settingsInput.Value())
	m.settingsInput.Blur()
	m.settingsField = editNone
	m.settingsTmpVal = ""
	if msg.Code == tea.KeyEsc || val == "" {
		return m, nil
	}
	switch field {
	case editRoot:
		return m.saveSettings(func() (config.Config, error) {
			return config.AddRoot(val)
		})
	case editCustomPath:
		m.settingsTmpVal = val
		return m.startSettingsEdit(editCustomEcosystem, "")
	case editCustomEcosystem:
		return m.saveSettings(func() (config.Config, error) {
			return config.AddCustomFixedPath(path, val)
		})
	}
	return m, nil
}

func (m Model) startSettingsEdit(field settingsEditField, initial string) (Model, tea.Cmd) {
	m.settingsField = field
	ti := textinput.New()
	switch field {
	case editRoot:
		ti.Placeholder = "~/path/to/scan"
		ti.Prompt = "Root: "
	case editCustomPath:
		ti.Placeholder = "~/path/to/exclude"
		ti.Prompt = "Path: "
	case editCustomEcosystem:
		ti.Placeholder = "e.g. Node.js"
		ti.Prompt = "Ecosystem: "
	}
	ti.SetWidth(max(1, m.contentWidth()-lipgloss.Width(ti.Prompt)-1))
	ti.SetValue(initial)
	cmd := ti.Focus()
	m.settingsInput = ti
	return m, cmd
}

func (m Model) nextSelectableCursor(dir int) int {
	for i := m.settingsCursor + dir; i >= 0 && i < len(m.settingsItems); i += dir {
		if m.settingsItems[i].Kind != settingsHeader {
			return i
		}
	}
	return m.settingsCursor
}

func (m Model) saveSettings(save func() (config.Config, error)) (Model, tea.Cmd) {
	s := m.session
	m.saving = newJob[config.Config](s.ctx)
	m.settingsMessage = "Saving settings..."
	return m, m.saving.run(func(ctx context.Context) (config.Config, error) {
		s.writes.Lock()
		defer s.writes.Unlock()
		if err := ctx.Err(); err != nil {
			return config.Config{}, err
		}
		return save()
	})
}

type change struct {
	index  int
	result scanner.ScanResult
}

func (m Model) startMutation(remove bool) (Model, tea.Cmd) {
	var changes []change
	for i, r := range m.results {
		if m.selected[i] && r.IsExcluded == remove {
			changes = append(changes, change{index: i, result: r})
		}
	}
	if len(changes) == 0 {
		m.message = "No directories selected to exclude"
		if remove {
			m.message = "No exclusions selected to remove"
		}
		return m, nil
	}

	m.removing = remove
	m.applyTotal, m.applyDone = len(changes), 0
	m.failed, m.skipped, m.firstFailure = 0, 0, nil
	m.message = ""
	s, ops := m.session, m.ops
	m.mutation = newJob[changeResult](s.ctx)
	return m, m.mutation.stream(func(ctx context.Context, emit func(changeResult)) error {
		s.writes.Lock()
		defer s.writes.Unlock()
		if ctx.Err() != nil {
			return nil
		}
		s.writeErr = mutateExclusions(ctx, ops, changes, remove, emit)
		return s.writeErr
	})
}

func mutateExclusions(ctx context.Context, ops exclusionOps, changes []change, remove bool, emit func(changeResult)) error {
	unlock, err := state.Lock()
	if err != nil {
		return fmt.Errorf("locking state: %w", err)
	}
	defer unlock()
	st, err := state.Load()
	if err != nil {
		return fmt.Errorf("loading state: %w", err)
	}

	mutate := ops.add
	if remove {
		mutate = ops.remove
	}

	// Each worker owns one slot. Tracking must not depend on the UI receiving
	// the corresponding progress event before it quits.
	changed := make([]bool, len(changes))
	var group errgroup.Group
	group.SetLimit(16)
	for i, c := range changes {
		if ctx.Err() != nil {
			break
		}
		path := c.result.Path
		if remove && !state.IsTracked(&st, path) {
			emit(changeResult{index: c.index, skipped: true, excluded: true})
			continue
		}
		group.Go(func() error {
			if ctx.Err() != nil {
				return nil
			}
			excluded, err := ops.check(ctx, path)
			if err == nil && excluded != remove {
				// Never take ownership of an exclusion added since the scan.
				// A tracked exclusion already gone can be forgotten.
				changed[i] = remove
				emit(changeResult{index: c.index, skipped: true, excluded: excluded})
				return nil
			}
			if ctx.Err() != nil {
				return nil
			}
			if err == nil {
				err = mutate(ctx, path)
				changed[i] = err == nil
			}
			if err != nil {
				err = fmt.Errorf("%s: %w", path, err)
			}
			emit(changeResult{index: c.index, err: err, excluded: !remove})
			return nil
		})
	}
	_ = group.Wait()

	count := 0
	for i, ok := range changed {
		if !ok {
			continue
		}
		r := changes[i].result
		if remove {
			state.RemoveExclusion(&st, r.Path)
		} else {
			state.AddExclusion(&st, r.Path, string(r.Category), r.Type, r.Ecosystem)
		}
		count++
	}
	if count > 0 {
		if err := state.Save(st); err != nil {
			return fmt.Errorf("saving state for %d exclusion changes: %w", count, err)
		}
	}
	return nil
}

func (m Model) updateMutation(msg jobMsg[changeResult]) (Model, tea.Cmd) {
	if !msg.current(m.mutation) {
		return m, nil
	}
	if msg.next != nil {
		v := msg.value
		if v.index < 0 || v.index >= len(m.results) {
			return m, msg.next
		}
		m.applyDone++
		if v.err != nil {
			m.failed++
			if m.firstFailure == nil {
				m.firstFailure = v.err
			}
		} else {
			if v.skipped {
				m.skipped++
			}
			m.results[v.index].IsExcluded = v.excluded
			delete(m.selected, v.index)
		}
		return m, msg.next
	}
	m.mutation.cancel()
	m.mutation = nil
	if msg.err != nil {
		return m.quit(msg.err)
	}
	success := m.applyDone - m.failed - m.skipped
	if m.removing {
		m.message = fmt.Sprintf("Removed %d exclusions", success)
		if m.skipped > 0 {
			m.message += fmt.Sprintf(" (%d untracked or absent)", m.skipped)
		}
	} else {
		m.message = fmt.Sprintf("Excluded %d directories", success)
		if m.skipped > 0 {
			m.message += fmt.Sprintf(" (%d already excluded)", m.skipped)
		}
	}
	if m.failed > 0 {
		m.message += fmt.Sprintf(" (%d failed) %v", m.failed, m.firstFailure)
	}
	return m, nil
}

func (m Model) contentWidth() int {
	return max(1, m.width-m.styles.contentBorderStyle.GetHorizontalFrameSize())
}

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	header := m.renderHeader()
	status := m.renderStatus()
	footer := m.renderFooter()
	rows := m.height - lipgloss.Height(header) - lipgloss.Height(status) - lipgloss.Height(footer) - m.styles.contentBorderStyle.GetVerticalFrameSize()
	frame := lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height)
	if rows < 1 || m.width < 4 {
		if m.settingsField != editNone {
			return frame.Render(m.settingsInput.View())
		}
		return frame.Render(status)
	}

	cw := m.contentWidth()
	var content string
	switch m.view {
	case viewScan:
		switch {
		case m.scan != nil:
			content = m.styles.renderScanView(m.results, m.selected, max(0, len(m.results)-1), cw, rows)
		case len(m.flatRows) > 0:
			content = m.styles.renderTreeView(m.flatRows, m.results, m.selected, m.cursor, cw, rows)
		default:
			content = m.styles.dimStyle.Render("  No matching directories found")
		}
	case viewAllExclusions:
		content = m.styles.renderExclusionsView(m.exclusions, m.excCursor, cw, rows)
	case viewSettings:
		if m.settingsField != editNone {
			rows--
		}
		if rows > 0 {
			content = m.styles.renderSettingsView(m.settingsItems, m.settingsCursor, cw, rows)
		}
		if m.settingsField != editNone {
			if content != "" {
				content += "\n"
			}
			content += m.settingsInput.View()
		}
	}

	content = lipgloss.NewStyle().MaxWidth(cw).Render(content)
	bordered := m.styles.contentBorderStyle.Width(m.width).Render(content)
	return frame.Render(lipgloss.JoinVertical(lipgloss.Left, header, status, bordered, footer))
}

func (m Model) renderHeader() string {
	tabs := []string{"Scan", "Exclusions", "Settings"}
	for i, label := range tabs {
		if view(i) == m.view {
			tabs[i] = m.styles.activeTabStyle.Render(label)
		} else {
			tabs[i] = m.styles.inactiveTabStyle.Render(label)
		}
	}
	title := "Nepenthe  " + strings.Join(tabs, " ")
	if lipgloss.Width(title)+m.styles.headerBarStyle.GetHorizontalFrameSize() > m.width {
		title = tabs[m.view]
	}
	return m.styles.headerBarStyle.Width(m.width).MaxHeight(1).Render(title)
}

func (m Model) renderStatus() string {
	var b strings.Builder
	switch m.view {
	case viewScan:
		if m.scan != nil {
			fmt.Fprintf(&b, "%s Scanning... %d found  ", m.spinner.View(), len(m.results))
			b.WriteString(m.styles.renderIndeterminateBar(20, m.tick))
			return b.String()
		}
		excluded, removing := 0, 0
		for i, r := range m.results {
			if r.IsExcluded {
				excluded++
				if m.selected[i] {
					removing++
				}
			}
		}
		b.WriteString(m.styles.statusBarStyle.Render(fmt.Sprintf("%d/%d excluded", excluded, len(m.results))))
		if len(m.results) > 0 {
			fmt.Fprintf(&b, "  %d to add  %d to remove", len(m.selected)-removing, removing)
			if m.groupMode == GroupByDirectory {
				b.WriteString(m.styles.dimStyle.Render("  [directory]"))
			} else {
				b.WriteString(m.styles.dimStyle.Render("  [ecosystem]"))
			}
		}
		switch {
		case m.listing != nil:
			fmt.Fprintf(&b, "\n%s Loading all exclusions...", m.spinner.View())
		case m.mutation != nil:
			action := "Applying exclusions"
			if m.removing {
				action = "Removing exclusions"
			}
			fmt.Fprintf(&b, "\n%s %s %d/%d  %s", m.spinner.View(), action, m.applyDone, m.applyTotal,
				m.styles.renderProgressBar(30, m.applyDone, m.applyTotal))
		case m.message != "":
			b.WriteString("\n" + m.styles.dimStyle.Inline(true).Render(format.TerminalText(m.message)))
		}
		if m.measure != nil {
			fmt.Fprintf(&b, "\n%s Measuring sizes %d/%d  %s", m.spinner.View(), len(m.measured), len(m.results),
				m.styles.renderProgressBar(30, len(m.measured), len(m.results)))
		}

	case viewAllExclusions:
		nepentheCount := 0
		for _, e := range m.exclusions {
			if e.Source == "nepenthe" {
				nepentheCount++
			}
		}
		otherCount := len(m.exclusions) - nepentheCount
		b.WriteString(m.styles.statusBarStyle.Render(
			fmt.Sprintf("%d total (%d by Nepenthe, %d by other tools)",
				len(m.exclusions), nepentheCount, otherCount),
		))

	case viewSettings:
		b.WriteString(m.styles.dimStyle.Inline(true).Render(format.TerminalText(m.settingsMessage)))
	}
	return b.String()
}

func (m Model) renderFooter() string {
	switch {
	case m.scan != nil || m.mutation != nil || m.saving != nil:
		return m.help.ShortHelpView([]key.Binding{keys.Quit})
	case m.listing != nil:
		return m.help.ShortHelpView([]key.Binding{key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")), keys.Quit})
	case m.view == viewScan:
		if len(m.results) == 0 {
			return m.help.ShortHelpView([]key.Binding{keys.SwitchV, keys.Settings, keys.Quit})
		}
		return m.help.View(scanKeyMap{keys})
	case m.view == viewAllExclusions:
		return m.help.View(exclusionsKeyMap{keys})
	case m.view == viewSettings:
		if m.settingsField != editNone {
			return m.help.View(settingsEditKeyMap{})
		}
		return m.help.View(settingsKeyMap{keys})
	}
	return ""
}

func (theme *styles) help() help.Model {
	h := help.New()
	h.SetWidth(80)
	h.Styles.ShortKey = theme.helpKeyStyle
	h.Styles.ShortDesc = theme.helpDescStyle
	h.Styles.ShortSeparator = theme.dimStyle
	h.Styles.FullKey = theme.helpKeyStyle
	h.Styles.FullDesc = theme.helpDescStyle
	h.Styles.FullSeparator = theme.dimStyle

	return h
}

package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ryanwersal/nepenthe/internal/scanner"
	"github.com/ryanwersal/nepenthe/internal/state"
)

func testModel(t *testing.T) Model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	m, err := New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.ops = exclusionOps{}
	return m
}

func runeKey(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

func progress[T any](j *job[T], value T) jobMsg[T] {
	return jobMsg[T]{source: j, value: value, next: func() tea.Msg { return nil }}
}

func scanned(m Model, results ...scanner.ScanResult) Model {
	for _, r := range results {
		m, _ = m.update(progress(m.scan, r))
	}
	m, _ = m.update(jobMsg[scanner.ScanResult]{source: m.scan})
	return m
}

func TestScanSelectionAndMeasurement(t *testing.T) {
	m := testModel(t)
	m.cfg.EnabledCategories = []string{"dependencies", "containers"}
	m.cfg.Consent.Categories = map[string]bool{"containers": false}
	m = scanned(m,
		scanner.ScanResult{Path: "/a", Category: scanner.CategoryDependencies},
		scanner.ScanResult{Path: "/a/", Category: scanner.CategoryCustom},
		scanner.ScanResult{Path: "/b", Category: scanner.CategoryOptional},
		scanner.ScanResult{Path: "/c", Category: scanner.CategoryCustom},
		scanner.ScanResult{Path: "/d", Category: scanner.CategoryDependencies, IsExcluded: true},
		scanner.ScanResult{Path: "/e", Category: scanner.CategoryContainers},
	)
	if len(m.results) != 5 || len(m.selected) != 2 || !m.selected[0] || !m.selected[2] {
		t.Fatalf("results %v, selected %v", m.results, m.selected)
	}
	for _, idx := range []int{-1, 5, 1, 1} {
		m, _ = m.update(progress(m.measure, scanner.SizeMeasurement{Index: idx, SizeBytes: 32, FileCount: 3}))
	}
	if len(m.measured) != 1 || m.treeRoot.SizeBytes != 32 || m.treeRoot.FileCount != 3 {
		t.Fatalf("incorrect measurements %v, root %+v", m.measured, m.treeRoot)
	}
	m.message = "Excluded 1 directory"
	m, _ = m.update(jobMsg[scanner.SizeMeasurement]{source: m.measure})
	if m.message != "Excluded 1 directory" {
		t.Fatal("measurement overwrote foreground outcome")
	}
}

func TestRescanRejectsOldResultsAndMeasurements(t *testing.T) {
	m := testModel(t)
	oldScan := m.scan
	m = scanned(m, makeResults("/old")...)
	oldMeasure := m.measure
	m, _ = m.update(runeKey("s"))
	m, save := m.update(tea.KeyPressMsg{Code: tea.KeySpace})
	if m.saving == nil || save == nil {
		t.Fatal("expected settings save")
	}
	if _, cmd := m.update(tea.KeyPressMsg{Code: tea.KeySpace}); cmd != nil {
		t.Fatal("started overlapping settings writes")
	}
	saved := save()
	m, _ = m.update(saved)
	m, _ = m.update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.scan == nil || oldMeasure.ctx.Err() == nil || len(m.results) != 0 || len(m.flatRows) != 0 {
		t.Fatal("settings did not invalidate the old scan")
	}
	m, _ = m.update(progress(oldScan, scanner.ScanResult{Path: "/stale"}))
	m, _ = m.update(jobMsg[scanner.ScanResult]{source: oldScan, err: errors.New("stale scan")})
	m = scanned(m, makeResults("/new")...)
	m, _ = m.update(progress(oldMeasure, scanner.SizeMeasurement{Index: 0, SizeBytes: 123}))
	m, _ = m.update(jobMsg[scanner.SizeMeasurement]{source: oldMeasure})
	m, _ = m.update(saved)
	if len(m.results) != 1 || m.results[0].Path != "/new" || m.results[0].SizeBytes != 0 || m.measure == nil || m.rescan || m.Err() != nil {
		t.Fatal("stale event changed the new scan")
	}
}

func TestEmptyScanNavigationAndCancelledListing(t *testing.T) {
	m := scanned(testModel(t))
	m.ops.list = func(ctx context.Context) ([]string, error) { return []string{"/new"}, ctx.Err() }
	m, _ = m.update(runeKey("e"))
	old := m.listing
	m, _ = m.update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m, cmd := m.update(runeKey("e"))
	m, _ = m.update(jobMsg[[]SystemExclusion]{source: old, err: errors.New("stale")})
	if old.ctx.Err() == nil || m.listing == nil || m.view != viewScan {
		t.Fatal("cancelled request affected the current listing")
	}
	m, _ = m.update(cmd())
	if m.view != viewAllExclusions || len(m.exclusions) != 1 || m.exclusions[0].Path != "/new" {
		t.Fatalf("unexpected exclusions %v", m.exclusions)
	}
	m, _ = m.update(runeKey("e"))
	m, _ = m.update(runeKey("s"))
	if m.view != viewSettings {
		t.Fatal("settings inaccessible after empty scan")
	}
}

func TestSettingsEditKeysAndSmallWindow(t *testing.T) {
	m := scanned(testModel(t))
	m, _ = m.update(runeKey("s"))
	m.settingsCursor = len(m.settingsItems) - 1
	m, cmd := m.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || m.settingsField != editCustomPath {
		t.Fatal("custom path input did not receive focus")
	}
	m, _ = m.update(runeKey("q"))
	m, _ = m.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.settingsTmpVal != "q" || m.settingsField != editCustomEcosystem {
		t.Fatal("q should be editable text")
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 1, Height: 1}, {Width: 24, Height: 8}, {Width: 80, Height: 24}} {
		m, _ = m.update(size)
		if v := m.View().Content; lipgloss.Width(v) > size.Width || lipgloss.Height(v) > size.Height {
			t.Fatalf("view exceeds %+v: %q", size, v)
		}
	}
	m, _ = m.update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.settingsTmpVal != "" || m.settingsField != editNone {
		t.Fatal("cancel left stale input")
	}
	m, _ = m.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next, quit := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if _, ok := quit().(tea.QuitMsg); !ok || next.(Model).session.ctx.Err() == nil {
		t.Fatal("ctrl+c did not cancel during editing")
	}
}

func TestStreamDrainsBeforeReportingError(t *testing.T) {
	m := testModel(t)
	want := errors.New("fixed paths failed")
	cmds := m.scan.stream(func(_ context.Context, emit func(scanner.ScanResult)) error {
		emit(scanner.ScanResult{Path: "/first"})
		return want
	})().(tea.BatchMsg)
	cmds[0]()
	m, next := m.update(cmds[1]())
	if len(m.results) != 1 || m.treeRoot != nil || next == nil {
		t.Fatal("scan progress should be flat and precede completion")
	}
	m, quit := m.update(next())
	if !errors.Is(m.Err(), want) || quit == nil || m.measure != nil || m.session.ctx.Err() == nil {
		t.Fatal("scan failure should cancel without measuring")
	}
}

func TestCloseUnblocksStream(t *testing.T) {
	m := testModel(t)
	started, finished := make(chan struct{}), make(chan struct{})
	cmds := m.scan.stream(func(_ context.Context, emit func(scanner.ScanResult)) error {
		close(started)
		for range 1000 {
			emit(scanner.ScanResult{})
		}
		return nil
	})().(tea.BatchMsg)
	go func() { cmds[0](); close(finished) }()
	<-started
	m.Close()
	m.Close()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled producer remained blocked without a reader")
	}
	if _, cmd := m.Update(cmds[1]()); cmd != nil {
		t.Fatal("rescheduled a cancelled reader")
	}
}

func runMutation(t *testing.T, m Model, key tea.KeyPressMsg) Model {
	t.Helper()
	m, cmd := m.update(key)
	if m.mutation == nil || cmd == nil {
		t.Fatal("expected mutation")
	}
	for _, key := range []tea.KeyPressMsg{runeKey("e"), runeKey("s"), runeKey("r"), tea.KeyPressMsg{Code: tea.KeyEnter}} {
		if _, cmd := m.update(key); cmd != nil {
			t.Fatal("started conflicting work during mutation")
		}
	}
	cmds := cmd().(tea.BatchMsg)
	go cmds[0]()
	next := cmds[1]
	for m.mutation != nil {
		before := m.applyDone
		m, next = m.update(next())
		if m.mutation != nil && m.applyDone != before+1 {
			t.Fatal("progress must advance one step per completed operation")
		}
	}
	return m
}

func TestApplyTracksOnlySuccessfulNewExclusions(t *testing.T) {
	m := scanned(testModel(t), makeResults("/success", "/failed", "/external", "/unknown")...)
	m.ops.check = func(_ context.Context, path string) (bool, error) {
		if path == "/unknown" {
			return false, errors.New("status unavailable")
		}
		return path == "/external", nil
	}
	m.ops.add = func(_ context.Context, path string) error {
		switch path {
		case "/success":
			return nil
		case "/failed":
			return errors.New("mutation failed")
		default:
			t.Errorf("unexpected add %s", path)
			return nil
		}
	}
	m = runMutation(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	st, err := state.Load()
	if err != nil || len(st.Exclusions) != 1 || st.Exclusions[0].Path != "/success" || st.Exclusions[0].Ecosystem != "Test" {
		t.Fatalf("tracking %+v, error %v", st, err)
	}
	if m.applyDone != 4 || m.failed != 2 || m.skipped != 1 || !m.results[0].IsExcluded || !m.results[2].IsExcluded || len(m.selected) != 2 || !m.selected[1] || !m.selected[3] {
		t.Fatalf("unexpected outcome %q selected %v", m.message, m.selected)
	}
}

func TestRemoveOnlyTrackedExclusions(t *testing.T) {
	m := testModel(t)
	st := state.State{Version: 1}
	for _, path := range []string{"/success", "/failed", "/untouched"} {
		state.AddExclusion(&st, path, "dependencies", "sticky", "Test")
	}
	if err := state.Save(st); err != nil {
		t.Fatal(err)
	}
	results := makeResults("/success", "/failed", "/external")
	for i := range results {
		results[i].IsExcluded = true
	}
	m = scanned(m, results...)
	if _, cmd := m.update(runeKey("r")); cmd != nil {
		t.Fatal("empty selection started a mutation")
	}
	for i := range results {
		m.selected[i] = true
	}
	m.ops.check = func(_ context.Context, path string) (bool, error) {
		if path == "/external" {
			t.Error("checked third-party path")
		}
		return true, nil
	}
	m.ops.remove = func(_ context.Context, path string) error {
		switch path {
		case "/success":
			return nil
		case "/failed":
			return errors.New("failed")
		default:
			t.Errorf("removed untracked path %q", path)
			return nil
		}
	}
	m = runMutation(t, m, runeKey("r"))
	st, err := state.Load()
	if err != nil || len(st.Exclusions) != 2 || !state.IsTracked(&st, "/failed") || !state.IsTracked(&st, "/untouched") {
		t.Fatalf("tracking %+v, error %v", st, err)
	}
	if m.results[0].IsExcluded || !m.results[1].IsExcluded || !m.results[2].IsExcluded || !m.selected[1] || m.skipped != 1 || !strings.Contains(m.message, "untracked") {
		t.Fatalf("unexpected outcome %s", m.message)
	}
}

func TestClosePersistsSuccessWithoutProgressReader(t *testing.T) {
	original := testModel(t)
	results := make([]scanner.ScanResult, 200)
	for i := range results {
		results[i] = scanner.ScanResult{Path: fmt.Sprintf("/%d", i), Type: "sticky", Category: scanner.CategoryDependencies}
	}
	m := scanned(original, results...)
	m.ops.check = func(context.Context, string) (bool, error) { return false, nil }
	var calls atomic.Int64
	started := make(chan struct{})
	m.ops.add = func(ctx context.Context, path string) error {
		if calls.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			return nil
		}
		<-ctx.Done()
		return ctx.Err()
	}
	m, cmd := m.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	cmds := cmd().(tea.BatchMsg)
	go cmds[0]()
	<-started
	original.Close()
	st, err := state.Load()
	if err != nil || len(st.Exclusions) != 1 || calls.Load() > 16 || m.mutation.ctx.Err() == nil {
		t.Fatalf("after close got %v, %v, %d calls", st, err, calls.Load())
	}
}

func TestStaleMutationCannotFinishNewRequest(t *testing.T) {
	m := scanned(testModel(t), makeResults("/one")...)
	m, _ = m.startMutation(false)
	old := m.mutation
	m, _ = m.update(progress(old, changeResult{index: 0, err: errors.New("first attempt failed")}))
	m, _ = m.update(jobMsg[changeResult]{source: old})
	m, _ = m.startMutation(false)
	current := m.mutation
	m, _ = m.update(progress(old, changeResult{index: 0, excluded: true}))
	m, _ = m.update(jobMsg[changeResult]{source: old, err: errors.New("late error")})
	if m.mutation != current || m.applyDone != 0 || !m.selected[0] || m.results[0].IsExcluded || m.Err() != nil {
		t.Fatal("stale mutation updated or terminated the retry")
	}
}

func TestGroupSwitchPreservesFocusedResult(t *testing.T) {
	m := scanned(testModel(t), makeResults("/project/a", "/project/b")...)
	for _, key := range []string{"l", "j", "j", "g", "g"} {
		m, _ = m.update(runeKey(key))
	}
	row := m.flatRows[m.cursor]
	if !row.IsLeaf || row.Node.ResultIdx != 1 {
		t.Fatal("switching grouping lost the focused directory")
	}
}

func TestSettingsDeletionKeepsCursorSelectable(t *testing.T) {
	m := scanned(testModel(t))
	m, _ = m.update(runeKey("s"))
	m, _ = m.startSettingsEdit(editCustomPath, "/example")
	m, _ = m.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = m.update(runeKey("Example"))
	m, cmd := m.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = m.update(cmd())
	m.settingsCursor = len(m.settingsItems) - 2
	m, cmd = m.update(runeKey("d"))
	m, _ = m.update(cmd())
	if len(m.cfg.CustomFixedPaths) != 0 || m.settingsItems[m.settingsCursor].Kind != settingsAddButton {
		t.Fatal("deleting the last custom path should focus the add button")
	}
}

package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sebastianappelberg/disk/pkg/clean"
)

// The tests below remove files, which moves them to the Trash, so they only
// run on Linux, where the Trash can be pointed at a temp dir through
// XDG_DATA_HOME.
func redirectTrash(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("needs a Trash that can be redirected to a temp dir")
	}
	// The Linux Trash ignores a relative XDG_DATA_HOME and falls back to the
	// real one, and t.TempDir is relative when TMPDIR is.
	dataHome, err := filepath.Abs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", dataHome)
}

// newTestModel returns a model listing a, b and c in a temp dir, with the
// cursor on b. Only the paths in create exist on disk.
func newTestModel(t *testing.T, create ...string) (model, []string) {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	var files []clean.CleanableFile
	var rows []table.Row
	for _, name := range []string{"a", "b", "c"} {
		path := filepath.Join(dir, name)
		if slices.Contains(create, name) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		paths = append(paths, path)
		files = append(files, clean.CleanableFile{Path: path, Size: 1, PathsToRemove: []string{path}})
		rows = append(rows, table.Row{path, "1 B", ""})
	}

	tbl := table.New(
		table.WithColumns([]table.Column{{Title: "Folder", Width: 80}, {Title: "Size", Width: 8}, {Title: "Last Used", Width: 20}}),
		table.WithRows(rows),
		table.WithFocused(true),
		table.WithHeight(10),
	)
	tbl.SetCursor(1)
	m := model{table: tbl, cleanableFiles: files, total: 3, inProgressWg: &sync.WaitGroup{}, unshown: &unshownErrors{}}
	return m, paths
}

// pressRemove presses w, runs the command it returns, as Bubble Tea would,
// and feeds the resulting message back into Update.
func pressRemove(t *testing.T, m model) model {
	t.Helper()
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
	if cmd != nil {
		updated, _ = updated.Update(cmd())
	}
	m.inProgressWg.Wait()
	return updated.(model)
}

func checkListed(t *testing.T, m model, want []string) {
	t.Helper()
	var gotFiles, gotRows []string
	for _, f := range m.cleanableFiles {
		gotFiles = append(gotFiles, f.Path)
	}
	for _, r := range m.table.Rows() {
		gotRows = append(gotRows, r[0])
	}
	if !slices.Equal(gotFiles, want) {
		t.Errorf("cleanableFiles = %q, want %q", gotFiles, want)
	}
	if !slices.Equal(gotRows, want) {
		t.Errorf("table rows = %q, want %q", gotRows, want)
	}
}

// TestRemoveKeepsCleanableFilesInSync removes the middle row and checks that
// the files behind the table still line up with the rows.
func TestRemoveKeepsCleanableFilesInSync(t *testing.T) {
	redirectTrash(t)
	m, paths := newTestModel(t, "a", "b", "c")

	got := pressRemove(t, m)

	checkListed(t, got, []string{paths[0], paths[2]})
	if got.errMsg != "" {
		t.Errorf("errMsg = %q, want none", got.errMsg)
	}
	if _, err := os.Stat(paths[1]); !os.IsNotExist(err) {
		t.Errorf("%s should have been moved to the Trash, stat err = %v", paths[1], err)
	}
}

// TestRemoveFailureRestoresItem removes an item that can't be moved to the
// Trash because it no longer exists, and checks that it comes back in its
// old place with an error shown until the next key press.
func TestRemoveFailureRestoresItem(t *testing.T) {
	redirectTrash(t)
	m, paths := newTestModel(t, "a", "c")

	got := pressRemove(t, m)

	checkListed(t, got, paths)
	if !strings.Contains(got.errMsg, paths[1]) {
		t.Errorf("errMsg = %q, want an error naming %s", got.errMsg, paths[1])
	}
	if !strings.Contains(got.statusView(), "Could not move") {
		t.Errorf("bottom bar = %q, want the error", got.statusView())
	}
	if got.totalReclaimed != 0 || got.total != 3 {
		t.Errorf("totalReclaimed, total = %d, %d, want 0, 3 as before the key press", got.totalReclaimed, got.total)
	}

	updated, _ := got.Update(tea.KeyMsg{Type: tea.KeyDown})
	if msg := updated.(model).errMsg; msg != "" {
		t.Errorf("errMsg after the next key press = %q, want none", msg)
	}
}

// TestRemoveCountsReclaimedSpace removes one row and checks that its size is
// counted as reclaimed while the reclaimable total stays the same. Exclude
// isn't covered: it saves to the user config, whose location is fixed when
// the package loads.
func TestRemoveCountsReclaimedSpace(t *testing.T) {
	redirectTrash(t)
	m, _ := newTestModel(t, "a", "b", "c")
	for i := range m.cleanableFiles {
		m.cleanableFiles[i].Size = int64(10 * (i + 1))
	}
	m.total = 60

	got := pressRemove(t, m)

	if got.totalReclaimed != 20 {
		t.Errorf("totalReclaimed = %d, want 20", got.totalReclaimed)
	}
	if got.total != 60 {
		t.Errorf("total = %d, want 60", got.total)
	}
}

// TestRemoveFailureAfterEmptyTableNavigation empties the table, presses Down
// while the removal is pending, then lets it fail. The restored row must be
// selectable again rather than leaving the cursor at -1.
func TestRemoveFailureAfterEmptyTableNavigation(t *testing.T) {
	redirectTrash(t)
	m, paths := newTestModel(t)
	m.cleanableFiles = m.cleanableFiles[1:2]
	m.table.SetRows(m.table.Rows()[1:2])
	m.table.SetCursor(0)

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
	updated, _ = updated.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated, _ = updated.Update(cmd())
	m.inProgressWg.Wait()
	got := updated.(model)

	checkListed(t, got, paths[1:2])
	if c := got.table.Cursor(); c != 0 {
		t.Fatalf("cursor = %d, want 0", c)
	}
	// Retrying must not panic and fails again, bringing the row back.
	got = pressRemove(t, got)
	checkListed(t, got, paths[1:2])
}

// TestRemoveFailureAfterQuitIsReported lets a removal fail after the user
// quit, so its message never reaches Update, and checks that the error is
// still reported. An error the TUI has shown is not reported again.
func TestRemoveFailureAfterQuitIsReported(t *testing.T) {
	redirectTrash(t)
	m, paths := newTestModel(t, "a") // b and c don't exist, so removing them fails.

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
	updated, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	cmd() // Bubble Tea drops the message after quit.
	m.inProgressWg.Wait()

	var out strings.Builder
	m.unshown.report(&out)
	if !strings.Contains(out.String(), "Could not move "+paths[1]) {
		t.Errorf("report = %q, want the error for %s", out.String(), paths[1])
	}

	// The cursor is now on c.
	shown := pressRemove(t, updated.(model))
	if !strings.Contains(shown.errMsg, paths[2]) {
		t.Fatalf("errMsg = %q, want the error for %s", shown.errMsg, paths[2])
	}
	out.Reset()
	m.unshown.report(&out)
	if strings.Count(out.String(), "Could not move") != 1 {
		t.Errorf("report = %q, want only the error that wasn't shown", out.String())
	}
}

// TestRemoveFailureKeepsSelection removes a, moves to c while the removal is
// pending, then lets it fail. Restoring a above c must leave c selected, so
// the next key acts on the row the user picked.
func TestRemoveFailureKeepsSelection(t *testing.T) {
	redirectTrash(t)
	m, paths := newTestModel(t, "b", "c") // a doesn't exist, so removing it fails.
	m.table.SetCursor(0)

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
	updated, _ = updated.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated, _ = updated.Update(cmd())
	m.inProgressWg.Wait()
	got := updated.(model)

	checkListed(t, got, paths)
	if c := got.table.Cursor(); got.cleanableFiles[c].Path != paths[2] {
		t.Errorf("selected %s, want %s", got.cleanableFiles[c].Path, paths[2])
	}
}

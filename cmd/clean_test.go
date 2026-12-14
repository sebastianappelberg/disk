package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sebastianappelberg/disk/pkg/clean"
)

// TestRemoveKeepsCleanableFilesInSync removes the middle row and checks that
// the files behind the table still line up with the rows. Removal moves files
// to the Trash, so the test only runs on Linux, where the Trash can be pointed
// at a temp dir through XDG_DATA_HOME.
func TestRemoveKeepsCleanableFilesInSync(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs a Trash that can be redirected to a temp dir")
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	dir := t.TempDir()
	var paths []string
	var files []clean.CleanableFile
	var rows []table.Row
	for _, name := range []string{"a", "b", "c"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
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
	m := model{table: tbl, cleanableFiles: files, inProgressWg: &sync.WaitGroup{}}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
	m.inProgressWg.Wait()
	got := updated.(model)

	want := []string{paths[0], paths[2]}
	var gotFiles, gotRows []string
	for _, f := range got.cleanableFiles {
		gotFiles = append(gotFiles, f.Path)
	}
	for _, r := range got.table.Rows() {
		gotRows = append(gotRows, r[0])
	}
	if !slices.Equal(gotFiles, want) {
		t.Errorf("cleanableFiles = %q, want %q", gotFiles, want)
	}
	if !slices.Equal(gotRows, want) {
		t.Errorf("table rows = %q, want %q", gotRows, want)
	}
	if _, err := os.Stat(paths[1]); !os.IsNotExist(err) {
		t.Errorf("%s should have been moved to the Trash, stat err = %v", paths[1], err)
	}
}

// TestRemoveCountsReclaimedSpace removes one row and checks that its size is
// counted as reclaimed while the reclaimable total stays the same. Like
// TestRemoveKeepsCleanableFilesInSync it only runs on Linux, with the Trash in
// a temp dir. Exclude isn't covered: it saves to the user config, whose
// location is fixed when the package loads.
func TestRemoveCountsReclaimedSpace(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs a Trash that can be redirected to a temp dir")
	}
	dataHome, err := filepath.Abs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", dataHome)

	dir := t.TempDir()
	var files []clean.CleanableFile
	var rows []table.Row
	for i, name := range []string{"a", "b"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		size := int64(10 * (i + 1))
		files = append(files, clean.CleanableFile{Path: path, Size: size, PathsToRemove: []string{path}})
		rows = append(rows, table.Row{path, "", ""})
	}

	tbl := table.New(
		table.WithColumns([]table.Column{{Title: "Folder", Width: 80}, {Title: "Size", Width: 8}, {Title: "Last Used", Width: 20}}),
		table.WithRows(rows),
		table.WithFocused(true),
		table.WithHeight(10),
	)
	tbl.SetCursor(1)
	m := model{table: tbl, cleanableFiles: files, total: 30, inProgressWg: &sync.WaitGroup{}}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
	m.inProgressWg.Wait()
	got := updated.(model)

	if got.totalReclaimed != 20 {
		t.Errorf("totalReclaimed = %d, want 20", got.totalReclaimed)
	}
	if got.total != 30 {
		t.Errorf("total = %d, want 30", got.total)
	}
}

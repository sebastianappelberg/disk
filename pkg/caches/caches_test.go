package caches

import (
	"github.com/sebastianappelberg/disk/pkg/storage"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var (
	now      = time.Now().Truncate(time.Second)
	old      = now.AddDate(0, 0, -60)
	recent   = now.AddDate(0, 0, -5)
	cutoff   = now.AddDate(0, 0, -30)
	twoMB    = int64(2 * storage.MegaByte)
	halfAMeg = int64(storage.MegaByte / 2)
)

// writeFile creates a (sparse) file of the given size and modification time, creating parent folders as needed.
func writeFile(t *testing.T, path string, size int64, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	setModTime(t, path, modTime)
}

func setModTime(t *testing.T, path string, modTime time.Time) {
	t.Helper()
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}

// tempDir returns a new temporary folder with symlinks resolved (on macOS the temp folder is under the /var symlink),
// since locations reached through a symlink are skipped.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func analyze(locations ...string) map[string]storage.File {
	analyzer := NewAnalyzer(
		WithLocations(locations),
		WithSizeFilter(1),
		WithMinAgeFilter(cutoff),
	)
	result := make(map[string]storage.File)
	for _, f := range analyzer.Analyze() {
		result[f.GetPath()] = f
	}
	return result
}

func TestAnalyze(t *testing.T) {
	root := tempDir(t)
	caches := filepath.Join(root, "Caches")
	logs := filepath.Join(root, "Logs")

	// Big and untouched for 60 days: included.
	writeFile(t, filepath.Join(caches, "stale", "data.bin"), twoMB, old)
	setModTime(t, filepath.Join(caches, "stale"), old)
	// Big, old folder, but a file deep inside was written recently: still in use, excluded.
	writeFile(t, filepath.Join(caches, "in-use", "old.bin"), twoMB, old)
	writeFile(t, filepath.Join(caches, "in-use", "a", "b", "fresh.bin"), 10, recent)
	setModTime(t, filepath.Join(caches, "in-use", "a", "b"), old)
	setModTime(t, filepath.Join(caches, "in-use", "a"), old)
	setModTime(t, filepath.Join(caches, "in-use"), old)
	// Old but below the 1MB minimum size: excluded.
	writeFile(t, filepath.Join(caches, "small", "data.bin"), halfAMeg, old)
	setModTime(t, filepath.Join(caches, "small"), old)
	// Big, old files but the folder itself was modified recently (e.g. an entry was deleted): excluded.
	writeFile(t, filepath.Join(caches, "young", "data.bin"), twoMB, old)
	setModTime(t, filepath.Join(caches, "young"), recent)
	// A loose file directly in a location is a candidate too.
	writeFile(t, filepath.Join(logs, "big.log"), twoMB, old)
	// Folders in a second location are candidates too.
	writeFile(t, filepath.Join(logs, "App", "old.log"), twoMB, old)
	setModTime(t, filepath.Join(logs, "App"), old)
	// Symlinks are never candidates.
	if err := os.Symlink(filepath.Join(caches, "stale"), filepath.Join(caches, "link")); err != nil {
		t.Fatal(err)
	}

	result := analyze(caches, logs, filepath.Join(root, "missing"))

	want := map[string]int64{
		filepath.Join(caches, "stale"): twoMB,
		filepath.Join(logs, "App"):     twoMB,
		filepath.Join(logs, "big.log"): twoMB,
	}
	if len(result) != len(want) {
		t.Errorf("got %d candidates %v; want %d", len(result), keys(result), len(want))
	}
	for path, size := range want {
		f, ok := result[path]
		if !ok {
			t.Errorf("missing candidate %q", path)
			continue
		}
		if f.Size != size {
			t.Errorf("%q size = %d; want %d", path, f.Size, size)
		}
		if !f.ModTime.Equal(old) {
			t.Errorf("%q last used = %v; want %v", path, f.ModTime, old)
		}
	}
}

func TestAnalyzeAgeUsesNewestModification(t *testing.T) {
	root := tempDir(t)
	// The newest file is 40 days old, everything else 60: included with a 30 day limit, but last used is 40 days ago.
	fortyDays := now.AddDate(0, 0, -40)
	writeFile(t, filepath.Join(root, "app", "a.bin"), twoMB, old)
	writeFile(t, filepath.Join(root, "app", "sub", "b.bin"), 10, fortyDays)
	setModTime(t, filepath.Join(root, "app", "sub"), old)
	setModTime(t, filepath.Join(root, "app"), old)

	result := analyze(root)
	f, ok := result[filepath.Join(root, "app")]
	if !ok {
		t.Fatalf("missing candidate, got %v", keys(result))
	}
	if !f.ModTime.Equal(fortyDays) {
		t.Errorf("last used = %v; want %v", f.ModTime, fortyDays)
	}
}

func TestAnalyzeSkipsSymlinkedLocations(t *testing.T) {
	root := tempDir(t)
	// Old personal files that must never be offered as cache entries.
	documents := filepath.Join(root, "Documents")
	writeFile(t, filepath.Join(documents, "Thesis", "thesis.pdf"), twoMB, old)
	setModTime(t, filepath.Join(documents, "Thesis"), old)
	// The location itself is a symlink, e.g. ~/.cache -> ~/Documents.
	linkedLocation := filepath.Join(root, "home", ".cache")
	if err := os.MkdirAll(filepath.Dir(linkedLocation), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(documents, linkedLocation); err != nil {
		t.Fatal(err)
	}
	// A parent of the location is a symlink, e.g. ~/Library -> a folder that contains Documents.
	linkedParent := filepath.Join(root, "home", "Library")
	if err := os.Symlink(root, linkedParent); err != nil {
		t.Fatal(err)
	}

	result := analyze(linkedLocation, filepath.Join(linkedParent, "Documents"))
	if len(result) != 0 {
		t.Errorf("got candidates %v through symlinked locations; want none", keys(result))
	}
	// Sanity check: the same folder is a candidate when it's a real cache location.
	if result := analyze(documents); len(result) != 1 {
		t.Errorf("got candidates %v; want the Thesis folder", keys(result))
	}
}

func TestAnalyzeSkipsIncompleteEntries(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read folders without read permission")
	}
	root := tempDir(t)
	// Enough old, readable data, but a recent file below an unreadable folder: its last use is unknown.
	writeFile(t, filepath.Join(root, "app", "old.bin"), twoMB, old)
	locked := filepath.Join(root, "app", "locked")
	writeFile(t, filepath.Join(locked, "fresh.bin"), 10, recent)
	setModTime(t, locked, old)
	setModTime(t, filepath.Join(root, "app"), old)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	if result := analyze(root); len(result) != 0 {
		t.Errorf("got candidates %v; want none", keys(result))
	}
}

func TestAnalyzeWithoutLocations(t *testing.T) {
	if files := NewAnalyzer(WithLocations(nil)).Analyze(); len(files) != 0 {
		t.Errorf("got %d candidates; want none", len(files))
	}
}

func keys(m map[string]storage.File) []string {
	var result []string
	for k := range m {
		result = append(result, k)
	}
	return result
}

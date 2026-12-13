package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, path string, size int, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}

func setModTime(t *testing.T, path string, modTime time.Time) {
	t.Helper()
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}

func TestGetUsage(t *testing.T) {
	old := time.Now().AddDate(0, -6, 0).Truncate(time.Second)
	recent := time.Now().AddDate(0, 0, -2).Truncate(time.Second)

	root := t.TempDir()
	dir := filepath.Join(root, "app")
	writeFile(t, filepath.Join(dir, "a.bin"), 100, old)
	writeFile(t, filepath.Join(dir, "nested", "deeper", "b.bin"), 250, recent)
	setModTime(t, filepath.Join(dir, "nested", "deeper"), old)
	setModTime(t, filepath.Join(dir, "nested"), old)
	setModTime(t, dir, old)

	size, lastModified, err := GetUsage(dir)
	if err != nil {
		t.Fatal(err)
	}
	if size != 350 {
		t.Errorf("size = %d; want 350", size)
	}
	if !lastModified.Equal(recent) {
		t.Errorf("lastModified = %v; want the deep file's %v", lastModified, recent)
	}
}

func TestGetUsageFile(t *testing.T) {
	modTime := time.Now().AddDate(0, -1, 0).Truncate(time.Second)
	path := filepath.Join(t.TempDir(), "file.log")
	writeFile(t, path, 42, modTime)

	size, lastModified, err := GetUsage(path)
	if err != nil || size != 42 || !lastModified.Equal(modTime) {
		t.Errorf("GetUsage = (%d, %v, %v); want (42, %v, nil)", size, lastModified, err, modTime)
	}
}

func TestGetUsageMissing(t *testing.T) {
	size, lastModified, err := GetUsage(filepath.Join(t.TempDir(), "missing"))
	if err == nil || size != 0 || !lastModified.IsZero() {
		t.Errorf("GetUsage = (%d, %v, %v); want (0, zero time, error)", size, lastModified, err)
	}
}

func TestGetUsageUnreadableSubfolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read folders without read permission")
	}
	dir := filepath.Join(t.TempDir(), "app")
	writeFile(t, filepath.Join(dir, "old.bin"), 100, time.Now().AddDate(0, -6, 0))
	locked := filepath.Join(dir, "locked")
	writeFile(t, filepath.Join(locked, "fresh.bin"), 10, time.Now())
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	if _, _, err := GetUsage(dir); !errors.Is(err, ErrIncompleteUsage) {
		t.Errorf("GetUsage error = %v; want %v", err, ErrIncompleteUsage)
	}
}

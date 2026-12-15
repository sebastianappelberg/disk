//go:build linux

package trash

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// newTrashHome points XDG_DATA_HOME at a temp dir and returns the Trash path
// inside it. The Trash itself is not created.
func newTrashHome(t *testing.T) string {
	t.Helper()
	dataHome := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataHome)
	return filepath.Join(dataHome, "Trash")
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// assertTrashInfo checks infoPath records origPath, URL-escaped as the spec requires.
func assertTrashInfo(t *testing.T, infoPath, origPath string) {
	t.Helper()
	escaped := (&url.URL{Path: origPath}).EscapedPath()
	want := regexp.MustCompile(`^\[Trash Info\]\nPath=` + regexp.QuoteMeta(escaped) +
		`\nDeletionDate=\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\n$`)
	if got := readFile(t, infoPath); !want.MatchString(got) {
		t.Errorf("%s = %q, want match for %s", infoPath, got, want)
	}
}

func TestPutCreatesMissingTrash(t *testing.T) {
	trashDir := newTrashHome(t)
	src := filepath.Join(t.TempDir(), "a file.txt")
	writeFile(t, src, "data")

	if err := Put(src); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Errorf("source still exists: %v", err)
	}
	if got := readFile(t, filepath.Join(trashDir, "files", "a file.txt")); got != "data" {
		t.Errorf("trashed content = %q", got)
	}
	info := filepath.Join(trashDir, "info", "a file.txt.trashinfo")
	assertTrashInfo(t, info, src)
	// Spaces are URL-escaped in Path=.
	if got := readFile(t, info); !strings.Contains(got, "/a%20file.txt\n") {
		t.Errorf("Path= not escaped: %q", got)
	}
}

func TestPutSameNameTwice(t *testing.T) {
	trashDir := newTrashHome(t)
	first := filepath.Join(t.TempDir(), "same.txt")
	second := filepath.Join(t.TempDir(), "same.txt")
	writeFile(t, first, "first")
	writeFile(t, second, "second")

	if err := Put(first, second); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if got := readFile(t, filepath.Join(trashDir, "files", "same.txt")); got != "first" {
		t.Errorf("files/same.txt = %q, want first", got)
	}
	if got := readFile(t, filepath.Join(trashDir, "files", "same.txt.2")); got != "second" {
		t.Errorf("files/same.txt.2 = %q, want second", got)
	}
	assertTrashInfo(t, filepath.Join(trashDir, "info", "same.txt.trashinfo"), first)
	assertTrashInfo(t, filepath.Join(trashDir, "info", "same.txt.2.trashinfo"), second)
}

func TestPutLeavesExistingTrashItemsAlone(t *testing.T) {
	trashDir := newTrashHome(t)
	// An item in files/ without .trashinfo, and an unrelated file in info/
	// that the old JSON sidecar code would have truncated.
	writeFile(t, filepath.Join(trashDir, "files", "x"), "old item")
	writeFile(t, filepath.Join(trashDir, "info", "x.2.trashinfo"), "old info")
	writeFile(t, filepath.Join(trashDir, "files", "x.metadata.json"), "unrelated")

	src := filepath.Join(t.TempDir(), "x")
	writeFile(t, src, "new")
	if err := Put(src); err != nil {
		t.Fatalf("Put: %v", err)
	}

	for path, want := range map[string]string{
		filepath.Join(trashDir, "files", "x"):               "old item",
		filepath.Join(trashDir, "info", "x.2.trashinfo"):    "old info",
		filepath.Join(trashDir, "files", "x.metadata.json"): "unrelated",
		filepath.Join(trashDir, "files", "x.3"):             "new",
	} {
		if got := readFile(t, path); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	assertTrashInfo(t, filepath.Join(trashDir, "info", "x.3.trashinfo"), src)
	if _, err := os.Lstat(filepath.Join(trashDir, "info", "x.trashinfo")); !os.IsNotExist(err) {
		t.Errorf("unexpected info/x.trashinfo: %v", err)
	}
}

func TestPutMissingSourceRemovesReservation(t *testing.T) {
	trashDir := newTrashHome(t)
	err := Put(filepath.Join(t.TempDir(), "missing"))
	if !os.IsNotExist(err) {
		t.Fatalf("Put error = %v, want not-exist", err)
	}
	entries, _ := os.ReadDir(filepath.Join(trashDir, "info"))
	if len(entries) != 0 {
		t.Errorf("info/ has leftover entries: %v", entries)
	}
}

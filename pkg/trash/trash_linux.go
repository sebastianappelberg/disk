//go:build linux

// Package trash.
//
// On Linux, items are moved to the user's home Trash as described by the
// FreeDesktop.org Trash specification, so desktop file managers can list and
// restore them: https://specifications.freedesktop.org/trash-spec/latest/
package trash

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Put moves the given files or directories to the user's home Trash
// ($XDG_DATA_HOME/Trash, or ~/.local/share/Trash), creating it if needed.
// It stops at the first path that cannot be moved and returns its error.
func Put(paths ...string) error {
	trashDir, err := homeTrashDir()
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := put(trashDir, path); err != nil {
			return err
		}
	}
	return nil
}

// homeTrashDir returns the home Trash directory and makes sure its files/
// and info/ subdirectories exist.
func homeTrashDir() (string, error) {
	dataHome := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(dataHome) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	trashDir := filepath.Join(dataHome, "Trash")
	for _, sub := range []string{"files", "info"} {
		if err := os.MkdirAll(filepath.Join(trashDir, sub), 0o700); err != nil {
			return "", err
		}
	}
	return trashDir, nil
}

func put(trashDir, path string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	name, infoPath, err := reserveName(trashDir, absPath)
	if err != nil {
		return err
	}
	if err := os.Rename(absPath, filepath.Join(trashDir, "files", name)); err != nil {
		_ = os.Remove(infoPath)
		if errors.Is(err, syscall.EXDEV) {
			return fmt.Errorf("cannot move %s to the Trash: it is on a different filesystem than %s", absPath, trashDir)
		}
		return err
	}
	return nil
}

// reserveName picks a name that is free in both files/ and info/, and claims
// it by creating info/<name>.trashinfo exclusively. Clashing names get a
// numeric suffix: name, name.2, name.3, ...
func reserveName(trashDir, absPath string) (name, infoPath string, err error) {
	base := filepath.Base(absPath)
	info := trashInfo(absPath, time.Now())
	for i := 1; ; i++ {
		name = base
		if i > 1 {
			name = base + "." + strconv.Itoa(i)
		}
		// Skip names already used in files/, e.g. by an item without .trashinfo.
		if _, err := os.Lstat(filepath.Join(trashDir, "files", name)); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return "", "", err
			}
			continue
		}
		infoPath = filepath.Join(trashDir, "info", name+".trashinfo")
		f, err := os.OpenFile(infoPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		_, err = f.WriteString(info)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(infoPath)
			return "", "", err
		}
		return name, infoPath, nil
	}
}

// trashInfo returns the contents of a .trashinfo file for absPath.
func trashInfo(absPath string, deletedAt time.Time) string {
	return "[Trash Info]\n" +
		"Path=" + (&url.URL{Path: absPath}).EscapedPath() + "\n" +
		"DeletionDate=" + deletedAt.Format("2006-01-02T15:04:05") + "\n"
}

package storage

import (
	"errors"
	"os"
	"time"
)

// ErrIncompleteUsage is returned by GetUsage when part of the walked tree couldn't be read, so neither the size nor the
// last modification time can be trusted.
var ErrIncompleteUsage = errors.New("part of the folder couldn't be read")

// GetUsage returns the total size of path and the most recent modification time of path itself or anything inside
// it. Both values are gathered in the same walk.
//
// Unlike SizeCalculator.GetSize the result is never cached: that cache is keyed on the folder's own modification
// time, which doesn't change when files deeper down are modified, so it can't be used to tell when a folder was
// last used.
//
// Symlinks are not followed. An error is returned if path, or anything inside it, couldn't be read.
func GetUsage(path string) (size int64, lastModified time.Time, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, time.Time{}, err
	}
	lastModified = info.ModTime()
	if !info.IsDir() {
		return info.Size(), lastModified, nil
	}
	// A fresh walker per call: walkers share a WaitGroup, so concurrent walks on one walker would wait for each other.
	walker := NewFileWalker[File](
		WithDecisionFilter[File](IdentityFilter),
		WithMapper(IdentityMapper),
	)
	for file := range walker.GetFiles(path) {
		if !file.IsDir {
			size += file.Size
		}
		if file.ModTime.After(lastModified) {
			lastModified = file.ModTime
		}
	}
	if walker.Incomplete() {
		return size, lastModified, ErrIncompleteUsage
	}
	return size, lastModified, nil
}

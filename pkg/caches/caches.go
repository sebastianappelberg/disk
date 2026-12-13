// Package caches suggests regenerable OS-level caches, logs and developer data for removal.
//
// Each immediate child of a cache location, file or folder, is its own candidate. Because tools rewrite deep inside
// their cache folder without touching the folder itself, a candidate's last use is the most recent modification time
// of anything inside it, not the folder's own modification time.
package caches

import (
	"github.com/sebastianappelberg/disk/pkg/storage"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// DefaultMinAge is the default number of days nothing inside a cache entry may have been modified.
const DefaultMinAge = 30

const (
	defaultMinSize = 50 * storage.MegaByte
	// Limits how many candidates are walked at the same time. Each walk is itself parallel.
	maxConcurrentWalks = 8
)

type AnalyzerOption func(*Analyzer)

// WithLocations replaces the default, OS-specific, cache locations.
func WithLocations(locations []string) AnalyzerOption {
	return func(a *Analyzer) {
		a.locations = locations
	}
}

// WithMinAgeFilter only includes candidates that haven't been modified since minAge.
func WithMinAgeFilter(minAge time.Time) AnalyzerOption {
	return func(a *Analyzer) {
		a.minAge = minAge
	}
}

// WithSizeFilter only includes candidates of at least size megabytes.
func WithSizeFilter(size int) AnalyzerOption {
	return func(a *Analyzer) {
		if size >= 0 {
			a.minSize = int64(size) * storage.MegaByte
		}
	}
}

type Analyzer struct {
	locations []string
	minSize   int64
	minAge    time.Time
}

func NewAnalyzer(options ...AnalyzerOption) *Analyzer {
	a := &Analyzer{
		locations: defaultLocations(),
		minSize:   defaultMinSize,
		minAge:    time.Now().AddDate(0, 0, -DefaultMinAge),
	}
	for _, option := range options {
		option(a)
	}
	return a
}

// Locations returns the cache locations whose immediate children are analyzed.
func (a *Analyzer) Locations() []string {
	return a.locations
}

// Analyze returns the immediate children of every cache location that are at least the minimum size and haven't been
// modified since the minimum age, sorted by path.
//
// Skipped are: locations that are missing, unreadable or reached through a symlink (e.g. ~/.cache linking to a folder of
// personal files), symlinks inside a location, and entries that couldn't be read completely, since their size and last
// use would be unreliable.
func (a *Analyzer) Analyze() []storage.File {
	var candidates []storage.File
	for _, location := range a.locations {
		if !resolvesToItself(location) {
			continue
		}
		entries, err := os.ReadDir(location)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			candidates = append(candidates, storage.File{Base: filepath.Clean(location), Name: e.Name(), IsDir: e.IsDir()})
		}
	}

	var wg sync.WaitGroup
	semaphore := make(chan struct{}, maxConcurrentWalks)
	complete := make([]bool, len(candidates))
	for i := range candidates {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			f := &candidates[i]
			var err error
			f.Size, f.ModTime, err = storage.GetUsage(f.GetPath())
			complete[i] = err == nil
		}(i)
	}
	wg.Wait()

	var files []storage.File
	for i, f := range candidates {
		if complete[i] && f.Size >= a.minSize && f.ModTime.Before(a.minAge) {
			files = append(files, f)
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].GetPath() < files[j].GetPath()
	})
	return files
}

// resolvesToItself reports whether path is absolute and neither it nor any of its parents is a symlink.
func resolvesToItself(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && resolved == filepath.Clean(path)
}

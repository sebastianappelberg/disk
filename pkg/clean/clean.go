package clean

import (
	"github.com/sebastianappelberg/disk/pkg/caches"
	"github.com/sebastianappelberg/disk/pkg/clutter"
	"github.com/sebastianappelberg/disk/pkg/config"
	"github.com/sebastianappelberg/disk/pkg/games"
	"github.com/sebastianappelberg/disk/pkg/media"
	"github.com/sebastianappelberg/disk/pkg/trash"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Args struct {
	Root        string
	MinAge      int
	MinSize     int
	MaxPlaytime int
	// CacheMinAge is the minimum number of days since anything inside an OS cache entry was modified. When nil,
	// caches.DefaultMinAge is used.
	CacheMinAge *int
}

// cacheMinAge returns the configured cache age in days, or caches.DefaultMinAge when it's omitted.
func (a Args) cacheMinAge() int {
	if a.CacheMinAge == nil {
		return caches.DefaultMinAge
	}
	return *a.CacheMinAge
}

type CleanableFile struct {
	Path          string
	ModTime       time.Time
	Size          int64
	PathsToRemove []string
}

// Removable is to be implemented by any file
type Removable interface {
	// GetPaths returns the paths to the files that needs to be deleted to "fully" delete the given file.
	GetPaths() []string
}

func (f CleanableFile) Remove() error {
	return trash.Put(f.PathsToRemove...)
}

func (f CleanableFile) Exclude() {
	config.ExcludeFolder(f.Path)
}

func Clean(args Args) []CleanableFile {
	minAge := time.Now().AddDate(0, 0, -args.MinAge)
	clutterAnalyzer := clutter.NewAnalyzer(
		clutter.WithSizeFilter(args.MinSize),
		clutter.WithMinAgeFilter(minAge),
	)
	gamesAnalyzer := games.NewAnalyzer(
		games.WithMaxPlaytime(time.Duration(args.MaxPlaytime)*time.Hour),
		games.WithLastPlayedBefore(minAge),
	)
	cacheAnalyzer := caches.NewAnalyzer(
		caches.WithSizeFilter(args.MinSize),
		caches.WithMinAgeFilter(time.Now().AddDate(0, 0, -args.cacheMinAge())),
	)
	mediaAnalyzer := media.NewAnalyzer()
	files := clutterAnalyzer.Analyze(args.Root)
	// TODO: Could probably get all analyzers on the same format.
	var cleanables []CleanableFile
	for _, file := range files {
		cleanables = append(cleanables, CleanableFile{
			Path:          file.GetPath(),
			ModTime:       file.ModTime,
			Size:          file.Size,
			PathsToRemove: file.GetPaths(),
		})
	}
	gms, err := gamesAnalyzer.Analyze()
	if err == nil {
		for _, g := range gms {
			cleanables = append(cleanables, CleanableFile{
				Path:          g.Path,
				ModTime:       g.LastPlayed,
				Size:          g.Size,
				PathsToRemove: g.GetPaths(),
			})
		}
	}
	mediaFiles := mediaAnalyzer.Analyze(args.Root)
	for _, file := range mediaFiles {
		cleanables = append(cleanables, CleanableFile{
			Path:          file.GetPath(),
			ModTime:       file.ModTime,
			Size:          file.Size,
			PathsToRemove: file.GetPaths(),
		})
	}
	// OS caches are always analyzed, regardless of args.Root.
	var cacheRows []CleanableFile
	for _, file := range cacheAnalyzer.Analyze() {
		cacheRows = append(cacheRows, CleanableFile{
			Path:          file.GetPath(),
			ModTime:       file.ModTime,
			Size:          file.Size,
			PathsToRemove: file.GetPaths(),
		})
	}
	return combine(cleanables, cacheRows, cacheAnalyzer.Locations(), config.UserExcludedFolders)
}

// combine merges the rows of the path based analyzers with the cache rows:
//  1. Rows that are, contain or are inside a cache location are dropped: the cache analyzer alone decides what's
//     suggested there, with its own age rule, and suggests every entry of a location separately. Paths are compared
//     canonically, so a relative scan or a scan through a symlinked home folder is matched too.
//  2. Rows whose removal is already covered by another row are dropped, see dedupe.
//  3. Rows whose path was excluded by the user are dropped, matching the exact path as before.
func combine(rows, cacheRows []CleanableFile, cacheLocations []string, excluded config.FolderSet) []CleanableFile {
	var locations []string
	for _, location := range cacheLocations {
		locations = append(locations, canonicalPath(location))
	}
	var result []CleanableFile
	for _, row := range rows {
		if len(locations) == 0 || !overlapsAny(canonicalPaths(removalPaths(row)), locations) {
			result = append(result, row)
		}
	}
	result = dedupe(append(result, cacheRows...))

	var filtered []CleanableFile
	for _, row := range result {
		if !excluded[row.Path] {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

// dedupe drops every row whose removal paths are all already removed by a row that's kept, keeping the order of the
// remaining rows. That covers rows inside another row, e.g. a clutter folder inside a cache entry, and exact
// duplicates, of which the first is kept. Rows that share a path but remove different things, like two Steam games
// sharing an install folder with separate manifests, are both kept.
//
// Paths are compared as absolute paths by whole path elements, so /a/b is not considered to be inside /a/bc.
func dedupe(files []CleanableFile) []CleanableFile {
	paths := make([][]string, len(files))
	shortest := make([]int, len(files))
	for i, file := range files {
		for _, path := range removalPaths(file) {
			path = absPath(path)
			paths[i] = append(paths[i], path)
			if shortest[i] == 0 || len(path) < shortest[i] {
				shortest[i] = len(path)
			}
		}
	}
	// A row can only be covered by rows with a path at most as long as its shortest, so visit those first.
	order := make([]int, len(files))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return shortest[order[a]] < shortest[order[b]]
	})

	removed := make(map[string]bool)
	keep := make([]bool, len(files))
	for _, i := range order {
		covered := len(paths[i]) > 0
		for _, path := range paths[i] {
			if !removed[path] && !hasAncestorIn(path, removed) {
				covered = false
				break
			}
		}
		if covered {
			continue
		}
		keep[i] = true
		for _, path := range paths[i] {
			removed[path] = true
		}
	}

	var result []CleanableFile
	for i, file := range files {
		if keep[i] {
			result = append(result, file)
		}
	}
	return result
}

// removalPaths returns the paths removing file would remove, falling back to its displayed path.
func removalPaths(file CleanableFile) []string {
	if len(file.PathsToRemove) > 0 {
		return file.PathsToRemove
	}
	return []string{file.Path}
}

// absPath returns the cleaned absolute form of path, or the cleaned path if it can't be made absolute.
func absPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return abs
}

// canonicalPath returns path with symlinks resolved, or its cleaned absolute form if it can't be resolved (e.g. because
// it doesn't exist anymore).
func canonicalPath(path string) string {
	// Make the path absolute first: for a relative path, EvalSymlinks would only resolve symlinks in the relative part,
	// not in the working folder, which can itself be reached through a symlink.
	path = absPath(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func canonicalPaths(paths []string) []string {
	result := make([]string, 0, len(paths))
	for _, path := range paths {
		result = append(result, canonicalPath(path))
	}
	return result
}

// overlapsAny reports whether any of paths is, contains or is inside any of others. All paths must be absolute.
func overlapsAny(paths, others []string) bool {
	for _, path := range paths {
		path = absPath(path)
		for _, other := range others {
			if path == other || isInside(path, other) || isInside(other, path) {
				return true
			}
		}
	}
	return false
}

// hasAncestorIn reports whether any proper ancestor of path is in paths.
func hasAncestorIn(path string, paths map[string]bool) bool {
	for {
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		if paths[parent] {
			return true
		}
		path = parent
	}
}

// isInside reports whether path is strictly inside dir. Both must be cleaned.
func isInside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == "." || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

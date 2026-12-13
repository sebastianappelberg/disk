package clean

import (
	"github.com/sebastianappelberg/disk/pkg/caches"
	"github.com/sebastianappelberg/disk/pkg/config"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func rows(paths ...string) []CleanableFile {
	var files []CleanableFile
	for _, p := range paths {
		p = filepath.FromSlash(p)
		files = append(files, CleanableFile{Path: p, PathsToRemove: []string{p}})
	}
	return files
}

func paths(files []CleanableFile) []string {
	result := []string{}
	for _, f := range files {
		result = append(result, filepath.ToSlash(f.Path))
	}
	return result
}

func TestDedupe(t *testing.T) {
	tests := []struct {
		name  string
		input []CleanableFile
		want  []string
	}{
		{
			name:  "nothing overlaps",
			input: rows("/src/a/node_modules", "/src/b/node_modules", "/games/Game1"),
			want:  []string{"/src/a/node_modules", "/src/b/node_modules", "/games/Game1"},
		},
		{
			name:  "row inside another row is dropped, regardless of order",
			input: rows("/src/a/node_modules/x/node_modules", "/src/a/node_modules", "/src/a/node_modules/y/dist"),
			want:  []string{"/src/a/node_modules"},
		},
		{
			name:  "sibling with a common name prefix is not inside",
			input: rows("/src/a/build", "/src/a/build2", "/src/a/buildx/out"),
			want:  []string{"/src/a/build", "/src/a/build2", "/src/a/buildx/out"},
		},
		{
			name:  "clutter row inside a cache row is dropped",
			input: rows("/home/me/Library/Caches/JetBrains/IntelliJ/caches", "/home/me/Library/Caches/JetBrains"),
			want:  []string{"/home/me/Library/Caches/JetBrains"},
		},
		{
			name:  "trailing separators are ignored when comparing",
			input: rows("/src/a/", "/src/a/dist"),
			want:  []string{"/src/a/"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := paths(dedupe(tt.input))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dedupe() = %v; want %v", got, tt.want)
			}
		})
	}
}

func TestDedupeExactDuplicatesKeepFirst(t *testing.T) {
	input := []CleanableFile{
		{Path: "/src/a/dist", Size: 1, PathsToRemove: []string{"/src/a/dist"}},
		{Path: "/src/a/dist", Size: 2, PathsToRemove: []string{"/src/a/dist"}},
	}
	got := dedupe(input)
	if len(got) != 1 || got[0].Size != 1 {
		t.Errorf("dedupe() = %+v; want only the first row", got)
	}
}

func TestDedupeKeepsRowsWithDifferentRemovals(t *testing.T) {
	steam := filepath.FromSlash("/steam/steamapps")
	install := filepath.Join(steam, "common", "Half-Life")
	halfLife := CleanableFile{Path: install, PathsToRemove: []string{install, filepath.Join(steam, "appmanifest_70.acf")}}
	counterStrike := CleanableFile{Path: install, PathsToRemove: []string{install, filepath.Join(steam, "appmanifest_10.acf")}}
	// A row whose removals are all covered by another row is still dropped.
	installOnly := CleanableFile{Path: install, PathsToRemove: []string{install}}

	got := dedupe([]CleanableFile{halfLife, counterStrike, installOnly})
	if len(got) != 2 || !reflect.DeepEqual(got[0], halfLife) || !reflect.DeepEqual(got[1], counterStrike) {
		t.Errorf("dedupe() = %+v; want both games", got)
	}
}

func TestCombine(t *testing.T) {
	home := filepath.FromSlash("/home/me")
	locations := []string{
		filepath.Join(home, "Library", "Caches"),
		filepath.Join(home, "Library", "Developer", "Xcode", "DerivedData"),
		filepath.Join(home, ".cache"),
	}
	tests := []struct {
		name      string
		rows      []CleanableFile
		cacheRows []CleanableFile
		excluded  config.FolderSet
		want      []string
	}{
		{
			name:      "row equal to a cache location yields to the cache rows",
			rows:      rows("/home/me/.cache", "/home/me/Library/Developer/Xcode/DerivedData"),
			cacheRows: rows("/home/me/.cache/uv", "/home/me/Library/Developer/Xcode/DerivedData/App-abc"),
			want:      []string{"/home/me/.cache/uv", "/home/me/Library/Developer/Xcode/DerivedData/App-abc"},
		},
		{
			name:      "row containing a cache location yields to the cache rows",
			rows:      rows("/home/me/Library"),
			cacheRows: rows("/home/me/Library/Caches/Homebrew"),
			want:      []string{"/home/me/Library/Caches/Homebrew"},
		},
		{
			name: "row inside a cache location is dropped even without a cache row for its entry",
			// E.g. an old ~/Library/Caches/cache folder that the cache analyzer rejected because it's still in use.
			rows: rows("/home/me/Library/Caches/cache", "/home/me/src/app/node_modules"),
			want: []string{"/home/me/src/app/node_modules"},
		},
		{
			name:      "exact exclusions still apply to every row",
			rows:      rows("/home/me/src/app/node_modules"),
			cacheRows: rows("/home/me/.cache/uv", "/home/me/.cache/pip"),
			excluded:  config.FolderSet{"/home/me/src/app/node_modules": true, "/home/me/.cache/uv": true},
			want:      []string{"/home/me/.cache/pip"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := paths(combine(tt.rows, tt.cacheRows, locations, tt.excluded))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("combine() = %v; want %v", got, tt.want)
			}
		})
	}
}

func TestCombineRelativeScan(t *testing.T) {
	// `disk clean .` run from the home folder: clutter rows are relative, cache locations and rows absolute.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	location := filepath.Join(cwd, ".cache")
	clutterRows := rows("./.cache", "./src/app/node_modules", "./.cache/huggingface/cache")
	cacheRows := rows(filepath.Join(location, "uv"))
	excluded := config.FolderSet{"./src/app/node_modules": true}

	got := paths(combine(clutterRows, cacheRows, []string{location}, excluded))
	want := []string{filepath.ToSlash(filepath.Join(location, "uv"))}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("combine() = %v; want %v", got, want)
	}
}

func TestCacheMinAgeDefault(t *testing.T) {
	if got := (Args{}).cacheMinAge(); got != caches.DefaultMinAge {
		t.Errorf("omitted CacheMinAge = %d; want %d", got, caches.DefaultMinAge)
	}
	zero := 0
	if got := (Args{CacheMinAge: &zero}).cacheMinAge(); got != 0 {
		t.Errorf("explicit CacheMinAge 0 = %d; want 0", got)
	}
}

func TestCombineExactExclusionsForOtherRows(t *testing.T) {
	// ./node_modules was excluded while scanning project A. Scanning project B by absolute path from inside B must
	// still show B's node_modules, as it did before cache rows existed.
	projectB, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	excluded := config.FolderSet{"./node_modules": true}
	nodeModulesB := filepath.Join(projectB, "node_modules")
	cacheLocations := []string{filepath.FromSlash("/home/me/.cache")}

	got := paths(combine(rows(nodeModulesB, "./node_modules"), nil, cacheLocations, excluded))
	want := []string{filepath.ToSlash(nodeModulesB)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("combine() = %v; want %v", got, want)
	}
}

func TestCombineThroughSymlinkedHome(t *testing.T) {
	// `disk clean .` run from a home folder reached through a symlink: the scanned paths go through the alias, the cache
	// locations don't.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	for _, dir := range []string{
		filepath.Join(home, ".cache", "uv"),
		filepath.Join(home, "Library", "Caches", "App", "cache"),
		filepath.Join(home, "src", "app", "node_modules"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(home, alias); err != nil {
		t.Fatal(err)
	}
	chdir(t, alias)

	locations := []string{filepath.Join(home, ".cache"), filepath.Join(home, "Library", "Caches")}
	cacheRows := rows(filepath.Join(home, ".cache", "uv"))
	clutterRows := rows(
		"./.cache",
		// Rejected by the cache analyzer (e.g. App is still in use), so it must not come back through clutter.
		filepath.Join(alias, "Library", "Caches", "App", "cache"),
		"./src/app/node_modules",
	)

	got := paths(combine(clutterRows, cacheRows, locations, nil))
	want := []string{"./src/app/node_modules", filepath.ToSlash(filepath.Join(home, ".cache", "uv"))}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("combine() = %v; want %v", got, want)
	}
}

// chdir changes the working folder to dir, with PWD set like a shell would, for the duration of the test.
func chdir(t *testing.T, dir string) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PWD", dir)
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Fatal(err)
		}
	})
}

package games

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// vdfString quotes s as a VDF string value, escaping backslashes (e.g. in Windows paths) and quotes.
func vdfString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newFakeSteam creates a Steam installation with one game in its own library. It also lists:
//   - an unavailable library (e.g. a disconnected drive),
//   - a library where two apps share one install folder and the recently played app's
//     manifest is truncated, so that folder must not be offered for cleanup.
func newFakeSteam(t *testing.T) string {
	t.Helper()
	steam := t.TempDir()
	missingLibrary := filepath.Join(t.TempDir(), "unplugged")
	sharedLibrary := t.TempDir()

	writeFile(t, filepath.Join(steam, "steamapps", "libraryfolders.vdf"), `"libraryfolders"
{
	"0"
	{
		"path"		`+vdfString(steam)+`
		"totalsize"		"2048"
	}
	"1"
	{
		"path"		`+vdfString(missingLibrary)+`
		"totalsize"		"456"
	}
	"2"
	{
		"path"		`+vdfString(sharedLibrary)+`
		"totalsize"		"4096"
	}
}
`)
	writeFile(t, filepath.Join(steam, "steamapps", "appmanifest_440.acf"), `"AppState"
{
	"appid"		"440"
	"name"		"Team Fortress 2"
	"installdir"		"Team Fortress 2"
	"SizeOnDisk"		"2048"
}
`)
	writeFile(t, filepath.Join(sharedLibrary, "steamapps", "appmanifest_10.acf"), `"AppState"
{
	"appid"		"10"
	"name"		"Counter-Strike"
	"installdir"		"Half-Life"
	"SizeOnDisk"		"4096"
}
`)
	writeFile(t, filepath.Join(sharedLibrary, "steamapps", "appmanifest_70.acf"), `"AppState"
{
	"appid"		"70"
`)
	writeFile(t, filepath.Join(steam, "config", "loginusers.vdf"), `"users"
{
	"76561197960265729"
	{
		"AccountName"		"someone"
	}
}
`)
	// localconfig.vdf lives under the SteamID3 form of the user id above.
	writeFile(t, filepath.Join(steam, "userdata", "1", "config", "localconfig.vdf"), `"UserLocalConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"Apps"
				{
					"440"
					{
						"LastPlayed"		"1600000000"
						"Playtime"		"90"
					}
					"70"
					{
						"LastPlayed"		"`+strconv.FormatInt(time.Now().Unix(), 10)+`"
						"Playtime"		"6000"
					}
				}
			}
		}
	}
}
`)
	return steam
}

func TestGetSteamGames(t *testing.T) {
	steam := newFakeSteam(t)

	games, err := getSteamGames(steam)
	if err != nil {
		t.Fatalf("getSteamGames: %v", err)
	}
	if len(games) != 1 {
		t.Fatalf("expected 1 game (missing library and library with an unreadable manifest skipped), got %d: %+v", len(games), games)
	}
	g := games[0]
	want := SteamGame{
		AppId:        "440",
		Name:         "Team Fortress 2",
		Path:         filepath.Join(steam, "steamapps", "common", "Team Fortress 2"),
		ManifestPath: filepath.Join(steam, "steamapps", "appmanifest_440.acf"),
		Playtime:     90 * time.Minute,
		Size:         2048,
		LastPlayed:   time.Unix(1600000000, 0),
	}
	if g != want {
		t.Errorf("got  %+v\nwant %+v", g, want)
	}
}

func TestGetSteamGamesMissingInstall(t *testing.T) {
	if _, err := getSteamGames(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected an error for a missing Steam installation")
	}
}

func TestDedupeByPath(t *testing.T) {
	low := SteamGame{AppId: "10", Path: "/common/Half-Life", Playtime: time.Minute}
	high := SteamGame{AppId: "70", Path: "/common/Half-Life", Playtime: time.Hour}
	other := SteamGame{AppId: "440", Path: "/common/TF2"}
	another := SteamGame{AppId: "620", Path: "/common/Portal 2"}

	tests := map[string][]SteamGame{
		"higher playtime first": {high, other, low, another},
		"higher playtime last":  {low, other, high, another},
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			got := dedupeByPath(input)
			want := []SteamGame{high, other, another}
			if len(got) != len(want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("index %d: got %+v, want %+v", i, got[i], want[i])
				}
			}
		})
	}
}

func TestReadGameConfigRejectsUnsafeInstallDir(t *testing.T) {
	dir := t.TempDir()
	for _, installDir := range []string{"", ".", "..", "../outside", "a/b", `a\b`, "/abs", "common/..", "*", "Half*", "Half-Lif?", " Half-Life", "Half-Life ", "Half-Life.", ".. "} {
		t.Run(installDir, func(t *testing.T) {
			path := filepath.Join(dir, "appmanifest_1.acf")
			writeFile(t, path, `"AppState"
{
	"appid"		"1"
	"installdir"		`+vdfString(installDir)+`
}
`)
			if g, err := readGameConfig(path); err == nil {
				t.Errorf("installdir %q accepted, game path %q", installDir, g.Path)
			}
		})
	}
}

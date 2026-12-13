//go:build linux

package games

import (
	"os"
	"path/filepath"
	"testing"
)

func skipIfSystemSteam(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("/usr/lib/steam"); err == nil {
		t.Skip("/usr/lib/steam exists on this machine")
	}
}

func TestGetSteamPathLocalShare(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	want := filepath.Join(home, ".local", "share", "Steam")
	if err := os.MkdirAll(want, 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := getSteamPath()
	if err != nil {
		t.Fatalf("getSteamPath: %v", err)
	}
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGetSteamPathPrefersDotSteam(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	want := filepath.Join(home, ".steam", "steam")
	for _, dir := range []string{want, filepath.Join(home, ".local", "share", "Steam")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	got, err := getSteamPath()
	if err != nil {
		t.Fatalf("getSteamPath: %v", err)
	}
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGetSteamPathNotInstalled(t *testing.T) {
	skipIfSystemSteam(t)
	t.Setenv("HOME", t.TempDir())

	if _, err := getSteamPath(); err == nil {
		t.Fatal("expected an error when Steam is not installed")
	}
}

func TestAnalyzeWithoutSteamReturnsError(t *testing.T) {
	skipIfSystemSteam(t)
	t.Setenv("HOME", t.TempDir())

	games, err := NewAnalyzer().Analyze()
	if err == nil {
		t.Fatal("expected an error when Steam is not installed")
	}
	if len(games) != 0 {
		t.Errorf("expected no games, got %+v", games)
	}
}

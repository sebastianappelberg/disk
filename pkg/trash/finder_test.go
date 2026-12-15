package trash

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeOsascript writes a shell script standing in for /usr/bin/osascript.
func fakeOsascript(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "osascript")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeFiles(t *testing.T, names ...string) []string {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for _, n := range names {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

// Awkward paths reach osascript exactly, as arguments after the fixed script.
func TestFinderPutPassesPathsAsArguments(t *testing.T) {
	// Create the stand-in first: it skips on Windows, which rejects these file names.
	out := filepath.Join(t.TempDir(), "args")
	bin := fakeOsascript(t, `for a in "$@"; do printf '%s\0' "$a"; done > "`+out+`"`)
	paths := writeFiles(t, "plain", `with "quotes" and spaces`, `x" & do shell script "echo pwned`, "ünïcödé 日本語", "new\nline")
	if err := finderPut(bin, time.Minute, paths); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if want := osascriptArgs(paths); !reflect.DeepEqual(got, want) {
		t.Errorf("osascript got %q, want %q", got, want)
	}
	if got := got[2*len(finderScript):]; !reflect.DeepEqual(got, paths) {
		t.Errorf("path arguments = %q, want %q", got, paths)
	}
}

func TestParseOsascriptError(t *testing.T) {
	exitErr := errors.New("exit status 1")
	tests := []struct {
		stderr       string
		wantCode     int
		wantMsg      string
		notPermitted bool
	}{
		{"0:233: execution error: Not authorized to send Apple events to Finder. (-1743)\n", -1743, "not allowed to control Finder", true},
		{"0:233: execution error: Finder got an error: AppleEvent timed out. (-1712)\n", -1712, "Finder did not respond in time", false},
		{"0:233: execution error: Finder got an error: Something odd. (-10000)\n", -10000, "Finder got an error: Something odd.", false},
		{"osascript: weird failure\n", 0, "osascript: weird failure", false},
		{"", 0, "exit status 1", false},
	}
	for _, tt := range tests {
		err := parseOsascriptError(tt.stderr, exitErr)
		if err.Code != tt.wantCode || !strings.HasPrefix(err.Msg, tt.wantMsg) {
			t.Errorf("parse(%q) = %d %q, want %d %q", tt.stderr, err.Code, err.Msg, tt.wantCode, tt.wantMsg)
		}
		if errors.Is(err, ErrNotPermitted) != tt.notPermitted {
			t.Errorf("parse(%q): errors.Is(ErrNotPermitted) = %v", tt.stderr, !tt.notPermitted)
		}
		if !errors.Is(err, exitErr) {
			t.Errorf("parse(%q) does not wrap the exit error", tt.stderr)
		}
	}

	// Through finderPut, a denied permission still matches ErrNotPermitted.
	bin := fakeOsascript(t, `echo "0:1: execution error: Not authorized to send Apple events to Finder. (-1743)" >&2; exit 1`)
	if err := finderPut(bin, time.Minute, writeFiles(t, "a")); !errors.Is(err, ErrNotPermitted) {
		t.Errorf("finderPut err = %v, want ErrNotPermitted", err)
	}
}

func TestFinderPutTimeout(t *testing.T) {
	bin := fakeOsascript(t, "exec sleep 30")
	start := time.Now()
	err := finderPut(bin, 200*time.Millisecond, writeFiles(t, "a"))
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("took %s, want it stopped near the timeout", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "may still move the items") {
		t.Errorf("err = %v, want a timeout noting the move may still complete", err)
	}
}

func TestFinderPutRefusesSymlink(t *testing.T) {
	paths := writeFiles(t, "file")
	link := filepath.Join(filepath.Dir(paths[0]), "link")
	if err := os.Symlink(paths[0], link); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	bin := fakeOsascript(t, `touch "`+ran+`"`)
	err := finderPut(bin, time.Minute, []string{paths[0], link})
	if !errors.Is(err, ErrSymlink) || !strings.Contains(err.Error(), link) {
		t.Errorf("err = %v, want ErrSymlink naming %s", err, link)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("osascript ran although a path was a symlink")
	}
}

func TestFinderPutRefusesMissingPath(t *testing.T) {
	paths := writeFiles(t, "file")
	ran := filepath.Join(t.TempDir(), "ran")
	bin := fakeOsascript(t, `touch "`+ran+`"`)
	err := finderPut(bin, time.Minute, []string{paths[0], filepath.Join(filepath.Dir(paths[0]), "missing")})
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want os.ErrNotExist", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("osascript ran although a path was missing")
	}
}

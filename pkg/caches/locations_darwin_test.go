//go:build darwin

package caches

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultLocationsAreAbsolute(t *testing.T) {
	locations := defaultLocations()
	if len(locations) != len(darwinLocations) {
		t.Fatalf("got %d locations; want %d", len(locations), len(darwinLocations))
	}
	for _, location := range locations {
		if strings.Contains(location, "~") || !filepath.IsAbs(location) {
			t.Errorf("location %q must be an absolute path without ~", location)
		}
	}
}

// ~/.cache is never scanned, under any capitalization (macOS volumes are usually case-insensitive): tools keep
// credentials there, e.g. Hugging Face access tokens in ~/.cache/huggingface.
func TestDotCacheIsNotALocation(t *testing.T) {
	for _, location := range darwinLocations {
		first := strings.ToLower(strings.Split(filepath.ToSlash(location), "/")[0])
		if first == ".cache" {
			t.Errorf("location %q is inside ~/.cache", location)
		}
	}
}

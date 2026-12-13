//go:build !darwin

package caches

// defaultLocations returns no locations: cache analysis is only implemented for macOS so far.
func defaultLocations() []string {
	return nil
}

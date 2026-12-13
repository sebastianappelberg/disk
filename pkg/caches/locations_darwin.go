//go:build darwin

package caches

import (
	"os"
	"path/filepath"
)

// darwinLocations are relative to the user's home folder. Everything directly inside them is regenerable or disposable:
// deleting it costs at most a re-download, a rebuild or lost log history, never user data.
var darwinLocations = []string{
	// Apple's designated place for regenerable app data; macOS purges it itself when disk space runs low.
	// Covers Homebrew, go-build, pip, Yarn, JetBrains, CocoaPods, SwiftPM, browsers, etc.
	"Library/Caches",
	// Diagnostic logs and crash reports. Not regenerable, but disposable: only log history is lost.
	"Library/Logs",
	// Per-project Xcode build output and indexes, recreated on the next build.
	"Library/Developer/Xcode/DerivedData",
	// Debug symbols per device OS version, copied from the device again when it's next connected.
	"Library/Developer/Xcode/iOS DeviceSupport",
	"Library/Developer/Xcode/watchOS DeviceSupport",
	"Library/Developer/Xcode/tvOS DeviceSupport",
	"Library/Developer/Xcode/visionOS DeviceSupport",
	// Simulator caches, recreated by Xcode.
	"Library/Developer/CoreSimulator/Caches",
	// Downloaded developer documentation, fetched again by Xcode.
	"Library/Developer/Xcode/DocumentationCache",
	// SwiftUI preview simulators, recreated by Xcode.
	"Library/Developer/Xcode/UserData/Previews",
}

// Deliberately excluded:
//   - Library/Developer/Xcode/Archives: holds the dSYMs needed to symbolicate crash reports of shipped builds.
//   - Library/Developer/Xcode/Products: contents and regenerability couldn't be verified.
//   - Library/Developer/CoreSimulator/Devices: simulator state and installed apps; use `xcrun simctl delete unavailable`.
//   - Simulator runtimes (CoreSimulator/Profiles/Runtimes, /Library/Developer/CoreSimulator/Volumes): managed by simctl.
//   - Library/Containers/*/Data/Library/Caches: reading other apps' containers triggers macOS privacy prompts.
//   - Library/Application Support/MobileSync/Backup: device backups are user data.
//   - Electron caches in Library/Application Support: mixed with user data (folders named "Cache" are already clutter).
//   - /Library/Caches, /private/var/folders: owned by root or managed by the OS and often in use.
//   - .cache: not a native macOS cache folder; tools also keep credentials there (e.g. Hugging Face access tokens).
//   - .m2/repository: may hold locally built artifacts (mvn install) that can't be downloaded again.

func defaultLocations() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	// Locations reached through a symlink are skipped by Analyze, so resolve the home folder itself in case it's linked.
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return nil
	}
	locations := make([]string, 0, len(darwinLocations))
	for _, location := range darwinLocations {
		locations = append(locations, filepath.Join(home, location))
	}
	return locations
}

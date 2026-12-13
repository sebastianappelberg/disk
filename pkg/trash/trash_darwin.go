//go:build darwin

package trash

import "time"

// Put moves the given files or directories to the Trash through Finder, so
// Finder handles name collisions, items on other volumes and "Put Back".
//
// Missing paths and symbolic links (matching ErrSymlink) are refused before
// anything is moved. The first call may trigger a macOS Automation permission
// prompt for the terminal; if it is denied, the error matches ErrNotPermitted.
// If Finder fails or times out, some items may already be in the Trash.
func Put(filePaths ...string) error {
	return finderPut("/usr/bin/osascript", 2*time.Minute, filePaths)
}

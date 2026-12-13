//go:build linux

package games

import (
	"errors"
	"os"
	"path/filepath"
)

func getSteamPath() (string, error) {
	var paths []string
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths,
			filepath.Join(home, ".steam", "steam"),
			filepath.Join(home, ".local", "share", "Steam"),
		)
	}
	paths = append(paths, "/usr/lib/steam")
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	return "", errors.New("could not find steam installation path")
}

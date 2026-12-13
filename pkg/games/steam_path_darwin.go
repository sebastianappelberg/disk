//go:build darwin

package games

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func getSteamPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("could not find steam installation path: %w", err)
	}
	path := filepath.Join(home, "Library", "Application Support", "Steam")
	if _, err := os.Stat(path); err != nil {
		return "", errors.New("could not find steam installation path")
	}
	return path, nil
}

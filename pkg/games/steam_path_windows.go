//go:build windows

package games

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

func getSteamPath() (string, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		// Try fallback for 32-bit Windows
		key, err = registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, registry.QUERY_VALUE)
		if err != nil {
			return "", fmt.Errorf("could not find steam installation path: %w", err)
		}
	}
	defer key.Close()

	steamPath, _, err := key.GetStringValue("InstallPath")
	if err != nil {
		return "", fmt.Errorf("could not find steam installation path: %w", err)
	}
	return steamPath, nil
}

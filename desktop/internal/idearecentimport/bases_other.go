//go:build !darwin

package idearecentimport

import (
	"os"
	"path/filepath"
)

// configBases returns the platform's JetBrains config root: %APPDATA%\JetBrains on
// Windows, ~/.config/JetBrains on Linux.
func configBases() ([]string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return []string{filepath.Join(base, "JetBrains")}, nil
}

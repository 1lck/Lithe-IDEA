//go:build darwin

package idearecentimport

import (
	"os"
	"path/filepath"
)

// configBases returns the JetBrains config root (~/Library/Application Support/JetBrains)
// and, for pre-2020 versions, the legacy preferences root where IDEA kept its product
// directories directly.
func configBases() ([]string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return []string{filepath.Join(base, "JetBrains"), filepath.Join(home, "Library", "Preferences")}, nil
}

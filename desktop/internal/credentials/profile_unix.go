//go:build !windows

package credentials

import "os"

func createProfileFile(dir string) (*os.File, error) {
	return os.CreateTemp(dir, ".credential-*")
}

func secureProfileFile(file *os.File) error { return file.Chmod(0o600) }

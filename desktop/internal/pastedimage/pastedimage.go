// Package pastedimage saves the pictures the user pastes where a program wants a file: a terminal
// and the prompt of an agent conversation each keep them in a folder of their own.
package pastedimage

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Keep is how long a pasted picture stays; the next one saved in its folder removes older ones.
const Keep = 7 * 24 * time.Hour

// SaveTimeout bounds saving one picture.
const SaveTimeout = 30 * time.Second

// Save writes png to a new file of its own in the folder directory names and returns the file's
// path. The folder and the file are private to the user, and the other pasted pictures there
// older than Keep are removed.
func Save(directory func() (string, error), png []byte, now time.Time) (string, error) {
	folder, err := directory()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	// A folder made before, by hand or by an older build, is made private too.
	if err := os.Chmod(folder, 0o700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(folder, "paste-"+now.Format("20060102-150405")+"-*.png")
	if err != nil {
		return "", err
	}
	name := file.Name()
	_, err = file.Write(png)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name)
		return "", err
	}
	prune(folder, filepath.Base(name), now)
	return name, nil
}

// prune removes the pasted pictures in folder older than Keep, all but keep, the one just
// written. Tidying is a courtesy: the paste has worked whether or not it does.
func prune(folder, keep string, now time.Time) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	cutoff := now.Add(-Keep)
	for _, entry := range entries {
		name := entry.Name()
		if name == keep || !entry.Type().IsRegular() || !strings.HasPrefix(name, "paste-") || !strings.HasSuffix(name, ".png") {
			continue
		}
		if info, err := entry.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(folder, name))
		}
	}
}

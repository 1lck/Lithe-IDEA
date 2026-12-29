//go:build !windows

package documentio

func retryDocumentReplacement(replace func() error) error { return replace() }

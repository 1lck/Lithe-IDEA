package workbench

import (
	"context"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// documentPathTimeout bounds one answer of Core's file URI rule.
const documentPathTimeout = 5 * time.Second

// documentPaths resolves file URIs into this host's native absolute paths with Core, which owns
// the file:// rule. The answer has one entry per URI, in the same order; an empty entry is a URI
// that names no local file. Callers run it off the window thread.
func (a *App) documentPaths(ctx context.Context, uris []string) ([]string, error) {
	return a.documentPathsOn(ctx, uris, core.DocumentPathPlatform())
}

// A remote file link names a file on the POSIX host, even on a Windows client.
func (a *App) documentPathsOn(ctx context.Context, uris []string, platform string) ([]string, error) {
	if len(uris) == 0 {
		return nil, nil
	}
	if a.kernel == nil {
		return nil, errors.New("document paths need the Core that resolves file URIs")
	}
	resolved, err := a.kernel.PluginDocumentPaths(ctx, uris, platform)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(uris))
	for index, path := range resolved {
		if index < len(paths) && path != nil {
			paths[index] = *path
		}
	}
	return paths, nil
}

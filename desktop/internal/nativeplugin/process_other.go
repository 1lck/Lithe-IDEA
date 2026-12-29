//go:build !cgo

package nativeplugin

import (
	"context"
	"fmt"
)

const processSupported = false

var errNoProcess = fmt.Errorf("%w, which a build without cgo does not have", ErrIsolated)

func openViewProcess(context.Context, Options) (OpenedView, error) { return nil, errNoProcess }

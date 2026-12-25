// Package assets provides the same Alma artwork to the IDE and module package.
package assets

import _ "embed"

//go:embed icon.png
var Icon []byte

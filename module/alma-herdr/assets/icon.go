// Package assets provides the same Alma artwork to the IDE and module package.
//
// The marks of the CLIs come from Alma (desktop-native/internal/app/hds_route.go
// and its hds_assets); each belongs to its owner.
package assets

import _ "embed"

//go:embed icon.png
var Icon []byte

var (
	//go:embed claude.svg
	Claude []byte
	//go:embed pi.svg
	Pi []byte
	//go:embed agy.svg
	Agy []byte // in one ink; in color it is AgyColor

	//go:embed agy.png
	AgyColor []byte
	//go:embed codex.png
	CodexColor []byte
	//go:embed codex-mask.png
	Codex []byte // its silhouette, in the alpha
)

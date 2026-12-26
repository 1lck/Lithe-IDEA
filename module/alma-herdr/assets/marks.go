// Package assets has the marks of the CLIs. They come from Alma
// (desktop-native/internal/app/hds_route.go and its hds_assets); each belongs to
// its owner. The folder also has what Lithe's plugin list shows of the module.
package assets

import _ "embed"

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

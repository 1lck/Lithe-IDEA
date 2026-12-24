//go:build !windows || !amd64

package conpty

// bundled is empty: only the Windows build for amd64 carries a ConPTY.
var bundled []file

package toolchain

// ResolveNativePath resolves symbolic links (and Windows directory junctions)
// for an existing path.
func ResolveNativePath(absolute string) (string, error) {
	return resolveNativePath(absolute)
}

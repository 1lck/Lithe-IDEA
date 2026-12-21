//go:build !unix

package workbench

func isTerminalLinkNotDir(error) bool {
	return false
}

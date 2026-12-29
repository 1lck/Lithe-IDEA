package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
)

// A plugin's source sets opt into package presentation. User marks, custom
// roles and resource folders retain their own presentation.
func packageRoot(entry core.ResolvedDirectoryEntry) bool {
	return entry.Source == "plugin" && (entry.Role == "sources" || entry.Role == "tests")
}

// A build plugin can also mark each individual package to supply its icon.
// Those marks inside a source set should not break a compact package chain.
func pluginPackage(entry core.ResolvedDirectoryEntry) bool {
	return entry.Source == "plugin" && entry.Role == "package" && !entry.Excluded
}

// packageRowLabel is evaluated on a layout change, never while painting or
// scrolling. A hierarchy that contains a non-package segment stays a path.
func (p *project) packageRowLabel(n *treeNode) string {
	if !n.dir || !p.packagePath(n) {
		return ""
	}
	return strings.ReplaceAll(n.folderLabel(), "/", ".")
}

func (p *project) packagePath(n *treeNode) bool {
	if len(p.indexing.pluginMarksByKey) == 0 || p.tree.isModuleRoot(n) {
		return false
	}
	for path := n.path; path != ""; path = treeParentPath(path) {
		entry := p.indexing.presentation[path]
		if entry.Excluded {
			return false
		}
		if packageRoot(entry) {
			return path != n.path
		}
		if (marksRow(entry) && !pluginPackage(entry)) || !fileicons.IsPackageSegmentName(path[strings.LastIndexByte(path, '/')+1:]) {
			return false
		}
	}
	return false
}

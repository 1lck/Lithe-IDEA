package workbench

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file holds the file operations of the project tree that the menu runs without a dialog
// (matrix id workspace-files): Duplicate copies a file or folder beside itself under a Core-chosen
// "copy" name via workspace.planDuplicate and workspace.copyEntry. It also holds moveToTrash, which
// the Delete dialog uses to send items to the system's trash, so they can be restored
// (filetree_batch.go).

const (
	duplicateRetryLimit  = 512
	maxDuplicateExisting = 100_000
)

// duplicateTreeItem copies the row's file or folder next to it as "<name> copy", "<name> copy 2"
// and so on through Core without blocking the window thread, and shows the copy in the tree.
func (a *App) duplicateTreeItem(p *project, n *treeNode) {
	if n == nil || n == p.tree.root {
		return
	}
	if p.remote != nil {
		a.remoteDuplicateTreeItem(p, n)
		return
	}
	sourceRel := n.path
	if a.rejectTreeWrite(p, "project_tree_duplicate", false, sourceRel) {
		return
	}
	if parent := treeParentPath(sourceRel); parent != "" && a.rejectTreeWrite(p, "project_tree_duplicate", true, parent) {
		return
	}
	a.performed("workspace.file.duplicate", surfaceContextMenu)
	p.tree.beginCopySource(sourceRel)
	root, kernel, tree := p.root, a.kernel, &p.tree
	a.background(p, 0, func(ctx context.Context) func(*App) {
		entry, err := duplicateTreeEntry(ctx, kernel, tree, root, sourceRel)
		return func(a *App) {
			defer tree.endCopySource(sourceRel)
			if err != nil {
				a.operationFailed("project_tree_duplicate", documentLogError(err))
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.duplicateFailed", map[string]string{"reason": treeErrorReason(err)}))
				return
			}
			a.listTree(p, treeDir(p, entry.FullPath))
			a.loadGit(p)
			a.refreshActiveVcsStatuses(p)
		}
	})
}

// duplicateTreeEntry supplies native sibling facts to Core's workspace.planDuplicate and copies
// through workspace.copyEntry without replacing an existing entry, replanning on collision
// within a bounded retry budget.
func duplicateTreeEntry(ctx context.Context, kernel Kernel, tree *fileTree, root, sourceRel string) (core.WorkspaceEntry, error) {
	if kernel == nil {
		return core.WorkspaceEntry{}, errors.ErrUnsupported
	}
	sourceFull := filepath.Join(root, filepath.FromSlash(sourceRel))
	info, err := os.Lstat(sourceFull)
	if err != nil {
		return core.WorkspaceEntry{}, err
	}
	entries, err := os.ReadDir(filepath.Dir(sourceFull))
	if err != nil {
		return core.WorkspaceEntry{}, err
	}
	existing := make([]string, 0, min(len(entries), maxDuplicateExisting))
	for _, entry := range entries {
		if len(existing) == maxDuplicateExisting {
			break
		}
		existing = append(existing, entry.Name())
	}
	sourceDir := path.Dir(sourceRel)
	for attempt := 0; attempt < duplicateRetryLimit; attempt++ {
		if err := ctx.Err(); err != nil {
			return core.WorkspaceEntry{}, err
		}
		chosen, err := kernel.PlanWorkspaceDuplicate(ctx, filepath.Base(sourceFull), info.IsDir(), existing, false)
		if err != nil {
			return core.WorkspaceEntry{}, err
		}
		target := path.Join(sourceDir, chosen)
		if tree != nil && tree.reserveCopyTarget(target) != copyTargetReserved {
			if len(existing) >= maxDuplicateExisting {
				return core.WorkspaceEntry{}, &core.Error{Code: core.CodeEntryExists, Command: "workspace.copyEntry"}
			}
			existing = append(existing, chosen)
			continue
		}
		entry, err := kernel.CopyWorkspaceEntry(ctx, root, sourceRel, target)
		if tree != nil {
			tree.releaseCopyTarget(target)
		}
		var refusal *core.Error
		if !errors.As(err, &refusal) || refusal.Code != core.CodeEntryExists {
			return entry, err
		}
		if len(existing) >= maxDuplicateExisting {
			return core.WorkspaceEntry{}, err
		}
		existing = append(existing, chosen)
	}
	return core.WorkspaceEntry{}, &core.Error{Code: core.CodeEntryExists, Command: "workspace.copyEntry"}
}

// moveToTrash sends the file or folder at full to the system trash with the platform's own
// command: Finder on macOS, the shell's recycle bin on Windows, and gio where it is available.
func moveToTrash(full string) error {
	return moveToTrashContext(context.Background(), full)
}

func moveToTrashContext(ctx context.Context, full string) error {
	output, err := trashCommand(ctx, full).CombinedOutput()
	if err != nil {
		if message := strings.TrimSpace(string(output)); message != "" {
			return &trashError{message: message}
		}
		return err
	}
	return nil
}

// trashCommand is the command that sends full to the trash. The path is passed as an argument or
// an environment variable, never spliced into a script.
func trashCommand(ctx context.Context, full string) *exec.Cmd {
	switch runtime.GOOS {
	case "darwin":
		return exec.CommandContext(ctx, "osascript",
			"-e", "on run argv",
			"-e", "tell application \"Finder\" to delete POSIX file (item 1 of argv)",
			"-e", "end run", "--", full)
	case "windows":
		script := "Add-Type -AssemblyName Microsoft.VisualBasic; $p = $env:LITHE_TRASH_PATH; " +
			"if (Test-Path -LiteralPath $p -PathType Container) { [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteDirectory($p, 'OnlyErrorDialogs', 'SendToRecycleBin') } " +
			"else { [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteFile($p, 'OnlyErrorDialogs', 'SendToRecycleBin') }"
		cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
		cmd.Env = append(os.Environ(), "LITHE_TRASH_PATH="+full)
		hideConsole(cmd)
		return cmd
	default:
		return exec.CommandContext(ctx, "gio", "trash", "--", full)
	}
}

// trashError is a trash command's own message, shown as the reason.
type trashError struct{ message string }

func (e *trashError) Error() string { return e.message }

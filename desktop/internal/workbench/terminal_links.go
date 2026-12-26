package workbench

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
)

const terminalLinkTimeout = 15 * time.Second

// terminalUserHomeDir resolves the local home directory for ~ expansion; tests replace it.
var terminalUserHomeDir = os.UserHomeDir

// openTerminalLink asks Core's terminal.parseLinkTarget to interpret a clicked terminal
// link (OSC 8, detected web URL, or plain-text token) and opens allowlisted external URLs
// or existing local/remote files.
func (a *App) openTerminalLink(p *project, t *terminal, target string, explicitLink bool) {
	if strings.TrimSpace(target) == "" {
		return
	}
	a.post(func(a *App) {
		if a.project != p || t == nil || p.terms.find(t.id) == nil {
			return
		}
		a.performed("terminal.link.open", surfaceButton)
		kernel := a.kernel
		termID := t.id
		remote := p.remote != nil
		var (
			baseDir    string
			binding    *core.RemoteWorkspace
			localRoot  string
			remoteRoot string
		)
		if remote {
			binding = p.remote.binding
			localRoot = p.root
			remoteRoot = binding.RemoteRoot()
			baseDir = p.remoteTerminalDir(t.dir)
		} else {
			baseDir = t.dir
			if baseDir == "" {
				baseDir = p.root
			}
		}
		a.background(p, terminalLinkTimeout, func(ctx context.Context) func(*App) {
			homeDir := ""
			if !remote {
				// log-exempt: 预期的缺失：未设置用户主目录时省略 ~ 展开。
				if home, err := terminalUserHomeDir(); err == nil {
					homeDir = home
				}
			}
			apply := resolveTerminalLink(ctx, p, kernel, binding, localRoot, remoteRoot, baseDir, homeDir, target, remote, explicitLink)
			if apply == nil {
				return nil
			}
			return func(a *App) {
				if a.project != p || p.terms.find(termID) == nil {
					return
				}
				apply(a)
			}
		})
	})
}

func resolveTerminalLink(
	ctx context.Context,
	p *project,
	kernel Kernel,
	binding *core.RemoteWorkspace,
	localRoot, remoteRoot, baseDir, homeDir, target string,
	remote, explicitLink bool,
) func(*App) {
	targets, err := kernel.ParseTerminalLinkTargets(ctx, core.TerminalLinkTargetRequest{
		Texts:         []string{target},
		BaseDirectory: baseDir,
		HomeDirectory: homeDir,
	})
	if err != nil {
		return func(a *App) {
			// log-exempt: 用户取消：关闭项目或窗口取消终端链接解析。
			if errors.Is(err, context.Canceled) {
				return
			}
			cleanErr := p.logError(err)
			a.operationFailed("terminal_link_open", cleanErr)
			if explicitLink {
				a.notifyError(a.text.Terminal.OpenLinkFailed(cleanErr.Error()))
			}
		}
	}
	if len(targets) == 0 || targets[0] == nil {
		return func(a *App) {
			if explicitLink {
				a.operationRejected("terminal_link_open", "unsupported_target")
			}
		}
	}
	parsed := targets[0]
	switch parsed.Kind {
	case core.TerminalLinkExternal:
		if !isAllowedExternalTerminalURL(parsed.URL) {
			return func(a *App) {
				if explicitLink {
					a.operationRejected("terminal_link_open", "unsupported_scheme")
				}
			}
		}
		return func(a *App) {
			if err := openURL(parsed.URL); err != nil {
				a.operationFailed("open_url", err)
				a.notifyError(a.text.Terminal.OpenLinkFailed(err.Error()))
			}
		}
	case core.TerminalLinkFile:
		hasLine := parsed.Line != nil
		line := zeroBasedTerminalCoord(parsed.Line)
		column := zeroBasedTerminalCoord(parsed.Column)
		notifyOnReject := explicitLink || parsed.Explicit
		if !remote {
			return openLocalTerminalFile(parsed.Path, hasLine, line, column, notifyOnReject)
		}
		return openRemoteTerminalFile(ctx, kernel, binding, localRoot, remoteRoot, parsed.Path, hasLine, line, column, notifyOnReject)
	default:
		return func(a *App) {
			if explicitLink {
				a.operationRejected("terminal_link_open", "unsupported_target")
			}
		}
	}
}

func openLocalTerminalFile(path string, hasLine bool, line, column int, notifyOnReject bool) func(*App) {
	info, statErr := os.Stat(path)
	if statErr == nil {
		if info.Mode().IsRegular() {
			return func(a *App) {
				if hasLine {
					a.openFileAtPosition(a.project, path, line, column)
				} else {
					a.openFile(a.project, path)
				}
			}
		}
		return func(a *App) {
			if notifyOnReject {
				a.operationRejected("terminal_link_open", "not_a_file")
				a.notifyError(i18n.Shared(a.language(), "desktop.terminal.linkNotFile"))
			}
		}
	}
	if errors.Is(statErr, fs.ErrNotExist) || isTerminalLinkNotDir(statErr) {
		if !notifyOnReject {
			// log-exempt: 预期的缺失：终端普通文本词元不对应现有文件时静默忽略。
			return nil
		}
		return func(a *App) {
			a.operationRejected("terminal_link_open", "target_missing")
			a.notifyError(i18n.Shared(a.language(), "desktop.terminal.linkMissing"))
		}
	}
	cleanErr := documentLogError(statErr)
	return func(a *App) {
		a.operationFailed("terminal_link_open", cleanErr)
		a.notifyError(a.text.Terminal.OpenLinkFailed(cleanErr.Error()))
	}
}

func openRemoteTerminalFile(ctx context.Context, kernel Kernel, binding *core.RemoteWorkspace, localRoot, remoteRoot, hostPath string, hasLine bool, line, column int, notifyOnReject bool) func(*App) {
	localPath, ok := remoteplaceholder.LocalPath(localRoot, remoteRoot, hostPath)
	if !ok {
		if !notifyOnReject {
			// Non-explicit plain-text tokens outside valid host paths are ignored silently.
			return nil
		}
		return func(a *App) {
			a.operationRejected("terminal_link_open", "target_missing")
			a.notifyError(i18n.Shared(a.language(), "desktop.terminal.linkMissing"))
		}
	}
	session := binding.SessionID()
	if session == "" {
		if !notifyOnReject {
			// Non-explicit plain-text tokens are ignored silently when disconnected.
			return nil
		}
		return func(a *App) {
			a.operationRejected("terminal_link_open", "remote_disconnected")
			a.notifyError(i18n.Shared(a.language(), "desktop.remote.terminal.notConnected"))
		}
	}
	meta, statErr := kernel.RemoteStat(ctx, session, hostPath)
	if statErr == nil {
		if meta.Kind == core.RemoteFileKindFile {
			return func(a *App) {
				if hasLine {
					a.openFileAtPosition(a.project, localPath, line, column)
				} else {
					a.openFile(a.project, localPath)
				}
			}
		}
		return func(a *App) {
			if notifyOnReject {
				a.operationRejected("terminal_link_open", "not_a_file")
				a.notifyError(i18n.Shared(a.language(), "desktop.terminal.linkNotFile"))
			}
		}
	}
	// log-exempt: 用户取消：关闭项目或窗口取消远端终端链接检查。
	if errors.Is(statErr, context.Canceled) {
		return nil
	}
	if isRemoteNotFoundErr(statErr) {
		if !notifyOnReject {
			// log-exempt: 预期的缺失：远端终端普通文本词元不对应现有文件时静默忽略。
			return nil
		}
		return func(a *App) {
			a.operationRejected("terminal_link_open", "target_missing")
			a.notifyError(i18n.Shared(a.language(), "desktop.terminal.linkMissing"))
		}
	}
	cleanErr := remoteLogError(statErr)
	return func(a *App) {
		a.operationFailed("terminal_link_open", cleanErr)
		a.notifyError(a.text.Terminal.OpenLinkFailed(cleanErr.Error()))
	}
}

func isAllowedExternalTerminalURL(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return parsed.Host != ""
	case "mailto":
		return strings.TrimSpace(parsed.Opaque) != ""
	default:
		return false
	}
}

func zeroBasedTerminalCoord(coord *int) int {
	if coord == nil || *coord <= 1 {
		return 0
	}
	return *coord - 1
}

func isRemoteNotFoundErr(err error) bool {
	var coreErr *core.Error
	if !errors.As(err, &coreErr) {
		return false
	}
	return coreErr.Code == core.CodeWorkspaceNotFound ||
		coreErr.Code == core.CodeEntryNotFound ||
		(coreErr.Code == core.CodeProcessFailed && remoteFailureCode(coreErr) == "NOT_A_DIRECTORY")
}

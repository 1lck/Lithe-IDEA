package workbench

import (
	"context"
	"slices"
	"sort"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Take a stable inventory on the window thread. A changing inventory cannot
// be combined with results captured before a project or server restart.
func (a *App) querySymbolServers(p *project) []*pluginServer {
	servers := a.workspaceSymbolServers(p)
	servers = slices.DeleteFunc(servers, func(s *pluginServer) bool { return s.session == nil || s.preparingProject })
	sort.Slice(servers, func(i, j int) bool { return servers[i].session.PluginID < servers[j].session.PluginID })
	return servers
}

func (s workspaceQueryScope) symbolServersCurrent(a *App, p *project) bool {
	return a.plugins == s.service && slices.Equal(s.servers, a.querySymbolServers(p))
}

func (out *workspaceQueryResult) symbol(path, name string, kind, depth int, position core.PluginDocumentPosition) {
	if len(name) == 0 || len(name) > 1024 || kind < 1 {
		out.Truncated = true
		return
	}
	out.Items = append(out.Items, workspaceQueryItem{Name: name, Kind: kind, Depth: depth, Path: path, Line: position.Line, Column: position.UTF16Column})
}

func (a *App) workspaceSymbols(ctx context.Context, s workspaceQueryScope, q workspaceQuery) any {
	out := workspaceQueryResult{Items: []workspaceQueryItem{}, LanguageServer: true}
	resolve := a.workspaceLocationResolver(ctx, s.root)
	remaining := q.CandidateLimit
	for _, server := range s.servers {
		if remaining == 0 {
			out.Truncated = true
			break
		}
		symbols, err := s.service.QueryWorkspaceSymbols(ctx, server.session, q.Query)
		if err != nil {
			return a.workspaceQueryError(ctx, err)
		}
		for _, symbol := range symbols {
			if remaining == 0 {
				out.Truncated = true
				return out
			}
			remaining--
			if ctx.Err() != nil {
				return workspaceActionTimeout()
			}
			if symbol.Range == nil {
				out.Truncated = true
				continue
			}
			identity, err := resolve(symbol.URI)
			if err != nil {
				return a.workspaceQueryError(ctx, err)
			}
			if identity == nil {
				out.Truncated = true
				continue
			}
			out.symbol(identity.RelativePath, symbol.Name, symbol.Kind, 0, symbol.Range.Start)
		}
	}
	return out
}

func (a *App) workspaceDocumentOutline(ctx context.Context, s workspaceQueryScope, q workspaceQuery) any {
	symbols, err := s.service.QueryDocumentSymbols(ctx, s.server.session, s.uri)
	if err != nil {
		return a.workspaceQueryError(ctx, err)
	}
	return workspaceOutlineRows(q.Path, symbols, q.CandidateLimit)
}

// Only traverse the bounded prefix, including for deep or malformed trees.
func workspaceOutlineRows(path string, symbols []core.DocumentSymbol, remaining int) workspaceQueryResult {
	out := workspaceQueryResult{Items: []workspaceQueryItem{}, LanguageServer: true}
	var visit func([]core.DocumentSymbol, int) bool
	visit = func(nodes []core.DocumentSymbol, depth int) bool {
		for _, node := range nodes {
			if remaining <= 0 {
				out.Truncated = true
				return false
			}
			remaining--
			out.symbol(path, node.Name, node.Kind, depth, node.SelectionRange.Start)
			if len(node.Children) > 0 && !visit(node.Children, depth+1) {
				return false
			}
		}
		return true
	}
	visit(symbols, 0)
	return out
}

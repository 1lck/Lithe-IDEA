package core

import "context"

// RankCandidate is a host-enumerated name and its optional identity, path, or container.
type RankCandidate struct {
	Name      string `json:"name"`
	Path      string `json:"path,omitempty"`
	Container string `json:"container,omitempty"`
}

// SymbolQueryResult is Core's split of a symbol search query into an optional qualifier
// and the trailing member name.
type SymbolQueryResult struct {
	Query     string  `json:"query"`
	Qualifier *string `json:"qualifier,omitempty"`
	Member    string  `json:"member"`
}

// SymbolSearchQuery asks Core to split a qualified symbol query (such as Class.method or
// Class#method) so LSP workspace/symbol receives the member name while RankNames ranks with
// the full query.
func (c *Client) SymbolSearchQuery(ctx context.Context, query string) (SymbolQueryResult, error) {
	var result SymbolQueryResult
	err := c.Execute(ctx, "workspace.symbolQuery", struct {
		Query string `json:"query"`
	}{query}, &result)
	return result, err
}

// RankNames returns indices in Core's matching order. It is for inventories
// the host enumerates, such as a remote catalog, not indexed local workspaces.
func (c *Client) RankNames(ctx context.Context, query string, candidates []RankCandidate) ([]int, error) {
	return c.rankNames(ctx, query, candidates, false)
}

// RankSymbolNames ranks symbol candidates in Core's matching order, enabling qualified
// symbol matching (such as Class.member, Class#member, or ns::member).
func (c *Client) RankSymbolNames(ctx context.Context, query string, candidates []RankCandidate) ([]int, error) {
	return c.rankNames(ctx, query, candidates, true)
}

func (c *Client) rankNames(ctx context.Context, query string, candidates []RankCandidate, qualifiedSymbols bool) ([]int, error) {
	var result struct {
		Matches []struct {
			Index int `json:"index"`
		} `json:"matches"`
	}
	err := c.Execute(ctx, "workspace.rankNames", struct {
		Query            string          `json:"query"`
		Candidates       []RankCandidate `json:"candidates"`
		Limit            int             `json:"limitPerTier"`
		QualifiedSymbols bool            `json:"qualifiedSymbols,omitempty"`
	}{query, nonNil(candidates), len(candidates), qualifiedSymbols}, &result)
	if err != nil {
		return nil, err
	}
	indices := make([]int, 0, len(result.Matches))
	for _, match := range result.Matches {
		indices = append(indices, match.Index)
	}
	return indices, nil
}

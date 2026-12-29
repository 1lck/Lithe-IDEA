package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
)

// NewItem is a template offered in a folder's New menu by one installed package.
type NewItem struct {
	core.ContributedNewItem
	Package string
	Version string
	Asset   pluginicons.Declaration
}

// NewItems projects the enabled catalog in Core's localized order.
func (snapshot InstalledSnapshot) NewItems() []NewItem {
	var items []NewItem
	for _, declared := range snapshot.catalog.NewItems {
		installed := snapshot.manifests[declared.PluginIndex].entry.Installed
		item := NewItem{ContributedNewItem: declared, Package: installed.Path, Version: installed.Version}
		if icon := declared.Icon; icon != nil {
			item.Asset = pluginicons.Declaration{Path: icon.Path, DarkPath: icon.DarkPath, Mode: icon.Mode}
		}
		items = append(items, item)
	}
	return items
}

// NewItemRequest names an existing directory relative to the active workspace.
// An empty source root is an explicit mark on the workspace itself.
type NewItemRequest struct {
	ActionID   string  `json:"actionID"`
	Directory  string  `json:"directory"`
	SourceRoot *string `json:"sourceRoot,omitempty"`
	VariantID  string  `json:"variantID,omitempty"`
	Name       string  `json:"name"`
	Language   string  `json:"language"`
}

type newItemDecoder interface {
	DecodeNewItemProposal(context.Context, string, json.RawMessage) (core.NewItemProposal, error)
}

// ProposeNewItem calls only the selected version. The plugin proposes a suffix
// and content. Core validates those before the host can authorize a write.
func (s *Service) ProposeNewItem(ctx context.Context, item NewItem, ref ContextRef, request NewItemRequest) (core.NewItemProposal, error) {
	if s == nil || s.Host == nil {
		return core.NewItemProposal{}, ErrBackendUnavailable
	}
	decoder, ok := s.kernel.(newItemDecoder)
	if !ok {
		return core.NewItemProposal{}, errors.New("new items require proposal validation")
	}
	if workspace, err := s.Contexts.Lookup(ref); err != nil || !workspace.Trusted {
		return core.NewItemProposal{}, ErrContextExpired
	}
	session, err := s.Host.EnsureBackendVersion(ctx, item.PluginID, item.Version)
	if err != nil {
		return core.NewItemProposal{}, err
	}
	request.ActionID = item.ID
	raw, err := session.Call(ctx, item.Function, mustMarshal(request), mustMarshal(ref), 15*time.Second)
	if err != nil {
		return core.NewItemProposal{}, err
	}
	return decoder.DecodeNewItemProposal(ctx, item.Kind, raw)
}

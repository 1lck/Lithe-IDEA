package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

type syntheticPluginSearchSource struct {
	mu        sync.Mutex
	providers []pluginservice.SearchProviderInfo
	replies   map[string]json.RawMessage
	failFor   map[string]error
	activated []pluginservice.SearchProviderItem
	actErr    error
	queried   []string
}

func (s *syntheticPluginSearchSource) SearchProviders(string) []pluginservice.SearchProviderInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]pluginservice.SearchProviderInfo(nil), s.providers...)
}

func (s *syntheticPluginSearchSource) QuerySearchProvider(ctx context.Context, _, providerKey, query string, limit int, _ string) ([]pluginservice.SearchProviderItem, error) {
	s.mu.Lock()
	s.queried = append(s.queried, providerKey)
	err := s.failFor[providerKey]
	raw := s.replies[providerKey]
	var meta pluginservice.SearchProviderInfo
	for _, prov := range s.providers {
		if prov.Key == providerKey {
			meta = prov
			break
		}
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	decoded, err := core.NewClient().DecodePluginSearchResults(ctx, query, limit, raw)
	if err != nil {
		return nil, err
	}
	out := make([]pluginservice.SearchProviderItem, 0, len(decoded))
	for _, item := range decoded {
		out = append(out, pluginservice.SearchProviderItem{
			ProviderKey:   meta.Key,
			ProviderTitle: meta.Title,
			ProviderIcon:  meta.Icon,
			PluginID:      meta.PluginID,
			SessionID:     "synthetic-session",
			ContextID:     "synthetic-ctx",
			Item:          item,
		})
	}
	return out, nil
}

func (s *syntheticPluginSearchSource) ActivateSearchItem(_ context.Context, _ string, item pluginservice.SearchProviderItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activated = append(s.activated, item)
	return s.actErr
}

func TestVisibleEverywherePluginTabsPromotesActiveOverflow(t *testing.T) {
	providers := []pluginservice.SearchProviderInfo{
		{Key: "dev.lithe.test.a\x00one", Title: "Alpha"},
		{Key: "dev.lithe.test.b\x00two", Title: "Beta"},
		{Key: "dev.lithe.test.c\x00three", Title: "Gamma"},
	}
	vis, ovf := visibleEverywherePluginTabs(providers, false, "", 2)
	if len(vis) != 2 || len(ovf) != 1 || vis[0].Title != "Alpha" || vis[1].Title != "Beta" || ovf[0].Title != "Gamma" {
		t.Fatalf("default partition = vis:%+v ovf:%+v", vis, ovf)
	}
	vis, ovf = visibleEverywherePluginTabs(providers, true, providers[2].Key, 2)
	if len(vis) != 2 || len(ovf) != 1 || vis[0].Title != "Alpha" || vis[1].Title != "Gamma" || ovf[0].Title != "Beta" {
		t.Fatalf("promoted partition = vis:%+v ovf:%+v", vis, ovf)
	}
	vis, ovf = visibleEverywherePluginTabs(providers, true, providers[2].Key, 1)
	if len(vis) != 1 || len(ovf) != 2 || vis[0].Title != "Gamma" || ovf[0].Title != "Alpha" || ovf[1].Title != "Beta" {
		t.Fatalf("single-slot promoted partition = vis:%+v ovf:%+v", vis, ovf)
	}
}

func TestSearchEverywherePluginProvidersMergeTabsAndActivation(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	controller := filepath.Join(srcDir, "ClientController.java")
	if err := os.WriteFile(controller, []byte("package app;\nclass ClientController {\n    // line 3\n    void list() {}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	source := &syntheticPluginSearchSource{
		providers: []pluginservice.SearchProviderInfo{
			{Key: "dev.lithe.test.routes\x00endpoints", PluginID: "dev.lithe.test.routes", ID: "endpoints", Title: "Endpoints", Icon: "services", IncludeInAll: true},
			{Key: "dev.lithe.test.db\x00tables", PluginID: "dev.lithe.test.db", ID: "tables", Title: "Tables", Icon: "database", IncludeInAll: true},
			// Duplicate display title from a second synthetic plugin checks sibling key uniqueness.
			{Key: "dev.lithe.test.docs\x00endpoints", PluginID: "dev.lithe.test.docs", ID: "endpoints", Title: "Endpoints", Icon: "search", IncludeInAll: false},
		},
		replies: map[string]json.RawMessage{
			"dev.lithe.test.routes\x00endpoints": json.RawMessage(`{"items":[{"id":"ep-1","title":"/system/client/list","subtitle":"ClientController#list","badge":"GET","target":{"kind":"file","path":"src/ClientController.java","line":4,"column":5}}]}`),
			"dev.lithe.test.db\x00tables":        json.RawMessage(`{"items":[{"id":"tbl-1","title":"client_list","subtitle":"public.client_list","badge":"TABLE","target":{"kind":"function","function":"db.openTable","data":{"table":"client_list"}}}]}`),
			"dev.lithe.test.docs\x00endpoints":   json.RawMessage(`{"items":[{"id":"doc-1","title":"/docs/client","subtitle":"OpenAPI","badge":"DOC","target":{"kind":"file","path":"src/ClientController.java","line":1}}]}`),
		},
	}
	h.app.searchPluginSource = source
	h.app.everywhereView.delay = 0

	p := h.app.project
	h.app.openEverywhere(p)
	defer h.app.closeEverywhere(p)
	h.app.everywhereView.query.SetText("/system/client/list")
	h.settleChain()
	h.await("plugin route merged on All tab", func() bool {
		return len(p.everywhere.matches) > 0 && p.everywhere.matches[0].Kind == everywherePluginMatchKind && *p.everywhere.matches[0].SymbolName == "/system/client/list"
	})

	// Dedicated provider tab queries only Tables and activates its function target.
	h.app.everywhereView.scope = everywhereScopePlugin
	h.app.everywhereView.pluginProviderKey = "dev.lithe.test.db\x00tables"
	h.app.everywhereView.query.SetText("client_list")
	h.app.updateEverywhere(p, h.app.everywhereView.query.Text(), h.app.everywhereView.scope)
	h.settleChain()
	h.await("tables provider tab shows only table item", func() bool {
		return len(p.everywhere.matches) == 1 && *p.everywhere.matches[0].SymbolName == "client_list"
	})
	h.app.openEverywhereResult(p, p.everywhere.matches[0])
	h.await("function target activated", func() bool {
		source.mu.Lock()
		defer source.mu.Unlock()
		return len(source.activated) == 1 && source.activated[0].Item.ID == "tbl-1"
	})

	// File target opens the file at the requested line and column.
	h.app.everywhereView.scope = everywhereScopePlugin
	h.app.everywhereView.pluginProviderKey = "dev.lithe.test.routes\x00endpoints"
	h.app.everywhereView.query.SetText("/system/client/list")
	h.app.updateEverywhere(p, h.app.everywhereView.query.Text(), h.app.everywhereView.scope)
	h.settleChain()
	h.await("endpoints provider tab shows route item", func() bool {
		return len(p.everywhere.matches) == 1 && *p.everywhere.matches[0].SymbolName == "/system/client/list"
	})
	h.app.openEverywhereResult(p, p.everywhere.matches[0])
	h.await("controller file opened", func() bool {
		return len(p.docs.list) == 1 && p.docs.list[0].path == controller
	})

	// Tab cycles past Text into plugin provider tabs without panicking.
	h.app.everywhereView.scope = 5
	h.app.everywhereView.pluginProviderKey = ""
	res := h.app.everywhereKey(p, gfx.KeyEvent{Key: gfx.KeyTab, Target: everywhereQueryID})
	if !res.Handled || h.app.everywhereView.scope != everywhereScopePlugin || h.app.everywhereView.pluginProviderKey != "dev.lithe.test.routes\x00endpoints" {
		t.Fatalf("Tab from Text = handled:%v scope:%d key:%q", res.Handled, h.app.everywhereView.scope, h.app.everywhereView.pluginProviderKey)
	}

	// Failing provider is dropped from UI cleanly without failing the popup.
	source.mu.Lock()
	source.failFor = map[string]error{"dev.lithe.test.routes\x00endpoints": errors.New("provider timeout")}
	source.mu.Unlock()
	h.app.everywhereView.query.SetText("/system/other")
	h.app.updateEverywhere(p, h.app.everywhereView.query.Text(), h.app.everywhereView.scope)
	h.settleChain()
	h.await("failed provider settles cleanly", func() bool {
		return !h.app.everywherePluginsLoading(p) && len(p.everywhere.matches) == 0 && !p.everywhere.failed
	})
}

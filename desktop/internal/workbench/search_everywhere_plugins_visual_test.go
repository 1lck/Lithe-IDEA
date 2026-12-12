//go:build vivahead && lithevisual

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestVisualSearchEverywherePluginProviders(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			kernel := &testKernel{Client: core.NewClient()}
			h, _, shot := ellipsisVisual(t, kernel, look.theme, look.language, "search-plugin-providers")
			root := t.TempDir()
			srcDir := filepath.Join(root, "src")
			if err := os.MkdirAll(srcDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(srcDir, "ClientController.java"), []byte(
				"package com.example;\n\n@RequestMapping(\"/system/client\")\npublic class ClientController {\n    @GetMapping(\"/list\")\n    public List<Client> list() {\n        return List.of();\n    }\n}\n",
			), 0o644); err != nil {
				t.Fatal(err)
			}
			h.open(root)
			source := &syntheticPluginSearchSource{
				providers: []pluginservice.SearchProviderInfo{
					{Key: "dev.lithe.test.routes\x00endpoints", PluginID: "dev.lithe.test.routes", ID: "endpoints", Title: "Endpoints", Icon: "services", IncludeInAll: true},
					{Key: "dev.lithe.test.db\x00tables", PluginID: "dev.lithe.test.db", ID: "tables", Title: "Tables", Icon: "database", IncludeInAll: true},
					{Key: "dev.lithe.test.docs\x00mappers", PluginID: "dev.lithe.test.docs", ID: "mappers", Title: "Mappers", Icon: "plugin", IncludeInAll: true},
				},
				replies: map[string]json.RawMessage{
					"dev.lithe.test.routes\x00endpoints": json.RawMessage(`{"items":[{"id":"ep-1","title":"/system/client/list","subtitle":"ClientController#list","badge":"GET","target":{"kind":"file","path":"src/ClientController.java","line":6,"column":5}},{"id":"ep-2","title":"/system/client/export","subtitle":"ClientController#export","badge":"POST","target":{"kind":"file","path":"src/ClientController.java","line":5}}]}`),
					"dev.lithe.test.db\x00tables":        json.RawMessage(`{"items":[{"id":"tbl-1","title":"system_client","subtitle":"public.system_client","badge":"TABLE","target":{"kind":"function","function":"db.openTable"}}]}`),
					"dev.lithe.test.docs\x00mappers":     json.RawMessage(`{"items":[]}`),
				},
			}
			h.app.searchPluginSource = source
			h.app.everywhereView.delay = 0

			p := h.app.project
			h.app.openEverywhere(p)
			defer h.app.closeEverywhere(p)
			h.app.everywhereView.query.SetText("/system/client/list")
			h.app.updateEverywhere(p, h.app.everywhereView.query.Text(), h.app.everywhereView.scope)
			h.settleChain()
			h.await("all tab merged results", func() bool {
				return !h.app.everywherePluginsLoading(p) && len(p.everywhere.matches) >= 2 && h.shows("/system/client/list")
			})
			shot("all-merged")

			h.app.everywhereView.scope = everywhereScopePlugin
			h.app.everywhereView.pluginProviderKey = "dev.lithe.test.routes\x00endpoints"
			h.app.everywhereView.preview = true
			h.app.updateEverywhere(p, h.app.everywhereView.query.Text(), h.app.everywhereView.scope)
			h.settleChain()
			h.await("endpoints tab with preview", func() bool {
				return !h.app.everywherePluginsLoading(p) && len(p.everywhere.matches) == 2 && h.shows("ClientController#list")
			})
			shot("provider-tab-preview")
		})
	}
}

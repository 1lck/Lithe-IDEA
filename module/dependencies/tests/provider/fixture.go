// Test-only API-35 exporter, never linked into or installed with the viewer.
package main

import (
	"encoding/json"
	"errors"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

func routed(c *lithe.Context) bool {
	return c.Caller() != nil && c.Caller().PluginID() == "dev.lithe.dependencies" && c.WorkspaceContext() != nil
}

func fixtureInventory(params json.RawMessage, call *lithe.Context) (any, error) {
	if !routed(call) {
		return nil, errors.New("expected relayed viewer request")
	}
	data, err := list(params, call)
	if err != nil {
		return nil, err
	}
	s := data.(snapshot)
	rows := make([]any, 0, len(s.Rows))
	for _, row := range s.Rows {
		eco := "npm"
		if row.Source == "go.mod" {
			eco = "Go"
		}
		rows = append(rows, struct {
			declaration
			Ecosystem string `json:"ecosystem"`
		}{row, eco})
	}
	return map[string]any{"rows": rows, "issue": s.Issue, "warnings": s.Warnings, "limited": s.Limited}, nil
}

func fixtureUpdate(params json.RawMessage, call *lithe.Context) (any, error) {
	if !routed(call) {
		return nil, errors.New("expected relayed viewer request")
	}
	data, err := checkDependency(params, call)
	if err != nil {
		return nil, err
	}
	out := struct {
		result
		Advice  string            `json:"advice,omitempty"`
		Release map[string]string `json:"release,omitempty"`
	}{result: data.(result)}
	if out.Strategy == "manifest" {
		out.Advice = "检查声明范围与测试结果。"
	}
	if out.Latest != "5.8.3" || out.Strategy != "lock" {
		return out, nil
	}
	var input struct{ Lookup string }
	if err := json.Unmarshal(params, &input); err != nil {
		return nil, err
	}
	// Replayed excerpt from Microsoft's version-specific release. No maintainer
	// upgrade recommendation in this note: the advice belongs to this fixture.
	for _, row := range load(call.Host().Workspace(), *call.WorkspaceContext(), call.CheckCancelled).Rows {
		if row.Lookup == input.Lookup && row.Name == "typescript" && row.Source == "package.json" {
			out.Advice = "声明范围允许 5.8.3，可只更新锁文件。"
			out.Release = map[string]string{
				"version": "5.8.3", "title": "TypeScript 5.8.3",
				"summary": "Note: this tag was recreated to point at the correct commit. The npm package contained the correct content.",
				"url":     "https://github.com/microsoft/TypeScript/releases/tag/v5.8.3",
			}
		}
	}
	return out, call.CheckCancelled()
}

package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestResolveToolchainConsumerPreferencesMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("toolchains/consumer-preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Document json.RawMessage `json:"document"`
		Cases    []struct {
			Directory string         `json:"directory"`
			Consumer  *string        `json:"consumer"`
			Expected  ToolchainFixed `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("consumer-preferences.json fixture contained no cases")
	}
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for i, tc := range fixture.Cases {
		consumer := ""
		if tc.Consumer != nil {
			consumer = *tc.Consumer
		}
		got, err := client.ResolveToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceRequest{
			Document:  fixture.Document,
			Directory: tc.Directory,
			Consumer:  consumer,
			Tool:      "dev.example.runtime:sdk",
		})
		if err != nil {
			t.Fatalf("case %d (%s, %q): %v", i, tc.Directory, consumer, err)
		}
		if got.Fixed == nil || *got.Fixed != tc.Expected {
			t.Fatalf("case %d (%s, %q): fixed = %+v, want %+v", i, tc.Directory, consumer, got.Fixed, tc.Expected)
		}
		if !validPreferenceSourceKind(got.Source.Kind) {
			t.Fatalf("case %d: invalid source kind %q", i, got.Source.Kind)
		}
		if got.Inheritance == nil {
			t.Fatalf("case %d: inheritance is nil, want non-nil slice", i)
		}
		if len(bytes.TrimSpace(got.Stored)) == 0 {
			t.Fatalf("case %d: stored is empty, want JSON value or null", i)
		}
	}
}

func TestResolveToolchainConsumerPreferencesRunOverrideAndEmptyDocument(t *testing.T) {
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	doc := json.RawMessage(`{
		"version": 1,
		"workspace": {
			"tools": {"dev.example.runtime:sdk": {"home": "/fixture/ws-sdk"}},
			"consumers": {
				"dev.example.build/engine": {"dev.example.runtime:sdk": {"home": "/fixture/consumer-sdk"}}
			}
		}
	}`)
	for _, fixed := range []ToolchainFixed{
		{Home: "/fixture/run-home"},
		{Executable: "/fixture/run-bin/sdk"},
	} {
		got, err := client.ResolveToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceRequest{
			Document:  doc,
			Directory: ".",
			Consumer:  "dev.example.build/engine",
			Tool:      "dev.example.runtime:sdk",
			Fixed:     &fixed,
		})
		if err != nil {
			t.Fatalf("fixed %+v: %v", fixed, err)
		}
		if got.Fixed == nil || *got.Fixed != fixed {
			t.Fatalf("fixed = %+v, want %+v", got.Fixed, fixed)
		}
		if got.Source.Kind != "run" || len(got.Inheritance) != 0 {
			t.Fatalf("source/inheritance = %+v / %+v, want run with empty inheritance", got.Source, got.Inheritance)
		}
		var stored ToolchainFixed
		if err := json.Unmarshal(got.Stored, &stored); err != nil || stored.Home != "/fixture/consumer-sdk" {
			t.Fatalf("stored = %s (err=%v), want consumer-sdk preserved", got.Stored, err)
		}
	}

	empty, err := client.ResolveToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceRequest{
		Document:  json.RawMessage(`{"version":1}`),
		Directory: ".",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
	})
	if err != nil {
		t.Fatalf("empty document: %v", err)
	}
	if empty.Fixed != nil || empty.Source.Kind != "automatic" || empty.Inheritance == nil || len(empty.Inheritance) != 0 || string(bytes.TrimSpace(empty.Stored)) != "null" {
		t.Fatalf("empty result = %+v (stored=%s), want automatic with null stored", empty, empty.Stored)
	}
}

func TestResolveToolchainConsumerPreferencesRejectsInvalidInputs(t *testing.T) {
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	validDoc := json.RawMessage(`{"version":1}`)
	cases := []struct {
		name string
		req  ToolchainConsumerPreferenceRequest
	}{
		{"nil document", ToolchainConsumerPreferenceRequest{Directory: ".", Tool: "dev.example.runtime:sdk"}},
		{"bad version", ToolchainConsumerPreferenceRequest{Document: json.RawMessage(`{"version":2}`), Directory: ".", Tool: "dev.example.runtime:sdk"}},
		{"bad consumer", ToolchainConsumerPreferenceRequest{Document: validDoc, Directory: ".", Consumer: "/", Tool: "dev.example.runtime:sdk"}},
		{"bad tool", ToolchainConsumerPreferenceRequest{Document: validDoc, Directory: ".", Tool: "BAD/TOOL"}},
		{"relative fixed home", ToolchainConsumerPreferenceRequest{Document: validDoc, Directory: ".", Tool: "dev.example.runtime:sdk", Fixed: &ToolchainFixed{Home: "relative/path"}}},
		{"both home and executable", ToolchainConsumerPreferenceRequest{Document: validDoc, Directory: ".", Tool: "dev.example.runtime:sdk", Fixed: &ToolchainFixed{Home: "/fixture/a", Executable: "/fixture/b"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.ResolveToolchainConsumerPreferences(ctx, tc.req)
			var rejection *MarketplaceRejection
			if !errors.As(err, &rejection) || rejection.Code != "plugin.toolchain.invalidParams" {
				t.Fatalf("err = %v (%T), want MarketplaceRejection(plugin.toolchain.invalidParams)", err, err)
			}
		})
	}
}

func TestResolveToolchainConsumerPreferencesIsPayloadOnlyOverRemoteWorkspace(t *testing.T) {
	if !payloadOnlyCommands["toolchains.resolveConsumerPreferences"] {
		t.Fatal("toolchains.resolveConsumerPreferences must be in payloadOnlyCommands")
	}
	client := NewClient()
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx, cancel := context.WithTimeout(WithRemoteWorkspace(context.Background(), binding), 10*time.Second)
	defer cancel()
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "toolchains.resolveConsumerPreferences"); wire != nil || err != nil {
		t.Fatalf("remoteWorkspaceRequest = %+v, %v; want nil, nil", wire, err)
	}
	got, err := client.ResolveToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceRequest{
		Document:  json.RawMessage(`{"version":1,"workspace":{"tools":{"dev.example.runtime:sdk":{"home":"/fixture/ws"}}}}`),
		Directory: ".",
		Tool:      "dev.example.runtime:sdk",
	})
	if err != nil {
		t.Fatalf("payload-only remote resolve failed: %v", err)
	}
	if got.Fixed == nil || got.Fixed.Home != "/fixture/ws" {
		t.Fatalf("fixed = %+v, want /fixture/ws", got.Fixed)
	}
}

func TestEditToolchainConsumerPreferencesMatchesSharedFixtureAndRules(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("toolchains/consumer-preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Document json.RawMessage `json:"document"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	compact := func(raw json.RawMessage) string {
		t.Helper()
		var buf bytes.Buffer
		if err := json.Compact(&buf, raw); err != nil {
			t.Fatalf("compact json %q: %v", raw, err)
		}
		return buf.String()
	}
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Explicit override preserves sibling workspace and directory entries.
	edited, err := client.EditToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceEditRequest{
		Document:  fixture.Document,
		Directory: "nested/child",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
		Value:     &ToolchainConsumerPreferenceValue{Fixed: &ToolchainFixed{Home: "/fixture/explicit-sdk"}},
	})
	if err != nil {
		t.Fatalf("edit explicit override: %v", err)
	}
	if edited.Preferences.Fixed == nil || edited.Preferences.Fixed.Home != "/fixture/explicit-sdk" {
		t.Fatalf("edited fixed = %+v, want /fixture/explicit-sdk", edited.Preferences.Fixed)
	}
	var origDoc, editedDoc map[string]json.RawMessage
	if err := json.Unmarshal(fixture.Document, &origDoc); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(edited.Document, &editedDoc); err != nil {
		t.Fatal(err)
	}
	if compact(editedDoc["workspace"]) != compact(origDoc["workspace"]) {
		t.Fatalf("workspace sibling mutated: got %s, want %s", compact(editedDoc["workspace"]), compact(origDoc["workspace"]))
	}
	var origDirs, editedDirs map[string]json.RawMessage
	if err := json.Unmarshal(origDoc["directories"], &origDirs); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(editedDoc["directories"], &editedDirs); err != nil {
		t.Fatal(err)
	}
	if compact(editedDirs["nested"]) != compact(origDirs["nested"]) {
		t.Fatalf("directories.nested sibling mutated: got %s, want %s", compact(editedDirs["nested"]), compact(origDirs["nested"]))
	}

	// Symbolic inheritance modes round-trip through Core.
	for _, inherit := range []string{"workspace", "tool", "consumer"} {
		sym, err := client.EditToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceEditRequest{
			Document:  edited.Document,
			Directory: "nested/child",
			Consumer:  "dev.example.build/engine",
			Tool:      "dev.example.runtime:sdk",
			Value:     &ToolchainConsumerPreferenceValue{Inherit: inherit},
		})
		if err != nil {
			t.Fatalf("edit inherit %q: %v", inherit, err)
		}
		if compact(sym.Preferences.Stored) != `{"inherit":"`+inherit+`"}` {
			t.Fatalf("inherit %q stored = %s", inherit, compact(sym.Preferences.Stored))
		}
		if sym.Preferences.Fixed == nil || sym.Preferences.Fixed.Home == "" {
			t.Fatalf("inherit %q resolved nil fixed: %+v", inherit, sym.Preferences)
		}
	}

	// Resetting with Value == nil must send explicit "value": null, prune empty containers,
	// and restore the original fixture document.
	resetToInherit, err := client.EditToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceEditRequest{
		Document:  edited.Document,
		Directory: "nested/child",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
		Value:     nil,
	})
	if err != nil {
		t.Fatalf("reset to inherited: %v", err)
	}
	if compact(resetToInherit.Preferences.Stored) != "null" {
		t.Fatalf("reset stored = %s, want null", compact(resetToInherit.Preferences.Stored))
	}
	if resetToInherit.Preferences.Fixed == nil || resetToInherit.Preferences.Fixed.Home != "/fixture/parent-choice" {
		t.Fatalf("reset fixed = %+v, want /fixture/parent-choice", resetToInherit.Preferences.Fixed)
	}

	// Wire marshaling explicitly keeps `"value":null` when Value is nil.
	rawReq, err := json.Marshal(ToolchainConsumerPreferenceEditRequest{
		Document:  json.RawMessage(`{"version":1}`),
		Directory: ".",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
		Value:     nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(rawReq, []byte(`"value":null`)) {
		t.Fatalf("serialized request missing explicit value:null: %s", rawReq)
	}

	// Removing an absent override from an empty v1 document is a no-op.
	emptyDoc := json.RawMessage(`{"version":1}`)
	noop, err := client.EditToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceEditRequest{
		Document:  emptyDoc,
		Directory: ".",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
		Value:     nil,
	})
	if err != nil {
		t.Fatalf("noop reset: %v", err)
	}
	if compact(noop.Document) != `{"version":1}` || compact(noop.Preferences.Stored) != "null" || noop.Preferences.Source.Kind != "automatic" {
		t.Fatalf("noop reset = %+v (doc=%s), want untouched empty v1", noop.Preferences, compact(noop.Document))
	}

	// Setting then resetting a single workspace consumer override prunes empty containers back to {"version":1}.
	added, err := client.EditToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceEditRequest{
		Document:  emptyDoc,
		Directory: ".",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
		Value:     &ToolchainConsumerPreferenceValue{Fixed: &ToolchainFixed{Home: "/fixture/only-one"}},
	})
	if err != nil {
		t.Fatalf("add workspace consumer override: %v", err)
	}
	pruned, err := client.EditToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceEditRequest{
		Document:  added.Document,
		Directory: ".",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
		Value:     nil,
	})
	if err != nil {
		t.Fatalf("prune workspace consumer override: %v", err)
	}
	if compact(pruned.Document) != `{"version":1}` {
		t.Fatalf("pruned document = %s, want {\"version\":1}", compact(pruned.Document))
	}

	// Invalid requests fail closed with plugin.toolchain.invalidParams.
	invalidCases := []struct {
		name string
		req  ToolchainConsumerPreferenceEditRequest
	}{
		{"nil document", ToolchainConsumerPreferenceEditRequest{Directory: ".", Tool: "dev.example.runtime:sdk", Value: nil}},
		{"bad version", ToolchainConsumerPreferenceEditRequest{Document: json.RawMessage(`{"version":2}`), Directory: ".", Tool: "dev.example.runtime:sdk", Value: nil}},
		{"invalid consumer", ToolchainConsumerPreferenceEditRequest{Document: emptyDoc, Directory: ".", Consumer: "/", Tool: "dev.example.runtime:sdk", Value: nil}},
		{"invalid tool", ToolchainConsumerPreferenceEditRequest{Document: emptyDoc, Directory: ".", Tool: "BAD/TOOL", Value: nil}},
		{"illegal inherit on workspace general tool", ToolchainConsumerPreferenceEditRequest{Document: emptyDoc, Directory: ".", Tool: "dev.example.runtime:sdk", Value: &ToolchainConsumerPreferenceValue{Inherit: "workspace"}}},
		{"relative fixed home", ToolchainConsumerPreferenceEditRequest{Document: emptyDoc, Directory: ".", Tool: "dev.example.runtime:sdk", Value: &ToolchainConsumerPreferenceValue{Fixed: &ToolchainFixed{Home: "relative/sdk"}}}},
		{"empty value struct", ToolchainConsumerPreferenceEditRequest{Document: emptyDoc, Directory: ".", Tool: "dev.example.runtime:sdk", Value: &ToolchainConsumerPreferenceValue{}}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.EditToolchainConsumerPreferences(ctx, tc.req)
			var rejection *MarketplaceRejection
			if !errors.As(err, &rejection) || rejection.Code != "plugin.toolchain.invalidParams" {
				t.Fatalf("err = %v (%T), want MarketplaceRejection(plugin.toolchain.invalidParams)", err, err)
			}
		})
	}

	// Value with both Fixed and Inherit set fails before crossing C ABI.
	if _, err := client.EditToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceEditRequest{
		Document:  emptyDoc,
		Directory: ".",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
		Value:     &ToolchainConsumerPreferenceValue{Fixed: &ToolchainFixed{Home: "/fixture/a"}, Inherit: "workspace"},
	}); err == nil {
		t.Fatal("value with both Fixed and Inherit must fail")
	}
}

func TestEditToolchainConsumerPreferencesIsPayloadOnlyOverRemoteWorkspace(t *testing.T) {
	if !payloadOnlyCommands["toolchains.editConsumerPreferences"] {
		t.Fatal("toolchains.editConsumerPreferences must be in payloadOnlyCommands")
	}
	client := NewClient()
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx, cancel := context.WithTimeout(WithRemoteWorkspace(context.Background(), binding), 10*time.Second)
	defer cancel()
	if wire, _, _, err := remoteWorkspaceRequest(ctx, "toolchains.editConsumerPreferences"); wire != nil || err != nil {
		t.Fatalf("remoteWorkspaceRequest = %+v, %v; want nil, nil", wire, err)
	}
	edited, err := client.EditToolchainConsumerPreferences(ctx, ToolchainConsumerPreferenceEditRequest{
		Document:  json.RawMessage(`{"version":1}`),
		Directory: ".",
		Consumer:  "dev.example.build/engine",
		Tool:      "dev.example.runtime:sdk",
		Value:     &ToolchainConsumerPreferenceValue{Fixed: &ToolchainFixed{Home: "/fixture/ws"}},
	})
	if err != nil {
		t.Fatalf("payload-only remote edit failed: %v", err)
	}
	if edited.Preferences.Fixed == nil || edited.Preferences.Fixed.Home != "/fixture/ws" {
		t.Fatalf("fixed = %+v, want /fixture/ws", edited.Preferences.Fixed)
	}
}

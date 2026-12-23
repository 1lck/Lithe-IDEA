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

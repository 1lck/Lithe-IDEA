package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestToolchainPinEditingMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("toolchain-pin-edit.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Request struct {
			Document  json.RawMessage    `json:"document"`
			Directory string             `json:"directory"`
			Edits     []ToolchainPinEdit `json:"edits"`
		} `json:"request"`
		Document any `json:"document"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err = NewClient().EditToolchainPins(ctx, fixture.Request.Document, fixture.Request.Directory, fixture.Request.Edits)
	if err != nil {
		t.Fatal(err)
	}
	var got any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, fixture.Document) {
		t.Fatalf("edited document = %s", data)
	}
}

func TestToolchainProviderErrorCodesMatchSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("toolchains/error-code-versions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string `json:"name"`
			Version  int    `json:"version"`
			Number   int    `json:"number"`
			Code     string `json:"code"`
			Expected string `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("error-code-versions fixture had no cases")
	}
	client := NewClient()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			manifest := map[string]any{
				"schemaVersion":    0,
				"id":               "dev.lithe.test.toolchain",
				"displayName":      "Toolchain fixture",
				"version":          "1.0.0",
				"pluginAPIVersion": 0,
				"requires": map[string]any{
					"backend":            0,
					"toolDefinitions":    0,
					"toolchainProviders": tc.Version,
				},
				"vendor": map[string]any{
					"id":                   "dev.lithe.test",
					"displayName":          "Test",
					"signatureRequirement": "publisherPackage",
				},
				"permissions": []string{"backend.launch", "toolchains.provide"},
				"backend": map[string]any{
					"launch": map[string]any{"kind": "packaged", "path": "provider.exe"},
				},
				"toolchainProviders": []any{map[string]any{
					"id":          "fixture",
					"displayName": "Fixture provider",
					"tools":       []string{"dev.lithe.test.toolchain:tool"},
				}},
				"toolDefinitions": []any{map[string]any{
					"id":                "dev.lithe.test.toolchain:tool",
					"displayName":       "Fixture tool",
					"executableLayouts": []any{map[string]any{"path": "bin/fixture"}},
					"executables": []any{
						map[string]any{"id": "provider", "kind": "toolchain", "scope": "project"},
						map[string]any{"id": "shell", "kind": "command", "command": "fixture-tool"},
					},
					"version":  map[string]any{"arguments": []string{"--version"}, "pattern": "Fixture (\\d+(?:\\.\\d+)*)"},
					"commands": []string{"fixture-tool"},
					"launch":   []string{"${executable}", "${arguments}"},
				}},
			}
			manifestJSON, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			registryJSON, err := json.Marshal(struct {
				Plugins []ToolchainPlugin `json:"plugins"`
			}{[]ToolchainPlugin{{Manifest: manifestJSON}}})
			if err != nil {
				t.Fatal(err)
			}
			reqJSON, err := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "toolchains/query",
				"params": map[string]any{
					"operationID": "query-1",
					"generation":  1,
					"providerID":  "fixture",
					"authority":   map[string]any{"kind": "local"},
					"context":     nil,
					"workspace":   nil,
					"tools":       []string{"dev.lithe.test.toolchain:tool"},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			respJSON, err := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"error": map[string]any{
					"code":    tc.Number,
					"message": "Fixture diagnostic.",
					"data": map[string]any{
						"code":        tc.Code,
						"operationID": "query-1",
						"providerID":  "fixture",
					},
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			reg, regErr := client.ToolchainRegistryOf(ctx, []json.RawMessage{manifestJSON})
			if tc.Version == 0 || tc.Version == 1 {
				if regErr != nil {
					t.Fatalf("ToolchainRegistryOf failed for version %d: %v", tc.Version, regErr)
				}
				if len(reg.Providers) != 1 || reg.Providers[0].Version != tc.Version {
					t.Fatalf("ToolchainRegistryOf providers = %+v, want 1 provider with version %d", reg.Providers, tc.Version)
				}
			} else {
				var regRejection *MarketplaceRejection
				if !errors.As(regErr, &regRejection) || regRejection.Code != tc.Expected {
					t.Fatalf("ToolchainRegistryOf error = %v, want *MarketplaceRejection with code %q", regErr, tc.Expected)
				}
			}

			_, err = client.DecodeToolchainReply(ctx, ToolchainQuery{
				Registry:          registryJSON,
				PluginID:          "dev.lithe.test.toolchain",
				Request:           reqJSON,
				Response:          respJSON,
				CurrentGeneration: 1,
				Filesystem:        []ToolchainFileFact{},
				Platform:          "macos",
			})
			var rejection *MarketplaceRejection
			if !errors.As(err, &rejection) || rejection.Code != tc.Expected {
				t.Fatalf("DecodeToolchainReply error = %v, want *MarketplaceRejection with code %q", err, tc.Expected)
			}
		})
	}
}

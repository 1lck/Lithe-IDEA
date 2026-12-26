package core

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestPlanKeymapImportBindingsMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("keymap/import-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                  `json:"name"`
			Request  KeymapImportPlanRequest `json:"request"`
			Expected *KeymapImportPlan       `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("import-plan-v1.json has no cases")
	}
	client := NewClient()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.PlanKeymapImportBindings(testContext(t), tc.Request)
			if tc.Expected == nil {
				var coreErr *Error
				if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
					t.Fatalf("error = %v, want %s", err, CodeInvalidRequest)
				}
				return
			}
			if err != nil {
				t.Fatalf("PlanKeymapImportBindings error = %v", err)
			}
			if !reflect.DeepEqual(got, *tc.Expected) {
				t.Fatalf("got %#v, want %#v", got, *tc.Expected)
			}
		})
	}
}

func TestPlanKeymapImportBindingsNilSlicesAndInvalidRequests(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)

	got, err := client.PlanKeymapImportBindings(ctx, KeymapImportPlanRequest{
		Current:  nil,
		Incoming: KeymapImportIncoming{Bindings: nil},
	})
	if err != nil {
		t.Fatalf("nil slices error = %v", err)
	}
	if len(got.Displaced) != 0 || len(got.Conflicts) != 0 {
		t.Fatalf("nil slices = %#v, want empty", got)
	}

	got, err = client.PlanKeymapImportBindings(ctx, KeymapImportPlanRequest{
		Current: []KeymapImportCurrentBindings{
			{CommandID: "one", Keys: []KeymapImportShortcut{{Key: "f9", Modifiers: nil}}},
		},
		Incoming: KeymapImportIncoming{
			Bindings: []KeymapImportCommandBindings{
				{CommandID: "one", Keys: nil},
			},
		},
	})
	if err != nil {
		t.Fatalf("nil inner slices error = %v", err)
	}
	if len(got.Displaced) != 0 || len(got.Conflicts) != 0 {
		t.Fatalf("nil inner slices = %#v, want empty", got)
	}

	invalidCases := []struct {
		name string
		req  KeymapImportPlanRequest
	}{
		{
			name: "duplicate current commandID",
			req: KeymapImportPlanRequest{
				Current: []KeymapImportCurrentBindings{
					{CommandID: "dup", Keys: nil},
					{CommandID: "dup", Keys: nil},
				},
			},
		},
		{
			name: "duplicate key in current command",
			req: KeymapImportPlanRequest{
				Current: []KeymapImportCurrentBindings{
					{CommandID: "one", Keys: []KeymapImportShortcut{{Key: "f9"}, {Key: "f9"}}},
				},
			},
		},
		{
			name: "duplicate incoming commandID",
			req: KeymapImportPlanRequest{
				Current: []KeymapImportCurrentBindings{{CommandID: "one"}},
				Incoming: KeymapImportIncoming{
					Bindings: []KeymapImportCommandBindings{
						{CommandID: "one", Keys: []KeymapImportShortcut{{Key: "f9"}}},
						{CommandID: "one", Keys: []KeymapImportShortcut{{Key: "f8"}}},
					},
				},
			},
		},
		{
			name: "unknown incoming commandID",
			req: KeymapImportPlanRequest{
				Current: []KeymapImportCurrentBindings{{CommandID: "one"}},
				Incoming: KeymapImportIncoming{
					Bindings: []KeymapImportCommandBindings{
						{CommandID: "missing", Keys: []KeymapImportShortcut{{Key: "f9"}}},
					},
				},
			},
		},
		{
			name: "bare letter rejected",
			req: KeymapImportPlanRequest{
				Current: []KeymapImportCurrentBindings{{CommandID: "one"}},
				Incoming: KeymapImportIncoming{
					Bindings: []KeymapImportCommandBindings{
						{CommandID: "one", Keys: []KeymapImportShortcut{{Key: "a", Modifiers: nil}}},
					},
				},
			},
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.PlanKeymapImportBindings(ctx, tc.req)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("error = %v, want %s", err, CodeInvalidRequest)
			}
		})
	}
}

func TestPlanKeymapImportBindingsWorksWithUnattachedRemoteWorkspace(t *testing.T) {
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx := WithRemoteWorkspace(testContext(t), binding)
	got, err := NewClient().PlanKeymapImportBindings(ctx, KeymapImportPlanRequest{
		Current: []KeymapImportCurrentBindings{
			{CommandID: "editor.find", Keys: []KeymapImportShortcut{{Key: "f", Modifiers: []string{"meta"}}}},
			{CommandID: "navigate.gotoLine", Keys: []KeymapImportShortcut{{Key: "l", Modifiers: []string{"meta"}}}},
		},
		Incoming: KeymapImportIncoming{
			Bindings: []KeymapImportCommandBindings{
				{CommandID: "navigate.gotoLine", Keys: []KeymapImportShortcut{{Key: "f", Modifiers: []string{"meta"}}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("unattached remote workspace error = %v", err)
	}
	want := KeymapImportPlan{
		Displaced: []KeymapImportCommandBindings{
			{CommandID: "editor.find", Keys: []KeymapImportShortcut{{Key: "f", Modifiers: []string{"meta"}}}},
		},
		Conflicts: []KeymapImportConflict{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestPlanKeymapImportSourcesMatchesSharedFixture(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/keymap-import/keymap-import-provider.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(contractfixture.CoreFixture("keymap/source-plans-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Limits KeymapImportSourceLimits `json:"limits"`
		Cases  []struct {
			ProviderID string `json:"providerID"`
			Expected   *struct {
				Recognition []KeymapImportRecognitionProbe `json:"recognition"`
				Inputs      []KeymapImportInputSelector    `json:"inputs"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("source-plans-v1.json has no cases")
	}
	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.ProviderID, func(t *testing.T) {
			got, err := client.PlanKeymapImportSources(ctx, manifest, tc.ProviderID)
			if tc.Expected == nil {
				var coreErr *Error
				if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
					t.Fatalf("error = %v, want %s", err, CodeInvalidRequest)
				}
				return
			}
			if err != nil {
				t.Fatalf("PlanKeymapImportSources error = %v", err)
			}
			want := KeymapImportSourcePlan{
				Inputs:      tc.Expected.Inputs,
				Recognition: tc.Expected.Recognition,
				Limits:      fixture.Limits,
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestDecodeKeymapImportMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("keymap/import-provider-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				CommandIDs []string        `json:"commandIDs"`
				Reply      json.RawMessage `json:"reply"`
			} `json:"request"`
			Expected *KeymapImportIncoming `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("import-provider-v1.json has no cases")
	}
	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.DecodeKeymapImport(ctx, tc.Request.CommandIDs, tc.Request.Reply)
			if tc.Expected == nil {
				var coreErr *Error
				if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
					t.Fatalf("error = %v, want %s", err, CodeInvalidRequest)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecodeKeymapImport error = %v", err)
			}
			if !reflect.DeepEqual(got, *tc.Expected) {
				t.Fatalf("got %#v, want %#v", got, *tc.Expected)
			}
		})
	}
}

func TestKeymapImportSourceCommandsInvalidInputsAndRequestUnknownSession(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)

	for _, tc := range []struct {
		name string
		call func() error
	}{
		{
			name: "empty manifest",
			call: func() error {
				_, err := client.PlanKeymapImportSources(ctx, nil, "first")
				return err
			},
		},
		{
			name: "invalid manifest",
			call: func() error {
				_, err := client.PlanKeymapImportSources(ctx, json.RawMessage(`{}`), "first")
				return err
			},
		},
		{
			name: "empty decode reply",
			call: func() error {
				_, err := client.DecodeKeymapImport(ctx, []string{"one"}, nil)
				return err
			},
		},
		{
			name: "null decode reply",
			call: func() error {
				_, err := client.DecodeKeymapImport(ctx, []string{"one"}, json.RawMessage(`null`))
				return err
			},
		},
		{
			name: "unknown session request",
			call: func() error {
				_, err := client.RequestPluginKeymapImport(ctx, PluginKeymapImportRequest{
					SessionID:  "missing-session",
					ProviderID: "first",
					SnapshotID: "snap-1",
				})
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			var coreErr *Error
			if !errors.As(err, &coreErr) {
				t.Fatalf("expected *core.Error, got %T: %v", err, err)
			}
		})
	}
}

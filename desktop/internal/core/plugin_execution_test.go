package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestDeclarativeExecutionMatchesCommandPlansFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.Path("fixtures/languages/command-plans.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name       string          `json:"name"`
			Plugin     string          `json:"plugin"`
			LanguageID string          `json:"languageID"`
			Operation  string          `json:"operation"`
			Request    json.RawMessage `json:"request"`
			Expected   struct {
				Status string                      `json:"status"`
				Code   string                      `json:"code"`
				Plan   json.RawMessage             `json:"plan"`
				Items  []DeclarativeDiscoveredTest `json:"items"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	ctx := testContext(t)
	checked := 0
	for _, tc := range fixture.Cases {
		if tc.Operation != "runPlan" && tc.Operation != "discoverTests" && tc.Operation != "testPlan" {
			continue
		}
		checked++
		t.Run(tc.Operation+"/"+tc.Name, func(t *testing.T) {
			manifest, err := os.ReadFile(contractfixture.Path("fixtures/languages/" + tc.Plugin))
			if err != nil {
				t.Fatal(err)
			}
			switch tc.Operation {
			case "runPlan":
				var req DeclarativeRunPlanRequest
				if err := json.Unmarshal(tc.Request, &req); err != nil {
					t.Fatal(err)
				}
				got, err := client.PlanDeclarativeRun(ctx, manifest, tc.LanguageID, req)
				if tc.Expected.Status == "rejected" {
					assertMarketplaceCode(t, err, tc.Expected.Code)
					return
				}
				if err != nil {
					t.Fatalf("PlanDeclarativeRun() error: %v", err)
				}
				var want DeclarativeRunPlan
				if err := json.Unmarshal(tc.Expected.Plan, &want); err != nil {
					t.Fatal(err)
				}
				want.Arguments = nonNil(want.Arguments)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("PlanDeclarativeRun() = %#v, want %#v", got, want)
				}
			case "discoverTests":
				var req DeclarativeTestDiscoveryRequest
				if err := json.Unmarshal(tc.Request, &req); err != nil {
					t.Fatal(err)
				}
				got, err := client.DiscoverDeclarativeTests(ctx, manifest, tc.LanguageID, req)
				if tc.Expected.Status == "rejected" {
					assertMarketplaceCode(t, err, tc.Expected.Code)
					return
				}
				if err != nil {
					t.Fatalf("DiscoverDeclarativeTests() error: %v", err)
				}
				want := tc.Expected.Items
				if want == nil {
					want = []DeclarativeDiscoveredTest{}
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("DiscoverDeclarativeTests() = %#v, want %#v", got, want)
				}
			case "testPlan":
				var req DeclarativeTestPlanRequest
				if err := json.Unmarshal(tc.Request, &req); err != nil {
					t.Fatal(err)
				}
				got, err := client.PlanDeclarativeTest(ctx, manifest, tc.LanguageID, req)
				if tc.Expected.Status == "rejected" {
					assertMarketplaceCode(t, err, tc.Expected.Code)
					return
				}
				if err != nil {
					t.Fatalf("PlanDeclarativeTest() error: %v", err)
				}
				var want DeclarativeTestPlan
				if err := json.Unmarshal(tc.Expected.Plan, &want); err != nil {
					t.Fatal(err)
				}
				want.Arguments = nonNil(want.Arguments)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("PlanDeclarativeTest() = %#v, want %#v", got, want)
				}
			}
		})
	}
	if checked == 0 {
		t.Fatal("command-plans.json contained no runPlan/discoverTests/testPlan cases")
	}
}

func TestDeclarativeExecutionNilSlicesRejectionsAndPayloadOnlyRouting(t *testing.T) {
	manifest := json.RawMessage(`{
		"schemaVersion": 0,
		"id": "dev.lithe.test.exec-core",
		"displayName": "Exec Core Fixture",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"languages": 0, "executionProviders": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["process.run", "process.test"],
		"activationEvents": ["onRun:script", "onTest:script"],
		"languages": [{"id": "script", "displayName": "Script", "fileExtensions": ["sc"]}],
		"executionProviders": [{
			"languageID": "script",
			"run": {"executable": {"command": "runner"}, "arguments": ["${file}"]},
			"test": {
				"frameworkID": "script-test",
				"workspaceLabel": "All Script Tests",
				"projectMarkers": ["project.sc"],
				"testFilePatterns": ["*_test.sc"],
				"executable": {"command": "runner"},
				"workspaceArguments": ["test"],
				"fileArguments": ["test", "${file}"],
				"testCaseArguments": ["test", {"value": "${file}", "when": "fileSelected"}, "-k", "${testName}"]
			}
		}]
	}`)
	client := NewClient()
	// Unattached remote workspace proves all three commands stay local via payloadOnlyCommands.
	remoteCtx := WithRemoteWorkspace(context.Background(), NewRemoteWorkspace("/placeholder", "/srv/app", nil))

	items, err := client.DiscoverDeclarativeTests(remoteCtx, manifest, "script", DeclarativeTestDiscoveryRequest{RelativeProjectFilePaths: nil})
	if err != nil {
		t.Fatalf("DiscoverDeclarativeTests(nil) error: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("DiscoverDeclarativeTests(nil) = %#v, want empty", items)
	}

	runPlan, err := client.PlanDeclarativeRun(remoteCtx, manifest, "script", DeclarativeRunPlanRequest{RelativeFilePath: "main.sc"})
	if err != nil {
		t.Fatalf("PlanDeclarativeRun() error: %v", err)
	}
	if runPlan.Executable.Command != "runner" || len(runPlan.Arguments) != 1 || runPlan.Arguments[0] != "main.sc" {
		t.Fatalf("PlanDeclarativeRun() = %#v", runPlan)
	}

	// Nil file list normalizes to [] (not null), which Core rejects as unsupportedProject rather than invalid_request.
	_, err = client.PlanDeclarativeTest(remoteCtx, manifest, "script", DeclarativeTestPlanRequest{
		Scope:                    DeclarativeTestScope{Kind: "workspace"},
		RelativeProjectFilePaths: nil,
	})
	assertMarketplaceCode(t, err, "plugin.test.unsupportedProject")

	testPlan, err := client.PlanDeclarativeTest(remoteCtx, manifest, "script", DeclarativeTestPlanRequest{
		Scope:                    DeclarativeTestScope{Kind: "workspace"},
		RelativeProjectFilePaths: []string{"project.sc"},
	})
	if err != nil {
		t.Fatalf("PlanDeclarativeTest() error: %v", err)
	}
	if testPlan.FrameworkID != "script-test" || testPlan.Executable.Command != "runner" {
		t.Fatalf("PlanDeclarativeTest() = %#v", testPlan)
	}

	// Rejection paths.
	_, err = client.PlanDeclarativeRun(testContext(t), manifest, "unknown", DeclarativeRunPlanRequest{RelativeFilePath: "main.sc"})
	assertMarketplaceCode(t, err, "plugin.execution.unavailable")

	_, err = client.PlanDeclarativeRun(testContext(t), manifest, "script", DeclarativeRunPlanRequest{RelativeFilePath: "../escape.sc"})
	assertMarketplaceCode(t, err, "plugin.path.invalid")

	_, err = client.DiscoverDeclarativeTests(testContext(t), json.RawMessage(`{"id":123}`), "script", DeclarativeTestDiscoveryRequest{})
	assertMarketplaceCode(t, err, "plugin.manifest.invalid")
}

func assertMarketplaceCode(t *testing.T, err error, want string) {
	t.Helper()
	var rejection *MarketplaceRejection
	if !errors.As(err, &rejection) {
		t.Fatalf("error = %v (%T), want *MarketplaceRejection with code %q", err, err, want)
	}
	if rejection.Code != want {
		t.Fatalf("rejection.Code = %q, want %q (message=%q)", rejection.Code, want, rejection.Message)
	}
}

package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestWorkspaceApplication(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/run-configuration-types/workspace-launch.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), context.Background()
	kinds, _, err := client.RunConfigurationTypes(ctx, &RunTypePlugins{Plugins: []RunTypePlugin{{Manifest: manifest}}})
	if err != nil {
		t.Fatal(err)
	}
	var launcher *ApplicationLauncher
	for _, kind := range kinds {
		if kind.RunType != nil && kind.RunType.Type == "application" {
			launcher = kind.Launcher
		}
	}
	if launcher == nil || launcher.Function != "application.plan" || launcher.Targets == nil || launcher.Targets.Field != "entry" || launcher.RuntimeVersionField != "runtime" {
		t.Fatalf("application declaration = %+v", launcher)
	}
	root, temp := t.TempDir(), t.TempDir()
	decode := func(op, value string) (ApplicationResult, error) {
		return client.DecodeApplication(ctx, ApplicationReply{Manifest: manifest, WorkspaceRoot: root, TemporaryDirectory: temp, Type: "application", Operation: op, Result: json.RawMessage(value)})
	}
	list, err := decode("targets", `{"targets":[{"title":"Main","values":{"entry":"demo.Main","module":"api"}}]}`)
	if err != nil || len(list.Targets) != 1 || list.Targets[0].Values["module"] != "api" {
		t.Fatalf("targets=%+v err=%v", list, err)
	}
	run, err := decode("launch", `{"arguments":["-cp","${temporaryFile:cp}","demo.Main"],"temporaryFiles":[{"name":"cp","contents":"."}]}`)
	if err != nil || run.Start == nil || run.Start.Executable.Value != "vm" || len(run.Start.Arguments) != 3 || run.Start.Arguments[1] != filepath.Join(temp, "cp") {
		t.Fatalf("run=%+v err=%v", run.Start, err)
	}
	_, err = decode("launch", `{"arguments":[],"executable":{"kind":"tool","tool":"other"}}`)
	if err == nil {
		t.Fatal("allowed launcher tool override")
	}
	_, err = decode("targets", `{"targets":[{"title":"Main","values":{"entry":"demo.Main","runtime":"11"}}]}`)
	var rejection *MarketplaceRejection
	if !errors.As(err, &rejection) {
		t.Fatalf("picker supplied a runtime: %v", err)
	}
}

package core

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestCLISharedFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := os.ReadFile(contractfixture.CoreFixture("application/cli-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Launch []struct {
			Args                       []string
			Action                     string
			Detach, NewWindow, HandOff bool
			// Path is the planned path where the case names one; PluginID the plugin of a link.
			Path, PluginID string
		}
		Targets []struct {
			Kind, Mode string
			Plugins    bool
			Commands   []string
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	for _, test := range fixture.Launch {
		plan, err := client.PlanCLILaunch(ctx, test.Args)
		if err != nil || plan.Action != test.Action || plan.Detach != test.Detach ||
			plan.NewWindow != test.NewWindow || plan.HandOff != test.HandOff {
			t.Fatalf("launch %+v: %+v %v", test, plan, err)
		}
		if test.Path != "" && plan.Path != test.Path {
			t.Fatalf("launch %+v planned path %q", test, plan.Path)
		}
		// Only the link action carries a link, and its href is the canonical form of the plugin's.
		switch {
		case test.Action == "link" && (plan.Link == nil || plan.Link.Kind != "plugin" || plan.Link.PluginID != test.PluginID || plan.Link.Href != "lithe://plugins/"+test.PluginID):
			t.Fatalf("link %+v planned %+v", test, plan.Link)
		case test.Action != "link" && plan.Link != nil:
			t.Fatalf("launch %+v planned a link %+v", test, plan.Link)
		}
	}
	for _, test := range fixture.Targets {
		target, err := client.CLIOpenTarget(ctx, test.Kind)
		if err != nil || target.Mode != test.Mode || target.Plugins != test.Plugins {
			t.Fatalf("target %+v: %+v %v", test, target, err)
		}
		for _, command := range test.Commands {
			if !slices.Contains(target.Commands, command) {
				t.Fatalf("target %s does not permit %s", test.Kind, command)
			}
		}
	}
}

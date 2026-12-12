package core

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// The binding sends every case of Core's shared contribution catalog fixture and must decode
// Core's answer field for field: a field Core emits that the binding does not declare fails the
// strict decode of the expected response.
func TestInstalledContributionsFollowTheSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/installed-contributions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Plugins []InstalledPluginManifest `json:"plugins"`
			} `json:"request"`
			Response json.RawMessage `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the fixture has no cases")
	}
	client := NewClient()
	for _, item := range fixture.Cases {
		decoder := json.NewDecoder(bytes.NewReader(item.Response))
		decoder.DisallowUnknownFields()
		var want InstalledContributions
		if err := decoder.Decode(&want); err != nil {
			t.Fatalf("%s: the binding does not declare Core's answer: %v", item.Name, err)
		}
		got, err := client.InstalledContributionsOf(testContext(t), item.Request.Plugins)
		if err != nil {
			t.Fatalf("%s: %v", item.Name, err)
		}
		// Encoding compacts the raw features and defaults, which the fixture indents.
		gotJSON, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		wantJSON, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(gotJSON, wantJSON) {
			t.Fatalf("%s:\ngot  %s\nwant %s", item.Name, gotJSON, wantJSON)
		}
	}
}

// No installed plugin still sends an empty list, which Core answers with empty lists.
func TestInstalledContributionsOfNothing(t *testing.T) {
	got, err := NewClient().InstalledContributionsOf(testContext(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Plugins) != 0 || len(got.Summaries) != 0 || len(got.Rejected) != 0 {
		t.Fatalf("contributions = %+v", got)
	}
}

// A rejection names the plugin, the code and the field Core reported.
func TestManifestRejectionNamesThePlugin(t *testing.T) {
	var rejection ManifestRejection
	rejection.Error.Code, rejection.Error.Message, rejection.Error.Field = "invalid_manifest", "unknown field", "ui"
	if got := rejection.Err("dev.lithe.test").Error(); got != "plugin dev.lithe.test manifest rejected: invalid_manifest at ui: unknown field" {
		t.Fatalf("error = %q", got)
	}
}

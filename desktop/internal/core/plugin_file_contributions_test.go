package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func readPluginFixture(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/" + name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatal(err)
	}
}

func TestCustomEditorsFollowTheSharedFixture(t *testing.T) {
	type payload struct {
		Path     string               `json:"path"`
		Choices  []CustomEditorChoice `json:"choices"`
		EditorID string               `json:"editorID"`
	}
	var fixture struct {
		Editors []CustomEditorOffer `json:"editors"`
		Resolve []struct {
			Name    string                 `json:"name"`
			Payload payload                `json:"payload"`
			Result  CustomEditorResolution `json:"result"`
		} `json:"resolve"`
		Choose []struct {
			Name    string  `json:"name"`
			Payload payload `json:"payload"`
			Result  *struct {
				Choices []CustomEditorChoice `json:"choices"`
			} `json:"result"`
		} `json:"choose"`
	}
	readPluginFixture(t, "custom-editors.json", &fixture)
	if len(fixture.Resolve) == 0 || len(fixture.Choose) == 0 {
		t.Fatal("the fixture has no cases")
	}
	client := NewClient()
	for _, item := range fixture.Resolve {
		got, err := client.ResolveCustomEditors(testContext(t), item.Payload.Path, fixture.Editors, item.Payload.Choices)
		if err != nil || !reflect.DeepEqual(got, item.Result) {
			t.Errorf("%s: %+v, %v", item.Name, got, err)
		}
	}
	for _, item := range fixture.Choose {
		got, err := client.ChooseCustomEditor(testContext(t), item.Payload.Path, fixture.Editors, item.Payload.Choices, item.Payload.EditorID)
		if item.Result == nil {
			if err == nil {
				t.Errorf("%s: %+v", item.Name, got)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, item.Result.Choices) {
			t.Errorf("%s: %+v, %v", item.Name, got, err)
		}
	}
}

func TestFileMenusFollowTheSharedFixture(t *testing.T) {
	var fixture struct {
		Menus []FileMenuOffer `json:"menus"`
		Cases []struct {
			Name   string             `json:"name"`
			Path   string             `json:"path"`
			Place  string             `json:"place"`
			Result FileMenuResolution `json:"result"`
		} `json:"cases"`
	}
	readPluginFixture(t, "file-menus.json", &fixture)
	if len(fixture.Cases) == 0 {
		t.Fatal("the fixture has no cases")
	}
	client := NewClient()
	for _, item := range fixture.Cases {
		got, err := client.ResolveFileMenus(testContext(t), item.Path, item.Place, fixture.Menus)
		if err != nil || !reflect.DeepEqual(got, item.Result) {
			t.Errorf("%s: %+v, %v", item.Name, got, err)
		}
	}
}

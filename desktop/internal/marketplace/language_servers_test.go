package marketplace

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLanguageServerReleasesMatchHostAndKeepOrder(t *testing.T) {
	data := []byte(`{"schemaVersion":1,"servers":[{
        "id":"fixture","name":"Fixture LS","languages":["alpha","beta"],"arguments":["--stdio"],
        "plugin":{"id":"test.example.fixture","version":"2.0.0","serverVersion":"1.0.0"},
        "releases":[
            {"version":"3","downloads":[{"platforms":["other"]}]},
            {"version":"2","downloads":[{"platforms":["other"]},{"platforms":["host"],"url":"https://example.org/file.zip","archive":"zip","executable":"server"}]},
            {"version":"1","downloads":[{"platforms":["host","other"]}]}
        ]
    },{
        "id":"other","name":"Other LS","languages":["alpha"],"focus":"diagnostics",
        "initializationOptions":{"check":true},"workspaceConfiguration":{"mode":"project"},
        "releases":[{"version":"1","downloads":[{"platforms":["host"],"executable":"alternative"}]}]
    }]}`)
	catalog, err := serverOffers(data, "host")
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog["alpha"]) != 2 || len(catalog["beta"]) != 1 {
		t.Fatalf("candidates by language: %+v", catalog)
	}
	other := catalog["alpha"][1]
	if other.ID != "other" || other.Focus != "diagnostics" || string(other.InitializationOptions) != `{"check":true}` || string(other.WorkspaceConfiguration) != `{"mode":"project"}` {
		t.Fatalf("alternative lost its role or defaults: %+v", other)
	}
	for _, lang := range []string{"alpha", "beta"} {
		offer := catalog[lang][0]
		releases := offer.Releases
		if len(releases) != 2 || releases[0].Version != "2" || releases[0].Executable != "server" || releases[1].Version != "1" || offer.Plugin.ServerVersion != "1.0.0" || offer.Arguments[0] != "--stdio" {
			t.Fatalf("%s: %+v", lang, offer)
		}
	}
	service := New(nil, &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != serverCatalogURL {
			t.Errorf("unexpected catalog %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data))), Request: r}, nil
	})})
	if offers, err := service.LanguageServers(t.Context(), "host"); err == nil || offers != nil {
		t.Fatal("accepted catalog with an unpinned digest")
	}
}

func TestLanguageServerInstallerResolvesPlatformAndPackage(t *testing.T) {
	data := []byte(`{"schemaVersion":1,"installers":{"manager":{"steps":[["installer","{package}"]],"windows":[["manager.exe","{package}"]]}},"servers":[{"id":"fixture","method":"manager","package":"sample","runtime":"runner","languages":["test"],"releases":[{"version":"1.0","downloads":[{"platforms":["windows-x64","linux-x64"],"executable":"lib/run"}]}]}]}`)
	for platform, command := range map[string]string{"windows-x64": "manager.exe", "linux-x64": "installer"} {
		catalog, err := serverOffers(data, platform)
		if err != nil {
			t.Fatal(err)
		}
		r := catalog["test"][0].Releases[0]
		if r.Installer == nil || r.Installer.Steps[0][0] != command || r.Package != "sample" || r.Runtime != "runner" {
			t.Fatalf("%s: %+v", platform, r)
		}
	}
}

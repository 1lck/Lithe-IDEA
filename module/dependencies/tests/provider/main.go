package main

import (
	"encoding/json"
	"os"
	"strings"
	"unicode"

	"dev.lithe/dependencies/tests/provider/internal/inventory"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const (
	operation        = "dependencies.inventory"
	maxRows          = 256
	maxManifestBytes = 128 << 10
)

func main() {
	backend := lithe.NewBackend("dev.lithe.test.inventory").Version("0.1.0")
	if err := backend.Function(operation, fixtureInventory); err != nil {
		os.Exit(1)
	}
	if err := backend.Function("dependencies.update", fixtureUpdate); err != nil {
		os.Exit(1)
	}
	// A private function unrelated to the viewer, for liveness checks on the
	// captured provider session. It is not exported over API-35.
	if err := backend.Function("fixture.ping", func(_ json.RawMessage, _ *lithe.Context) (any, error) {
		return map[string]bool{"ready": true}, nil
	}); err != nil {
		os.Exit(1)
	}
	os.Exit(backend.Listen())
}

type workspace interface {
	GetFolders(lithe.WorkspaceContext) (json.RawMessage, error)
	ReadFile(lithe.WorkspaceContext, any) (json.RawMessage, error)
}

type declaration struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Kind    string `json:"kind"`
	Source  string `json:"source"`
	Locked  string `json:"locked"`
	Lookup  string `json:"lookup"`
	Reason  string `json:"reason"`
}

type snapshot struct {
	Rows     []declaration `json:"rows"`
	Issue    string        `json:"issue"`
	Warnings []string      `json:"warnings"`
	Limited  bool          `json:"limited"`
}

func empty(issue string) snapshot {
	return snapshot{Rows: []declaration{}, Issue: issue, Warnings: []string{}}
}

// The native host supplies the workspace reference separately from params.
func list(_ json.RawMessage, call *lithe.Context) (any, error) {
	call.SuppressSuccessDiagnostics()
	data := empty("noProject")
	if ctx := call.WorkspaceContext(); ctx != nil {
		host := call.Host()
		data = empty("")
		for _, method := range []string{"getFolders", "readFile"} {
			if ok, err := host.Supports("lithe/host/workspace/" + method); err != nil || !ok {
				data.Issue = "unavailable"
				break
			}
		}
		if data.Issue == "" {
			data = load(host.Workspace(), *ctx, call.CheckCancelled)
		}
	}
	if err := call.CheckCancelled(); err != nil {
		return nil, err
	}
	if data.Issue != "" && data.Issue != "noProject" {
		if err := call.Diagnostics().Degraded(operation, data.Issue); err != nil {
			return nil, err
		}
	}
	if data.Limited {
		if err := call.Diagnostics().Degraded(operation, "rowLimit"); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func load(ws workspace, ctx lithe.WorkspaceContext, check func() error) snapshot {
	if check() != nil {
		return empty("")
	}
	var roots struct{ Folders []struct{ RootID string } }
	raw, err := ws.GetFolders(ctx)
	if err != nil || json.Unmarshal(raw, &roots) != nil || roots.Folders == nil {
		return empty("unavailable")
	}
	if len(roots.Folders) == 0 {
		return empty("noProject")
	}
	root := roots.Folders[0].RootID
	if root == "" {
		return empty("unavailable")
	}
	data := empty("")
	for _, name := range []string{"go.mod", "package.json"} {
		if check() != nil {
			break
		}
		raw, err := ws.ReadFile(ctx, map[string]any{"resource": map[string]string{"rootID": root, "path": name}})
		if check() != nil {
			break
		}
		if hostCode(err) == "plugin.host.notFound" {
			continue
		}
		var file struct {
			Text        *string
			IsTruncated *bool
		}
		if err != nil || json.Unmarshal(raw, &file) != nil || file.Text == nil || file.IsTruncated == nil || *file.IsTruncated || len(*file.Text) > maxManifestBytes {
			data.Warnings = append(data.Warnings, name)
			continue
		}
		rows, err := inventory.Parse(name, []byte(*file.Text))
		if err != nil {
			data.Warnings = append(data.Warnings, name)
			continue
		}
		if len(rows) == 0 || check() != nil {
			continue
		}
		meta := metadata(name, *file.Text, ws, ctx, root)
		if check() != nil {
			break
		}
		// An optional/local override must also protect a same-name peer or dev row.
		if name == "package.json" {
			meta.local = make(map[string]bool)
			for _, row := range rows {
				if row.Version == "[redacted]" || strings.HasPrefix(row.Version, "workspace:") {
					meta.local[row.Name] = true
				}
			}
		}
		for _, row := range rows {
			if len(data.Rows) == maxRows {
				data.Limited = true
				break
			}
			data.Rows = append(data.Rows, meta.describe(row))
		}
	}
	if len(data.Warnings) > 0 {
		data.Issue = "manifestUnavailable"
	}
	return data
}

func cell(value string) string {
	runes := []rune(value)
	if len(runes) > 1024 {
		runes = runes[:1024]
		runes[1023] = '…'
	}
	for i, r := range runes {
		if unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control) {
			runes[i] = '�'
		}
	}
	return string(runes)
}

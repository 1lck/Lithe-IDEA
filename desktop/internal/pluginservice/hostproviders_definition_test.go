package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type definitionProviderKernel struct {
	*realActionDecoder
	service *Service
	answer  json.RawMessage
}

func (k *definitionProviderKernel) InvokePluginFunctionInContext(_ context.Context, session, operation, plugin, _ string, params, _ json.RawMessage, _ int) (string, error) {
	var argument struct {
		Document struct {
			ID      string `json:"documentID"`
			Version int    `json:"version"`
		} `json:"document"`
		Position struct {
			Line      int `json:"line"`
			Character int `json:"character"`
		} `json:"position"`
	}
	if err := json.Unmarshal(params, &argument); err != nil || argument.Document.ID == "" {
		return "", errors.New("definition provider did not receive the versioned document envelope")
	}
	backend := k.service.Host.Running(plugin)
	if backend == nil || backend.Session.ID != session {
		return "", ErrBackendUnavailable
	}
	backend.observe(core.BackendEvent{
		Type:        "requestCompleted",
		OperationID: operation,
		Result:      mustMarshal(map[string]any{"value": k.answer}),
	})
	return operation, nil
}

func TestPluginDefinitionsNormalizesFileURIs(t *testing.T) {
	kernel := &definitionProviderKernel{realActionDecoder: &realActionDecoder{notifyKernel: &notifyKernel{}}}
	s, workspace := openEditorServiceWith(t, kernel, &fakeWorkbench{})
	kernel.service = s

	const pluginID = "dev.lithe.test.definition"
	const sessionID = "session-definition"
	s.Host.mu.Lock()
	s.Host.sessions[pluginID] = &BackendSession{
		host:      s.Host,
		PluginID:  pluginID,
		Session:   pluginbackend.Session{ID: sessionID},
		functions: map[string]bool{"def.locate": true},
		waiters:   map[string]chan core.BackendEvent{},
		done:      make(chan struct{}),
		changed:   make(chan struct{}),
		ready:     true,
	}
	s.Host.mu.Unlock()

	callCtx := pluginhost.WithCaller(t.Context(), pluginhost.Caller{PluginID: pluginID, SessionID: sessionID})
	_, failure := s.HostServices.Respond(callCtx, methodRegisterEditorProviders, json.RawMessage(`{`+contextJSONOf(workspace)+`,"id":"defs","selector":{"fileExtensions":["java"]},"providers":{"definition":{"function":"def.locate"}}}`))
	if failure != nil {
		t.Fatalf("register definition provider: %+v", failure)
	}

	targetPath := filepath.Join(workspace.Path, "UserMapper.xml")
	localURI := fileURI(targetPath)
	remoteAuthorityURI := "file://fileserver/share/UserMapper.xml"
	windowsDriveURI := "file:///D:/work/demo-app/module-a/src/main/resources/mapper/UserMapper.xml"
	jarURI := "jar:file:///lib/rt.jar!/java/lang/String.class"

	kernel.answer = mustMarshal([]map[string]any{
		{
			"uri": localURI,
			"range": map[string]any{
				"start": map[string]int{"line": 17, "character": 16},
				"end":   map[string]int{"line": 17, "character": 40},
			},
		},
		{
			"targetUri": localURI,
			"targetRange": map[string]any{
				"start": map[string]int{"line": 10, "character": 0},
				"end":   map[string]int{"line": 20, "character": 0},
			},
			"targetSelectionRange": map[string]any{
				"start": map[string]int{"line": 12, "character": 4},
				"end":   map[string]int{"line": 12, "character": 18},
			},
		},
		{
			"uri": remoteAuthorityURI,
			"range": map[string]any{
				"start": map[string]int{"line": 0, "character": 0},
				"end":   map[string]int{"line": 0, "character": 5},
			},
		},
		{
			"uri": windowsDriveURI,
			"range": map[string]any{
				"start": map[string]int{"line": 17, "character": 16},
				"end":   map[string]int{"line": 17, "character": 40},
			},
		},
		{
			"uri": jarURI,
			"range": map[string]any{
				"start": map[string]int{"line": 1, "character": 2},
				"end":   map[string]int{"line": 1, "character": 8},
			},
		},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	got, err := s.PluginDefinitions(ctx, workspace.Path, "Main.java", "java", "1", 1, 0, 0)
	if err != nil {
		t.Fatalf("PluginDefinitions error: %v", err)
	}
	if len(got) != 5 {
		t.Fatalf("len(locations) = %d, want 5: %+v", len(got), got)
	}

	if got[0].FilePath != targetPath || got[0].Range.Start.Line != 17 || got[0].Range.Start.UTF16Column != 16 || got[0].Range.End.Line != 17 || got[0].Range.End.UTF16Column != 40 {
		t.Fatalf("local location = %+v, want FilePath=%q range 17:16..17:40", got[0], targetPath)
	}
	if got[1].FilePath != targetPath || got[1].Range.Start.Line != 12 || got[1].Range.Start.UTF16Column != 4 {
		t.Fatalf("LocationLink selection = %+v, want FilePath=%q range 12:4", got[1], targetPath)
	}

	wantRemotePath := ""
	wantDrivePath := ""
	if runtime.GOOS == "windows" {
		wantRemotePath = `\\fileserver\share\UserMapper.xml`
		wantDrivePath = `D:\work\demo-app\module-a\src\main\resources\mapper\UserMapper.xml`
	} else {
		wantDrivePath = filepath.FromSlash("/D:/work/demo-app/module-a/src/main/resources/mapper/UserMapper.xml")
	}
	if got[2].FilePath != wantRemotePath {
		t.Fatalf("remote authority URI %q -> FilePath=%q, want %q", remoteAuthorityURI, got[2].FilePath, wantRemotePath)
	}
	if got[3].FilePath != wantDrivePath {
		t.Fatalf("Windows drive URI %q -> FilePath=%q, want %q", windowsDriveURI, got[3].FilePath, wantDrivePath)
	}
	if got[4].FilePath != "" || got[4].URI != jarURI {
		t.Fatalf("non-file URI = %+v, want empty FilePath and preserved URI %q", got[4], jarURI)
	}
}

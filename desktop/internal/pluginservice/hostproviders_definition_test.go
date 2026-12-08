package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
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

func TestFileURILocalPathWindowsAndPOSIX(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		goos string
		want string
	}{
		{
			name: "windows issue 2811 drive path",
			raw:  "file:///D:/work/demo-app/module-a/src/main/resources/mapper/UserMapper.xml",
			goos: "windows",
			want: `D:\work\demo-app\module-a\src\main\resources\mapper\UserMapper.xml`,
		},
		{
			name: "windows lowercase drive path",
			raw:  "file:///d:/work/UserMapper.xml",
			goos: "windows",
			want: `d:\work\UserMapper.xml`,
		},
		{
			name: "windows drive root",
			raw:  "file:///D:/",
			goos: "windows",
			want: `D:\`,
		},
		{
			name: "windows percent encoded colon spaces and utf8",
			raw:  "file:///D%3A/work/my%20app/%E4%B8%AD%E6%96%87/UserMapper.xml",
			goos: "windows",
			want: `D:\work\my app\中文\UserMapper.xml`,
		},
		{
			name: "windows uppercase scheme",
			raw:  "FILE:///D:/work/Upper.xml",
			goos: "windows",
			want: `D:\work\Upper.xml`,
		},
		{
			name: "windows localhost authority",
			raw:  "file://localhost/D:/work/Bar.xml",
			goos: "windows",
			want: `D:\work\Bar.xml`,
		},
		{
			name: "windows uppercase localhost authority",
			raw:  "file://LOCALHOST/D:/work/Bar.xml",
			goos: "windows",
			want: `D:\work\Bar.xml`,
		},
		{
			name: "windows unc path",
			raw:  "file://fileserver/share/Baz.xml",
			goos: "windows",
			want: `\\fileserver\share\Baz.xml`,
		},
		{
			name: "windows unc path with empty host and double slash",
			raw:  "file:////fileserver/share/Baz.xml",
			goos: "windows",
			want: `\\fileserver\share\Baz.xml`,
		},
		{
			name: "windows unc share root",
			raw:  "file://fileserver/share",
			goos: "windows",
			want: `\\fileserver\share`,
		},
		{
			name: "windows rejects relative posix-like path",
			raw:  "file:///relative/no-drive.xml",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects bare drive without slash",
			raw:  "file:///D:",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects non-alpha drive",
			raw:  "file:///1:/bad.xml",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects unc host without share",
			raw:  "file://fileserver",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects unc host with trailing slash only",
			raw:  "file://fileserver/",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects unc empty share segment",
			raw:  "file://fileserver//share/a.xml",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects unc dotdot share",
			raw:  "file://fileserver/../a.xml",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects unc drive colon in share",
			raw:  "file://fileserver/C:/a.xml",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects drive in host",
			raw:  "file://C:/work/bad.xml",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects userinfo",
			raw:  "file://user@localhost/D:/a.xml",
			goos: "windows",
			want: "",
		},
		{
			name: "windows rejects opaque file uri",
			raw:  "file:relative/a.xml",
			goos: "windows",
			want: "",
		},
		{
			name: "darwin standard path",
			raw:  "file:///Users/dev/Foo.xml",
			goos: "darwin",
			want: filepath.FromSlash("/Users/dev/Foo.xml"),
		},
		{
			name: "linux localhost path",
			raw:  "file://localhost/Users/dev/Foo.xml",
			goos: "linux",
			want: filepath.FromSlash("/Users/dev/Foo.xml"),
		},
		{
			name: "darwin percent encoded spaces and utf8",
			raw:  "file:///tmp/my%20app/%E4%B8%AD%E6%96%87.xml",
			goos: "darwin",
			want: filepath.FromSlash("/tmp/my app/中文.xml"),
		},
		{
			name: "posix rejects remote authority",
			raw:  "file://fileserver/share/Baz.xml",
			goos: "darwin",
			want: "",
		},
		{
			name: "posix rejects userinfo",
			raw:  "file://user@localhost/Users/dev/Foo.xml",
			goos: "linux",
			want: "",
		},
		{
			name: "posix rejects opaque file uri",
			raw:  "file:relative/Foo.xml",
			goos: "darwin",
			want: "",
		},
		{
			name: "non-file jar uri",
			raw:  "jar:file:///lib/rt.jar!/java/lang/String.class",
			goos: "windows",
			want: "",
		},
		{
			name: "non-file https uri",
			raw:  "https://example.com/a",
			goos: "darwin",
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := url.Parse(tc.raw)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", tc.raw, err)
			}
			if got := FileURILocalPath(parsed, tc.goos); got != tc.want {
				t.Fatalf("FileURILocalPath(%q, %q) = %q, want %q", tc.raw, tc.goos, got, tc.want)
			}
		})
	}

	if got := FileURILocalPath(nil, "windows"); got != "" {
		t.Fatalf("FileURILocalPath(nil, windows) = %q, want empty", got)
	}
	if got := FileURILocalPath(&url.URL{Scheme: "FILE", Path: "/D:/work/Upper.xml"}, "windows"); got != `D:\work\Upper.xml` {
		t.Fatalf("uppercase URL struct = %q", got)
	}
}

// The macOS smoke test uses the pinned native loader and the built Core, not
// a web view or a headless driver. The host network and credential services are offline fixtures.
package main

/*
#include <stdlib.h>
#include <mach-o/dyld.h>
#include "lithe_core.h"
*/
import "C"

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	panel "dev.lithe.github/tests"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func init() { runtime.LockOSThread() }

// The loader may stage a private copy under a different name. Compare bytes,
// including newly mapped images, not just the spelling of the library path.
func hostImages() map[string]bool {
	images := map[string]bool{}
	for i, count := C.uint32_t(0), C._dyld_image_count(); i < count; i++ {
		images[C.GoString(C._dyld_get_image_name(i))] = true
	}
	return images
}

func verifyMapping(initial map[string]bool, digest string, expected bool) error {
	loaded := false
	for path := range hostImages() {
		if initial[path] {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			// Frameworks in the system shared cache need not exist on disk.
			if os.IsNotExist(err) && (strings.HasPrefix(path, "/System/") || strings.HasPrefix(path, "/usr/lib/")) {
				continue
			}
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) == digest {
			loaded = true
		}
	}
	if loaded != expected {
		return fmt.Errorf("host mapped native module: got %t, want %t", loaded, expected)
	}
	fmt.Printf("macOS dyld: host mapped module=%t\n", loaded)
	return nil
}

type object = map[string]any

func core(command string, payload object, out any) error {
	data, err := json.Marshal(object{"command": command, "payload": payload})
	if err != nil {
		return err
	}
	input := C.CString(string(data))
	defer C.free(unsafe.Pointer(input))
	output := C.lithe_core_execute_json(input)
	if output == nil {
		return errors.New("no Core response")
	}
	defer C.lithe_core_free_string(output)
	var reply struct {
		OK    bool
		Data  json.RawMessage
		Error struct{ Code string }
	}
	if err := json.Unmarshal([]byte(C.GoString(output)), &reply); err != nil {
		return err
	}
	if !reply.OK {
		return fmt.Errorf("%s: %s", command, reply.Error.Code)
	}
	if out != nil {
		return json.Unmarshal(reply.Data, out)
	}
	return nil
}

type backend struct {
	SessionID string
	folder    string
}

func (b backend) wait(ctx context.Context, phase string) (json.RawMessage, error) {
	for ctx.Err() == nil {
		var batch struct {
			Events []struct {
				SessionID, State, OperationID, Method, Type string
				Result                                      struct {
					Value         json.RawMessage
					HostRequestID string
					Params        struct {
						URL, Method string
						Headers     map[string]string
					}
				}
			}
		}
		if err := core("lsp.waitEvents", object{"sessionId": b.SessionID, "timeoutMilliseconds": 100}, &batch); err != nil {
			return nil, err
		}
		for _, e := range batch.Events {
			if e.SessionID != b.SessionID {
				continue
			}
			if e.Type == "hostRequest" {
				var result any
				switch e.Method {
				case "lithe/host/workspace/getContext":
					result = object{"contextID": "fixture", "generation": 1, "authority": object{"kind": "local"}, "folders": []object{{"path": b.folder}}}
				case "lithe/host/credentials/get":
					result = object{"secret": "fixture-only"}
				case "lithe/host/network/request":
					p := e.Result.Params
					if p.Method != "GET" || p.Headers["Authorization"] != "Bearer fixture-only" {
						return nil, errors.New("unexpected transport request")
					}
					var body string
					switch p.URL {
					case "https://api.github.com/user":
						body = `{"login":"fixture"}`
					case "https://api.github.com/search/issues?q=involves%3A%40me+is%3Aopen+archived%3Afalse&sort=updated&order=desc&per_page=20&page=1":
						body = `{"items":[{"number":7,"title":"Native round trip","state":"open","user":{"login":"fixture"},"repository_url":"https://api.github.com/repos/demo/repo"}]}`
					default:
						return nil, errors.New("unexpected API path")
					}
					result = object{"status": 200, "headers": object{}, "body": body, "encoding": "utf8"}
				default:
					return nil, errors.New("unexpected host request")
				}
				if err := core("lsp.hostResponse", object{"sessionId": b.SessionID, "hostRequestID": e.Result.HostRequestID, "result": result}, nil); err != nil {
					return nil, err
				}
				continue
			}
			if e.State == phase {
				return nil, nil
			}
			if e.State == "stopped" || e.State == "failed" {
				return nil, errors.New("unexpected backend termination")
			}
			if (phase == "repos" || phase == "account") && e.OperationID == "smoke."+phase && e.Type == "requestCompleted" && e.Method == "lithe/function/invoke" {
				return e.Result.Value, nil
			}
			if phase == "list" && e.OperationID == "smoke.list" && e.Type == "requestCompleted" && e.Method == "lithe/function/invoke" {
				var page struct{ Items []struct{ Title string } }
				if json.Unmarshal(e.Result.Value, &page) != nil || len(page.Items) != 1 || page.Items[0].Title != "Native round trip" {
					return nil, errors.New("unexpected GitHub list result")
				}
				return e.Result.Value, nil
			}
		}
	}
	return nil, ctx.Err()
}

func (b backend) stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session := object{"sessionId": b.SessionID}
	err := core("lsp.stopServer", session, nil)
	_, stopped := b.wait(ctx, "stopped")
	return errors.Join(err, stopped, core("lsp.destroyServer", session, nil))
}

func smoke(root, fixture string) (err error) {
	data, err := os.ReadFile(filepath.Join(root, "plugin.json"))
	if err != nil {
		return err
	}
	var manifest struct {
		ID      string
		Backend struct{ Launch struct{ Path string } }
		UI      struct {
			ToolWindows []struct {
				ID         string
				NativeView struct {
					Library, SHA256 string
					MaxPending      uint32
				}
			}
		}
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	b := backend{folder: fixture}
	uri := url.URL{Scheme: "file", Path: fixture}
	if err := core("lsp.startServer", object{
		"pluginId": manifest.ID, "providerId": manifest.ID, "role": "backend", "functionRelayEnabled": false,
		"hostServices": []string{"credentials", "lithe/host/network/request", "workspace"},
		"rootUri":      uri.String(), "workingDirectory": fixture, "environment": object{"PATH": "/usr/bin", "HOME": fixture},
		"executablePath": filepath.Join(root, manifest.Backend.Launch.Path), "locale": "zh-CN",
	}, &b); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, b.stop()) }()
	ready, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := b.wait(ready, "ready"); err != nil {
		return err
	}
	w := manifest.UI.ToolWindows[0]
	wake := new(app.Invalidator)
	var completed atomic.Bool
	var frames int
	var viewErr error
	worker := make(chan error, 4)
	o := panel.Options{Package: root, PluginID: manifest.ID, Locale: "zh-CN", Library: w.NativeView.Library,
		SHA256: w.NativeView.SHA256, MaxPending: w.NativeView.MaxPending, Surface: "toolWindow:" + w.ID}
	o.Invoke = func(ctx context.Context, name string, args json.RawMessage) (result json.RawMessage, err error) {
		defer func() {
			select {
			case worker <- err:
			default:
			}
		}()
		var params object
		if json.Unmarshal(args, &params) != nil {
			return nil, errors.New("malformed query")
		}
		op, phase := "smoke.repos", "repos"
		switch name {
		case "github.account":
			if params["action"] != "status" {
				return nil, errors.New("only fixture status is allowed")
			}
			op, phase = "smoke.account", "account"
		case "github.repos":
			if params["action"] != "get" {
				return nil, errors.New("unexpected repositories query")
			}
		case "github.list":
			op, phase = "smoke.list", "list"
			// This isolated workspace has no origin; only personal search is expected.
			if params["kind"] != "inbox" || params["state"] != "open" || params["repo"] != "" {
				return nil, errors.New("unexpected initial query")
			}
		default:
			return nil, fmt.Errorf("unexpected function %s", name)
		}
		if err := core("lsp.functionRequest", object{
			"sessionId": b.SessionID, "operationId": op, "nativeView": true,
			"context":  object{"contextID": "fixture", "generation": 1},
			"function": object{"pluginID": manifest.ID, "functionID": name}, "params": params,
		}, nil); err != nil {
			return nil, err
		}
		result, err = b.wait(ctx, phase)
		if ctx.Err() != nil {
			err = errors.Join(err, core("lsp.cancelOperation", object{"sessionId": b.SessionID, "operationId": op}, nil))
		}
		if err == nil && name == "github.list" {
			completed.Store(true)
		}
		return result, err
	}
	// Wake runs after the bridge has queued the reply. The initial draw has
	// no redraw request; only a subsequent frame can consume the completion.
	o.Wake = func() { wake.Invalidate() }
	o.Execution.Mode = panel.InProcess
	if os.Getenv("GITHUB_PANEL_ISOLATED") == "1" {
		o.Execution.Mode = panel.Isolated
		o.Execution.Executable, err = os.Executable()
		if err != nil {
			return err
		}
	}
	initial := hostImages()
	s, err := panel.OpenView(context.Background(), o)
	if err != nil {
		return err
	}
	var delivered bool
	err = app.RunApplication(func(a *app.Application) error {
		_, err := desktop.OpenWindow(a, app.Config{Title: "GitHub · Native smoke", Width: 380, Height: 480, Invalidator: wake}, ui.PageConfig{View: func() {
			ready := completed.Load()
			ui.Column().Fill().Children(func() { viewErr = errors.Join(viewErr, s.View()) })
			frames++
			if ready || viewErr != nil {
				delivered = ready
				a.Delivery().Post(a.Quit)
			}
		}})
		return err
	})
	err = errors.Join(err, viewErr, verifyMapping(initial, o.SHA256, o.Execution.Mode == panel.InProcess), s.Close(), capi.LastError())
	if frames != 0 {
		select {
		case callErr := <-worker:
			err = errors.Join(err, callErr)
		case <-time.After(5 * time.Second):
			err = errors.Join(err, errors.New("native callback missing"))
		}
	}
	if !delivered || frames < 2 {
		err = errors.Join(err, errors.New("no result frame"))
	}
	return err
}

func main() {
	if err := smoke(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("macOS: native window → v2 → Core nativeView → packaged Zig backend → fixture host → result frame; clean shutdown")
}

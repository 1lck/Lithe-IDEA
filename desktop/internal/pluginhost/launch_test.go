package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// launchPackage creates a package holding an executable program and a data file.
func launchPackage(t *testing.T) string {
	t.Helper()
	root := writePackage(t, map[string]string{
		"bin/server":  "binary",
		"lib/data.js": "code",
		"lib/main.js": "entry",
	})
	if runtime.GOOS == "windows" {
		current, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		image, err := os.ReadFile(current)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "bin", "server"), image, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(root, "bin", "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestVerifyLaunchPackaged(t *testing.T) {
	root := launchPackage(t)
	resolved, err := VerifyLaunch(root, Launch{
		Kind:     LaunchPackaged,
		Path:     "bin/server",
		Required: []string{"lib/data.js"},
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if resolved.Executable != filepath.Join(root, "bin", "server") {
		t.Fatalf("executable = %q", resolved.Executable)
	}
	if len(resolved.Required) != 1 || resolved.Required[0] != filepath.Join(root, "lib", "data.js") {
		t.Fatalf("required = %v", resolved.Required)
	}
	if resolved.Entry != "" || resolved.Runtime != "" {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestVerifyLaunchPackagedRefusals(t *testing.T) {
	root := launchPackage(t)
	cases := map[string]Launch{
		"no program":       {Kind: LaunchPackaged},
		"missing program":  {Kind: LaunchPackaged, Path: "bin/absent"},
		"not executable":   {Kind: LaunchPackaged, Path: "lib/data.js"},
		"escaping program": {Kind: LaunchPackaged, Path: "../server"},
		"missing required": {Kind: LaunchPackaged, Path: "bin/server", Required: []string{"lib/absent"}},
		"unknown kind":     {Kind: "container"},
	}
	for name, launch := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := VerifyLaunch(root, launch); !errors.Is(err, ErrPackagePath) && !errors.Is(err, ErrNotExecutable) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestVerifyLaunchRuntime(t *testing.T) {
	root := launchPackage(t)
	resolved, err := VerifyLaunch(root, Launch{
		Kind:            LaunchRuntime,
		PackagedRuntime: "bin/server",
		Entry:           "lib/main.js",
		Required:        []string{"lib/data.js"},
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if resolved.Runtime != filepath.Join(root, "bin", "server") {
		t.Fatalf("runtime = %q", resolved.Runtime)
	}
	if resolved.Entry != filepath.Join(root, "lib", "main.js") {
		t.Fatalf("entry = %q", resolved.Entry)
	}
	if len(resolved.Required) != 1 {
		t.Fatalf("required = %v", resolved.Required)
	}
}

func TestVerifyLaunchRuntimeWithoutEntry(t *testing.T) {
	root := launchPackage(t)
	resolved, err := VerifyLaunch(root, Launch{Kind: LaunchRuntime, PackagedRuntime: "bin/server"})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if resolved.Entry != "" {
		t.Fatalf("entry = %q", resolved.Entry)
	}
}

func TestVerifyLaunchRuntimeRefusesMissingRuntime(t *testing.T) {
	root := launchPackage(t)
	if _, err := VerifyLaunch(root, Launch{Kind: LaunchRuntime, Entry: "lib/main.js"}); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
}

func TestVerifyLaunchRefusesSymlinkedProgram(t *testing.T) {
	root := launchPackage(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skipf("this platform cannot create symbolic links: %v", err)
	}
	if _, err := VerifyLaunch(root, Launch{Kind: LaunchPackaged, Path: "linked"}); !errors.Is(err, ErrPackageSymlink) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveCommand(t *testing.T) {
	lookup := func(name string) (string, error) {
		if name == "gopls" {
			return "/usr/local/bin/gopls", nil
		}
		return "", errors.New("not found")
	}
	// The first available command wins, in the order the plan offers them.
	if path, err := ResolveCommand([]string{"pylsp", "gopls"}, lookup); err != nil || path != "/usr/local/bin/gopls" {
		t.Fatalf("path = %q, err = %v", path, err)
	}
	// A missing command is plugin.command.missing, naming every command looked for.
	var missing *CommandMissingError
	if _, err := ResolveCommand([]string{"pylsp", "pyright"}, lookup); !errors.As(err, &missing) || strings.Join(missing.Commands, ",") != "pylsp,pyright" {
		t.Fatalf("err = %v", err)
	}
	// The contract lists bare command names; a path would name a file the host never
	// checked.
	if _, err := ResolveCommand([]string{"/bin/sh", `..\sh`}, lookup); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
	if _, err := ResolveCommand([]string{"gopls"}, nil); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
	if _, err := ResolveCommand(nil, lookup); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
}

func TestVerifyLaunchSystemCommand(t *testing.T) {
	root := launchPackage(t)
	resolved, err := VerifyLaunch(root, Launch{
		Kind:     LaunchSystemCommand,
		Commands: []string{"gopls"},
		Required: []string{"lib/data.js"},
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	// The host resolves the command itself, so verification leaves it empty and only
	// proves the package files the launch needs.
	if resolved.Executable != "" || resolved.Runtime != "" {
		t.Fatalf("resolved = %+v", resolved)
	}
	if len(resolved.Required) != 1 || resolved.Required[0] != filepath.Join(root, "lib", "data.js") {
		t.Fatalf("required = %v", resolved.Required)
	}
	// Required package paths are still verified.
	if _, err := VerifyLaunch(root, Launch{Kind: LaunchSystemCommand, Required: []string{"lib/absent"}}); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
}

func TestGrantServicesIntersects(t *testing.T) {
	noop := func(context.Context, json.RawMessage) (json.RawMessage, *Failure) {
		return json.RawMessage(`{}`), nil
	}
	catalog := []core.PluginHostAPIMethod{
		{Method: MethodPrefix + "workspace/listContexts", Service: "workspace", Grant: "workspace", CoreServed: false},
		{Method: MethodPrefix + "workspace/getContext", Service: "workspace", Grant: "workspace", CoreServed: false},
		{Method: MethodPrefix + "workspace/getFolders", Service: "workspace", Grant: "workspace", CoreServed: false},
		{Method: MethodPrefix + "workspace/stat", Service: "workspace", Grant: MethodPrefix + "workspace/stat", CoreServed: false},
		{Method: MethodPrefix + "editor/applyEdits", Service: "editor", Grant: MethodPrefix + "editor/applyEdits", CoreServed: false},
		{Method: MethodPrefix + "functions/invoke", Service: "functions", Grant: "functions", CoreServed: true},
		{Method: MethodPrefix + "agents/write", Service: "agents", Grant: MethodPrefix + "agents/write", CoreServed: true},
		{Method: MethodPrefix + "mixed/core", Service: "mixed", Grant: "mixed", CoreServed: true},
		{Method: MethodPrefix + "mixed/native", Service: "mixed", Grant: "mixed", CoreServed: false},
		{Method: MethodPrefix + "subscriptions/dispose", Service: "subscriptions", Grant: "", CoreServed: false},
	}

	services := NewServices()
	for _, method := range []string{
		MethodPrefix + "workspace/listContexts",
		MethodPrefix + "workspace/getContext",
		MethodPrefix + "workspace/stat",
		MethodPrefix + "documents/list",
	} {
		if err := services.Register(method, noop); err != nil {
			t.Fatal(err)
		}
	}
	// Missing workspace/getFolders keeps aggregate "workspace" out; missing mixed/native keeps "mixed" out.
	// Core-served grants pass without native handlers; implicit methods and unknown grants are dropped.
	granted := GrantServices([]string{
		"workspace",
		MethodPrefix + "workspace/stat",
		MethodPrefix + "workspace/stat",
		MethodPrefix + "editor/applyEdits",
		"functions",
		MethodPrefix + "agents/write",
		"mixed",
		MethodPrefix + "subscriptions/dispose",
		"unknown",
		"ai",
	}, catalog, services)
	want := MethodPrefix + "workspace/stat,functions," + MethodPrefix + "agents/write"
	if strings.Join(granted, ",") != want {
		t.Fatalf("granted = %v, want %s", granted, want)
	}

	// Registering the last native method admits aggregate "workspace" and "mixed".
	if err := services.Register(MethodPrefix+"workspace/getFolders", noop); err != nil {
		t.Fatal(err)
	}
	if err := services.Register(MethodPrefix+"mixed/native", noop); err != nil {
		t.Fatal(err)
	}
	granted = GrantServices([]string{"workspace", "mixed"}, catalog, services)
	if strings.Join(granted, ",") != "workspace,mixed" {
		t.Fatalf("complete aggregate grants = %v, want [workspace mixed]", granted)
	}

	if GrantServices([]string{MethodPrefix + "editor/applyEdits"}, catalog, services) != nil {
		t.Fatal("an unregistered method was granted")
	}
	if GrantServices(nil, catalog, services) != nil {
		t.Fatal("an empty request granted something")
	}
	if GrantServices([]string{MethodPrefix + "workspace/stat"}, nil, services) != nil {
		t.Fatal("an empty catalog granted something")
	}
	if GrantServices([]string{MethodPrefix + "workspace/stat"}, catalog, nil) != nil {
		t.Fatal("a nil registry granted something")
	}
}

func TestVerifyLaunchAcceptsHostRuntimeWithPackagedEntry(t *testing.T) {
	root := writePackage(t, map[string]string{"provider/main.jar": "jar"})
	resolved, err := VerifyLaunch(root, Launch{
		Kind:  LaunchRuntime,
		Tool:  "java",
		Entry: "provider/main.jar",
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if resolved.Runtime != "" || resolved.Entry != filepath.Join(root, "provider", "main.jar") {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestToolEntryIsVerifiedInsideThePackage(t *testing.T) {
	root := launchPackage(t)
	resolved, err := VerifyLaunch(root, Launch{Kind: LaunchTool, Tool: "interpreter", Entry: filepath.Join(root, "lib/main.js")})
	if err != nil || resolved.Entry != filepath.Join(root, "lib/main.js") {
		t.Fatalf("tool entry was not verified: %+v %v", resolved, err)
	}
	if _, err := VerifyLaunch(root, Launch{Kind: LaunchTool, Tool: "interpreter", Entry: "../outside.js"}); err == nil {
		t.Fatal("tool entry escaped the installed package")
	}
}

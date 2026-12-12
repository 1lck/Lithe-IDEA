package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestTargetClassifiesActualFileAndFolder(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "-中文 file.txt")
	if err := os.WriteFile(path, []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := core.NewClient()
	for _, test := range []struct {
		path string
		file bool
	}{{root, false}, {path, true}} {
		actual, file, err := Target(ctx, client, test.path)
		expected, resolveErr := filepath.EvalSymlinks(test.path)
		if err != nil || resolveErr != nil || actual != expected || file != test.file {
			t.Fatalf("classify %q: %q %v %v", test.path, actual, file, err)
		}
	}
	if _, _, err := Target(ctx, client, filepath.Join(root, "missing")); err == nil {
		t.Fatal("missing target accepted")
	}
	if actual, file, err := Target(ctx, client, ""); actual != "" || file || err != nil {
		t.Fatalf("the start screen observed %q %v %v", actual, file, err)
	}
}

// Copies meet only on the same user data; a development build never meets the installed app,
// and two development binaries meet only when they are the same build.
func TestInstanceIDSeparatesUserDataAndDevelopmentBuilds(t *testing.T) {
	data := filepath.Join(t.TempDir(), "Lithe")
	installed := InstanceID(data, "")
	if InstanceID(data+string(filepath.Separator), "") != installed {
		t.Fatal("the same folder written with a trailing separator is another instance")
	}
	if InstanceID(filepath.Join(t.TempDir(), "Lithe"), "") == installed {
		t.Fatal("other user data shares the instance")
	}
	build := DevelopmentBuild()
	if build == "" || InstanceID(data, build) == installed {
		t.Fatal("a development build shares the installed app's instance")
	}
	if DevelopmentBuild() != build || InstanceID(data, build+"0") == InstanceID(data, build) {
		t.Fatal("a development binary is not named by its own build")
	}
}

func TestHandOffArgsKeepADashedPathAPath(t *testing.T) {
	if args := HandOffArgs("", nil); args == nil || len(args) != 0 {
		t.Fatalf("the start screen hands %q", args)
	}
	path := filepath.Join(t.TempDir(), "-dashed")
	if args := HandOffArgs(path, nil); !slices.Equal(args, []string{"--", path}) {
		t.Fatalf("handed %q", args)
	}
}

func TestHandOffArgsGiveALinkAsItsCanonicalHref(t *testing.T) {
	link := &core.CLILink{Kind: "plugin", PluginID: "dev.lithe.test.sample", Href: "lithe://plugins/dev.lithe.test.sample"}
	if args := HandOffArgs("", link); !slices.Equal(args, []string{link.Href}) {
		t.Fatalf("handed %q", args)
	}
}

// File Explorer's folder menu starts `lithe.exe -- "<folder>\."`: the dot keeps a drive root's
// trailing separator away from the closing quote. Any folder name and the root itself must open
// as a project, and reach the running copy as the cleaned folder it plans again.
func TestFolderMenuLaunchOpensTheFolderAsAProject(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "-a b & 100% 工程")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	top := filepath.VolumeName(root) + string(filepath.Separator)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := core.NewClient()
	for _, dir := range []string{folder, top} {
		arg := strings.TrimSuffix(dir, string(filepath.Separator)) + string(filepath.Separator) + "."
		want, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		launch, err := client.PlanCLILaunch(ctx, []string{"--", arg})
		if err != nil || launch.Action != "open" || launch.Path != arg || !launch.HandOff || launch.Detach || launch.NewWindow {
			t.Fatalf("planned %q: %+v %v", arg, launch, err)
		}
		path, file, err := Target(ctx, client, launch.Path)
		if err != nil || path != want || file {
			t.Fatalf("target %q: %q %v %v", arg, path, file, err)
		}
		handed, err := client.PlanCLILaunch(ctx, HandOffArgs(path, launch.Link))
		if err != nil || handed.Action != "open" || handed.Path != path || !handed.HandOff {
			t.Fatalf("the running copy planned %q: %+v %v", path, handed, err)
		}
	}
}

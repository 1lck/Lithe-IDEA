package crashorigin

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"
)

var libraryExt = map[string]string{"darwin": ".dylib", "linux": ".so", "windows": ".dll"}[runtime.GOOS]

const childCase = "LITHE_TEST_CRASH_CASE"

type crashCase struct {
	name     string
	function string
	golang   bool                            // in the library built with Go, otherwise the C one
	alone    bool                            // without the library built with Go, whose runtime takes some signals first
	loading  bool                            // crashes before it is loaded
	survives bool                            // nothing crashes the process
	lithe    bool                            // no plugin's mistake
	report   string                          // in what the runtime reports
	runChild func(*exec.Cmd) ([]byte, error) // optional coordination with the parent
	after    func()                          // the function returned
}

var crashCases = []crashCase{
	{name: "bad write", function: "bad_write"},
	{name: "abort", function: "aborts"},
	{name: "missing function", function: "missing_function"},
	{name: "broken function pointer", function: "broken_function"},
	{name: "bad write in a system library", function: "bad_write_in_system"},
	{name: "stack overflow", function: "too_deep"},
	{name: "bad write on its own thread", function: "thread_bad_write"},
	{name: "abort on its own thread", function: "thread_aborts"},
	{name: "bad write in a system library on its own thread", function: "thread_bad_write_in_system"},
	{name: "while loading", loading: true, survives: runtime.GOOS == "windows"}, // there it only fails to load
	{name: "abort without a library of Go", function: "aborts", alone: true},
	{name: "bad write in a system library without a library of Go", function: "bad_write_in_system", alone: true},
	{name: "Go panic", function: "go_panics", golang: true},
	{name: "Go nil pointer", function: "go_missing", golang: true},
	{name: "Go panic in a goroutine", function: "goroutine_panics", golang: true},
	{name: "Go nil pointer in a goroutine", function: "goroutine_missing", golang: true},
	{name: "Go nil pointer it recovers from", function: "recovers", golang: true, survives: true},
	{name: "Lithe recovers from its nil pointer", survives: true},
	{name: "Lithe panics", lithe: true, report: "panic: Lithe gave up"},
	{name: "Lithe panics when called back", function: "calls", lithe: true, report: "panic: Lithe gave up"},
	{name: "Lithe misuses a system library", lithe: true},
}

func init() {
	crashCases = append(crashCases, systemCases...)
	if os.Getenv(childCase) != "" {
		runtime.LockOSThread() // keep the child's plugin call on the startup thread
	}
}

func TestMain(m *testing.M) {
	if name := os.Getenv(childCase); name != "" {
		for _, c := range crashCases {
			if c.name == name {
				crashChild(c)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCrashNamesThePlugin(t *testing.T) {
	dir := t.TempDir()
	buildLibraries(t, dir)
	for _, c := range crashCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "crash")
			timeout := time.Minute
			if c.runChild != nil {
				timeout = 10 * time.Second
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], dir, file)
			child.Env = append(os.Environ(), childCase+"="+c.name)
			child.WaitDelay = time.Second
			run := c.runChild
			if run == nil {
				run = (*exec.Cmd).CombinedOutput
			}
			out, err := run(child)
			if exit := (*exec.ExitError)(nil); c.survives != (err == nil) || err != nil && (!errors.As(err, &exit) || ctx.Err() != nil) {
				t.Fatalf("the process ended with %v:\n%s", err, out)
			}
			report, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			crash, ok, rest := Read(report)
			want := testLibrary(c)
			if named := !c.survives && !c.lithe; ok != named || named && crash.Library != want {
				t.Fatalf("named %v %+v, want %v %+v; the process printed:\n%s", ok, crash, named, want, out)
			}
			if ok && (crash.CauseName() == "" || (crash.Offset == 0) != c.loading) {
				t.Errorf("incomplete record %+v", crash)
			}
			if !strings.Contains(string(rest), c.report) {
				t.Errorf("the runtime reported %q, want %q", rest, c.report)
			}
			t.Logf("%s at %#x, exit: %v", crash.CauseName(), crash.Offset, child.ProcessState)
		})
	}
}

func testLibrary(c crashCase) Library {
	file := "c" + libraryExt
	if c.golang {
		file = "go" + libraryExt
	} else if c.loading {
		file = "loading" + libraryExt
	}
	return Library{Plugin: `dev.lithe.test."` + file, Version: "1.2.3", File: file}
}

func buildLibraries(t *testing.T, dir string) {
	t.Helper()
	compiler, err := exec.Command("go", "env", "CC").Output()
	if err != nil {
		t.Fatal(err)
	}
	cc := strings.TrimSpace(string(compiler))
	for _, command := range [][]string{
		{cc, "-shared", "-fPIC", "-O2", "-fno-optimize-sibling-calls", "-o", filepath.Join(dir, "c"+libraryExt), "testdata/library.c"},
		{cc, "-shared", "-fPIC", "-O2", "-fno-optimize-sibling-calls", "-DCRASH_WHILE_LOADING", "-o", filepath.Join(dir, "loading"+libraryExt), "testdata/library.c"},
		{"go", "build", "-buildmode=c-shared", "-ldflags=-s -w", "-o", filepath.Join(dir, "go"+libraryExt), "./testdata/golibrary"},
	} {
		if out, err := exec.CommandContext(t.Context(), command[0], command[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", command, err, out)
		}
	}
}

// crashChild loads both libraries as Lithe does and has one of them crash this process.
func crashChild(c crashCase) {
	dir, file := os.Args[1], os.Args[2]
	report := captureCrashes(file)
	Record(report)
	load := func(c crashCase) uintptr {
		library := testLibrary(c)
		loaded := Loading(library)
		handle, err := openLibrary(filepath.Join(dir, library.File))
		if err != nil {
			loaded("")
			if c.loading {
				os.Exit(0)
			}
			panic(err)
		}
		loaded(library.File)
		return handle
	}
	call := func(handle uintptr, function string, arguments ...uintptr) {
		address, err := librarySymbol(handle, function)
		if err != nil {
			panic(err)
		}
		purego.SyscallN(address, arguments...)
	}
	handle := load(crashCase{})
	if !c.alone {
		golang := load(crashCase{golang: true})
		call(golang, "recovers") // its runtime has taken the signals over now
		if c.golang {
			handle = golang
		}
	}
	switch {
	case c.loading:
		load(c)
	case c.name == "Lithe recovers from its nil pointer":
		litheRecovers()
	case c.name == "Lithe panics":
		panic("Lithe gave up")
	case c.name == "Lithe panics when called back":
		call(handle, c.function, purego.NewCallback(func() uintptr { panic("Lithe gave up") }))
	case c.name == "Lithe misuses a system library":
		misuseSystem()
	default:
		call(handle, c.function)
		if c.after != nil {
			c.after()
		}
	}
}

func litheRecovers() {
	defer func() {
		if recover() == nil {
			panic("nothing to recover")
		}
	}()
	// The host needs the same room for Windows exception dispatch as the Go plugin.
	if runtime.GOOS == "windows" {
		var frame [32 << 10]byte
		runtime.KeepAlive(&frame)
	}
	var missing *Crash
	println(missing.Offset)
}

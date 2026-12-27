// Package processes finds the processes of this machine that run given command lines, and ends them.
package processes

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/shirou/gopsutil/v4/process"
)

const windows = runtime.GOOS == "windows"

// endPoll is how often End looks whether the processes are gone.
const endPoll = 20 * time.Millisecond

// Process is a running process. ID and Started together name it: the system uses an ID again.
type Process struct {
	ID, Parent int32
	// Started is when it started, in milliseconds since 1970.
	Started   int64
	Arguments []string
	// Executable is its file, "" when the system does not tell.
	Executable func() string
	handle     *process.Process
}

// Table is the processes that ran when it was read.
type Table []*Process

// Read reads the processes this user may see the arguments of.
func Read(ctx context.Context) (Table, error) {
	all, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var table Table
	for _, handle := range all {
		started, err := handle.CreateTimeWithContext(ctx)
		if err != nil {
			continue
		}
		parent, _ := handle.PpidWithContext(ctx)
		arguments := argumentsOf(ctx, handle)
		table = append(table, &Process{
			ID: handle.Pid, Parent: parent, Started: started, Arguments: arguments, handle: handle,
			Executable: func() string {
				executable, _ := handle.Exe()
				return executable
			},
		})
	}
	return table, ctx.Err()
}

func argumentsOf(ctx context.Context, handle *process.Process) []string {
	arguments, _ := handle.CmdlineSliceWithContext(ctx)
	return arguments
}

// Find is the process of an ID that started at that time, nil when it is gone.
func (t Table) Find(id int32, started int64) *Process {
	at := slices.IndexFunc(t, func(p *Process) bool { return p.ID == id && p.Started == started })
	if at < 0 {
		return nil
	}
	return t[at]
}

// startedBy says whether parent started p, and is not a later process with the ID of the one that did.
func (p *Process) startedBy(parent *Process) bool {
	return p.Parent == parent.ID && p.ID != parent.ID && parent.Started <= p.Started
}

// Ancestors are the parent of p, its parent and so on.
func (t Table) Ancestors(p *Process) []*Process {
	chain := []*Process{p}
	for {
		at := slices.IndexFunc(t, chain[len(chain)-1].startedBy)
		if at < 0 || slices.Contains(chain, t[at]) {
			return chain[1:]
		}
		chain = append(chain, t[at])
	}
}

// Tree is p and every process it or one of those started.
func (t Table) Tree(p *Process) []*Process {
	tree := []*Process{p}
	for i := 0; i < len(tree); i++ {
		for _, child := range t {
			if child.startedBy(tree[i]) && !slices.Contains(tree, child) {
				tree = append(tree, child)
			}
		}
	}
	return tree
}

// Command is a command line to look for.
type Command struct {
	program   string
	arguments []string
}

// NewCommand is the command line of a program with its arguments.
func NewCommand(program string, arguments []string) Command {
	return Command{program: programName(strings.TrimSpace(program)), arguments: words(arguments)}
}

// programName is the name of a program without its directory and, on Windows, its extension.
func programName(path string) string {
	name := filepath.Base(path)
	if windows {
		name = strings.ToLower(name)
		for _, extension := range []string{".com", ".exe", ".bat", ".cmd"} {
			if stem := strings.TrimSuffix(name, extension); stem != name && stem != "" {
				return stem
			}
		}
	}
	return name
}

// words are those of arguments without quotes: a shell or launcher between may have joined or split
// them.
func words(arguments []string) []string {
	return strings.FieldsFunc(strings.Join(arguments, " "), func(r rune) bool { return r == '"' || unicode.IsSpace(r) })
}

func same(a, b string) bool { return a == b || windows && strings.EqualFold(a, b) }

// runs says whether a process with the arguments was started with the command line: they end with
// its arguments and name its program before those.
func (c Command) runs(arguments []string) bool {
	all := words(arguments)
	split := len(all) - len(c.arguments)
	if c.program == "" || split < 1 || !slices.EqualFunc(all[split:], c.arguments, same) {
		return false
	}
	before := all[:split]
	if len(c.arguments) == 0 {
		// Without arguments the name alone would match any process that is told about the program.
		before = before[split-1:]
	}
	return slices.ContainsFunc(before, func(word string) bool { return programName(word) == c.program })
}

// Running is a process that runs some of the commands, named by their index, and the processes
// it started.
type Running struct {
	*Process
	Commands    []int
	Descendants []*Process
}

// Running finds the processes that run commands: of those that one starts in another, such as a
// launcher and the program it launches, the topmost. The trees of the processes of excluded are
// left out.
func (t Table) Running(commands []Command, excluded []int32) []Running {
	hidden := map[*Process]bool{}
	for _, p := range t {
		if slices.Contains(excluded, p.ID) {
			for _, each := range t.Tree(p) {
				hidden[each] = true
			}
		}
	}
	runs := map[*Process][]int{}
	for _, p := range t {
		for i, command := range commands {
			if !hidden[p] && command.runs(p.Arguments) {
				runs[p] = append(runs[p], i)
			}
		}
	}
	var found []Running
	for p, indexes := range runs {
		if !slices.ContainsFunc(t.Ancestors(p), func(ancestor *Process) bool {
			return slices.ContainsFunc(runs[ancestor], func(index int) bool { return slices.Contains(indexes, index) })
		}) {
			found = append(found, Running{p, indexes, t.Tree(p)[1:]})
		}
	}
	slices.SortFunc(found, func(a, b Running) int { return cmp.Or(cmp.Compare(a.Started, b.Started), cmp.Compare(a.ID, b.ID)) })
	return found
}

// IsProgram says whether p runs the program at one of paths, itself or in an interpreter.
func (p *Process) IsProgram(paths []string) bool {
	leading := p.Arguments[:min(2, len(p.Arguments))]
	return slices.ContainsFunc(paths, func(path string) bool {
		return slices.ContainsFunc(leading, func(word string) bool { return programName(word) == programName(path) }) || same(p.Executable(), path)
	})
}

// Name is the file name of the program p runs, "" when it is not known.
func (p *Process) Name() string {
	if executable := p.Executable(); executable != "" {
		return filepath.Base(executable)
	}
	if len(p.Arguments) > 0 && p.Arguments[0] != "" {
		return filepath.Base(p.Arguments[0])
	}
	return ""
}

// runs says whether p still runs. A process that ended but whose parent did not notice has no
// arguments anymore.
func (p *Process) runs(ctx context.Context) bool {
	running, err := p.handle.IsRunningWithContext(ctx)
	return err == nil && running && len(argumentsOf(ctx, p.handle)) > 0
}

// End ends processes: it asks them to, makes them when they still run after grace, and waits as long
// again. It says how many ran, and fails when some still do, with the error of the system when that
// refused.
func End(ctx context.Context, processes []*Process, grace time.Duration) (int, error) {
	left := func() bool {
		processes = slices.DeleteFunc(processes, func(p *Process) bool { return !p.runs(context.WithoutCancel(ctx)) })
		return len(processes) > 0
	}
	processes = slices.Clone(processes)
	if !left() {
		return 0, nil
	}
	count := len(processes)
	var refused error
	for _, end := range []func(*process.Process) error{(*process.Process).Terminate, (*process.Process).Kill} {
		for _, p := range processes {
			if err := end(p.handle); err != nil && !errors.Is(err, os.ErrProcessDone) {
				refused = cmp.Or(refused, err)
			}
		}
		asked, cancel := context.WithTimeout(ctx, grace)
		for left() && asked.Err() == nil {
			select {
			case <-time.After(endPoll):
			case <-asked.Done():
			}
		}
		cancel()
		if len(processes) == 0 {
			return count, nil
		}
	}
	return count, cmp.Or(refused, context.DeadlineExceeded)
}

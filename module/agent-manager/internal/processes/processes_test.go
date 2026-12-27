package processes

import (
	"context"
	"io"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

// childMode makes the test program wait instead: "parent" starts a "child" first.
const childMode = "LITHE_TEST_PROCESS"

func TestMain(m *testing.M) {
	switch mode := os.Getenv(childMode); mode {
	case "":
		os.Exit(m.Run())
	case "parent":
		child := exec.Command(os.Args[0], os.Args[1:]...)
		child.Env = append(os.Environ(), childMode+"=child")
		if child.Start() != nil {
			os.Exit(1)
		}
		_ = child.Wait()
	default:
		// Longer than any test takes, so nothing is left when one fails.
		time.Sleep(time.Minute)
	}
}

func named(id, parent int32, started int64, arguments ...string) *Process {
	return &Process{ID: id, Parent: parent, Started: started, Arguments: arguments, Executable: func() string { return "" }}
}

func TestTheTopmostProcessOfEachServerIsFound(t *testing.T) {
	docs := NewCommand("npx", []string{"-y", "docs mcp"})
	local := NewCommand("/opt/bin/local-mcp", nil)
	cli := named(2, 1, 10, "node", "/usr/local/bin/claude", "chat")
	table := Table{
		named(1, 0, 1, "init"), cli,
		named(3, 2, 20, "npm exec", "npx", "-y", "docs", "mcp"),
		named(4, 3, 21, "/bin/sh", "-c", `npx -y "docs mcp"`),
		named(5, 4, 22, "node", "docs.js"),
		named(6, 1, 15, "/usr/bin/local-mcp"),
		named(7, 1, 30, "echo", "local-mcp", "x"),
		// Its parent's ID was used again.
		named(8, 6, 5, "node"),
	}
	found := table.Running([]Command{docs, local}, nil)
	if len(found) != 2 || found[0].ID != 6 || found[1].ID != 3 || !slices.Equal(found[1].Commands, []int{0}) ||
		len(found[0].Descendants) != 0 || len(found[1].Descendants) != 2 {
		t.Errorf("%+v", found)
	}
	if found = table.Running([]Command{docs, local}, []int32{3}); len(found) != 1 || found[0].ID != 6 {
		t.Errorf("without 3 and what it started: %+v", found)
	}
	parents := table.Ancestors(table[4])
	if at := slices.IndexFunc(parents, func(p *Process) bool { return p.IsProgram([]string{"/usr/local/bin/claude"}) }); at < 0 || parents[at] != cli {
		t.Errorf("the CLI is not found among %+v", parents)
	}
	if named(1, 0, 1, "node", "x", "claude").IsProgram([]string{"/usr/local/bin/claude"}) {
		t.Error("an argument is not the program")
	}
}

func TestAProcessTreeIsFoundAndEnded(t *testing.T) {
	command := exec.Command(os.Args[0], "serve", "lithe-process-test")
	command.Env = append(os.Environ(), childMode+"=parent")
	command.Stdout = io.Discard
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() { _ = command.Wait(); close(gone) }()
	t.Cleanup(func() { _ = command.Process.Kill(); <-gone })
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	wanted := []Command{NewCommand(os.Args[0], []string{"serve", "lithe-process-test"})}
	var found []Running
	for len(found) == 0 || len(found[0].Descendants) == 0 {
		table, err := Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found = table.Running(wanted, nil)
	}
	if len(found) != 1 || found[0].ID != int32(command.Process.Pid) || len(found[0].Descendants) != 1 || found[0].Name() == "" {
		t.Fatalf("%+v", found)
	}
	tree := append([]*Process{found[0].Process}, found[0].Descendants...)
	if ended, err := End(ctx, tree, 5*time.Second); ended != 2 || err != nil {
		t.Errorf("%d ended, %v", ended, err)
	}
	if ended, err := End(ctx, tree, time.Second); ended != 0 || err != nil {
		t.Errorf("again: %d ended, %v", ended, err)
	}
}

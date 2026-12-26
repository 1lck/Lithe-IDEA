package proc

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestMain doubles as another process that has a file open until its input ends.
func TestMain(m *testing.M) {
	if path := os.Getenv("PROC_TEST_HOLDS"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			os.Exit(1)
		}
		_, _ = os.Stdout.WriteString("open\n")
		_, _ = bufio.NewReader(os.Stdin).ReadByte()
		_ = f.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestAnotherProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "PROC_TEST_HOLDS="+path)
	HideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatalf("%q %v", line, err)
	}
	canAsk := true
	if runtime.GOOS != "windows" {
		_, err := exec.LookPath("lsof")
		canAsk = err == nil
	}
	if !Alive(cmd.Process.Pid) || !Alive(os.Getpid()) {
		t.Error("a process that runs is not alive")
	}
	if canAsk && !HoldsOpen(path) {
		t.Error("the file is open in another process")
	}
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if Alive(cmd.Process.Pid) || Alive(0) {
		t.Error("a process that ended is alive")
	}
	if HoldsOpen(path) || HoldsOpen(path+".none") {
		t.Error("nobody has the file open")
	}
}

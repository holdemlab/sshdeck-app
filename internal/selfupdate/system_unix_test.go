//go:build unix

// The real System, with harmless programs only: the test binary started again as
// a child that prints, exits, waits or kills itself. No shell, no package tool,
// no pkexec; Exec, which would replace the test, is not called.
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const childVar = "SSHDECK_APP_TEST_CHILD"

// The child does its part before the tests start, and never gets to them.
func init() {
	switch os.Getenv(childVar) {
	case "exit":
		fmt.Fprintln(os.Stdout, "to stdout")
		fmt.Fprintln(os.Stderr, "to stderr")
		for _, a := range os.Args[2:] {
			fmt.Printf("arg %q\n", a)
		}
		code, _ := strconv.Atoi(os.Args[1])
		os.Exit(code)
	case "wait":
		if err := os.WriteFile(os.Args[1], nil, 0o600); err != nil {
			os.Exit(1)
		}
		time.Sleep(30 * time.Second) // the parent ends it long before
		os.Exit(0)
	case "signal":
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
}

// child makes the next programs this test starts act as mode, and returns the
// test binary.
func child(t *testing.T, mode string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(childVar, mode)
	return exe
}

func TestMachineRunOutputAndStatus(t *testing.T) {
	exe := child(t, "exit")
	for _, code := range []int{0, 7, 126, 127} {
		out, exit, err := machine{}.Run(context.Background(), exe, strconv.Itoa(code), "a b", "$(x); y")
		if exit != code || err != nil {
			t.Errorf("Run = exit %d, %v; want %d, nil", exit, err, code)
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		// each argument arrives as it is: no shell is between
		want := []string{"to stdout", "to stderr", `arg "a b"`, `arg "$(x); y"`}
		if !slices.Equal(lines, want) {
			t.Errorf("output = %q, want both streams and the arguments %q", lines, want)
		}
	}
}

func TestMachineRunNotStarted(t *testing.T) {
	t.Parallel()
	_, _, err := machine{}.Run(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Run of a missing program: %v", err)
	}
}

func TestMachineRunContext(t *testing.T) {
	exe := child(t, "wait")
	marker := filepath.Join(t.TempDir(), "started")

	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := (machine{}).Run(ended, exe, marker); !errors.Is(err, context.Canceled) {
		t.Errorf("Run with an ended context: %v", err)
	}

	// the context ends while the child runs: the child is killed
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := machine{}.Run(ctx, exe, marker)
		done <- err
	}()
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the child ended by itself: %v", err)
		case <-ctx.Done():
			t.Fatal("the child never started")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v, want the context's error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return: the child was not killed")
	}
}

// A tool that a signal ended did start, and the context did not end.
func TestMachineRunSignal(t *testing.T) {
	exe := child(t, "signal")
	_, exit, err := machine{}.Run(context.Background(), exe)
	if exit == 0 || err != nil {
		t.Errorf("Run = exit %d, %v; want a failing status and no error", exit, err)
	}
}

// pkexec started by root asks nothing, and its package manager must not be
// killed half way: that run is waited for. Every other one ends with its context.
func TestMustFinish(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		euid int
		want bool
	}{
		{Pkexec, 0, true},
		{Pkexec, 1000, false},
		{DpkgQuery, 0, false},
		{Rpm, 0, false},
		{"/tmp/pkexec", 0, false},
	} {
		if got := mustFinish(c.name, c.euid); got != c.want {
			t.Errorf("mustFinish(%q, %d) = %v, want %v", c.name, c.euid, got, c.want)
		}
	}
}

func TestMachineExecutable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, mode := range map[string]os.FileMode{"tool": 0o755, "data": 0o644} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]bool{
		filepath.Join(dir, "tool"): true, filepath.Join(dir, "data"): false,
		filepath.Join(dir, "missing"): false, dir: false,
	} {
		if got := (machine{}).Executable(path); got != want {
			t.Errorf("Executable(%q) = %v, want %v", path, got, want)
		}
	}
}

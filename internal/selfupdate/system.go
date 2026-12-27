package selfupdate

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

// System is what the package update needs from the machine.
type System interface {
	Executable(path string) bool // a regular file with an execute bit
	// Run runs a tool without a shell and returns its combined output and exit
	// status. err is non-nil only when the tool did not start or ctx ended.
	Run(ctx context.Context, name string, args ...string) (output []byte, exit int, err error)
	Exec(path string) error // replaces the process; returns only on failure
}

// machine is the real System.
type machine struct{}

func (machine) Executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// Run waits for the tool to end, also when ctx ends and it cannot be stopped:
// the package manager that pkexec has started belongs to root, and whether it
// installed the update is only known from its exit status.
func (machine) Run(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if mustFinish(name, os.Geteuid()) {
		cmd.Cancel = func() error { return os.ErrProcessDone }
	}
	out, err := cmd.CombinedOutput()
	// err may tell of the context or of the failed kill although the tool ended
	// by itself
	switch state := cmd.ProcessState; {
	case state != nil && state.Exited():
		return out, state.ExitCode(), nil
	case ctx.Err() != nil:
		return out, -1, ctx.Err()
	case state == nil:
		return out, -1, err
	}
	return out, -1, nil // ended by a signal
}

// mustFinish reports whether the run is waited for even when its context ends:
// root is not asked for a password, so pkexec is at once the package manager,
// and killing it would leave a half installed package.
func mustFinish(name string, euid int) bool { return name == Pkexec && euid == 0 }

// Exec keeps the process, and so frees the single-instance name before the new
// program asks for it.
func (machine) Exec(path string) error {
	return syscall.Exec(path, os.Args, os.Environ())
}

package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os/exec"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/session"
)

// a server may still hold the channel of a canceled command
const refusedRetry = time.Second

// runScript runs the sh script on the machine of the session, on this computer
// or on a channel of the session's connection, and returns its exit status.
// The script is a constant without ' ! or \, so that login shells such as csh
// and fish pass it on unchanged; values arrive on stdin only.
func (s *Service) runScript(ctx context.Context, id session.ID, local bool, script string, stdin []byte, stdout, stderr io.Writer) (int, error) {
	if local {
		return runLocal(ctx, script, stdin, stdout, stderr)
	}
	run := func() (int, error) { return s.mgr.Run(ctx, id, "sh -c '"+script+"'", stdin, stdout, stderr) }
	status, err := run()
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) {
		select {
		case <-ctx.Done():
			return -1, ctx.Err()
		case <-time.After(refusedRetry):
		}
		status, err = run()
	}
	var missing *ssh.ExitMissingError
	var network net.Error
	switch {
	case err == nil:
		return status, nil
	case errors.As(err, &refused):
		return -1, errf(CodeIO, "the server allows no further channel on this connection: %v", refused)
	case errors.As(err, &missing), errors.As(err, &network), errors.Is(err, io.EOF), errors.Is(err, net.ErrClosed):
		return -1, errf(CodeNotConnected, "the connection was lost: %v", err)
	}
	return -1, coreError(err, CodeIO)
}

func runLocal(ctx context.Context, script string, stdin []byte, stdout, stderr io.Writer) (int, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), stdout, stderr
	cmd.WaitDelay = time.Second // for what the script may have started
	ownGroup(cmd)
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exit):
		return exit.ExitCode(), nil
	case errors.Is(err, exec.ErrNotFound):
		return -1, errf(CodeUnsupported, "sh is not installed")
	}
	return -1, wrap(CodeIO, err)
}

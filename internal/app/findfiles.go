package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/session"
)

const (
	MaxFindResults = 1000
	MaxFindPath    = 4096 // bytes of one result
	FindTimeout    = 30 * time.Second

	maxFindName   = 255
	maxFindStderr = 4096
	findRetry     = time.Second // a server may still hold the channel of a canceled search
)

// findCommand is what every search over SSH runs. The folder and the pattern
// arrive on standard input, so nothing of the user is part of it. Where the
// server has `timeout`, it ends find a little after FindTimeout even if it
// ignores the signal of a cancel. --foreground keeps find in the process group
// that the signal goes to, also under a login shell that stays around. One
// line without ' ! or \ : login shells such as csh and fish pass it on unchanged.
// Status 3 is a start folder that cannot be searched; -H follows a linked one,
// and no link below it. The two line ends finish a line that a login shell left
// open and leave an empty one: the sign that the script ran.
const findCommand = `sh -c 'IFS= read -r d || exit 2; IFS= read -r n || exit 2; ` +
	`case "$d" in "~") d=$HOME ;; "~/"*) d=$HOME/${d#??} ;; esac; ` +
	`ls -d "$d/." >/dev/null || exit 3; echo; echo; ` +
	`for t in "timeout --foreground 35" "timeout 35"; do $t sh -c : >/dev/null 2>&1; ` +
	`case $? in 0 | 124) exec $t find -H "$d" -name "$n" -print ;; esac; done; ` +
	`exec find -H "$d" -name "$n" -print'`

// FileSearchResult is what a file search found.
type FileSearchResult struct {
	Paths     []string `json:"paths"`     // at most MaxFindResults, in the order found
	Truncated bool     `json:"truncated"` // there were more
	TimedOut  bool     `json:"timedOut"`  // FindTimeout passed; Paths is what was found until then
	Partial   bool     `json:"partial"`   // find ended with errors, usually folders it may not read
}

// findOutput collects the paths a search prints, one per line, and calls stop
// when there is one too many.
type findOutput struct {
	paths     []string
	line      []byte
	long      bool // the current line is too long to be a path
	truncated bool
	ran       bool // an empty line came: find was reached
	stop      context.CancelFunc
}

func (o *findOutput) Write(p []byte) (int, error) {
	n := len(p)
	for !o.truncated && len(p) > 0 {
		part, rest, end := bytes.Cut(p, []byte("\n"))
		p = rest
		if o.long = o.long || len(o.line)+len(part) > MaxFindPath; !o.long {
			o.line = append(o.line, part...)
		}
		if !end {
			break
		}
		o.ran = o.ran || !o.long && len(o.line) == 0
		// anything else is from the start files of a login shell
		if !o.long && bytes.HasPrefix(o.line, []byte("/")) {
			if o.truncated = len(o.paths) == MaxFindResults; o.truncated {
				o.stop()
			} else {
				o.paths = append(o.paths, string(o.line))
			}
		}
		o.line, o.long = o.line[:0], false
	}
	return n, nil
}

// tail keeps the end of what is written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	t.b = t.b[max(0, len(t.b)-maxFindStderr):]
	return len(p), nil
}

func (t *tail) lastLine() string {
	s := strings.TrimSpace(string(t.b))
	return strings.TrimSpace(s[strings.LastIndexByte(s, '\n')+1:])
}

// findArgs checks what the page asked for and makes the pattern of the name.
func findArgs(dir, name string) (string, string, error) {
	dir, name = strings.TrimSpace(dir), strings.TrimSpace(name)
	switch {
	case dir == "":
		return "", "", invalidField("dir", "must not be empty")
	case len(dir) > MaxFindPath:
		return "", "", invalidField("dir", "more than %d bytes", MaxFindPath)
	case strings.ContainsFunc(dir, unicode.IsControl):
		return "", "", invalidField("dir", "must not hold control characters")
	case dir != "~" && !strings.HasPrefix(dir, "~/") && !strings.HasPrefix(dir, "/"):
		return "", "", invalidField("dir", "must be a full path, ~ or start with ~/")
	case name == "":
		return "", "", invalidField("name", "must not be empty")
	case len(name) > maxFindName:
		return "", "", invalidField("name", "more than %d bytes", maxFindName)
	case strings.ContainsFunc(name, unicode.IsControl):
		return "", "", invalidField("name", "must not hold control characters")
	case strings.Contains(name, "/"):
		return "", "", invalidField("name", "must not hold /")
	}
	if !strings.ContainsAny(name, "*?[") {
		name = "*" + name + "*"
	}
	return dir, name, nil
}

// FindFiles looks for files by name below dir on the machine the session is on.
// It only reads. One search per session at a time.
func (s *Service) FindFiles(id uint64, dir, name string) (FileSearchResult, error) {
	var none FileSearchResult
	dir, pattern, err := findArgs(dir, name)
	if err != nil {
		return none, err
	}
	info, err := s.info(session.ID(id))
	if err != nil {
		return none, err
	}
	if info.State != session.StateConnected.String() {
		return none, coreError(session.ErrNotConnected, CodeNotConnected)
	}
	user, cancel := context.WithCancel(context.Background()) // ends when the user ends it
	defer cancel()
	if err := s.addFind(session.ID(id), cancel); err != nil {
		return none, err
	}
	defer s.removeFind(session.ID(id))
	ctx, stop := context.WithTimeout(user, cmp.Or(s.findTimeout, FindTimeout))
	defer stop()

	local := info.Kind == "local"
	out := &findOutput{paths: []string{}, ran: local, stop: stop}
	var errOut tail
	var status int
	if local {
		status, err = findLocal(ctx, dir, pattern, out, &errOut)
	} else {
		status, err = s.findRemote(ctx, session.ID(id), dir+"\n"+pattern+"\n", out, &errOut)
	}

	res := FileSearchResult{Paths: out.paths, Truncated: out.truncated}
	switch {
	case user.Err() != nil:
		return none, errf(CodeCanceled, "the search was stopped")
	case res.Truncated:
	case ctx.Err() != nil || (!local && status == 124): // 124: the server's timeout
		res.TimedOut = true
	case err != nil:
		return none, err
	case status == 0:
	case status == 1 && out.ran || len(res.Paths) > 0: // 1: some folders could not be read
		res.Partial = true
	case status == 127 && !local:
		return none, errf(CodeUnsupported, "the server has no sh or no find: file search needs a POSIX system")
	default:
		return none, errf(CodeIO, "%s", cmp.Or(errOut.lastLine(), fmt.Sprintf("find failed with status %d", status)))
	}
	return res, nil
}

// findLocal runs find on this computer, without a shell.
func findLocal(ctx context.Context, dir, pattern string, stdout, stderr io.Writer) (int, error) {
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return -1, wrap(CodeIO, err)
		}
		dir = home + dir[1:]
	}
	// not filepath.Join: it drops the dot that asks for a folder one may enter
	if _, err := os.Stat(dir + "/."); err != nil {
		return -1, wrap(CodeIO, err)
	}
	cmd := exec.CommandContext(ctx, "find", "-H", dir, "-name", pattern, "-print")
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = time.Second // for what find may have started
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exit):
		return exit.ExitCode(), nil
	case errors.Is(err, exec.ErrNotFound):
		return -1, errf(CodeUnsupported, "find is not installed")
	}
	return -1, wrap(CodeIO, err)
}

// findRemote runs findCommand on a channel of the session's connection.
func (s *Service) findRemote(ctx context.Context, id session.ID, stdin string, stdout, stderr io.Writer) (int, error) {
	run := func() (int, error) { return s.mgr.Run(ctx, id, findCommand, []byte(stdin), stdout, stderr) }
	status, err := run()
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) {
		select {
		case <-ctx.Done():
			return -1, ctx.Err()
		case <-time.After(findRetry):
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

// addFind records the running search of a session, so that it can be canceled.
func (s *Service) addFind(id session.ID, cancel context.CancelFunc) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	switch m := s.meta[id]; {
	case m == nil:
		return errNoSession()
	case m.find != nil:
		return errf(CodeBusy, "a search is already running")
	default:
		m.find = cancel
		return nil
	}
}

func (s *Service) removeFind(id session.ID) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	if m := s.meta[id]; m != nil {
		m.find = nil
	}
}

// stopFind cancels the running search. Guarded by Service.sessMu.
func (m *meta) stopFind() {
	if m.find != nil {
		m.find()
	}
}

// CancelFindFiles stops the running search of a session; without one it does
// nothing.
func (s *Service) CancelFindFiles(id uint64) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	if m := s.meta[session.ID(id)]; m != nil {
		m.stopFind()
	}
	return nil
}

//go:build unix

package app_test

// The search in the file system. The script of the server side is run by a
// real shell and a real find over a temporary tree.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/sshtest"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// --- a server with exec ----------------------------------------------------

// execFunc answers one exec request. ctx ends when the client sends a signal
// or closes the channel.
type execFunc func(ctx context.Context, ch ssh.Channel, command string) (status int)

// findServer is what sshtest cannot play: it refuses channels, drops its
// connections and records what reaches it besides the shell.
type findServer struct {
	addr string
	exec execFunc

	mu      sync.Mutex
	conns   []net.Conn
	logins  int
	refuse  int // session channels still to be refused
	opens   int // session channels asked for
	execs   []string
	signals []string
	ended   int // exec channels that are gone
}

const refusal = "no more sessions on this test server"

func newFindServer(t *testing.T, run execFunc) *findServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	check(t, err)
	signer, err := ssh.NewSignerFromKey(priv)
	check(t, err)
	s := &findServer{exec: run}
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if string(pw) != password {
			return nil, errors.New("bad password")
		}
		s.locked(func() { s.logins++ })
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	check(t, err)
	s.addr = ln.Addr().String()
	t.Cleanup(func() {
		ln.Close()
		s.drop()
	})
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			s.locked(func() { s.conns = append(s.conns, nc) })
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					nc.Close()
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					var refused bool
					s.locked(func() {
						s.opens++
						if refused = s.refuse > 0; refused {
							s.refuse--
						}
					})
					if refused {
						nch.Reject(ssh.Prohibited, refusal)
						continue
					}
					go s.session(nch)
				}
			}()
		}
	}()
	return s
}

func (s *findServer) session(nch ssh.NewChannel) {
	ch, reqs, err := nch.Accept()
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	isExec := false
	for req := range reqs {
		switch req.Type {
		case "pty-req", "window-change":
			req.Reply(true, nil)
		case "shell":
			req.Reply(true, nil)
			go sshtest.EchoShell(ch, sshtest.Pty{Term: "xterm", Width: 80, Height: 24}, "", nil)
		case "exec":
			var p struct{ Command string }
			ssh.Unmarshal(req.Payload, &p)
			isExec = true
			s.locked(func() { s.execs = append(s.execs, p.Command) })
			req.Reply(true, nil)
			go func() {
				status := s.exec(ctx, ch, p.Command)
				ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(status)}))
				ch.Close()
			}()
		case "signal":
			var p struct{ Name string }
			ssh.Unmarshal(req.Payload, &p)
			s.locked(func() { s.signals = append(s.signals, p.Name) })
			cancel()
		default:
			req.Reply(false, nil)
		}
	}
	cancel()
	if isExec {
		s.locked(func() { s.ended++ })
	}
}

func (s *findServer) locked(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// drop cuts every connection, as a lost network does.
func (s *findServer) drop() {
	s.locked(func() {
		for _, c := range s.conns {
			c.Close()
		}
	})
}

func (s *findServer) commands() (out []string) {
	s.locked(func() { out = slices.Clone(s.execs) })
	return out
}

// waitStopped: the server saw n channels of searches go and, where the
// connection stays, was told to terminate.
func (s *findServer) waitStopped(t *testing.T, n int, told bool) {
	t.Helper()
	eventually(t, "the channel of the search to close", func() (done bool) {
		s.locked(func() { done = s.ended >= n })
		return done
	})
	s.locked(func() {
		if told && !slices.Contains(s.signals, "TERM") {
			t.Errorf("signals = %q, want TERM", s.signals)
		}
	})
}

// sessionOn opens a connected session on s and waits for its greeting.
func (s *findServer) sessionOn(f *fixture, name string) (id, att uint64) {
	f.t.Helper()
	info, att := f.open(f.add(name, &sshtest.Server{Addr: s.addr}))
	f.waitOutput(info.ID, att, "$ ")
	return info.ID, att
}

// answers is a server that replies to a search with fixed bytes and a status.
func answers(stdout, stderr string, status int) execFunc {
	return func(_ context.Context, ch ssh.Channel, _ string) int {
		io.ReadAll(ch)
		io.WriteString(ch, stdout)
		io.WriteString(ch.Stderr(), stderr)
		return status
	}
}

// held prints one path and then, for a name with "hang" in it, stays.
func held(started chan<- struct{}) execFunc {
	return func(ctx context.Context, ch ssh.Channel, _ string) int {
		in, _ := io.ReadAll(ch)
		io.WriteString(ch, "/found/first\n")
		if strings.Contains(string(in), "hang") {
			started <- struct{}{}
			<-ctx.Done()
		}
		return 0
	}
}

// --- a real shell on the server --------------------------------------------

// binDir is a PATH that holds only the named programs.
func binDir(t *testing.T, target func(name string) string, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		check(t, os.Symlink(target(name), filepath.Join(dir, name)))
	}
	return dir
}

func installed(t *testing.T) func(string) string {
	return func(name string) string {
		t.Helper()
		p, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("%s is not installed", name)
		}
		return p
	}
}

func script(t *testing.T, path, body string) {
	t.Helper()
	check(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700))
}

// realShell runs the command as sshd does: with the login shell, here bin/sh,
// with bin as the whole PATH and cwd as the current folder.
func realShell(bin, home, cwd string) execFunc {
	return func(ctx context.Context, ch ssh.Channel, command string) int {
		cmd := exec.CommandContext(ctx, filepath.Join(bin, "sh"), "-c", command)
		cmd.Dir = cwd
		cmd.Env = []string{"PATH=" + bin, "HOME=" + home, "LC_ALL=C"}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = ch, ch, ch.Stderr()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
		cmd.WaitDelay = time.Second
		err := cmd.Run()
		if exit := new(exec.ExitError); errors.As(err, &exit) {
			return exit.ExitCode()
		}
		if err != nil {
			io.WriteString(ch.Stderr(), err.Error())
			return 126
		}
		return 0
	}
}

// --- the tree and what is searched for in it -------------------------------

const planted = "PWNED" // what an injected command would create

// hostileTree is a folder whose names a shell would take for commands.
func hostileTree(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "ho me ф")
	for _, name := range []string{
		"notes.txt", "sub/my notes.md", "sub/Notes.upper", "Заметки/мир notes",
		"it's \"here\"/$(touch " + planted + ")/deep.dat",
		"; touch " + planted + "/`touch " + planted + "`.dat",
		"-delete", "-exec rm", "a && touch " + planted, "b | touch " + planted, "$HOME",
	} {
		write(t, filepath.Join(root, name), "")
	}
	return root
}

type search struct{ dir, name string }

// wanted is what a search below start must list: every entry whose own name
// matches pattern, the folder written as the search names it.
func wanted(t *testing.T, start, pattern string) []string {
	t.Helper()
	out := []string{}
	check(t, filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		ok, err := filepath.Match(pattern, d.Name())
		if ok {
			out = append(out, p)
		}
		return err
	}))
	slices.Sort(out)
	return out
}

// searches runs the same table over a session of any kind. home is the home
// folder of the machine the session is on and equals root.
func searches(t *testing.T, f *fixture, id uint64, root string, seen func(search, string)) {
	t.Helper()
	const hostile = "it's \"here\"/$(touch " + planted + ")"
	before := wanted(t, root, "*")
	for _, c := range []struct {
		search
		start, pattern string
	}{
		{search{root, "notes"}, root, "*notes*"},
		{search{"  " + root + " ", " notes "}, root, "*notes*"},
		{search{"~", "notes"}, root, "*notes*"}, // case differs: not Notes.upper
		{search{"~/sub", "notes"}, root + "/sub", "*notes*"},
		{search{"~/Заметки", "мир"}, root + "/Заметки", "*мир*"},
		{search{root, "my*"}, root, "my*"},
		{search{root, "no?es.txt"}, root, "no?es.txt"},
		{search{root, "[n]otes.txt"}, root, "[n]otes.txt"},
		{search{root, "no-such-name"}, root, "*no-such-name*"},
		{search{root + "/" + hostile, "deep"}, root + "/" + hostile, "*deep*"},
		{search{"~/" + hostile, "deep"}, root + "/" + hostile, "*deep*"},
		{search{"~/; touch " + planted, "dat"}, root + "/; touch " + planted, "*dat*"},
		{search{root, "$(touch " + planted + ")"}, root, "*$(touch " + planted + ")*"},
		{search{root, "`touch " + planted + "`"}, root, "*`touch " + planted + "`*"},
		{search{root, "; touch " + planted}, root, "*; touch " + planted + "*"},
		{search{root, "a && touch " + planted}, root, "*a && touch " + planted + "*"},
		{search{root, "| touch " + planted}, root, "*| touch " + planted + "*"},
		{search{root, "it's \"here\""}, root, "*it's \"here\"*"},
		{search{root, "'"}, root, "*'*"},
		{search{root, `"`}, root, `*"*`},
		{search{root, "-delete"}, root, "*-delete*"},
		{search{root, "-exec rm"}, root, "*-exec rm*"},
		{search{root, "$HOME"}, root, "*$HOME*"},
	} {
		got, err := f.svc.FindFiles(id, c.dir, c.name)
		if err != nil {
			t.Errorf("FindFiles(%q, %q): %v", c.dir, c.name, err)
			continue
		}
		slices.Sort(got.Paths)
		want := wanted(t, c.start, c.pattern)
		if got.Paths == nil || !slices.Equal(got.Paths, want) || got.Truncated || got.TimedOut || got.Partial {
			t.Errorf("FindFiles(%q, %q) = %+v\nwant %q", c.dir, c.name, got, want)
		}
		if seen != nil {
			seen(search{strings.TrimSpace(c.dir), strings.TrimSpace(c.name)}, c.pattern)
		}
	}
	// the tree is as it was: nothing was run, nothing deleted
	if got := wanted(t, root, "*"); !slices.Equal(got, before) {
		t.Errorf("the tree changed:\n%q\nwas\n%q", got, before)
	}
}

func notPlanted(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		check(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Name() == planted {
				t.Errorf("a command ran: %s exists", p)
			}
			return err
		}))
	}
}

// --- limits and refusals --------------------------------------------------------------

func TestFindLimits(t *testing.T) {
	t.Parallel()
	if app.MaxFindResults != 1000 || app.MaxFindPath != 4096 || app.FindTimeout != 30*time.Second {
		t.Errorf("limits = %d, %d, %v", app.MaxFindResults, app.MaxFindPath, app.FindTimeout)
	}
}

// Red if a value of the page that must be refused reaches a machine, or an
// acceptable one is refused.
func TestFindValidation(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, answers("", "", 0))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	long := "/" + strings.Repeat("d", 4095)
	for _, c := range []struct{ dir, name, field string }{
		{"", "x", "dir"}, {"   ", "x", "dir"}, {"sub", "x", "dir"}, {"./sub", "x", "dir"}, {"..", "x", "dir"},
		{"~root", "x", "dir"}, {"~x/y", "x", "dir"}, {"$HOME", "x", "dir"}, {"-delete", "x", "dir"},
		{"/a\nb", "x", "dir"}, {"/a\x00", "x", "dir"}, {"/a\rb", "x", "dir"}, {"/a\tb", "x", "dir"}, {"/a\x7f", "x", "dir"},
		{long + "d", "x", "dir"},
		{"/", "", "name"}, {"/", "  ", "name"}, {"/", "a/b", "name"}, {"/", "/", "name"}, {"/", "../x", "name"},
		{"/", "a\nb", "name"}, {"/", "a\x00", "name"}, {"/", "a\x1bb", "name"},
		{"/", strings.Repeat("n", 256), "name"}, {"/", strings.Repeat("ї", 128), "name"},
	} {
		_, err := f.svc.FindFiles(id, c.dir, c.name)
		if app.CodeOf(err) != app.CodeInvalid || !strings.Contains(err.Error(), "] "+c.field+": ") {
			t.Errorf("FindFiles(%.20q, %.20q) = %v, want E_INVALID on %s", c.dir, c.name, err, c.field)
		}
	}
	if got := srv.commands(); len(got) != 0 {
		t.Errorf("refused values reached the server: %d commands", len(got))
	}
	for _, c := range []search{{long, "x"}, {"/", strings.Repeat("n", 255)}, {"/", "-x"}, {"~/", "x"}} {
		_, err := f.svc.FindFiles(id, c.dir, c.name)
		if err != nil {
			t.Errorf("FindFiles(%.20q, %.20q): %v", c.dir, c.name, err)
		}
	}
}

// Red if a search is started for a session that is not there or not connected.
func TestFindNeedsAConnectedSession(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, answers("/x\n", "", 0))
	f := newFixture(t)
	_, err := f.svc.FindFiles(999, "~", "x")
	wantCode(t, err, app.CodeNotFound)

	asking := f.connect(f.add("asking", &sshtest.Server{Addr: srv.addr}))
	_, err = f.svc.FindFiles(asking.ID, "~", "x")
	wantCode(t, err, app.CodeNotConnected)

	id, _ := srv.sessionOn(f, "a")
	check(t, f.svc.CancelFindFiles(id)) // nothing runs
	must(f.svc.Disconnect(id))(t)
	eventually(t, "the session to close", func() bool { return f.info(id).State == "closed" })
	_, err = f.svc.FindFiles(id, "~", "x")
	wantCode(t, err, app.CodeNotConnected)
}

// --- SSH -------------------------------------------------------------------

// Red if the script finds something else than asked, needs `timeout`, leaves a
// value to the shell, or the command line holds anything of the user.
func TestFindOverSSH(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, shell string // shell "" links each program to its own
		timeout     bool
	}{
		{"sh", "", true},
		{"sh without timeout", "", false},
		{"dash", "dash", true},
		{"dash without timeout", "dash", false},
		{"busybox", "busybox", true}, // its shell always has its own timeout
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			target := installed(t)
			if c.shell != "" {
				multi := target(c.shell)
				target = func(name string) string {
					if name == "sh" || c.shell == "busybox" {
						return multi
					}
					return installed(t)(name)
				}
			}
			// touch is there so that an injected command would work
			names := []string{"sh", "find", "ls", "touch"}
			if c.timeout {
				names = append(names, "timeout")
			}
			bin := binDir(t, target, names...)
			root, cwd := hostileTree(t), t.TempDir()
			var mu sync.Mutex
			var stdins []string
			run := realShell(bin, root, cwd)
			srv := newFindServer(t, func(ctx context.Context, ch ssh.Channel, command string) int {
				return run(ctx, tap{ch, func(p []byte) {
					mu.Lock()
					defer mu.Unlock()
					stdins = append(stdins, string(p))
				}}, command)
			})
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			var sent strings.Builder
			searches(t, f, id, root, func(s search, pattern string) {
				sent.WriteString(s.dir + "\n" + pattern + "\n")
			})
			notPlanted(t, root, cwd)

			mu.Lock()
			defer mu.Unlock()
			if got := strings.Join(stdins, ""); got != sent.String() {
				t.Errorf("standard input of the searches:\n%q\nwant\n%q", got, sent.String())
			}
			fixedCommand(t, srv.commands(), planted, root, "notes")
		})
	}
}

// tap sees what a command reads.
type tap struct {
	ssh.Channel
	saw func([]byte)
}

func (c tap) Read(p []byte) (int, error) {
	n, err := c.Channel.Read(p)
	if n > 0 {
		c.saw(p[:n])
	}
	return n, err
}

// fixedCommand: every search ran the same `sh -c '...'`, with no value in it.
func fixedCommand(t *testing.T, commands []string, values ...string) {
	t.Helper()
	if len(commands) == 0 {
		t.Fatal("no command reached the server")
	}
	first := commands[0]
	if !strings.HasPrefix(first, "sh -c '") || !strings.HasSuffix(first, "'") || strings.Count(first, "'") != 2 {
		t.Errorf("command = %q, want sh -c with one quoted script", first)
	}
	for _, c := range commands {
		if c != first {
			t.Fatalf("the command changes with the search:\n%q\n%q", first, c)
		}
	}
	for _, v := range values {
		if strings.Contains(first, v) {
			t.Errorf("the command holds %q: %q", v, first)
		}
	}
}

// Red if the server does not limit a search itself where it can, or its limit
// is not reported as a time out.
func TestFindTimeoutOnTheServer(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		timeout string
		paths   []string
	}{
		"limit passed":            {"echo /partial/one; exit 124", []string{"/partial/one"}},
		"limit passed, no result": {"exit 124", []string{}},
		"arguments":               {`printf '%s\n' "$@" >"${0%/*}/args"; exec TIMEOUT "$@"`, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			target := installed(t)
			bin := binDir(t, target, "sh", "find", "ls")
			body := strings.Replace(c.timeout, "TIMEOUT", target("timeout"), 1)
			script(t, filepath.Join(bin, "timeout"), body)
			root := t.TempDir()
			srv := newFindServer(t, realShell(bin, root, root))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			got := must(f.svc.FindFiles(id, "~", "no-such-name"))(t)
			timedOut := name != "arguments"
			if !slices.Equal(got.Paths, c.paths) || got.TimedOut != timedOut || got.Truncated {
				t.Errorf("got %+v, want paths %q, timedOut %v", got, c.paths, timedOut)
			}
			if name != "arguments" {
				return
			}
			args := strings.Split(strings.TrimSpace(string(read(t, filepath.Join(bin, "args")))), "\n")
			var limit int
			for _, a := range args {
				if n, err := strconv.Atoi(strings.TrimSuffix(a, "s")); err == nil && limit == 0 {
					limit = n
				}
			}
			// FindTimeout and a few seconds more
			if limit <= 30 || limit > 45 || !slices.Contains(args, "find") || !slices.Contains(args, "-print") {
				t.Errorf("timeout got %q, want a limit just above 30 s around find", args)
			}
		})
	}
}

// Red if a server without find, with or without `timeout`, is not named as
// unsupported.
func TestFindWithoutFind(t *testing.T) {
	t.Parallel()
	for _, names := range [][]string{{"sh", "ls"}, {"sh", "ls", "timeout"}} {
		bin := binDir(t, installed(t), names...)
		srv := newFindServer(t, realShell(bin, bin, bin))
		f := newFixture(t)
		id, _ := srv.sessionOn(f, "a")
		_, err := f.svc.FindFiles(id, "~", "x")
		wantCode(t, err, app.CodeUnsupported)
		if err != nil && !strings.HasSuffix(err.Error(), "the server has no sh or no find: file search needs a POSIX system") {
			t.Errorf("%v: %v", names, err)
		}
	}
}

// Red if status and standard error are turned into another result.
func TestFindServerResults(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stdout, stderr string
		status         int
		code           app.Code
		message        string // the whole of it, after the code
		paths          []string
		partial        bool
	}{
		"nothing":                      {paths: []string{}},
		"nothing but a warning":        {stderr: "bash: warning: setlocale: LC_ALL\n", paths: []string{}},
		"nothing, a folder unreadable": {stdout: "\n", stderr: "find: '/c': Permission denied\n", status: 1, paths: []string{}, partial: true},
		"status 1 alone":               {stdout: "\n", status: 1, paths: []string{}, partial: true},
		"no script ran":                {stdout: "Welcome\n", stderr: "'sh' is not recognized\r\n", status: 1, code: app.CodeIO, message: "'sh' is not recognized"},
		"no sh or find":                {status: 127, code: app.CodeUnsupported, message: "the server has no sh or no find: file search needs a POSIX system"},
		"bad start folder": {stderr: "warning\nls: cannot access '/no/.': No such file or directory\n\n", status: 3,
			code: app.CodeIO, message: "ls: cannot access '/no/.': No such file or directory"},
		"another status":        {stderr: "first\nfind: last\n", status: 2, code: app.CodeIO, message: "find: last"},
		"status only":           {status: 2, code: app.CodeIO, message: "find failed with status 2"},
		"last of much noise":    {stderr: strings.Repeat("noise\n", 2000) + "find: last\n", status: 2, code: app.CodeIO, message: "find: last"},
		"paths and status 1":    {stdout: "/a\n/b\n", stderr: "find: '/c': Permission denied\n", status: 1, paths: []string{"/a", "/b"}, partial: true},
		"paths and status 2":    {stdout: "/a\n", status: 2, paths: []string{"/a"}, partial: true},
		"paths and a warning":   {stdout: "/a\n", stderr: "warning\n", paths: []string{"/a"}},
		"paths and status 127":  {stdout: "/a\n", status: 127, paths: []string{"/a"}, partial: true},
		"other lines on stdout": {stdout: "Welcome to the server\n/a\nrelative/path\n./b\n  /indented\n\n/z\n", paths: []string{"/a", "/z"}},
		"only other lines":      {stdout: "Welcome to the server\n", paths: []string{}},
		"markup stays text":     {stdout: "/t/<img src=x onerror=alert(1)>\n/t/$(id)\n", paths: []string{"/t/<img src=x onerror=alert(1)>", "/t/$(id)"}},
		"long lines are skipped": {
			stdout: "/a\n/" + strings.Repeat("l", app.MaxFindPath) + "\n/" + strings.Repeat("k", app.MaxFindPath-1) + "\n" +
				strings.Repeat("h", 1<<20) + "\n/z\n",
			paths: []string{"/a", "/" + strings.Repeat("k", app.MaxFindPath-1), "/z"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, answers(c.stdout, c.stderr, c.status))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			got, err := f.svc.FindFiles(id, "~", "x")
			if c.code != "" {
				wantCode(t, err, c.code)
				if want := "[" + string(c.code) + "] " + c.message; err.Error() != want {
					t.Errorf("error %q, want %q", err, want)
				}
				return
			}
			check(t, err)
			if got.Paths == nil || !slices.Equal(got.Paths, c.paths) || got.Partial != c.partial || got.Truncated || got.TimedOut {
				t.Errorf("got %.300q partial=%v truncated=%v timedOut=%v", got.Paths, got.Partial, got.Truncated, got.TimedOut)
			}
		})
	}
}

// Red if what a server writes on standard error is kept without a bound.
func TestFindBoundsStandardError(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, answers("", strings.Repeat("e", 1<<20), 2))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	_, err := f.svc.FindFiles(id, "~", "x")
	wantCode(t, err, app.CodeIO)
	if err != nil && (len(err.Error()) > 4096+64 || !strings.Contains(err.Error(), "eeee")) {
		t.Errorf("an error of %d bytes", len(err.Error()))
	}
}

// numbered is n paths in the order a server finds them.
func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "/f/" + strconv.Itoa(n-i)
	}
	return out
}

// Red if more than the limit is returned, the order changes, lines that arrive
// in pieces are cut, or a command that never stops printing is not ended.
func TestFindResultLimit(t *testing.T) {
	t.Parallel()
	lines := func(n int) string { return strings.Join(numbered(n), "\n") + "\n" }
	for name, c := range map[string]struct {
		run       execFunc
		paths     []string
		truncated bool
	}{
		"exactly the limit": {answers(lines(1000), "", 0), numbered(1000), false},
		"one more":          {answers(lines(1001), "", 0), numbered(1001)[:1000], true},
		// lines that are no results take no place
		"among other lines": {answers(strings.Repeat("hello\n", 5)+lines(1000), "", 0), numbered(1000), false},
		"in pieces": {func(_ context.Context, ch ssh.Channel, _ string) int {
			for _, piece := range []string{"/on", "e/file\n/t", "wo", "\n"} {
				io.WriteString(ch, piece)
			}
			return 0
		}, []string{"/one/file", "/two"}, false},
		"endless": {func(_ context.Context, ch ssh.Channel, _ string) int {
			for {
				if _, err := io.WriteString(ch, "/again\n"); err != nil {
					return 1
				}
			}
		}, slices.Repeat([]string{"/again"}, 1000), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, c.run)
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			var got app.FileSearchResult
			var err error
			within(t, waitFor, "FindFiles", func() { got, err = f.svc.FindFiles(id, "~", "x") })
			check(t, err)
			if !slices.Equal(got.Paths, c.paths) || got.Truncated != c.truncated || got.Partial || got.TimedOut {
				t.Errorf("%d paths, truncated=%v partial=%v timedOut=%v", len(got.Paths), got.Truncated, got.Partial, got.TimedOut)
			}
		})
	}
}

// Red if a search logs in again, asks the user, or writes into, resizes or
// closes the shell of the tab.
func TestFindLeavesTheSessionAlone(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, answers("/x\n", "find: denied\n", 1))
	f := newFixture(t)
	id, att := srv.sessionOn(f, "a")
	before, events := f.info(id), f.ev.count()
	for range 3 {
		must(f.svc.FindFiles(id, "~", "x"))(t)
	}
	if f.ev.count() != events {
		all, _ := f.ev.snapshot()
		t.Errorf("a search emitted events: %s", summary(all))
	}
	if after := f.info(id); after != before {
		t.Errorf("session %+v, was %+v", after, before)
	}
	check(t, f.svc.Write(id, "hi\r"))
	f.waitOutput(id, att, "you said: hi")
	srv.locked(func() {
		if srv.logins != 1 || len(srv.conns) != 1 || srv.opens != 4 {
			t.Errorf("logins %d, connections %d, channels %d; want one connection with a channel per search", srv.logins, len(srv.conns), srv.opens)
		}
	})
}

type outcome struct {
	res app.FileSearchResult
	err error
}

func (f *fixture) goFind(id uint64, name string) <-chan outcome {
	done := make(chan outcome, 1)
	go func() {
		res, err := f.svc.FindFiles(id, "~", name)
		done <- outcome{res, err}
	}()
	return done
}

func ended(t *testing.T, done <-chan outcome) outcome {
	t.Helper()
	select {
	case o := <-done:
		return o
	case <-time.After(waitFor):
		t.Fatal("FindFiles did not return")
		return outcome{}
	}
}

// running waits for a search that runs until it is stopped.
func running(t *testing.T, started <-chan struct{}, done <-chan outcome) {
	t.Helper()
	select {
	case <-started:
	case o := <-done:
		t.Fatalf("the search ended at once: %+v %v", o.res, o.err)
	case <-time.After(waitFor):
		t.Fatal("the search did not start")
	}
}

// Red if cancel, closing the tab or the end of the app leaves a search running
// here or on the server, or a session runs two at once.
func TestFindStops(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(f *fixture, id uint64) error{
		"cancel":   func(f *fixture, id uint64) error { return f.svc.CancelFindFiles(id) },
		"close":    func(f *fixture, id uint64) error { return f.svc.CloseSession(id) },
		"shutdown": func(f *fixture, _ uint64) error { return f.svc.ServiceShutdown() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			started := make(chan struct{}, 4)
			srv := newFindServer(t, held(started))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			other, _ := srv.sessionOn(f, "b")

			done := f.goFind(id, "hang")
			running(t, started, done)
			_, err := f.svc.FindFiles(id, "~", "x")
			wantCode(t, err, app.CodeBusy)
			must(f.svc.FindFiles(other, "~", "x"))(t) // one per session, not one in all

			within(t, waitFor, name, func() { check(t, stop(f, id)) })
			wantCode(t, ended(t, done).err, app.CodeCanceled)
			srv.waitStopped(t, 2, name == "cancel") // closing the connection races the signal
			if name != "cancel" {
				return
			}
			check(t, f.svc.CancelFindFiles(id))
			got := must(f.svc.FindFiles(id, "~", "x"))(t)
			if !slices.Equal(got.Paths, []string{"/found/first"}) {
				t.Errorf("after a cancel: %+v", got)
			}
		})
	}
}

// Red if a search outlives FindTimeout or loses what it had found.
func TestFindTimesOut(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, held(make(chan struct{}, 1)))
	f := newFixture(t)
	app.SetFindTimeout(f.svc, time.Second)
	id, _ := srv.sessionOn(f, "a")
	o := ended(t, f.goFind(id, "hang"))
	check(t, o.err)
	if !o.res.TimedOut || o.res.Partial || o.res.Truncated || !slices.Equal(o.res.Paths, []string{"/found/first"}) {
		t.Errorf("got %+v", o.res)
	}
	srv.waitStopped(t, 1, true)
}

// Red if a lost connection passes for a result or a cancel.
func TestFindConnectionLost(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		lose  func(*testing.T, *fixture, *findServer, uint64)
		codes []app.Code
	}{
		"network": {func(_ *testing.T, _ *fixture, s *findServer, _ uint64) { s.drop() }, []app.Code{app.CodeNotConnected}},
		// the user's own doing: either name of it will do
		"disconnect": {func(t *testing.T, f *fixture, _ *findServer, id uint64) { must(f.svc.Disconnect(id))(t) },
			[]app.Code{app.CodeNotConnected, app.CodeCanceled}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			started := make(chan struct{}, 1)
			srv := newFindServer(t, held(started))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			done := f.goFind(id, "hang")
			running(t, started, done)
			c.lose(t, f, srv, id)
			o := ended(t, done)
			if !slices.Contains(c.codes, app.CodeOf(o.err)) {
				t.Errorf("got %+v, %v; want %v", o.res, o.err, c.codes)
			}
		})
	}
}

// Red if a refused channel is not tried once more, is tried for ever, hides
// the server's reason, or the wait cannot be canceled.
func TestFindRefusedChannel(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T, refuse int) (*fixture, *findServer, uint64, uint64, int) {
		srv := newFindServer(t, answers("/x\n", "", 0))
		f := newFixture(t)
		id, att := srv.sessionOn(f, "a")
		var opens int
		srv.locked(func() { srv.refuse, opens = refuse, srv.opens })
		return f, srv, id, att, opens
	}
	asked := func(srv *findServer, before int) (n int) {
		srv.locked(func() { n = srv.opens - before })
		return n
	}
	t.Run("once", func(t *testing.T) {
		t.Parallel()
		f, srv, id, _, before := setup(t, 1)
		start := time.Now()
		got := must(f.svc.FindFiles(id, "~", "x"))(t)
		if !slices.Equal(got.Paths, []string{"/x"}) || got.Partial {
			t.Errorf("got %+v", got)
		}
		if n, d := asked(srv, before), time.Since(start); n != 2 || d < 500*time.Millisecond {
			t.Errorf("%d channels in %v, want a second one after about a second", n, d)
		}
	})
	t.Run("always", func(t *testing.T) {
		t.Parallel()
		f, srv, id, att, before := setup(t, 100)
		var err error
		within(t, waitFor, "FindFiles", func() { _, err = f.svc.FindFiles(id, "~", "x") })
		wantCode(t, err, app.CodeIO)
		if err != nil && (!strings.HasPrefix(err.Error(), "[E_IO] the server allows no further channel on this connection: ") ||
			!strings.Contains(err.Error(), refusal)) {
			t.Errorf("error %q", err)
		}
		if n := asked(srv, before); n != 2 {
			t.Errorf("%d channels asked for, want one retry", n)
		}
		check(t, f.svc.Write(id, "still\r"))
		f.waitOutput(id, att, "you said: still")
	})
	t.Run("canceled while waiting", func(t *testing.T) {
		t.Parallel()
		f, srv, id, _, before := setup(t, 100)
		done := f.goFind(id, "x")
		eventually(t, "the first refusal", func() bool { return asked(srv, before) > 0 })
		check(t, f.svc.CancelFindFiles(id))
		wantCode(t, ended(t, done).err, app.CodeCanceled)
		if n := asked(srv, before); n != 1 {
			t.Errorf("%d channels asked for after a cancel", n)
		}
	})
}

// --- the start folder ------------------------------------------------------

// badStartFolders: a folder that is not there, is a file or may not be entered
// is an error that names it, never an empty result.
func badStartFolders(t *testing.T, f *fixture, id uint64, root string) {
	t.Helper()
	bad := map[string]string{
		root + "/no-such-folder": "no-such-folder",
		"~/notes.txt":            "notes.txt",
		root + "/notes.txt":      "notes.txt",
	}
	if os.Getuid() != 0 {
		shut := filepath.Join(root, "shut")
		check(t, os.Mkdir(shut, 0))
		defer os.Remove(shut)
		bad[shut] = "shut"
	}
	for dir, named := range bad {
		got, err := f.svc.FindFiles(id, dir, "notes")
		if app.CodeOf(err) != app.CodeIO || !strings.Contains(err.Error(), named) {
			t.Errorf("FindFiles(%q) = %+v, %v; want E_IO naming %s", dir, got, err, named)
		}
	}
}

// talkative is a login shell whose start files print on both streams.
func talkative(run execFunc) execFunc {
	return func(ctx context.Context, ch ssh.Channel, command string) int {
		io.WriteString(ch, "Welcome to the server\nno line end")
		io.WriteString(ch.Stderr(), "bash: warning: setlocale: cannot change locale\n")
		return run(ctx, ch, command)
	}
}

// Red if a bad start folder passes for "nothing found" on a server, or what
// its login shell prints is taken for a result or for trouble.
func TestFindStartFolderOverSSH(t *testing.T) {
	t.Parallel()
	bin := binDir(t, installed(t), "sh", "find", "ls", "timeout")
	root := hostileTree(t)
	srv := newFindServer(t, talkative(realShell(bin, root, root)))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	badStartFolders(t, f, id, root)
	got := must(f.svc.FindFiles(id, "~", "notes.txt"))(t)
	if !slices.Equal(got.Paths, []string{root + "/notes.txt"}) || got.Partial {
		t.Errorf("with a talkative shell: %+v", got)
	}
	if os.Getuid() != 0 {
		closed := filepath.Join(root, "closed")
		check(t, os.Mkdir(closed, 0))
		t.Cleanup(func() { os.Chmod(closed, 0o700) })
		got = must(f.svc.FindFiles(id, "~", "no-such-name"))(t)
		if got.Paths == nil || len(got.Paths) != 0 || !got.Partial {
			t.Errorf("no match and a folder that cannot be read: %+v", got)
		}
	}
}

// linkedTree has a home that is a link, and in it a link that leads elsewhere.
func linkedTree(t *testing.T) (home string) {
	t.Helper()
	base := t.TempDir()
	write(t, base+"/real/want.txt", "")
	write(t, base+"/other/want-below", "")
	check(t, os.Symlink("../other", base+"/real/want-link"))
	check(t, os.Symlink("real", base+"/home"))
	return base + "/home"
}

// linkedSearches: a link named as the start is followed, one met below is not.
func linkedSearches(t *testing.T, f *fixture, id uint64, home string) {
	t.Helper()
	top := []string{home + "/want-link", home + "/want.txt"}
	for dir, want := range map[string][]string{
		"~":  top,
		home: top,
		// the start itself matches too
		"~/want-link": {home + "/want-link", home + "/want-link/want-below"},
	} {
		got, err := f.svc.FindFiles(id, dir, "want*")
		slices.Sort(got.Paths)
		if err != nil || !slices.Equal(got.Paths, want) || got.Partial {
			t.Errorf("FindFiles(%q) = %+v, %v; want %q", dir, got, err, want)
		}
	}
}

// Red if any of the ways the script runs find does not follow a linked start.
func TestFindLinkedFolderOverSSH(t *testing.T) {
	t.Parallel()
	for name, timeout := range map[string]string{
		"timeout":                      "exec TIMEOUT \"$@\"",
		"timeout without --foreground": "[ \"$1\" = --foreground ] && exit 125; exec TIMEOUT \"$@\"",
		"no timeout":                   "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bin := binDir(t, installed(t), "sh", "find", "ls")
			if timeout != "" {
				script(t, filepath.Join(bin, "timeout"), strings.Replace(timeout, "TIMEOUT", installed(t)("timeout"), 1))
			}
			home := linkedTree(t)
			srv := newFindServer(t, realShell(bin, home, bin))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			linkedSearches(t, f, id, home)
		})
	}
}

// Red if a cancel leaves find running on a server whose login shell stays the
// parent of the script and which signals the process group, as sshd does.
func TestFindEndsUnderAStayingLoginShell(t *testing.T) {
	t.Parallel()
	bin := binDir(t, installed(t), "sh", "ls", "timeout")
	script(t, filepath.Join(bin, "find"),
		`echo $$ >"${0%/*}/new"; /bin/mv "${0%/*}/new" "${0%/*}/pid"; exec /usr/bin/tail -f /dev/null >/dev/null 2>&1`)
	run := realShell(bin, bin, bin)
	srv := newFindServer(t, func(ctx context.Context, ch ssh.Channel, command string) int {
		return run(ctx, ch, command+"\nexit $?") // something left to do: the shell stays
	})
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	done := f.goFind(id, "x")
	pid := startedPid(t, filepath.Join(bin, "pid"))
	check(t, f.svc.CancelFindFiles(id))
	wantCode(t, ended(t, done).err, app.CodeCanceled)
	eventually(t, fmt.Sprintf("find (process %d) to end", pid), func() bool { return syscall.Kill(pid, 0) != nil })
}

// startedPid waits for a stand-in find to leave its process id in path. The
// stand-ins keep no pipe open: GNU tail would end by itself once it closes.
func startedPid(t *testing.T, path string) (pid int) {
	t.Helper()
	eventually(t, "find to start", func() bool {
		b, err := os.ReadFile(path)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil && pid > 0
	})
	t.Cleanup(func() {
		if t.Failed() {
			syscall.Kill(pid, syscall.SIGKILL) // started by this test
		}
	})
	return pid
}

// --- local shell -----------------------------------------------------------

// Red if the local search does not follow a linked start folder or home.
func TestFindLinkedFolderLocally(t *testing.T) {
	home := linkedTree(t)
	f, id := local(t, home)
	linkedSearches(t, f, id, home)
}

// local opens a local shell with home as the home folder.
func local(t *testing.T, home string) (*fixture, uint64) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	f := newFixture(t)
	info, err := f.svc.OpenLocal()
	check(t, err)
	eventually(t, "the local shell", func() bool { return f.info(info.ID).State == "connected" })
	return f, info.ID
}

// Red if the local search finds something else than asked or runs a shell.
func TestFindLocal(t *testing.T) {
	root := hostileTree(t)
	f, id := local(t, root)
	searches(t, f, id, root, nil)
	cwd, err := os.Getwd()
	check(t, err)
	notPlanted(t, root)
	if _, err := os.Stat(filepath.Join(cwd, planted)); err == nil {
		t.Errorf("a command ran in %s", cwd)
	}

	badStartFolders(t, f, id, root)
	if os.Getuid() != 0 {
		closed := filepath.Join(root, "closed")
		check(t, os.Mkdir(closed, 0))
		t.Cleanup(func() { os.Chmod(closed, 0o700) })
		got := must(f.svc.FindFiles(id, "~", "notes.txt"))(t)
		if !got.Partial || !slices.Equal(got.Paths, []string{filepath.Join(root, "notes.txt")}) {
			t.Errorf("with a folder that cannot be read: %+v", got)
		}
	}
}

// fakeFind makes find the given script; ${0%/*} in it is a folder of its own.
func fakeFind(t *testing.T, body string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	script(t, filepath.Join(dir, "find"), body)
	t.Setenv("PATH", dir)
	return dir
}

// Red if find gets other arguments than the folder and the pattern as they
// are, or its output, status and errors are read in another way than over SSH.
func TestFindLocalRunsFind(t *testing.T) {
	home := t.TempDir()
	f, id := local(t, home)
	bin := fakeFind(t, "")
	run := func(body, dir, name string) (app.FileSearchResult, error) {
		script(t, filepath.Join(bin, "find"), body)
		var res app.FileSearchResult
		var err error
		within(t, waitFor, "FindFiles", func() { res, err = f.svc.FindFiles(id, dir, name) })
		return res, err
	}
	odd := filepath.Join(t.TempDir(), "$(x)")
	check(t, os.Mkdir(odd, 0o700))
	check(t, os.Mkdir(filepath.Join(home, "su b"), 0o700))
	for _, c := range []struct{ dir, name, argv string }{
		{"~", "a b;$(x)", "-H\n" + home + "\n-name\n*a b;$(x)*\n-print\n"},
		{"~/su b", "-delete", "-H\n" + home + "/su b\n-name\n*-delete*\n-print\n"},
		{odd, "*.go", "-H\n" + odd + "\n-name\n*.go\n-print\n"},
	} {
		_, err := run(`printf '%s\n' "$@" >"${0%/*}/argv"`, c.dir, c.name)
		check(t, err)
		if got := string(read(t, filepath.Join(bin, "argv"))); got != c.argv {
			t.Errorf("find %q, want %q", got, c.argv)
		}
	}

	// find is not asked about a folder that is not there
	check(t, os.Remove(filepath.Join(bin, "argv")))
	_, err := run(`echo >"${0%/*}/argv"`, odd+"/no", "x")
	wantCode(t, err, app.CodeIO)
	if _, err := os.Stat(filepath.Join(bin, "argv")); err == nil {
		t.Error("find ran for a missing folder")
	}
	got, err := run("echo 'find: denied' >&2; exit 1", "~", "x")
	check(t, err)
	if !got.Partial || got.Paths == nil || len(got.Paths) != 0 {
		t.Errorf("status 1 without paths: %+v", got)
	}
	got, err = run("echo warning >&2; echo noise; echo /a", "~", "x")
	check(t, err)
	if got.Partial || !slices.Equal(got.Paths, []string{"/a"}) {
		t.Errorf("a warning and another line: %+v", got)
	}
	_, err = run("echo first >&2; echo 'find: last' >&2; exit 2", "~", "x")
	wantCode(t, err, app.CodeIO)
	if err != nil && err.Error() != "[E_IO] find: last" {
		t.Errorf("error %q", err)
	}
	_, err = run("exit 3", "~", "x")
	wantCode(t, err, app.CodeIO)
	if err != nil && err.Error() != "[E_IO] find failed with status 3" {
		t.Errorf("error %q", err)
	}
	got, err = run("echo /a; exit 1", "~", "x")
	check(t, err)
	if !got.Partial || !slices.Equal(got.Paths, []string{"/a"}) {
		t.Errorf("paths and a status: %+v", got)
	}
	got, err = run("exec /usr/bin/seq -f /f/%g 1000", "~", "x")
	check(t, err)
	if got.Truncated || len(got.Paths) != 1000 || got.Paths[999] != "/f/1000" {
		t.Errorf("exactly the limit: %d paths, truncated=%v", len(got.Paths), got.Truncated)
	}
	got, err = run("exec /usr/bin/yes /f", "~", "x")
	check(t, err)
	if !got.Truncated || got.Partial || len(got.Paths) != 1000 {
		t.Errorf("endless: %d paths, truncated=%v partial=%v", len(got.Paths), got.Truncated, got.Partial)
	}
	write(t, filepath.Join(bin, "out"), "/a\n/"+strings.Repeat("l", app.MaxFindPath)+"\n/z\n")
	got, err = run(`exec /bin/cat "${0%/*}/out"`, "~", "x")
	check(t, err)
	if !slices.Equal(got.Paths, []string{"/a", "/z"}) {
		t.Errorf("a long line: %.100q", got.Paths)
	}

	check(t, os.Remove(filepath.Join(bin, "find")))
	_, err = f.svc.FindFiles(id, "~", "x")
	wantCode(t, err, app.CodeUnsupported)
}

// Red if cancel, closing the tab, the end of the app or FindTimeout leaves the
// local find alive.
func TestFindLocalStops(t *testing.T) {
	for _, name := range []string{"cancel", "close", "shutdown", "timeout"} {
		t.Run(name, func(t *testing.T) {
			f, id := local(t, t.TempDir())
			if name == "timeout" {
				app.SetFindTimeout(f.svc, time.Second)
			}
			bin := fakeFind(t, `echo /found/first; echo $$ >"${0%/*}/new"; /bin/mv "${0%/*}/new" "${0%/*}/pid"; exec /usr/bin/tail -f /dev/null >/dev/null 2>&1`)
			done := f.goFind(id, "x")
			pid := startedPid(t, filepath.Join(bin, "pid"))
			switch name {
			case "cancel":
				_, err := f.svc.FindFiles(id, "~", "x")
				wantCode(t, err, app.CodeBusy)
				check(t, f.svc.CancelFindFiles(id))
			case "close":
				check(t, f.svc.CloseSession(id))
			case "shutdown":
				check(t, f.svc.ServiceShutdown())
			}
			o := ended(t, done)
			if name != "timeout" {
				wantCode(t, o.err, app.CodeCanceled)
			} else if o.err != nil || !o.res.TimedOut || !slices.Equal(o.res.Paths, []string{"/found/first"}) {
				t.Errorf("got %+v, %v", o.res, o.err)
			}
			eventually(t, fmt.Sprintf("process %d to end", pid), func() bool { return syscall.Kill(pid, 0) != nil })
		})
	}
}

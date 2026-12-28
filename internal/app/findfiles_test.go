//go:build unix

package app_test

// The search in the file system. The script is run by a real shell, find and
// grep over a temporary tree.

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
	"unicode/utf8"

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

// runs is the sign of the script that the search runs: a line that no start
// file prints, after one that closes what such a file left open.
const runs = "\n=sshdeck-find=\n"

// ran is what the script prints: the sign that it runs, the lines of find and
// grep, and how find ended.
func ran(lines string) string { return runs + lines + "=0\n" }

// held prints one result and then, for a search for "hang", stays.
func held(started chan<- struct{}) execFunc {
	return func(ctx context.Context, ch ssh.Channel, _ string) int {
		in, _ := io.ReadAll(ch)
		out := runs + "/found/first\n"
		if strings.Split(string(in), "\n")[2] != "" { // a search in contents
			out += "1:x\n"
		}
		io.WriteString(ch, out)
		if strings.Contains(string(in), "hang") {
			started <- struct{}{}
			<-ctx.Done()
		}
		return 0
	}
}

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

// --- queries and their results ---------------------------------------------

// byName is a search for names with the options a new window has.
func byName(dir, name string) app.FileQuery {
	return app.FileQuery{Dir: dir, Name: name, Recursive: true, Pattern: true, NameCase: true, ContentCase: true}
}

// with is byName("~", "") changed by f.
func with(f func(*app.FileQuery)) app.FileQuery {
	q := byName("~", "")
	f(&q)
	return q
}

// containing is a search in the contents of everything below the home folder.
func containing(content string) app.FileQuery {
	return with(func(q *app.FileQuery) { q.Content = content })
}

// bothKinds are the two kinds of search; "hang" makes held stay.
var bothKinds = map[string]app.FileQuery{"names": byName("~", "hang"), "contents": containing("hang")}

func paths(res app.FileSearchResult) []string {
	out := []string{}
	for _, h := range res.Hits {
		out = append(out, h.Path)
	}
	return out
}

// rows writes a result as the list shows it, below root and sorted.
func rows(root string, res app.FileSearchResult) []string {
	out := []string{}
	for _, h := range res.Hits {
		row := strings.TrimPrefix(h.Path, root+"/")
		if h.Line != 0 || h.Text != "" {
			row += fmt.Sprintf(":%d:%s", h.Line, h.Text)
		}
		out = append(out, row)
	}
	slices.Sort(out)
	return out
}

// wantRows runs q and compares the whole result.
func wantRows(t *testing.T, f *fixture, id uint64, root string, q app.FileQuery, want ...string) {
	t.Helper()
	var got app.FileSearchResult
	var err error
	within(t, waitFor, "FindFiles", func() { got, err = f.svc.FindFiles(id, q) })
	if err != nil {
		t.Errorf("FindFiles(%+v): %v", q, err)
		return
	}
	want = slices.Sorted(slices.Values(want))
	if r := rows(root, got); got.Hits == nil || !slices.Equal(r, want) || got.Truncated || got.TimedOut || got.Partial {
		t.Errorf("FindFiles(%+v) = %q partial=%v truncated=%v timedOut=%v\nwant %q",
			q, r, got.Partial, got.Truncated, got.TimedOut, want)
	}
}

// wantFail runs q and compares the whole message; an end in "…" leaves the
// rest open.
func wantFail(t *testing.T, f *fixture, id uint64, q app.FileQuery, code app.Code, message string) {
	t.Helper()
	got, err := f.svc.FindFiles(id, q)
	want := "[" + string(code) + "] " + message
	start, open := strings.CutSuffix(want, "…")
	if err == nil || !open && err.Error() != want || open && !strings.HasPrefix(err.Error(), start) {
		t.Errorf("FindFiles(%+v) = %+v, %v; want %s", q, got, err, want)
	}
}

const noLocale = `this machine has no UTF-8 locale (or no grep): letters outside ASCII can be searched ` +
	`only with "Match case" on and "Whole words" and "Regular expression" off`

// --- the tree and what is searched for in it -------------------------------

const planted = "PWNED" // what an injected command would create

// hostileValues would run a command or be taken for an option if a shell, find
// or grep read them as more than text. None holds a slash.
var hostileValues = []string{
	"$(touch " + planted + ")", "`touch " + planted + "`", "; touch " + planted, "a && touch " + planted,
	"| touch " + planted, "it's \"here\"", "'", `"`, "-delete", "-exec rm", "$HOME", "--help", "-r",
}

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
	write(t, filepath.Join(root, "values"), strings.Join(hostileValues, "\n")+"\n")
	return root
}

func everything(t *testing.T, root string) (out []string) {
	t.Helper()
	check(t, filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		out = append(out, p)
		return err
	}))
	return out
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

// hostileSearches puts every hostile value into each field.
func hostileSearches(t *testing.T, f *fixture, id uint64, root string) {
	t.Helper()
	before := everything(t, root)
	const folder = "it's \"here\"/$(touch " + planted + ")"
	for _, dir := range []string{root + "/" + folder, "~/" + folder} {
		wantRows(t, f, id, root, byName(dir, "deep"), folder+"/deep.dat")
	}
	wantRows(t, f, id, root, byName("~/; touch "+planted, "dat"), "; touch "+planted+"/`touch "+planted+"`.dat")
	for _, v := range hostileValues {
		for _, q := range []app.FileQuery{byName("~", v), with(func(q *app.FileQuery) { q.Name, q.Pattern = v, false })} {
			got, err := f.svc.FindFiles(id, q)
			if err != nil || got.Partial {
				t.Errorf("name %q: %+v, %v", v, got, err)
			}
			for _, p := range paths(got) {
				if !strings.Contains(filepath.Base(p), v) {
					t.Errorf("name %q found %q", v, p)
				}
			}
		}
		// the text is found where it is written
		wantRows(t, f, id, root, with(func(q *app.FileQuery) { q.Name, q.Content = "values", v }),
			valueRows(v)...)
		// as an expression it may be refused, but it stays an expression
		_, err := f.svc.FindFiles(id, with(func(q *app.FileQuery) { q.Content, q.Regex = v, true }))
		if err != nil && app.CodeOf(err) != app.CodeInvalid {
			t.Errorf("expression %q: %v", v, err)
		}
		_, err = f.svc.FindFiles(id, with(func(q *app.FileQuery) { q.Ignore, q.Content = v, v }))
		check(t, err)
		_, err = f.svc.FindFiles(id, with(func(q *app.FileQuery) { q.Ignore = "/" + v }))
		check(t, err)
	}
	// nothing was run, written or deleted
	if got := everything(t, root); !slices.Equal(got, before) {
		t.Errorf("the tree changed:\n%q\nwas\n%q", got, before)
	}
}

// valueRows are the lines of the file of hostile values that hold v.
func valueRows(v string) (out []string) {
	for i, line := range hostileValues {
		if strings.Contains(line, v) {
			out = append(out, fmt.Sprintf("values:%d:%s", i+1, line))
		}
	}
	return out
}

const metaText = `(a+b)*?{1}|^$.[x]\`

// searchTree is what the options of a search are tried on. Beside it lies a
// folder that only a link leads to.
func searchTree(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	root := base + "/ho me ф"
	for name, content := range map[string]string{
		"a.txt":     "Жук bug hello\nbugs a.b aXb\nbug again\n",
		"Notes.TXT": "BUG upper\n",
		"sub/b.txt": "one\n\t bug indented \t\n", "sub/deep/c.log": "bug\n", "sub/skip/z.txt": "bug\n",
		".hidden/h.txt": "bug\n", ".env": "bug\n", "skip/y.txt": "bug\n", "[x]/in.txt": "bug\n", "n:12:x": "bug\n",
		"a[1]": "meta " + metaText + " end\n", "a1": "(aab) meta x\n",
		"st*r": "", "q?": "", "qz": "", "Ёж.txt": "ЖУК\n",
		"k/big.log": "big " + strings.Repeat("x", 1<<20) + "\n", "k/bin.dat": "bin\x00\x01\n",
		"../other/z.txt": "far\n",
	} {
		write(t, filepath.Join(root, name), content)
	}
	check(t, os.Symlink("../other", root+"/out-link"))
	return root
}

// treeSearches runs the same table over a session of any kind. The home folder
// of the machine is root. folds: its grep and find know upper and lower case of
// letters outside ASCII.
func treeSearches(t *testing.T, f *fixture, id uint64, root string, folds bool) {
	t.Helper()
	find := func(q app.FileQuery, want ...string) {
		t.Helper()
		wantRows(t, f, id, root, q, want...)
	}
	name := func(n string, change ...func(*app.FileQuery)) app.FileQuery {
		q := byName("~", n)
		for _, c := range change {
			c(&q)
		}
		return q
	}
	hidden := func(q *app.FileQuery) { q.SkipHidden = true }
	anyCase := func(q *app.FileQuery) { q.NameCase = false }
	literal := func(q *app.FileQuery) { q.Pattern = false }
	flat := func(q *app.FileQuery) { q.Recursive = false }
	follow := func(q *app.FileQuery) { q.FollowLinks = true }
	ignore := func(list string) func(*app.FileQuery) { return func(q *app.FileQuery) { q.Ignore = list } }

	entries, err := os.ReadDir(root)
	check(t, err)
	var top []string
	for _, e := range entries {
		top = append(top, e.Name())
	}
	find(name("", flat), top...) // any name, one level, never the start itself

	txt := []string{".hidden/h.txt", "[x]/in.txt", "a.txt", "skip/y.txt", "sub/b.txt", "sub/skip/z.txt", "Ёж.txt"}
	without := func(gone ...string) (out []string) {
		for _, p := range txt {
			if !slices.Contains(gone, p) {
				out = append(out, p)
			}
		}
		return out
	}
	find(name("*.txt"), txt...)
	find(name(".txt"), txt...) // a part of the name
	find(name("*.txt", anyCase), append(without(), "Notes.TXT")...)
	find(name("*.txt", hidden), without(".hidden/h.txt")...)
	find(name("*.txt", ignore("skip:.hidden")), without(".hidden/h.txt", "skip/y.txt", "sub/skip/z.txt")...)
	find(name("*.txt", ignore("s?i*")), without("skip/y.txt", "sub/skip/z.txt")...)
	find(name("*.txt", ignore(root+"/sub/skip/")), without("sub/skip/z.txt")...)
	find(name("*.txt", ignore(root+"/[x]")), without("[x]/in.txt")...) // a path is no pattern
	find(with(func(q *app.FileQuery) { q.Dir, q.SkipHidden = "~/.hidden", true }), ".hidden/h.txt")
	find(byName("~/sub/deep", "deep"))

	find(name("a[1]"), "a1")
	find(name("a[1]", literal), "a[1]")
	find(name("*", literal), "st*r")
	find(name("?", literal), "q?")
	find(name("q?"), "q?", "qz")

	find(name("z.txt"), "sub/skip/z.txt")
	find(name("z.txt", follow), "out-link/z.txt", "sub/skip/z.txt")
	find(name("out-link"), "out-link")

	// contents: one row per line, the line trimmed
	all := []string{".env:1:bug", ".hidden/h.txt:1:bug", "[x]/in.txt:1:bug", "n:12:x:1:bug", "skip/y.txt:1:bug",
		"sub/b.txt:2:bug indented", "sub/deep/c.log:1:bug", "sub/skip/z.txt:1:bug",
		"a.txt:1:Жук bug hello", "a.txt:2:bugs a.b aXb", "a.txt:3:bug again"}
	find(containing("bug"), all...)
	in := func(n, content string, change ...func(*app.FileQuery)) app.FileQuery {
		q := name(n, change...)
		q.Content = content
		return q
	}
	words := func(q *app.FileQuery) { q.Words = true }
	regex := func(q *app.FileQuery) { q.Regex = true }
	noCase := func(q *app.FileQuery) { q.ContentCase = false }
	first := func(q *app.FileQuery) { q.FirstHit = true }
	find(in("", "bug", hidden, ignore("skip:[[]x]:sub")), append([]string{all[3]}, all[8:]...)...)
	find(in("", metaText), "a[1]:1:meta "+metaText+" end")
	find(in("a.txt", `^bug( a|s)`, regex), "a.txt:2:bugs a.b aXb", "a.txt:3:bug again")
	find(in("a.txt", "bug", words), "a.txt:1:Жук bug hello", "a.txt:3:bug again")
	find(in("a.txt", "bug", first), "a.txt:1:Жук bug hello")
	find(in("Notes.TXT", "bug"))
	find(in("Notes.TXT", "bug", noCase), "Notes.TXT:1:BUG upper")
	find(in("", "bug", flat, func(q *app.FileQuery) { q.Dir = "~/sub" }), "sub/b.txt:2:bug indented")
	find(in("z.txt", "far", follow), "out-link/z.txt:1:far")
	find(in("", "Жук"), "a.txt:1:Жук bug hello") // as written, on any machine

	got, err := f.svc.FindFiles(id, containing("big"))
	check(t, err)
	if len(got.Hits) != 1 || got.Hits[0].Path != root+"/k/big.log" || got.Hits[0].Line != 1 ||
		len(got.Hits[0].Text) > app.MaxFindText || !strings.HasPrefix(got.Hits[0].Text, "big xxx") {
		t.Errorf("a line of 1 MB: %.200q", fmt.Sprint(got))
	}
	got, err = f.svc.FindFiles(id, containing("bin"))
	check(t, err)
	if len(got.Hits) != 1 || got.Hits[0].Path != root+"/k/bin.dat" || got.Hits[0].Line > 1 || got.Partial {
		t.Errorf("a binary file: %+v", got)
	}

	cyrName := name("ёж", anyCase)
	cyr := []app.FileQuery{cyrName, in("", "жук", noCase), in("", "жук", noCase, words), in("", "Ж.к", regex)}
	if !folds {
		for _, q := range cyr {
			wantFail(t, f, id, q, app.CodeUnsupported, noLocale)
		}
	} else {
		find(cyr[0], "Ёж.txt")
		find(cyr[1], "a.txt:1:Жук bug hello", "Ёж.txt:1:ЖУК")
		find(cyr[2], "a.txt:1:Жук bug hello", "Ёж.txt:1:ЖУК")
		find(cyr[3], "a.txt:1:Жук bug hello")
	}

	wantFail(t, f, id, in("", "(", regex), app.CodeInvalid, "content: grep: …")
	wantFail(t, f, id, in("", "[z-", regex), app.CodeInvalid, "content: grep: …")
}

// --- limits and refusals ---------------------------------------------------

func TestFindLimits(t *testing.T) {
	t.Parallel()
	got := []int{app.MaxFindResults, app.MaxFindPath, app.MaxFindText, app.MaxFindContent, app.MaxFindIgnore}
	if !slices.Equal(got, []int{1000, 4096, 512, 1024, 32}) || app.FindTimeout != 30*time.Second {
		t.Errorf("limits = %v, %v", got, app.FindTimeout)
	}
}

// Red if a value of the page that must be refused reaches a machine, or an
// acceptable one is refused.
func TestFindValidation(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, answers(ran(""), "", 0))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	long := "/" + strings.Repeat("d", 4095)
	dir := func(v string) app.FileQuery { return byName(v, "x") }
	name := func(v string) app.FileQuery { return byName("/", v) }
	content := func(v string) app.FileQuery { return with(func(q *app.FileQuery) { q.Content = v }) }
	ignore := func(v string) app.FileQuery { return with(func(q *app.FileQuery) { q.Ignore = v }) }
	many := strings.Repeat("a:", 32)
	for field, refused := range map[string][]app.FileQuery{
		"dir": {dir(""), dir("   "), dir("sub"), dir("./sub"), dir(".."), dir("~root"), dir("~x/y"), dir("$HOME"),
			dir("-delete"), dir("/a\nb"), dir("/a\x00"), dir("/a\rb"), dir("/a\tb"), dir("/a\x7f"), dir(long + "d")},
		"name": {name("a/b"), name("/"), name("../x"), name("a\nb"), name("a\x00"), name("a\x1bb"),
			name(strings.Repeat("n", 256)), name(strings.Repeat("ї", 128))},
		"content": {content("a\nb"), content("a\x00"), content("a\tb"), content("a\rb"),
			content(strings.Repeat("c", 1025)), content(strings.Repeat("ї", 513))},
		"ignore": {ignore("a/b"), ignore("./x"), ignore("x/"), ignore("~/x"), ignore("ok:a\nb"), ignore("/a\x00"),
			ignore(many + "a"), ignore(strings.Repeat("n", 256)), ignore(long + "d")},
	} {
		for _, q := range refused {
			_, err := f.svc.FindFiles(id, q)
			if app.CodeOf(err) != app.CodeInvalid || !strings.Contains(err.Error(), "] "+field+": ") {
				t.Errorf("FindFiles(%.60q) = %v, want E_INVALID on %s", fmt.Sprint(q), err, field)
			}
		}
	}
	// a shell pattern cannot end in a lone backslash
	for _, v := range []string{`foo\`, `\`, `a?\`, `a\\\`} {
		wantFail(t, f, id, name(v), app.CodeInvalid, `name: must not end with \`)
	}
	wantFail(t, f, id, ignore("ok: a/b "), app.CodeInvalid, `ignore: "a/b" must be a folder name or a full path`)
	if got := srv.commands(); len(got) != 0 {
		t.Errorf("refused values reached the server: %d commands", len(got))
	}
	for _, q := range []app.FileQuery{
		dir(long), dir("~/"), name(""), name("  "), name(strings.Repeat("n", 255)), name("-x"),
		content(strings.Repeat("c", 1024)), content("   "), content("a/b"),
		ignore(many + ": :"), ignore(strings.Repeat("n", 255)), ignore(long + "/"),
		name(`foo\\`), with(func(q *app.FileQuery) { q.Name, q.Pattern = `foo\`, false }),
	} {
		_, err := f.svc.FindFiles(id, q)
		if err != nil {
			t.Errorf("FindFiles(%.60q): %v", fmt.Sprint(q), err)
		}
	}
}

// Red if a search is started for a session that is not there or not connected.
func TestFindNeedsAConnectedSession(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, answers(ran("/x\n"), "", 0))
	f := newFixture(t)
	q := byName("~", "x")
	_, err := f.svc.FindFiles(999, q)
	wantCode(t, err, app.CodeNotFound)

	asking := f.connect(f.add("asking", &sshtest.Server{Addr: srv.addr}))
	_, err = f.svc.FindFiles(asking.ID, q)
	wantCode(t, err, app.CodeNotConnected)

	id, _ := srv.sessionOn(f, "a")
	check(t, f.svc.CancelFindFiles(id)) // nothing runs
	must(f.svc.Disconnect(id))(t)
	eventually(t, "the session to close", func() bool { return f.info(id).State == "closed" })
	_, err = f.svc.FindFiles(id, q)
	wantCode(t, err, app.CodeNotConnected)
}

// --- what is sent ----------------------------------------------------------

// Red if the lines on standard input differ from the query: the folder, the
// flags, the expression, the pair of letters, ignored folders, the pattern.
func TestFindSendsTheQuery(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var in string
	srv := newFindServer(t, func(_ context.Context, ch ssh.Channel, _ string) int {
		b, _ := io.ReadAll(ch)
		mu.Lock()
		in = string(b)
		mu.Unlock()
		io.WriteString(ch, ran(""))
		return 0
	})
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	lines := func(l ...string) []string { return l }
	for _, c := range []struct {
		q                app.FileQuery
		dir, flags, expr string
		rest             []string // after the two letters
	}{
		{byName("/s", " notes "), "/s", "R", "", lines("n*notes*")},
		{app.FileQuery{Dir: "  /s/ "}, "/s", "", "", lines("n*")},
		{app.FileQuery{Dir: "/"}, "/", "", "", lines("n*")},
		{app.FileQuery{Dir: "~/", Name: "x*", Recursive: true, FollowLinks: true, SkipHidden: true, Pattern: true},
			"~", "RLhI", "", lines("nx*")},
		{byName("/", "no?e"), "/", "R", "", lines("nno?e")},
		{byName("/", "[n]o"), "/", "R", "", lines("n[n]o")},
		{with(func(q *app.FileQuery) { q.Name, q.Pattern = `a*b?[c]\d`, false }), "~", "R", "",
			lines(`n*a[*]b[?][[]c][\\]d*`)},
		// every character that means something in an extended expression
		{containing(` . [ \ ( ) * + ? { | ^ $ ] } - `), "~", "Rr", ` \. \[ \\ \( \) \* \+ \? \{ \| \^ \$ ] } - `, lines("n*")},
		{with(func(q *app.FileQuery) {
			q.Content, q.Regex, q.Words, q.FirstHit, q.ContentCase = `^a(b|c)+$`, true, true, true, false
		}), "~", "Riw1", `^a(b|c)+$`, lines("n*")},
		// options of an empty field say nothing
		{app.FileQuery{Dir: "~", Content: "x", ContentCase: true}, "~", "r", "x", lines("n*")},
		{app.FileQuery{Dir: "~", Words: true, Regex: true, FirstHit: true}, "~", "", "", lines("n*")},
		// letters outside ASCII ask for a UTF-8 locale only where case or the
		// expression depends on it
		{with(func(q *app.FileQuery) { q.Name, q.NameCase = "Ёж", false }), "~", "RIu", "", lines("n*Ёж*")},
		{byName("~", "Ёж"), "~", "R", "", lines("n*Ёж*")},
		// ? and [ take one character, which only a locale counts right
		{byName("~", "Фай?"), "~", "Ru", "", lines("nФай?")},
		{byName("~", "Ф[а]йл"), "~", "Ru", "", lines("nФ[а]йл")},
		{byName("~", "Фай*"), "~", "R", "", lines("nФай*")},
		{byName("~", "a?[b]"), "~", "R", "", lines("na?[b]")},
		{with(func(q *app.FileQuery) { q.Name, q.Pattern = "Фай?", false }), "~", "R", "", lines("n*Фай[?]*")},
		// plain text is searched byte by byte, whatever the name asks of find
		{with(func(q *app.FileQuery) { q.Name, q.NameCase, q.Content = "Ёж", false, "bug" }), "~", "RIur", "bug", lines("n*Ёж*")},
		{containing("жук"), "~", "Rr", "жук", lines("n*")},
		{with(func(q *app.FileQuery) { q.Content, q.ContentCase = "жук", false }), "~", "Riu", "жук", lines("n*")},
		{with(func(q *app.FileQuery) { q.Content, q.Words = "жук", true }), "~", "Rwu", "жук", lines("n*")},
		{with(func(q *app.FileQuery) { q.Content, q.Regex = "жук", true }), "~", "Ru", "жук", lines("n*")},
		{with(func(q *app.FileQuery) { q.Content, q.ContentCase = "bug", false }), "~", "Rir", "bug", lines("n*")},
		{with(func(q *app.FileQuery) { q.Ignore = ` node_modules :: s*: /proc/ :/srv/a[1]*?\b` }), "~", "R", "",
			lines("inode_modules", "is*", "p/proc", `p/srv/a[[]1][*][?][\\]b`, "n*")},
	} {
		if _, err := f.svc.FindFiles(id, c.q); err != nil {
			t.Errorf("%+v: %v", c.q, err)
			continue
		}
		want := strings.Join(append([]string{c.dir, c.flags, c.expr, "Ж", "ж"}, c.rest...), "\n") + "\n"
		mu.Lock()
		if in != want {
			t.Errorf("%+v sent\n%q\nwant\n%q", c.q, in, want)
		}
		mu.Unlock()
	}
	fixedCommand(t, srv.commands())
}

// fixedCommand: every search ran the same short `sh -c '...'` in one line that
// any login shell passes on unchanged.
func fixedCommand(t *testing.T, commands []string, values ...string) {
	t.Helper()
	if len(commands) == 0 {
		t.Fatal("no command reached the server")
	}
	first := commands[0]
	if !strings.HasPrefix(first, "sh -c '") || !strings.HasSuffix(first, "'") || strings.Count(first, "'") != 2 ||
		strings.ContainsAny(first, "!\\\n") || len(first) >= 4096 {
		t.Errorf("command of %d bytes = %q, want sh -c with one quoted line without ! and \\", len(first), first)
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

// --- a real shell, find and grep -------------------------------------------

// toolbox is a PATH for the script: each program from the machine, or all of
// them from one of its multi-call binaries.
func toolbox(t *testing.T, shell string, timeout bool) string {
	t.Helper()
	target := installed(t)
	if shell != "" {
		multi := target(shell)
		target = func(name string) string {
			if name == "sh" || shell == "busybox" {
				return multi
			}
			return installed(t)(name)
		}
	}
	// touch is there so that an injected command would work
	names := []string{"sh", "find", "ls", "grep", "cut", "env", "touch"}
	if timeout {
		names = append(names, "timeout")
	}
	return binDir(t, target, names...)
}

// folds tells whether the grep of bin knows the case of Cyrillic letters in a
// UTF-8 locale of this machine.
func folds(t *testing.T, bin string) bool {
	t.Helper()
	cmd := exec.Command(bin+"/sh", "-c", "echo Ж | grep -i -e ж")
	cmd.Env = []string{"PATH=" + bin, "LC_ALL=C.UTF-8"}
	return cmd.Run() == nil
}

// Red if the script finds something else than asked, needs `timeout`, leaves a
// value to the shell, or the command line holds anything of the user. LC_ALL=C
// on the server: the script has to find a UTF-8 locale itself.
func TestFindOverSSH(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, shell string // shell "" links each program to its own
		timeout     bool
	}{
		{"sh", "", true},
		{"sh without timeout", "", false},
		{"dash", "dash", true},
		{"busybox", "busybox", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bin := toolbox(t, c.shell, c.timeout)
			tree, hostile, cwd := searchTree(t), hostileTree(t), t.TempDir()
			serve := func(home string) (*fixture, *findServer, uint64) {
				srv := newFindServer(t, realShell(bin, home, cwd))
				f := newFixture(t)
				id, _ := srv.sessionOn(f, "a")
				return f, srv, id
			}
			f, _, id := serve(tree)
			knows := folds(t, bin)
			if c.shell != "busybox" && !knows {
				t.Skip("no C.UTF-8 locale on this machine")
			}
			treeSearches(t, f, id, tree, knows)

			f, srv, id := serve(hostile)
			hostileSearches(t, f, id, hostile)
			notPlanted(t, hostile, cwd)
			fixedCommand(t, srv.commands(), planted, hostile, "notes")
		})
	}
}

// Red if a name with a line break in it makes the search read or list what is
// not below the start folder.
func TestFindNameWithALineBreak(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"", "busybox"} {
		t.Run("shell "+shell, func(t *testing.T) {
			t.Parallel()
			outside := filepath.Join(t.TempDir(), "outside")
			write(t, outside, "secret bug\n")
			root := t.TempDir()
			write(t, root+"/ok", "bug\n")
			write(t, root+"/x\n"+outside, "bug\n") // a folder "x\n" that leads to the same path
			bin := toolbox(t, shell, true)
			srv := newFindServer(t, realShell(bin, root, root))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			wantRows(t, f, id, root, containing("bug"), "ok:1:bug")
			got := must(f.svc.FindFiles(id, byName("~", "o")))(t)
			if r := rows(root, got); !slices.Equal(r, []string{"ok"}) {
				t.Errorf("names: %q", r)
			}
		})
	}
}

// Red if a pipe or an unreadable file holds a search in contents up, or is not
// said.
func TestFindContentOfSpecialFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root+"/ok", "bug\n")
	check(t, syscall.Mkfifo(root+"/pipe", 0o600))
	bin := toolbox(t, "", true)
	srv := newFindServer(t, realShell(bin, root, root))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	wantRows(t, f, id, root, containing("bug"), "ok:1:bug")
	wantRows(t, f, id, root, byName("~", "pipe"), "pipe")
	if os.Getuid() == 0 {
		return
	}
	write(t, root+"/shut", "bug\n")
	check(t, os.Chmod(root+"/shut", 0))
	got := must(f.svc.FindFiles(id, containing("bug")))(t)
	if !got.Partial || !slices.Equal(rows(root, got), []string{"ok:1:bug"}) {
		t.Errorf("with a file that cannot be read: %+v", got)
	}
}

// Red if a line that is not UTF-8 keeps plain text from being found, which a
// grep does in a UTF-8 locale on musl: plain text is searched in the C locale,
// expressions and whole words in that of the search, and find stays in it.
func TestFindLinesThatAreNotUTF8(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"", "dash"} {
		t.Run("shell "+shell, func(t *testing.T) {
			t.Parallel()
			bin := toolbox(t, shell, true)
			if !folds(t, bin) {
				t.Skip("no C.UTF-8 locale on this machine")
			}
			// the grep of the machine, telling in which locale each call ran
			real, err := filepath.EvalSymlinks(bin + "/grep")
			check(t, err)
			check(t, os.Remove(bin+"/grep"))
			script(t, bin+"/grep", `echo "$LC_ALL $*" >>"${0%/*}/log"; exec `+real+` "$@"`)
			root := t.TempDir()
			write(t, root+"/Ёж.txt", "\317\360 needle\n")
			srv := newFindServer(t, realShell(bin, root, root))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			// run returns the locales of the greps that took the text
			run := func(q app.FileQuery) (app.FileSearchResult, []string) {
				t.Helper()
				write(t, bin+"/log", "")
				got := must(f.svc.FindFiles(id, q))(t)
				var locales []string
				for _, call := range strings.Split(string(read(t, bin+"/log")), "\n") {
					if locale, args, _ := strings.Cut(call, " "); strings.Contains(args, q.Content) {
						locales = append(locales, locale)
					}
				}
				return got, locales
			}
			for label, change := range map[string]func(*app.FileQuery){
				"as written":   func(*app.FileQuery) {},
				"any case":     func(q *app.FileQuery) { q.Content, q.ContentCase = "NEEDLE", false },
				"first match":  func(q *app.FileQuery) { q.FirstHit = true },
				"name by case": func(q *app.FileQuery) { q.Name, q.NameCase = "ёж", false },
			} {
				q := containing("needle")
				change(&q)
				got, locales := run(q)
				if len(got.Hits) != 1 || got.Hits[0].Path != root+"/Ёж.txt" || got.Hits[0].Line != 1 ||
					!strings.HasSuffix(got.Hits[0].Text, " needle") || got.Partial {
					t.Errorf("%s: %+v", label, got)
				}
				// the trial, the list of files, the lines
				if !slices.Equal(locales, []string{"C", "C", "C"}) {
					t.Errorf("%s: grep ran in the locales %q, want C", label, locales)
				}
			}
			for label, q := range map[string]app.FileQuery{
				"expression":    with(func(q *app.FileQuery) { q.Content, q.Regex = "ne+dle", true }),
				"whole words":   with(func(q *app.FileQuery) { q.Content, q.Words = "needle", true }),
				"other letters": with(func(q *app.FileQuery) { q.Content, q.ContentCase = "жук", false }),
			} {
				if _, locales := run(q); len(locales) < 2 || slices.ContainsFunc(locales, func(l string) bool { return l != "C.UTF-8" }) {
					t.Errorf("%s: grep ran in the locales %q, want C.UTF-8", label, locales)
				}
			}
		})
	}
}

// Red if the server's time limit does not reach the grep that find starts,
// which goes on alone when find is ended.
func TestFindTimeLimitReachesGrep(t *testing.T) {
	t.Parallel()
	bin := toolbox(t, "", false)
	check(t, os.Remove(bin+"/grep"))
	// a grep that does not come back, and limits of one second
	script(t, bin+"/grep", `for a; do [ "$a" = -l ] && { echo $$ >"${0%/*}/pid"; exec /bin/sleep 20; }; done; `+
		`exec `+installed(t)("grep")+` "$@"`)
	script(t, bin+"/timeout", `[ "$1" = --foreground ] && shift; shift; exec `+installed(t)("timeout")+` --foreground 1 "$@"`)
	root := t.TempDir()
	write(t, root+"/ok", "bug\n")
	srv := newFindServer(t, realShell(bin, root, root))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	var got app.FileSearchResult
	var err error
	within(t, waitFor, "FindFiles", func() { got, err = f.svc.FindFiles(id, containing("bug")) })
	check(t, err)
	if r := rows(root, got); len(r) != 0 {
		t.Errorf("got %q, want no rows", r)
	}
	pid := startedPid(t, bin+"/pid")
	eventually(t, fmt.Sprintf("grep (process %d) to end", pid), func() bool { return syscall.Kill(pid, 0) != nil })
}

// Red if every file that matches starts a timeout: that of musl and busybox
// systems leaves a process behind for a second, and many of them use up the
// processes of an account, so that lines go missing.
func TestFindStartsFewTimeouts(t *testing.T) {
	t.Parallel()
	bin := toolbox(t, "", false)
	script(t, bin+"/timeout", `echo x >>"${0%/*}/timeouts"; exec `+installed(t)("timeout")+` "$@"`)
	root := t.TempDir()
	const files = 40
	for i := range files {
		write(t, fmt.Sprintf("%s/%02d", root, i), "bug\n")
	}
	srv := newFindServer(t, realShell(bin, root, root))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	got, err := f.svc.FindFiles(id, containing("bug"))
	check(t, err)
	if len(got.Hits) != files {
		t.Errorf("%d rows, want %d", len(got.Hits), files)
	}
	started, err := os.ReadFile(bin + "/timeouts")
	check(t, err)
	if n := strings.Count(string(started), "x"); n > 5 {
		t.Errorf("timeout was started %d times for %d files", n, files)
	}
}

// Red if a name loses its spaces or backslashes on the way, or a folder to
// ignore takes a file of that name with it.
func TestFindOddNamesAndIgnoredFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	odd := []string{`back\slash`, " lead", "trail ", `end\`}
	for _, name := range odd {
		write(t, filepath.Join(root, name), "bug\n")
	}
	write(t, root+"/skip/in", "")
	write(t, root+"/d/skip", "")
	bin := toolbox(t, "", true)
	srv := newFindServer(t, realShell(bin, root, root))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	var lines []string
	for _, name := range odd {
		lines = append(lines, name+":1:bug")
	}
	wantRows(t, f, id, root, containing("bug"), lines...)
	// a name and a path of a folder to ignore, each also that of a file
	ignore := with(func(q *app.FileQuery) { q.Ignore = "skip:" + root + "/ lead" })
	wantRows(t, f, id, root, ignore, append([]string{"d", "d/skip"}, odd...)...)
}

// Red if a loop of links, followed, keeps a search from ending.
func TestFindLinkLoop(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"", "busybox"} {
		t.Run("shell "+shell, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root+"/d/want", "bug\n")
			check(t, os.Symlink("..", root+"/d/up"))
			bin := toolbox(t, shell, true)
			srv := newFindServer(t, realShell(bin, root, root))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			for _, q := range []app.FileQuery{byName("~", "want"), containing("bug")} {
				q.FollowLinks = true
				var got app.FileSearchResult
				var err error
				within(t, waitFor, "FindFiles", func() { got, err = f.svc.FindFiles(id, q) })
				if err != nil || !got.Partial || !slices.Contains(paths(got), root+"/d/want") {
					t.Errorf("%+v, %v", got, err)
				}
			}
		})
	}
}

// Red if a machine whose tools cannot do a search is given a wrong or empty
// result instead of being told what is missing.
func TestFindMissingAbilities(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T, name, body string) (*fixture, uint64, string) {
		bin := toolbox(t, "", false)
		check(t, os.Remove(bin+"/"+name))
		if body != "" {
			script(t, bin+"/"+name, strings.Replace(body, "REAL", installed(t)(name), 1))
		}
		root := t.TempDir()
		write(t, root+"/Ёж.txt", "bug Жук\n")
		srv := newFindServer(t, realShell(bin, root, root))
		f := newFixture(t)
		id, _ := srv.sessionOn(f, "a")
		return f, id, root
	}
	firstHit := with(func(q *app.FileQuery) { q.Content, q.FirstHit = "bug", true })
	const row = "Ёж.txt:1:bug Жук"
	t.Run("a find without -mindepth", func(t *testing.T) {
		t.Parallel()
		f, id, _ := setup(t, "find", `echo 'find: unrecognized: -mindepth' >&2; exit 1`)
		wantFail(t, f, id, byName("~", "x"), app.CodeUnsupported,
			"the find of this machine cannot do this search: find: unrecognized: -mindepth")
	})
	t.Run("a grep without -m", func(t *testing.T) {
		t.Parallel()
		f, id, root := setup(t, "grep",
			`for a; do [ "$a" = -m ] && { echo 'grep: unrecognized option: m' >&2; exit 2; }; done; exec REAL "$@"`)
		wantFail(t, f, id, firstHit, app.CodeUnsupported,
			"the grep of this machine cannot do this search: grep: unrecognized option: m")
		wantRows(t, f, id, root, containing("bug"), row)
	})
	t.Run("no UTF-8 locale", func(t *testing.T) {
		t.Parallel()
		f, id, root := setup(t, "grep", `LC_ALL=C exec REAL "$@"`)
		for _, q := range []app.FileQuery{
			with(func(q *app.FileQuery) { q.Name, q.NameCase = "ёж", false }),
			with(func(q *app.FileQuery) { q.Content, q.ContentCase = "жук", false }),
			with(func(q *app.FileQuery) { q.Content, q.Words = "Жук", true }),
			byName("~", "Ё?.txt"), byName("~", "Ё[ж].txt"),
		} {
			wantFail(t, f, id, q, app.CodeUnsupported, noLocale)
		}
		wantRows(t, f, id, root, containing("Жук"), row)
		wantRows(t, f, id, root, with(func(q *app.FileQuery) { q.Content, q.ContentCase = "BUG", false }), row)
		wantRows(t, f, id, root, byName("~", "Ёж"), "Ёж.txt")
		wantRows(t, f, id, root, byName("~", "Ё*"), "Ёж.txt")
	})
	t.Run("no grep", func(t *testing.T) {
		t.Parallel()
		f, id, root := setup(t, "grep", "")
		wantRows(t, f, id, root, byName("~", "txt"), "Ёж.txt")
		wantFail(t, f, id, containing("bug"), app.CodeUnsupported,
			"the grep of this machine cannot do this search: …")
	})
	t.Run("no find", func(t *testing.T) {
		t.Parallel()
		f, id, _ := setup(t, "find", "")
		_, err := f.svc.FindFiles(id, byName("~", "x"))
		wantCode(t, err, app.CodeUnsupported)
		if err != nil && !strings.Contains(err.Error(), "find") {
			t.Errorf("error %q does not say what is missing", err)
		}
	})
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
		for kind, q := range map[string]app.FileQuery{"names": byName("~", "no-such-name"), "contents": containing("x")} {
			t.Run(name+", "+kind, func(t *testing.T) {
				t.Parallel()
				bin := toolbox(t, "", false)
				script(t, filepath.Join(bin, "timeout"), strings.Replace(c.timeout, "TIMEOUT", installed(t)("timeout"), 1))
				root := t.TempDir()
				srv := newFindServer(t, realShell(bin, root, root))
				f := newFixture(t)
				id, _ := srv.sessionOn(f, "a")
				got := must(f.svc.FindFiles(id, q))(t)
				timedOut := name != "arguments"
				if !slices.Equal(paths(got), c.paths) || got.TimedOut != timedOut || got.Truncated {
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
				if limit <= 30 || limit > 45 || !slices.Contains(args, "find") {
					t.Errorf("timeout got %q, want a limit just above 30 s around find", args)
				}
			})
		}
	}
}

// --- what comes back -------------------------------------------------------

func hit(path string, line int, text string) app.FileHit {
	return app.FileHit{Path: path, Line: line, Text: text}
}

// Red if the lines of the script are read into another result.
func TestFindReadsTheOutput(t *testing.T) {
	t.Parallel()
	only := func(p ...string) (out []app.FileHit) {
		for _, path := range p {
			out = append(out, hit(path, 0, ""))
		}
		return out
	}
	long := "/" + strings.Repeat("k", app.MaxFindPath-1)
	for label, c := range map[string]struct {
		content           bool
		stdout, stderr    string
		status            int
		hits              []app.FileHit
		partial, timedOut bool
	}{
		"nothing":        {stdout: ran("")},
		"warnings":       {stdout: ran(""), stderr: "bash: warning: setlocale: LC_ALL\n"},
		"login noise":    {stdout: "\n\nWelcome\n\n/early\n=124\n=sshdeck-find= \nno line end" + ran("/a\n"), hits: only("/a")},
		"status 1":       {stdout: runs + "=1\n"},
		"an error line":  {stdout: runs + "/a\nfind: '/c': Permission denied\n/b\n=1\n", hits: only("/a", "/b"), partial: true},
		"other lines":    {stdout: ran("relative/path\n  /indented\n3:x\n/z\n"), hits: only("/z"), partial: true},
		"any status":     {stdout: ran("/a\n"), status: 2, hits: only("/a")},
		"no end line":    {stdout: runs + "/a\n", hits: only("/a"), partial: true},
		"server's limit": {stdout: runs + "/a\n=124\n", hits: only("/a"), timedOut: true},
		"markup":         {stdout: ran("/t/<img src=x onerror=alert(1)>\n/t/$(id)\n"), hits: only("/t/<img src=x onerror=alert(1)>", "/t/$(id)")},
		"long lines": {stdout: ran("/a\n/" + strings.Repeat("l", app.MaxFindPath) + "\n" + long + "\n" +
			strings.Repeat("h", 1<<20) + "\n/z\n"), hits: only("/a", long, "/z")},
		// no piece of a line that is too long passes for a row, however the
		// lines arrive
		"long lines in pieces": {stdout: ran(strings.Repeat(strings.Repeat("/", 6000)+"\n", 200) + "/z\n"), hits: only("/z")},
		"blocks of contents": {content: true,
			stdout: ran("/a\n3: \t hello \t\n10:a:b:2:\n=\n/b\n=\n/c\nBinary file /c matches\n/etc\n=\n/d\n1:x\x01y\x1bz\n=\n"),
			hits: []app.FileHit{hit("/a", 3, "hello"), hit("/a", 10, "a:b:2:"), hit("/b", 0, ""), hit("/c", 0, ""),
				hit("/d", 1, "x y z")}},
		"an error after a block": {content: true, stdout: runs + "/a\n1:x\n=\ngrep: /e: Permission denied\n=1\n",
			hits: []app.FileHit{hit("/a", 1, "x")}, partial: true},
		"a block cut off": {content: true, stdout: runs + "/a\n1:x\n", hits: []app.FileHit{hit("/a", 1, "x")}, partial: true},
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, answers(c.stdout, c.stderr, c.status))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			q := byName("~", "x")
			if c.content {
				q = containing("x")
			}
			got := must(f.svc.FindFiles(id, q))(t)
			if c.hits == nil {
				c.hits = []app.FileHit{}
			}
			if got.Hits == nil || !slices.Equal(got.Hits, c.hits) || got.Partial != c.partial ||
				got.TimedOut != c.timedOut || got.Truncated {
				t.Errorf("got %.400q partial=%v truncated=%v timedOut=%v", fmt.Sprint(got.Hits), got.Partial, got.Truncated, got.TimedOut)
			}
		})
	}
	t.Run("a line that is not UTF-8", func(t *testing.T) {
		t.Parallel()
		srv := newFindServer(t, answers(ran("/a\n1:caf\xe9 x\n=\n"), "", 0))
		f := newFixture(t)
		id, _ := srv.sessionOn(f, "a")
		got := must(f.svc.FindFiles(id, containing("x")))(t)
		if len(got.Hits) != 1 || !utf8.ValidString(got.Hits[0].Text) || !strings.HasPrefix(got.Hits[0].Text, "caf") {
			t.Errorf("got %q", fmt.Sprint(got.Hits))
		}
	})
}

// Red if a script that did not get to the search passes for a result, or its
// status is turned into another error.
func TestFindDidNotRun(t *testing.T) {
	t.Parallel()
	regex := with(func(q *app.FileQuery) { q.Content, q.Regex = "x", true })
	for label, c := range map[string]struct {
		q              app.FileQuery
		stdout, stderr string
		status         int
		code           app.Code
		message        string
	}{
		"cmd.exe":                     {stdout: "Welcome\n", stderr: "'sh' is not recognized\r\n", status: 1, code: app.CodeIO, message: "'sh' is not recognized"},
		"empty lines of a start file": {stdout: "\n\n/etc/motd\n\n", stderr: "ls: no\n", status: 3, code: app.CodeIO, message: "ls: no"},
		"status 0":                    {status: 0, code: app.CodeIO, message: "find failed with status 0"},
		"status 2":                    {stderr: "first\nfind: last\n", status: 2, code: app.CodeIO, message: "find: last"},
		"bad start folder":            {stderr: "warning\nls: cannot access '/no/.': No such file or directory\n\n", status: 3, code: app.CodeIO, message: "ls: cannot access '/no/.': No such file or directory"},
		"find cannot":                 {stderr: "find: unknown predicate\n", status: 4, code: app.CodeUnsupported, message: "the find of this machine cannot do this search: find: unknown predicate"},
		"bad expression":              {q: regex, stderr: "grep: Unmatched (\n", status: 5, code: app.CodeInvalid, message: "content: grep: Unmatched ("},
		"grep cannot":                 {q: containing("x"), stderr: "grep: invalid option\n", status: 5, code: app.CodeUnsupported, message: "the grep of this machine cannot do this search: grep: invalid option"},
		"no locale":                   {status: 6, code: app.CodeUnsupported, message: noLocale},
		"no sh":                       {status: 127, code: app.CodeUnsupported, message: "the server has no sh or no find: file search needs a POSIX system"},
		"last of much noise":          {stderr: strings.Repeat("noise\n", 2000) + "find: last\n", status: 2, code: app.CodeIO, message: "find: last"},
		"noise without end":           {stderr: strings.Repeat("e", 1<<20), status: 2, code: app.CodeIO, message: "eeee…"},
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, answers(c.stdout, c.stderr, c.status))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			if c.q.Dir == "" {
				c.q = byName("~", "x")
			}
			wantFail(t, f, id, c.q, c.code, c.message)
			_, err := f.svc.FindFiles(id, c.q)
			if err != nil && len(err.Error()) > 4096+128 {
				t.Errorf("an error of %d bytes", len(err.Error()))
			}
		})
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

// endless writes first and then line until the channel is gone.
func endless(first, line string) execFunc {
	return func(_ context.Context, ch ssh.Channel, _ string) int {
		io.WriteString(ch, first)
		for {
			if _, err := io.WriteString(ch, line); err != nil {
				return 1
			}
		}
	}
}

// Red if more than the limit of rows is returned, the order changes, lines that
// arrive in pieces are cut, or a command that never stops printing is not ended.
func TestFindResultLimit(t *testing.T) {
	t.Parallel()
	lines := func(n int) string { return strings.Join(numbered(n), "\n") + "\n" }
	found := func(n int) string { return "/a\n" + strings.Repeat("7:x\n", n) + "=\n" }
	name, content := byName("~", "x"), containing("x")
	for label, c := range map[string]struct {
		q         app.FileQuery
		run       execFunc
		paths     []string
		truncated bool
	}{
		"exactly the limit":           {name, answers(ran(lines(1000)), "", 0), numbered(1000), false},
		"one more":                    {name, answers(ran(lines(1001)), "", 0), numbered(1001)[:1000], true},
		"exactly the limit, of lines": {content, answers(ran(found(1000)), "", 0), slices.Repeat([]string{"/a"}, 1000), false},
		"one line more":               {content, answers(ran(found(1001)), "", 0), slices.Repeat([]string{"/a"}, 1000), true},
		"files without a line": {content, answers(ran(strings.Repeat("/a\n=\n", 1001)), "", 0),
			slices.Repeat([]string{"/a"}, 1000), true},
		"in pieces": {name, func(_ context.Context, ch ssh.Channel, _ string) int {
			for _, piece := range []string{"\n=sshde", "ck-find=", "\n/on", "e/file\n/t", "wo", "\n=", "0\n"} {
				io.WriteString(ch, piece)
			}
			return 0
		}, []string{"/one/file", "/two"}, false},
		"endless":          {name, endless(runs, "/a\n"), slices.Repeat([]string{"/a"}, 1000), true},
		"endless contents": {content, endless(runs+"/a\n", "1:x\n"), slices.Repeat([]string{"/a"}, 1000), true},
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, c.run)
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			var got app.FileSearchResult
			var err error
			within(t, waitFor, "FindFiles", func() { got, err = f.svc.FindFiles(id, c.q) })
			check(t, err)
			if !slices.Equal(paths(got), c.paths) || got.Truncated != c.truncated || got.Partial || got.TimedOut {
				t.Errorf("%d rows, truncated=%v partial=%v timedOut=%v", len(got.Hits), got.Truncated, got.Partial, got.TimedOut)
			}
		})
	}
}

// Red if a search logs in again, asks the user, or writes into, resizes or
// closes the shell of the tab.
func TestFindLeavesTheSessionAlone(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, answers(ran("/x\nfind: denied\n"), "", 1))
	f := newFixture(t)
	id, att := srv.sessionOn(f, "a")
	before, events := f.info(id), f.ev.count()
	for _, q := range []app.FileQuery{byName("~", "x"), containing("x"), byName("~", "x")} {
		must(f.svc.FindFiles(id, q))(t)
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

func (f *fixture) goFind(id uint64, q app.FileQuery) <-chan outcome {
	done := make(chan outcome, 1)
	go func() {
		res, err := f.svc.FindFiles(id, q)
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
		for kind, q := range bothKinds {
			t.Run(name+", "+kind, func(t *testing.T) {
				t.Parallel()
				started := make(chan struct{}, 4)
				srv := newFindServer(t, held(started))
				f := newFixture(t)
				id, _ := srv.sessionOn(f, "a")
				other, _ := srv.sessionOn(f, "b")

				done := f.goFind(id, q)
				running(t, started, done)
				_, err := f.svc.FindFiles(id, byName("~", "x"))
				wantCode(t, err, app.CodeBusy)
				must(f.svc.FindFiles(other, byName("~", "x")))(t) // one per session, not one in all

				within(t, waitFor, name, func() { check(t, stop(f, id)) })
				wantCode(t, ended(t, done).err, app.CodeCanceled)
				srv.waitStopped(t, 2, name == "cancel") // closing the connection races the signal
				if name != "cancel" {
					return
				}
				check(t, f.svc.CancelFindFiles(id))
				got := must(f.svc.FindFiles(id, byName("~", "x")))(t)
				if !slices.Equal(paths(got), []string{"/found/first"}) {
					t.Errorf("after a cancel: %+v", got)
				}
			})
		}
	}
}

// Red if a search outlives FindTimeout or loses what it had found.
func TestFindTimesOut(t *testing.T) {
	t.Parallel()
	for kind, q := range bothKinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, held(make(chan struct{}, 1)))
			f := newFixture(t)
			app.SetFindTimeout(f.svc, time.Second)
			id, _ := srv.sessionOn(f, "a")
			o := ended(t, f.goFind(id, q))
			check(t, o.err)
			if !o.res.TimedOut || o.res.Truncated || !slices.Equal(paths(o.res), []string{"/found/first"}) {
				t.Errorf("got %+v", o.res)
			}
			srv.waitStopped(t, 1, true)
		})
	}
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
			done := f.goFind(id, byName("~", "hang"))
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
		srv := newFindServer(t, answers(ran("/x\n"), "", 0))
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
		got := must(f.svc.FindFiles(id, byName("~", "x")))(t)
		if !slices.Equal(paths(got), []string{"/x"}) || got.Partial {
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
		within(t, waitFor, "FindFiles", func() { _, err = f.svc.FindFiles(id, byName("~", "x")) })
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
		done := f.goFind(id, byName("~", "x"))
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
		got, err := f.svc.FindFiles(id, byName(dir, "notes"))
		if app.CodeOf(err) != app.CodeIO || !strings.Contains(err.Error(), named) {
			t.Errorf("FindFiles(%q) = %+v, %v; want E_IO naming %s", dir, got, err, named)
		}
	}
}

// talkative is a login shell whose start files print on both streams.
func talkative(run execFunc) execFunc {
	return func(ctx context.Context, ch ssh.Channel, command string) int {
		io.WriteString(ch, "\n\nWelcome to the server\n\n/etc/motd\nno line end")
		io.WriteString(ch.Stderr(), "bash: warning: setlocale: cannot change locale\n")
		return run(ctx, ch, command)
	}
}

// Red if a bad start folder passes for "nothing found" on a server, or what
// its login shell prints is taken for a result or for trouble.
func TestFindStartFolderOverSSH(t *testing.T) {
	t.Parallel()
	bin := toolbox(t, "", true)
	root := hostileTree(t)
	srv := newFindServer(t, talkative(realShell(bin, root, root)))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	badStartFolders(t, f, id, root)
	got := must(f.svc.FindFiles(id, byName("~", "notes.txt")))(t)
	if !slices.Equal(paths(got), []string{root + "/notes.txt"}) || got.Partial {
		t.Errorf("with a talkative shell: %+v", got)
	}
	wantRows(t, f, id, root, with(func(q *app.FileQuery) { q.Name, q.Content = "values", "--help" }), "values:12:--help")
	if os.Getuid() != 0 {
		closed := filepath.Join(root, "closed")
		check(t, os.Mkdir(closed, 0))
		t.Cleanup(func() { os.Chmod(closed, 0o700) })
		got = must(f.svc.FindFiles(id, byName("~", "no-such-name")))(t)
		if got.Hits == nil || len(got.Hits) != 0 || !got.Partial {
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

// linkedSearches: a link named as the start is followed, one met below only on
// request. The start itself is no result.
func linkedSearches(t *testing.T, f *fixture, id uint64, home string) {
	t.Helper()
	for _, dir := range []string{"~", home} {
		wantRows(t, f, id, home, byName(dir, "want*"), "want-link", "want.txt")
	}
	wantRows(t, f, id, home, byName("~/want-link", "want*"), "want-link/want-below")
	all := byName("~", "want*")
	all.FollowLinks = true
	wantRows(t, f, id, home, all, "want-link", "want.txt", "want-link/want-below")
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
			bin := toolbox(t, "", false)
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

// stays stands in for find: it answers the trial run, leaves its process id and
// does not end.
const stays = `[ "$2" = /dev/null ] && exit 0; echo /found/first; echo $$ >"${0%/*}/new"; ` +
	`/bin/mv "${0%/*}/new" "${0%/*}/pid"; exec /usr/bin/tail -f /dev/null >/dev/null 2>&1`

// Red if a cancel leaves find running on a server whose login shell stays the
// parent of the script and which signals the process group, as sshd does.
func TestFindEndsUnderAStayingLoginShell(t *testing.T) {
	t.Parallel()
	for kind, q := range bothKinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			bin := toolbox(t, "", true)
			check(t, os.Remove(bin+"/find"))
			script(t, filepath.Join(bin, "find"), stays)
			run := realShell(bin, bin, bin)
			srv := newFindServer(t, func(ctx context.Context, ch ssh.Channel, command string) int {
				return run(ctx, ch, command+"\nexit $?") // something left to do: the shell stays
			})
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			done := f.goFind(id, q)
			pid := startedPid(t, filepath.Join(bin, "pid"))
			check(t, f.svc.CancelFindFiles(id))
			wantCode(t, ended(t, done).err, app.CodeCanceled)
			eventually(t, fmt.Sprintf("find (process %d) to end", pid), func() bool { return syscall.Kill(pid, 0) != nil })
		})
	}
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

// Red if the local search finds something else than the same search on a
// server, or runs anything of the user.
func TestFindLocal(t *testing.T) {
	if !folds(t, toolbox(t, "", false)) {
		t.Skip("no C.UTF-8 locale on this machine")
	}
	t.Setenv("LC_ALL", "C")
	tree := searchTree(t)
	f, id := local(t, tree)
	treeSearches(t, f, id, tree, true)

	root := hostileTree(t)
	f, id = local(t, root)
	hostileSearches(t, f, id, root)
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
		got := must(f.svc.FindFiles(id, byName("~", "notes.txt")))(t)
		if !got.Partial || !slices.Equal(paths(got), []string{filepath.Join(root, "notes.txt")}) {
			t.Errorf("with a folder that cannot be read: %+v", got)
		}
	}
}

// fakeTools is a PATH of this process with the tools of the machine and the
// given script as find; ${0%/*} in it is that folder.
func fakeTools(t *testing.T, find string) (bin string) {
	t.Helper()
	bin = toolbox(t, "", false)
	check(t, os.Remove(bin+"/find"))
	script(t, bin+"/find", find)
	t.Setenv("PATH", bin)
	return bin
}

// Red if the local search hands find other values than the query holds, reads
// its output in another way than over SSH, or does not say what is missing.
func TestFindLocalRunsTheScript(t *testing.T) {
	home := t.TempDir()
	f, id := local(t, home)
	bin := fakeTools(t, "")
	run := func(body string, q app.FileQuery) (app.FileSearchResult, error) {
		// the trial run on /dev/null passes
		script(t, bin+"/find", `[ "$2" = /dev/null ] && exit 0`+"\n"+body)
		var res app.FileSearchResult
		var err error
		within(t, waitFor, "FindFiles", func() { res, err = f.svc.FindFiles(id, q) })
		return res, err
	}
	odd := filepath.Join(t.TempDir(), "$(x)")
	check(t, os.Mkdir(odd, 0o700))
	check(t, os.Mkdir(filepath.Join(home, "su b"), 0o700))
	for _, c := range []struct{ dir, name, start, pattern string }{
		{"~", "a b;$(x)", home, "*a b;$(x)*"},
		{"~/su b", "-delete", home + "/su b", "*-delete*"},
		{odd, "*.go", odd, "*.go"},
	} {
		_, err := run(`printf '%s\n' "$@" >"${0%/*}/argv"`, byName(c.dir, c.name))
		check(t, err)
		got := string(read(t, bin+"/argv"))
		if !strings.HasPrefix(got, "-H\n"+c.start+"\n-mindepth\n1\n") ||
			!strings.HasSuffix(got, "\n(\n-name\n"+c.pattern+"\n)\n-print\n") {
			t.Errorf("find %q, want the folder %q and the name %q", got, c.start, c.pattern)
		}
	}

	// find is not asked about a folder that is not there
	check(t, os.Remove(bin+"/argv"))
	_, err := run(`echo >"${0%/*}/argv"`, byName(odd+"/no", "x"))
	wantCode(t, err, app.CodeIO)
	if _, err := os.Stat(bin + "/argv"); err == nil {
		t.Error("find ran for a missing folder")
	}
	write(t, bin+"/out", "/a\n/"+strings.Repeat("l", app.MaxFindPath)+"\n/z\n")
	for label, c := range map[string]struct {
		body    string
		rows    int
		partial bool
	}{
		"an error":          {"echo 'find: denied' >&2; exit 1", 0, true},
		"a status alone":    {"echo /a; exit 2", 1, false},
		"another line":      {"echo noise; echo /a", 1, true},
		"exactly the limit": {"exec /usr/bin/seq -f /f/%g 1000", 1000, false},
		"a long line":       {`exec /bin/cat "${0%/*}/out"`, 2, true},
	} {
		got, err := run(c.body, byName("~", "x"))
		check(t, err)
		if len(got.Hits) != c.rows || got.Truncated || label != "a long line" && got.Partial != c.partial {
			t.Errorf("%s: %d rows, partial=%v truncated=%v", label, len(got.Hits), got.Partial, got.Truncated)
		}
	}
	got, err := run("exec /usr/bin/yes /f", byName("~", "x"))
	check(t, err)
	if !got.Truncated || got.Partial || len(got.Hits) != 1000 {
		t.Errorf("endless: %d rows, truncated=%v partial=%v", len(got.Hits), got.Truncated, got.Partial)
	}

	script(t, bin+"/find", "echo 'find: unrecognized: -mindepth' >&2; exit 1")
	wantFail(t, f, id, byName("~", "x"), app.CodeUnsupported,
		"the find of this machine cannot do this search: find: unrecognized: -mindepth")
	for _, gone := range []string{"find", "sh"} {
		check(t, os.Remove(bin+"/"+gone))
		_, err = f.svc.FindFiles(id, byName("~", "x"))
		wantCode(t, err, app.CodeUnsupported)
	}
}

// Red if cancel, closing the tab, the end of the app or FindTimeout leaves the
// local find, a grandchild of the app, alive.
func TestFindLocalStops(t *testing.T) {
	for kind, q := range bothKinds {
		for _, name := range []string{"cancel", "close", "shutdown", "timeout"} {
			t.Run(name+", "+kind, func(t *testing.T) {
				f, id := local(t, t.TempDir())
				if name == "timeout" {
					app.SetFindTimeout(f.svc, time.Second)
				}
				bin := fakeTools(t, stays)
				done := f.goFind(id, q)
				pid := startedPid(t, filepath.Join(bin, "pid"))
				switch name {
				case "cancel":
					_, err := f.svc.FindFiles(id, q)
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
				} else if o.err != nil || !o.res.TimedOut || !slices.Equal(paths(o.res), []string{"/found/first"}) {
					t.Errorf("got %+v, %v", o.res, o.err)
				}
				eventually(t, fmt.Sprintf("process %d to end", pid), func() bool { return syscall.Kill(pid, 0) != nil })
			})
		}
	}
}

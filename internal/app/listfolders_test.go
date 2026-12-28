//go:build unix

package app_test

// The list of the folders inside one folder, which the folder chooser shows.
// The script is run by a real shell and find over a temporary tree.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

const (
	listFailed = "the folder could not be listed"
	listSlow   = "listing the folder took more than 10 seconds"
)

// listed is what the script prints: the sign that it runs, the folder, the
// names in it and the empty line at the end.
func listed(dir string, names ...string) string {
	return runs + strings.Join(append([]string{dir}, names...), "\n") + "\n\n"
}

// folderTools is the PATH of the script: that of a search and `test`.
func folderTools(t *testing.T, shell string, timeout bool) string {
	t.Helper()
	bin := toolbox(t, shell, timeout)
	test := "test"
	if shell == "busybox" {
		test = shell
	}
	check(t, os.Symlink(installed(t)(test), filepath.Join(bin, "test")))
	return bin
}

func listFolders(t *testing.T, f *fixture, id uint64, dir string) (got app.FolderList, err error) {
	t.Helper()
	within(t, waitFor, "ListFolders", func() { got, err = f.svc.ListFolders(id, dir) })
	return got, err
}

// wantFolders lists dir and compares the whole answer.
func wantFolders(t *testing.T, f *fixture, id uint64, dir, full string, folders ...string) {
	t.Helper()
	got, err := listFolders(t, f, id, dir)
	if err != nil {
		t.Errorf("ListFolders(%q): %v", dir, err)
		return
	}
	parent := path.Dir(full)
	if full == "/" {
		parent = ""
	}
	want := slices.Sorted(slices.Values(folders))
	if got.Dir != full || got.Parent != parent || got.Folders == nil || !slices.Equal(got.Folders, want) || got.Truncated {
		t.Errorf("ListFolders(%q) = %q in %q, parent %q, truncated=%v\nwant %q in %q, parent %q",
			dir, got.Folders, got.Dir, got.Parent, got.Truncated, want, full, parent)
	}
}

func wantListFail(t *testing.T, f *fixture, id uint64, dir string, code app.Code, message string) {
	t.Helper()
	got, err := listFolders(t, f, id, dir)
	if want := "[" + string(code) + "] " + message; err == nil || err.Error() != want {
		t.Errorf("ListFolders(%q) = %+v, %v; want %s", dir, got, err, want)
	}
}

// Names that are shown, and can be listed in turn: a shell, find or the page
// could take each of them for something else.
var goodFolders = []string{
	"plain", "a b", ".hid", ".x ..", `q"uote`, "x'y", "$(touch " + planted + ")", "; touch " + planted,
	"-n", "-rf", "=", "=0", "=124", "Тека", "*", "?", `back\s`, "<b>", "trail", "empty",
}

// Names that could not be handed back as they are: each would fail or, worse,
// lead into another folder.
var badFolders = []string{
	"trail ", "wide\u00a0", "\317\360", "\317\nfake", "nl\nfake", "tab\tx", "cr\rx", "\nlead", "..\nx",
}

func folderTree(t *testing.T) (root string) {
	t.Helper()
	root, outside := t.TempDir(), t.TempDir()
	for _, name := range append(slices.Clone(goodFolders), badFolders...) {
		check(t, os.Mkdir(filepath.Join(root, name), 0o700))
	}
	check(t, os.Mkdir(filepath.Join(outside, "inner"), 0o700))
	write(t, root+"/notes.txt", "")
	for link, target := range map[string]string{
		"linked": outside, "up": "..", "filelink": "notes.txt", "dangling": "nowhere", "loop": "loop",
	} {
		check(t, os.Symlink(target, filepath.Join(root, link)))
	}
	return root
}

// folderLists is what has to hold on a server and on this computer alike.
func folderLists(t *testing.T, f *fixture, id uint64, root string) {
	t.Helper()
	all := append(slices.Clone(goodFolders), "linked", "up")
	for _, dir := range []string{root, root + "/", "~", "  " + root + " "} {
		wantFolders(t, f, id, dir, root, all...)
	}
	// every name leads into the folder it names
	for _, name := range all {
		got, err := listFolders(t, f, id, root+"/"+name)
		if err != nil || got.Dir != root+"/"+name || got.Parent != root {
			t.Errorf("entering %q: %+v, %v", name, got, err)
		}
	}
	wantFolders(t, f, id, root+"/linked", root+"/linked", "inner") // the path as it was given
	wantFolders(t, f, id, "~/empty", root+"/empty")
	if got, _ := listFolders(t, f, id, root+"/empty"); got.Folders != nil {
		if raw, _ := json.Marshal(got); !strings.Contains(string(raw), `"folders":[]`) {
			t.Errorf("no folders is %s", raw)
		}
	}
	got, err := listFolders(t, f, id, "/")
	if err != nil || got.Dir != "/" || got.Parent != "" || len(got.Folders) == 0 {
		t.Errorf("the root: %+v, %v", got, err)
	}

	notPlanted(t, root) // before the folders that it could not walk into

	// no folder that is missing, a file or closed passes for an empty one
	bad := []string{root + "/no-such-folder", root + "/notes.txt"}
	if os.Getuid() != 0 {
		for name, mode := range map[string]os.FileMode{"shut": 0, "unreadable": 0o100} {
			dir := filepath.Join(root, name)
			check(t, os.Mkdir(dir, 0o700))
			check(t, os.Chmod(dir, mode))
			defer func() { os.Chmod(dir, 0o700); os.Remove(dir) }()
			bad = append(bad, dir)
		}
	}
	for _, dir := range bad {
		got, err := listFolders(t, f, id, dir)
		if app.CodeOf(err) != app.CodeIO || !strings.Contains(err.Error(), filepath.Base(dir)) {
			t.Errorf("ListFolders(%q) = %+v, %v; want E_IO naming it", dir, got, err)
		}
	}
}

// Red if the limits differ from the specified ones.
func TestListFoldersLimits(t *testing.T) {
	t.Parallel()
	if app.MaxFolders != 1000 || app.ListTimeout != 10*time.Second {
		t.Errorf("MaxFolders %d, ListTimeout %v", app.MaxFolders, app.ListTimeout)
	}
}

// Red if a folder is missing, a file is listed, a name changes or leads
// elsewhere, or a value or a name runs as a command. With and without
// `timeout`, under the chatter and the CDPATH of start files.
func TestListFoldersOverSSH(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		shell   string
		timeout bool
	}{{"", true}, {"dash", false}, {"busybox", true}} {
		t.Run(fmt.Sprintf("shell %s, timeout %v", c.shell, c.timeout), func(t *testing.T) {
			t.Parallel()
			bin := folderTools(t, c.shell, c.timeout)
			root := folderTree(t)
			run := realShell(bin, root, root)
			srv := newFindServer(t, talkative(func(ctx context.Context, ch ssh.Channel, command string) int {
				return run(ctx, ch, "CDPATH=/:..; export CDPATH; "+command)
			}))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			folderLists(t, f, id, root)
		})
	}
}

// Red if the local list differs from that of a server.
func TestListFoldersLocal(t *testing.T) {
	root := folderTree(t)
	f, id := local(t, root)
	folderLists(t, f, id, root)
	cwd, err := os.Getwd()
	check(t, err)
	if _, err := os.Stat(filepath.Join(cwd, planted)); err == nil {
		t.Errorf("a command ran in %s", cwd)
	}
}

// Red if anything of the folder is part of the command, or a refused folder
// reaches the server.
func TestListFoldersSendsTheFolder(t *testing.T) {
	t.Parallel()
	var sent []string
	srv := newFindServer(t, func(_ context.Context, ch ssh.Channel, _ string) int {
		in, _ := io.ReadAll(ch)
		sent = append(sent, string(in)) // one listing at a time
		io.WriteString(ch, listed("/d"))
		return 0
	})
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	for _, dir := range []string{"", " ", "relative", "~user", "-delete", "$HOME", "/a\nb", "/a\x00b",
		"/" + strings.Repeat("d", app.MaxFindPath)} {
		got, err := listFolders(t, f, id, dir)
		if app.CodeOf(err) != app.CodeInvalid || !strings.HasPrefix(err.Error(), "[E_INVALID] dir: ") {
			t.Errorf("ListFolders(%.40q) = %+v, %v; want E_INVALID dir", dir, got, err)
		}
	}
	if n := len(srv.commands()); n != 0 {
		t.Fatalf("%d commands for refused folders", n)
	}
	var want []string
	for _, v := range hostileValues {
		_, err := listFolders(t, f, id, "~/"+v)
		check(t, err)
		want = append(want, "~/"+v+"\n")
	}
	if !slices.Equal(sent, want) {
		t.Errorf("standard input = %q, want %q", sent, want)
	}
	fixedCommand(t, srv.commands(), planted, "-delete", "--help")
}

// Red if what a server prints is misread: a list that was cut passes for a
// whole one, or a name that cannot be used as it is gets through.
func TestListFoldersReadsTheOutput(t *testing.T) {
	t.Parallel()
	ok := func(dir string, folders ...string) *app.FolderList {
		return &app.FolderList{Dir: dir, Folders: append([]string{}, folders...)}
	}
	long := strings.Repeat("l", app.MaxFindPath+1)
	for label, c := range map[string]struct {
		stdout, stderr string
		status         int
		want           *app.FolderList
		message        string
	}{
		"start files":  {stdout: "Welcome\n\n/etc\n=sshdeck-find= \nno line end" + listed("/d", "a") + "after\n", want: ok("/d", "a")},
		"sorted, once": {stdout: listed("/d", "b", "a", "B", "b"), want: ok("/d", "B", "a", "b")},
		"the root":     {stdout: listed("/", "etc"), want: ok("/", "etc")},
		"odd names": {stdout: listed("/d", "\317\360", "a\rb", "a\x1b[2J", "trail ", "wide\u2003", ".", "..", "x/y", "/etc", long, "z"),
			want: ok("/d", "z")},
		"cut in the list":    {stdout: runs + "/d\na\n", message: listFailed},
		"cut in the folder":  {stdout: runs + "/d", message: listFailed},
		"cut after the sign": {stdout: runs, message: listFailed},
		"status 4":           {stdout: runs + "/d\na\n", status: 4, message: listFailed},
		"server's limit":     {stdout: runs + "/d\na\n", status: 124, message: listSlow},
		"folder not UTF-8":   {stdout: listed("/d/\317", "a"), message: listFailed},
		"folder with a tab":  {stdout: listed("/d/a\tb", "a"), message: listFailed},
		"folder with space":  {stdout: listed("/d/a ", "a"), message: listFailed},
		"folder not a path":  {stdout: listed("d", "a"), message: listFailed},
		"cannot enter":       {stderr: "warning\nsh: cd: can't cd to /no\n", status: 3, message: "sh: cd: can't cd to /no"},
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, answers(c.stdout, c.stderr, c.status))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			if c.want == nil {
				wantListFail(t, f, id, "~", app.CodeIO, c.message)
				return
			}
			wantFolders(t, f, id, "~", c.want.Dir, c.want.Folders...)
		})
	}
}

// Red if more than the limit of names is returned or a list that never ends is
// not ended.
func TestListFoldersLimit(t *testing.T) {
	t.Parallel()
	names := make([]string, app.MaxFolders+1)
	for i := range names {
		names[i] = strconv.Itoa(len(names) - i)
	}
	for label, c := range map[string]struct {
		run       execFunc
		want      []string
		truncated bool
	}{
		"exactly the limit": {answers(listed("/d", names[1:]...), "", 0), names[1:], false},
		"one more":          {answers(listed("/d", names...), "", 0), names[:app.MaxFolders], true},
		"endless": {func(_ context.Context, ch ssh.Channel, _ string) int {
			io.WriteString(ch, runs+"/d\n")
			for i := 0; ; i++ {
				if _, err := io.WriteString(ch, strconv.Itoa(i)+"\n"); err != nil {
					return 1
				}
			}
		}, nil, true},
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, c.run)
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			got, err := listFolders(t, f, id, "~")
			check(t, err)
			if len(got.Folders) != app.MaxFolders || got.Truncated != c.truncated || !slices.IsSorted(got.Folders) ||
				c.want != nil && !slices.Equal(got.Folders, slices.Sorted(slices.Values(c.want))) {
				t.Errorf("%d names, truncated=%v", len(got.Folders), got.Truncated)
			}
		})
	}
}

// hanging lists a folder and, for a folder called hang, stays.
func hanging(started chan<- struct{}) execFunc {
	return func(ctx context.Context, ch ssh.Channel, _ string) int {
		in, _ := io.ReadAll(ch)
		if !strings.Contains(string(in), "hang") {
			io.WriteString(ch, listed("/d", "a"))
			return 0
		}
		io.WriteString(ch, runs+"/d\na\n")
		started <- struct{}{}
		<-ctx.Done()
		return 0
	}
}

type listing struct {
	res app.FolderList
	err error
}

func (f *fixture) goList(id uint64, dir string) <-chan listing {
	done := make(chan listing, 1)
	go func() {
		res, err := f.svc.ListFolders(id, dir)
		done <- listing{res, err}
	}()
	return done
}

func listEnded(t *testing.T, done <-chan listing, d time.Duration) listing {
	t.Helper()
	select {
	case o := <-done:
		return o
	case <-time.After(d):
		t.Fatal("ListFolders did not return")
		return listing{}
	}
}

func listRunning(t *testing.T, started <-chan struct{}, done <-chan listing) {
	t.Helper()
	select {
	case <-started:
	case o := <-done:
		t.Fatalf("the listing ended at once: %+v %v", o.res, o.err)
	case <-time.After(waitFor):
		t.Fatal("the listing did not start")
	}
}

// Red if a listing and a search run at once in a session, or cancel, closing
// the tab or the end of the app leaves a listing running.
func TestListFoldersStops(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(f *fixture, id uint64) error{
		"cancel":   func(f *fixture, id uint64) error { return f.svc.CancelFindFiles(id) },
		"close":    func(f *fixture, id uint64) error { return f.svc.CloseSession(id) },
		"shutdown": func(f *fixture, _ uint64) error { return f.svc.ServiceShutdown() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			started := make(chan struct{}, 4)
			srv := newFindServer(t, hanging(started))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			other, _ := srv.sessionOn(f, "b")

			done := f.goList(id, "/hang")
			listRunning(t, started, done)
			_, err := f.svc.ListFolders(id, "~")
			wantCode(t, err, app.CodeBusy)
			_, err = f.svc.FindFiles(id, byName("~", "x"))
			wantCode(t, err, app.CodeBusy)
			must(f.svc.ListFolders(other, "~"))(t)

			within(t, waitFor, name, func() { check(t, stop(f, id)) })
			wantCode(t, listEnded(t, done, waitFor).err, app.CodeCanceled)
			srv.waitStopped(t, 2, name == "cancel")
			if name == "cancel" {
				wantFolders(t, f, id, "~", "/d", "a")
			}
		})
	}
	t.Run("a search runs", func(t *testing.T) {
		t.Parallel()
		started := make(chan struct{}, 1)
		srv := newFindServer(t, held(started))
		f := newFixture(t)
		id, _ := srv.sessionOn(f, "a")
		done := f.goFind(id, byName("~", "hang"))
		running(t, started, done)
		_, err := f.svc.ListFolders(id, "~")
		wantCode(t, err, app.CodeBusy)
		check(t, f.svc.CancelFindFiles(id))
		ended(t, done)
	})
}

// Red if a listing outlives ListTimeout, or what it had read passes for the
// folder. Takes ListTimeout.
func TestListFoldersTimesOut(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 1)
	srv := newFindServer(t, hanging(started))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	start := time.Now()
	o := listEnded(t, f.goList(id, "/hang"), app.ListTimeout+waitFor)
	if d := time.Since(start); o.err == nil || o.err.Error() != "[E_IO] "+listSlow || d < app.ListTimeout {
		t.Errorf("after %v: %+v, %v", d, o.res, o.err)
	}
	srv.waitStopped(t, 1, true)
}

// Red if a folder that takes for ever to read stays with the server's processes
// when the signal of a cancel is not heard: where there is `timeout`, it ends
// the reading, also when it reports that with 143, as busybox does.
func TestListFoldersEndsOnTheServer(t *testing.T) {
	t.Parallel()
	real := installed(t)("timeout")
	for name, timeout := range map[string]string{
		"status 124": `[ "$1" = --foreground ] && shift; shift; exec ` + real + ` --foreground 1 "$@"`,
		"status 143": `[ "$1" = --foreground ] && exit 1; shift; ` + real + ` --foreground 1 "$@"; s=$?; [ $s = 124 ] && exit 143; exit $s`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bin := folderTools(t, "", false)
			script(t, bin+"/timeout", timeout)
			check(t, os.Remove(bin+"/find"))
			script(t, bin+"/find", `echo $$ >"${0%/*}/pid"; exec /bin/sleep 20`)
			root := t.TempDir()
			srv := newFindServer(t, realShell(bin, root, root))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			wantListFail(t, f, id, "~", app.CodeIO, listSlow)
			pid := startedPid(t, bin+"/pid")
			eventually(t, fmt.Sprintf("find (process %d) to end", pid), func() bool { return syscall.Kill(pid, 0) != nil })
		})
	}
}

// Red if each folder starts a timeout, whose kind on musl and busybox systems
// leaves a process behind for a second, or each link starts a program.
func TestListFoldersStartsFewTimeouts(t *testing.T) {
	t.Parallel()
	bin := folderTools(t, "", false)
	script(t, bin+"/timeout", `echo x >>"${0%/*}/timeouts"; exec `+installed(t)("timeout")+` "$@"`)
	check(t, os.Remove(bin+"/test"))
	script(t, bin+"/test", `echo x >>"${0%/*}/tests"; exec `+installed(t)("test")+` "$@"`)
	root := t.TempDir()
	const folders = 40
	for i := range folders {
		check(t, os.Mkdir(fmt.Sprintf("%s/%02d", root, i), 0o700))
		check(t, os.Symlink(fmt.Sprintf("%02d", i), fmt.Sprintf("%s/link%02d", root, i)))
	}
	srv := newFindServer(t, realShell(bin, root, root))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	got, err := listFolders(t, f, id, "~")
	check(t, err)
	if len(got.Folders) != 2*folders {
		t.Errorf("%d folders, want %d", len(got.Folders), 2*folders)
	}
	if n := strings.Count(string(read(t, bin+"/timeouts")), "x"); n > 5 {
		t.Errorf("timeout was started %d times", n)
	}
	if b, err := os.ReadFile(bin + "/tests"); err == nil {
		t.Errorf("test was started %d times for %d links", strings.Count(string(b), "x"), folders)
	}
}

// Red if the first look into a folder, which hangs on a dead mount as the
// reading does, is not under the server's limit too.
func TestListFoldersFirstLookEndsOnTheServer(t *testing.T) {
	t.Parallel()
	bin := folderTools(t, "", false)
	script(t, bin+"/timeout", `[ "$1" = --foreground ] && shift; shift; exec `+installed(t)("timeout")+` --foreground 1 "$@"`)
	check(t, os.Remove(bin+"/ls"))
	script(t, bin+"/ls", `echo $$ >"${0%/*}/pid"; exec /bin/sleep 20`)
	root := t.TempDir()
	srv := newFindServer(t, realShell(bin, root, root))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	got, err := listFolders(t, f, id, "~")
	if app.CodeOf(err) != app.CodeIO {
		t.Errorf("got %+v, %v; want E_IO", got, err)
	}
	pid := startedPid(t, bin+"/pid")
	eventually(t, fmt.Sprintf("ls (process %d) to end", pid), func() bool { return syscall.Kill(pid, 0) != nil })
}

// Red if a find that did not get to its end passes for a whole list.
func TestListFoldersFindFails(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]string{"status 2": "exit 2", "killed": "kill -9 $$", "not there": "exit 127"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bin := folderTools(t, "", false)
			check(t, os.Remove(bin+"/find"))
			script(t, bin+"/find", "echo ./plain; "+end)
			root := t.TempDir()
			check(t, os.Mkdir(root+"/plain", 0o700))
			srv := newFindServer(t, realShell(bin, root, root))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			wantListFail(t, f, id, "~", app.CodeIO, listFailed)
		})
	}
}

// Red if a cancel or closing the tab leaves the local reading alive.
func TestListFoldersLocalStops(t *testing.T) {
	for _, name := range []string{"cancel", "close"} {
		t.Run(name, func(t *testing.T) {
			f, id := local(t, t.TempDir())
			bin := fakeTools(t, stays)
			done := f.goList(id, "~")
			pid := startedPid(t, filepath.Join(bin, "pid"))
			if name == "cancel" {
				check(t, f.svc.CancelFindFiles(id))
			} else {
				check(t, f.svc.CloseSession(id))
			}
			wantCode(t, listEnded(t, done, waitFor).err, app.CodeCanceled)
			eventually(t, fmt.Sprintf("process %d to end", pid), func() bool { return syscall.Kill(pid, 0) != nil })
		})
	}
}

// Red if a listing works without a connection, logs in again, touches the
// shell, or a refused channel or a lost connection pass for something else.
func TestListFoldersNeedsTheSession(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 1)
	srv := newFindServer(t, hanging(started))
	f := newFixture(t)
	id, att := srv.sessionOn(f, "a")
	_, err := f.svc.ListFolders(id+1000, "~")
	if err == nil {
		t.Error("a session that is not there")
	}
	before, events := f.info(id), f.ev.count()
	srv.locked(func() { srv.refuse = 1 })
	wantFolders(t, f, id, "~", "/d", "a")
	if after := f.info(id); after != before || f.ev.count() != events {
		t.Errorf("a listing changed the session: %+v, was %+v", after, before)
	}
	check(t, f.svc.Write(id, "hi\r"))
	f.waitOutput(id, att, "you said: hi")
	srv.locked(func() {
		if srv.logins != 1 || len(srv.conns) != 1 {
			t.Errorf("logins %d, connections %d", srv.logins, len(srv.conns))
		}
	})

	done := f.goList(id, "/hang")
	listRunning(t, started, done)
	srv.drop()
	wantCode(t, listEnded(t, done, waitFor).err, app.CodeNotConnected)
	eventually(t, "the session to notice", func() bool { return f.info(id).State != "connected" })
	_, err = f.svc.ListFolders(id, "~")
	wantCode(t, err, app.CodeNotConnected)
}

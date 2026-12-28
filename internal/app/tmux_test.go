//go:build unix

package app_test

// The history of tmux for the log of a session. The script is run by a real
// shell, with a real tmux or with stand-ins for tmux and ps.

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// historyOf returns the history without the line break it may end with.
func historyOf(t *testing.T, f *fixture, id uint64) string {
	t.Helper()
	got, err := f.svc.TmuxHistory(id)
	check(t, err)
	return strings.TrimSuffix(got, "\n")
}

func TestTmuxHistoryNeedsAConnectedSession(t *testing.T) {
	srv := newFindServer(t, answers(runs+"never\n", "", 0))
	f := newFixture(t)
	wantFailure := func(id uint64, code app.Code) {
		t.Helper()
		got, err := f.svc.TmuxHistory(id)
		wantCode(t, err, code)
		if got != "" {
			t.Errorf("history %q with an error", got)
		}
	}
	wantFailure(99, app.CodeNotFound)

	id, _ := srv.sessionOn(f, "a")
	must(f.svc.Disconnect(id))(t)
	eventually(t, "the session to close", func() bool { return f.info(id).State == "closed" })
	wantFailure(id, app.CodeNotConnected)

	tunnel := must(f.svc.Connect(f.info(id).ConfigID, true, false))(t)
	res := f.attach(tunnel.ID, 0)
	f.drive(tunnel.ID, res.Att, "connected", stdAnswer)
	wantFailure(tunnel.ID, app.CodeUnsupported)
	if got := srv.commands(); len(got) != 0 {
		t.Errorf("commands were run: %q", got)
	}
}

// Red if the command changes with the session, more than an empty line is sent
// to a server, or the output is not read as specified.
func TestTmuxHistoryReadsTheOutput(t *testing.T) {
	var out, stdin string
	var status int
	srv := newFindServer(t, func(_ context.Context, ch ssh.Channel, _ string) int {
		in, _ := io.ReadAll(ch)
		stdin = string(in)
		io.WriteString(ch, out)
		return status
	})
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")

	long := strings.Repeat("w", 10_000)
	for name, c := range map[string]struct {
		out, want string
		status    int
	}{
		"history":                 {out: "Welcome\n=sshdeck-find=x\n" + runs + "first\n\n  second\nlast\n", want: "first\n\n  second\nlast"},
		"spaces and empty lines":  {out: runs + "a   \n\nb  \n   \n\n\n", want: "a\n\nb"},
		"a long line stays whole": {out: runs + long + "\nend\n", want: long + "\nend"},
		"the sign in the pane":    {out: runs + "=sshdeck-find=\nafter\n", want: "=sshdeck-find=\nafter"},
		"nothing in the pane":     {out: runs},
		"no sign":                 {out: "Welcome\nmotd\n"},
		"nothing found":           {out: "Welcome\n", status: 4},
		"no sh":                   {status: 127},
	} {
		out, status = c.out, c.status
		if got := historyOf(t, f, id); got != c.want {
			t.Errorf("%s: %.80q, want %.80q", name, got, c.want)
		}
	}
	if stdin != "\n" {
		t.Errorf("standard input %q, want one empty line", stdin)
	}
	fixedCommand(t, srv.commands())

	out, status = runs+"ok \xff\xfe\nПривіт 🚀\n", 0
	if got := historyOf(t, f, id); !utf8.ValidString(got) || !strings.HasPrefix(got, "ok ") || !strings.HasSuffix(got, "\nПривіт 🚀") {
		t.Errorf("bytes that are not UTF-8: %q", got)
	}

	// more than 16 MiB: the end is kept, from the start of a line
	const limit, width = 16 << 20, 1000
	var b strings.Builder
	n := 0
	for ; b.Len() < limit+1<<20; n++ {
		fmt.Fprintf(&b, "%0*d\n", width-1, n)
	}
	out = runs + b.String()
	got := historyOf(t, f, id)
	first, _, _ := strings.Cut(got, "\n")
	if len(got) > limit || len(got) < limit-2*width || len(first) != width-1 ||
		!strings.HasSuffix(got, fmt.Sprintf("\n%0*d", width-1, n-1)) {
		t.Errorf("%d bytes, first line of %d", len(got), len(first))
	}
}

// Red if a refused channel or a lost connection is not an error of the usual
// code.
func TestTmuxHistoryFailures(t *testing.T) {
	srv := newFindServer(t, answers(runs+"x\n", "", 0))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	srv.locked(func() { srv.refuse = 2 }) // the retry is refused too
	_, err := f.svc.TmuxHistory(id)
	wantCode(t, err, app.CodeIO)
	if got := historyOf(t, f, id); got != "x" {
		t.Errorf("afterwards: %q", got)
	}
	srv.drop()
	eventually(t, "the session to close", func() bool { return f.info(id).State == "closed" })
	_, err = f.svc.TmuxHistory(id)
	wantCode(t, err, app.CodeNotConnected)
}

// Red if a server that does not answer holds the call for more than 10 s, or
// the call takes the place of a file search.
func TestTmuxHistoryTimesOut(t *testing.T) {
	started := make(chan struct{}, 1)
	srv := newFindServer(t, func(ctx context.Context, ch ssh.Channel, command string) int {
		io.ReadAll(ch)
		if !strings.Contains(command, "capture-pane") {
			io.WriteString(ch, ran("/found\n"))
			return 0
		}
		started <- struct{}{}
		<-ctx.Done()
		return 0
	})
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	begun := time.Now()
	done := make(chan string, 1)
	go func() {
		got, _ := f.svc.TmuxHistory(id)
		done <- got
	}()
	select {
	case <-started:
	case <-time.After(waitFor):
		t.Fatal("the script did not reach the server")
	}
	if _, err := f.svc.FindFiles(id, byName("/", "found")); err != nil {
		t.Errorf("a search meanwhile: %v", err)
	}
	select {
	case got := <-done:
		if d := time.Since(begun); got != "" || d < 9*time.Second {
			t.Errorf("%q after %v, want nothing after 10 s", got, d)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("TmuxHistory did not return")
	}
}

// --- stand-ins for tmux and ps ---------------------------------------------

// tmuxDirs sets TMUX_TMPDIR to a short folder of the test (socket paths are
// limited) and returns it with the folder of the sockets.
func tmuxDirs(t *testing.T) (tmp, sockets string) {
	t.Helper()
	tmp, err := os.MkdirTemp("", "tx")
	check(t, err)
	t.Cleanup(func() { os.RemoveAll(tmp) })
	sockets = filepath.Join(tmp, "tmux-"+strconv.Itoa(os.Getuid()))
	check(t, os.Mkdir(sockets, 0o700))
	t.Setenv("TMUX_TMPDIR", tmp)
	for _, v := range []string{"TMUX", "TMUX_PANE"} {
		t.Setenv(v, "") // restores it at the end
		os.Unsetenv(v)
	}
	return tmp, sockets
}

// fakeTmux puts a tmux into a folder of its own. It answers for the socket
// named after -L from the files that serve writes, and logs its calls.
func fakeTmux(t *testing.T) (bin string) {
	t.Helper()
	bin = t.TempDir()
	script(t, bin+"/tmux", `d=${0%/*}; echo "$*" >>"$d/calls"; prev=; for a; do
case "$prev" in -L) s=$a ;; -t) p=$a ;; esac
case "$a" in list-clients|capture-pane) c=$a ;; esac; prev=$a; done
case "$c" in list-clients) cat "$d/$s.clients" ;; capture-pane) cat "$d/$s$p" ;; *) exit 1 ;; esac`)
	return bin
}

// serve makes a socket whose clients and panes the stand-in knows.
func serve(t *testing.T, bin, sockets, name, clients string, panes map[string]string) {
	t.Helper()
	l, err := net.Listen("unix", filepath.Join(sockets, name))
	check(t, err)
	t.Cleanup(func() { l.Close() })
	write(t, filepath.Join(bin, name+".clients"), clients)
	for pane, text := range panes {
		write(t, filepath.Join(bin, name+pane), text)
	}
}

// sleeper starts a shell whose first line of output is the id of a process
// that stays. Orphaned, the process is no descendant of this one.
func sleeper(t *testing.T, orphaned bool) int {
	t.Helper()
	body := "sleep 60 >/dev/null & echo $!; wait"
	if orphaned {
		body = "sleep 60 >/dev/null 2>&1 & echo $!"
	}
	cmd := exec.Command("sh", "-c", body)
	out, err := cmd.StdoutPipe()
	check(t, err)
	check(t, cmd.Start())
	line, err := bufio.NewReader(out).ReadString('\n')
	check(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	check(t, err)
	t.Cleanup(func() {
		if p, err := os.FindProcess(pid); err == nil {
			p.Kill()
		}
		cmd.Wait()
	})
	return pid
}

// Red if the pane of a client outside this connection is taken, a socket name
// is run as code, or tmux is used for more than reading.
func TestTmuxHistoryFindsTheClientOfTheConnection(t *testing.T) {
	ps, err := exec.LookPath("ps")
	if err != nil {
		t.Skip("ps is not installed")
	}
	mine, other := sleeper(t, false), sleeper(t, true)
	home := t.TempDir()
	for _, daemon := range []string{"sshd-session", "sshd", "/usr/sbin/sshd", "dropbear"} {
		t.Run(daemon, func(t *testing.T) {
			tmp, sockets := tmuxDirs(t)
			bin := fakeTmux(t)
			// this process is the one that serves the connection
			script(t, bin+"/ps", fmt.Sprintf(`%s "$@" | sed "s|^\( *%d  *[0-9][0-9]*  *\).*|\1%s|"`, ps, os.Getpid(), daemon))
			sh := realShell(toolbox(t, "", false), home, home)
			srv := newFindServer(t, func(ctx context.Context, ch ssh.Channel, command string) int {
				return sh(ctx, ch, fmt.Sprintf("PATH='%s':/usr/bin:/bin; TMUX_TMPDIR='%s'; export PATH TMUX_TMPDIR; %s", bin, tmp, command))
			})
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")

			write(t, filepath.Join(sockets, "plain-file"), "")
			serve(t, bin, sockets, "a", fmt.Sprintf("%d %%1\n", other), map[string]string{"%1": "of another tab\n"})
			if got := historyOf(t, f, id); got != "" {
				t.Errorf("only a client elsewhere: %q", got)
			}
			odd := "b $(touch " + planted + ");x"
			odd = strings.ReplaceAll(odd, "/", "_")
			serve(t, bin, sockets, odd, fmt.Sprintf("%d %%3\n%d %%7\n", other, mine),
				map[string]string{"%3": "of another tab\n", "%7": "of this tab\n$(touch " + planted + ")\n"})
			if got, want := historyOf(t, f, id), "of this tab\n$(touch "+planted+")"; got != want {
				t.Errorf("history %q, want %q", got, want)
			}
			notPlanted(t, home, sockets, bin)
			for _, call := range strings.Split(strings.TrimSpace(string(read(t, bin+"/calls"))), "\n") {
				args := strings.Fields(call)
				if !slices.Contains(args, "list-clients") && !slices.Contains(args, "capture-pane") {
					t.Errorf("tmux %s", call)
				}
			}

			// nothing found: tmux fails, or there is no ps
			script(t, bin+"/tmux", "exit 1")
			if got := historyOf(t, f, id); got != "" {
				t.Errorf("tmux fails: %q", got)
			}
			script(t, bin+"/ps", "exit 127")
			if got := historyOf(t, f, id); got != "" {
				t.Errorf("no ps: %q", got)
			}
		})
	}
}

// Red if a local tab takes a client that does not descend from its own shell.
func TestTmuxHistoryLocalFindsTheClientOfTheShell(t *testing.T) {
	_, sockets := tmuxDirs(t)
	bin := fakeTmux(t)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	home := t.TempDir()
	f, id := local(t, home)
	att := f.attach(id, 0).Att
	child, itself := filepath.Join(home, "child"), filepath.Join(home, "itself")
	check(t, f.svc.Write(id, fmt.Sprintf("sleep 60 & echo $! >%s; echo $$ >%s; echo re\"\"ady\r", child, itself)))
	f.waitOutput(id, att, "ready\r\n")
	pid := func(path string) string { return strings.TrimSpace(string(read(t, path))) }
	background, err := strconv.Atoi(pid(child))
	check(t, err)
	t.Cleanup(func() { syscall.Kill(background, syscall.SIGKILL) }) // it outlives the shell

	serve(t, bin, sockets, "a", fmt.Sprintf("%d %%1\n", sleeper(t, false)), map[string]string{"%1": "beside the shell\n"})
	if got := historyOf(t, f, id); got != "" {
		t.Errorf("a client that is not of the shell: %q", got)
	}
	serve(t, bin, sockets, "b", pid(child)+" %2\n", map[string]string{"%2": "below the shell\n"})
	if got := historyOf(t, f, id); got != "below the shell" {
		t.Errorf("a child of the shell: %q", got)
	}
	// the shell of the tab is tmux itself
	write(t, filepath.Join(bin, "b.clients"), pid(itself)+" %2\n")
	if got := historyOf(t, f, id); got != "below the shell" {
		t.Errorf("the shell itself: %q", got)
	}
}

// --- a real tmux -----------------------------------------------------------

// Red if the history of a tmux in a local tab is cut, holds another tab's
// lines, or reading it changes the pane.
func TestTmuxHistoryLocal(t *testing.T) {
	tmux := installed(t)("tmux")
	_, sockets := tmuxDirs(t)
	socket := filepath.Join(sockets, "default") // of this test's own server
	t.Cleanup(func() { exec.Command(tmux, "-S", socket, "kill-server").Run() })
	conf := filepath.Join(t.TempDir(), "tmux.conf")
	write(t, conf, "set -g status off\n")
	t.Setenv("LC_ALL", "C")
	f, one := local(t, t.TempDir())
	f.autoAck()
	two := must(f.svc.OpenLocal())(t).ID
	none := must(f.svc.OpenLocal())(t).ID

	long := strings.Repeat("abcdefghij", 30)
	history := map[uint64]string{}
	for id, name := range map[uint64]string{one: "one", two: "two"} {
		eventually(t, "the shell", func() bool { return f.info(id).State == "connected" })
		f.attach(id, 0)
		check(t, f.svc.Write(id, fmt.Sprintf("exec tmux -u -f %s new -s %s sh\r", conf, name)))
		eventually(t, "tmux in the tab "+name, func() bool { return historyOf(t, f, id) != "" })
		check(t, f.svc.Write(id, fmt.Sprintf("seq -f %s-%%g 1 1500; echo %s Привіт; echo %s\r", name, long, `E""ND`)))
		eventually(t, "the output of the tab "+name, func() bool {
			history[id] = historyOf(t, f, id)
			_, after, ended := strings.Cut(history[id], "\nEND\n")
			return ended && after != "" // the next prompt
		})
	}
	for id, name := range map[uint64]string{one: "one", two: "two"} {
		lines := strings.Split(history[id], "\n")
		first, last := slices.Index(lines, name+"-1"), slices.Index(lines, name+"-1500")
		if first < 0 || last != first+1499 {
			t.Errorf("tab %s: first line at %d, last at %d of %d", name, first, last, len(lines))
		}
		seen := map[string]int{}
		for _, l := range lines {
			seen[l]++
			if strings.HasSuffix(l, " ") {
				t.Errorf("tab %s: spaces at the end of %q", name, l)
			}
		}
		if seen[name+"-1"] != 1 || seen[name+"-1500"] != 1 || seen[long+" Привіт"] != 1 {
			t.Errorf("tab %s: the first, last or long line is not there once", name)
		}
		other := map[string]string{"one": "two-", "two": "one-"}[name]
		if strings.Contains(history[id], other) {
			t.Errorf("tab %s holds lines of the other tab", name)
		}
		if again := historyOf(t, f, id); again != history[id] {
			t.Errorf("tab %s: the pane changed by being read", name)
		}
	}
	if got := historyOf(t, f, none); got != "" {
		t.Errorf("a tab without tmux: %.100q", got)
	}
	check(t, exec.Command(tmux, "-S", socket, "detach-client", "-s", "one").Run())
	eventually(t, "nothing for a detached session", func() bool { return historyOf(t, f, one) == "" })
}

// Red if a suspended tmux counts as the one in front, or a folder of sockets
// that others may write to is trusted.
func TestTmuxHistoryLocalNotInFrontOrNotSafe(t *testing.T) {
	tmux := installed(t)("tmux")
	_, sockets := tmuxDirs(t)
	socket := filepath.Join(sockets, "default") // of this test's own server
	t.Cleanup(func() { exec.Command(tmux, "-S", socket, "kill-server").Run() })
	f, id := local(t, t.TempDir())
	f.autoAck()
	eventually(t, "the shell", func() bool { return f.info(id).State == "connected" })
	f.attach(id, 0)
	check(t, f.svc.Write(id, "tmux -u -f /dev/null new sh\r"))
	inFront := func() bool { return historyOf(t, f, id) != "" }
	eventually(t, "tmux in the tab", inFront)

	check(t, os.Chmod(sockets, 0o777))
	if inFront() {
		t.Error("a folder open to others is trusted")
	}
	check(t, os.Chmod(sockets, 0o700))
	if !inFront() {
		t.Error("nothing from the folder that is closed again")
	}

	tty := must(exec.Command(tmux, "-S", socket, "list-clients", "-F", "#{client_tty}").Output())(t)
	check(t, exec.Command(tmux, "-S", socket, "suspend-client", "-t", strings.TrimSpace(string(tty))).Run())
	if inFront() {
		t.Error("a suspended tmux counts as the one in front")
	}
	check(t, f.svc.Write(id, "fg\r"))
	eventually(t, "tmux in front again", inFront)
}

// Red if, with a full-screen program in the pane, the screen that was there
// before it is lost or a line comes twice, with or without lines in the history.
func TestTmuxHistoryLocalFullScreenInThePane(t *testing.T) {
	tmux := installed(t)("tmux")
	_, sockets := tmuxDirs(t)
	socket := filepath.Join(sockets, "default") // of this test's own server
	t.Cleanup(func() { exec.Command(tmux, "-S", socket, "kill-server").Run() })
	conf := filepath.Join(t.TempDir(), "tmux.conf")
	write(t, conf, "set -g status off\n")
	// the real tmux, which can be told to refuse the saved screen
	bin := t.TempDir()
	refuse := filepath.Join(bin, "refuse")
	script(t, bin+"/tmux", fmt.Sprintf(`if [ -f '%s' ]; then for a; do [ "$a" = -a ] && exit 1; done; fi
exec '%s' "$@"`, refuse, tmux))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LC_ALL", "C")
	f, id := local(t, t.TempDir())
	f.autoAck()
	f.attach(id, 0)
	send := func(line string) {
		t.Helper()
		check(t, f.svc.Write(id, line+"\r"))
	}
	send(fmt.Sprintf("exec tmux -u -f %s new -s full sh", conf))
	// input typed before the prompt would be echoed in front of it
	prompt := func() {
		t.Helper()
		eventually(t, "the prompt", func() bool {
			h := historyOf(t, f, id)
			return strings.HasSuffix(h, "$") || strings.HasSuffix(h, "#")
		})
	}
	prompt()

	// full prints name-1 to name-n and starts a program on the alternate
	// screen, and returns the lines of the history once the program shows.
	full := func(name string, n int) (lines []string) {
		t.Helper()
		send(fmt.Sprintf(`seq -f %s-%%g 1 %d; printf '\033[?1049h\033[Hfull-%%s\n' %s; read x; printf '\033[?1049l'`, name, n, name))
		eventually(t, "the program "+name, func() bool {
			lines = strings.Split(historyOf(t, f, id), "\n")
			return slices.Contains(lines, "full-"+name)
		})
		return lines
	}
	// once: the numbers first to last are there one time each, in order, and
	// before the screen of the program.
	once := func(lines []string, name string, first, last int) {
		t.Helper()
		var got, want []string
		for _, l := range lines[:slices.Index(lines, "full-"+name)] {
			if strings.HasPrefix(l, name+"-") {
				got = append(got, l)
			}
		}
		for i := first; i <= last; i++ {
			want = append(want, fmt.Sprintf("%s-%d", name, i))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %d lines %.200q, want %s-%d to %s-%d once each", name, len(got), got, name, first, name, last)
		}
	}

	lines := full("short", 5) // nothing has left the screen yet
	once(lines, "short", 1, 5)
	send("")
	prompt()

	lines = full("long", 200) // most of it has
	once(lines, "long", 1, 200)
	if i := slices.Index(lines, "full-long"); lines[i-1] != "" {
		t.Errorf("no empty line before the screen of the program: %q", lines[i-1])
	}

	// without the saved screen the rest is still there
	write(t, refuse, "")
	lines = strings.Split(historyOf(t, f, id), "\n")
	if !slices.Contains(lines, "long-1") || !slices.Contains(lines, "full-long") || slices.Contains(lines, "long-200") {
		t.Errorf("-a refused: %d lines, ending %q", len(lines), lines[max(0, len(lines)-30):])
	}
}

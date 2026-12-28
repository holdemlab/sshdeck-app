//go:build unix

package app_test

// Opening a found file in the editor of its machine. A real shell looks for the
// editor and runs stand-ins for it that write down how they were started.

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

const (
	noEditor    = "[E_UNSUPPORTED] no editor found: set EDITOR on that machine or the editor in the settings of sshdeck"
	notThere    = "[E_UNSUPPORTED] the editor of that machine is not installed there"
	unsafeWords = "[E_UNSUPPORTED] the editor command of that machine cannot be passed on safely"
)

// Red if a line is given in the form another editor takes, or a word that a
// login shell would read as more than text is passed on.
func TestEditorArgv(t *testing.T) {
	t.Parallel()
	const path = "/srv/a b.txt"
	for _, c := range []struct {
		editor string
		line   int
		want   []string
	}{
		// busybox vi takes "+7" for the name of a file; every vi takes -c
		{"vi", 7, []string{"vi", "-c", "7", path}},
		{"/usr/bin/view", 7, []string{"/usr/bin/view", "-c", "7", path}},
		{"vim", 7, []string{"vim", "+7", path}},
		{"nvim", 7, []string{"nvim", "+7", path}},
		{"/usr/local/bin/vim  -u   NONE", 7, []string{"/usr/local/bin/vim", "-u", "NONE", "+7", path}},
		{"nano", 7, []string{"nano", "+7", path}},
		{"pico", 7, []string{"pico", "+7", path}},
		{"emacs", 7, []string{"emacs", "+7", path}},
		{"emacsclient -t", 7, []string{"emacsclient", "-t", "+7", path}},
		{"micro", 7, []string{"micro", "+7", path}},
		{"mcedit", 7, []string{"mcedit", "+7", path}},
		{"kak", 7, []string{"kak", "+7", path}},
		{"joe", 7, []string{"joe", "+7", path}},
		{"ne", 7, []string{"ne", "+7", path}},
		{"sensible-editor", 7, []string{"sensible-editor", "+7", path}},
		{"hx", 7, []string{"hx", path + ":7"}},
		{"/opt/helix", 7, []string{"/opt/helix", path + ":7"}},
		{"code -w", 7, []string{"code", "-w", path}},
		{"vimdiff", 7, []string{"vimdiff", path}},
		{"vi", 0, []string{"vi", path}},
		{"nano", 0, []string{"nano", path}},
		{"hx", 0, []string{"hx", path}},
		{"ed $(x) ;y \"z\" *", 0, []string{"ed", "$(x)", ";y", `"z"`, "*", path}},
	} {
		got, err := app.EditorArgv(c.editor, path, c.line)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("editorArgv(%q, %d) = %q, %v; want %q", c.editor, c.line, got, err, c.want)
		}
	}
	for _, editor := range []string{"a'b", "vim 'x'", `vim a\b`, "vim !x", "vim \x01", "vi\x7f", "vim a\x1bb"} {
		got, err := app.EditorArgv(editor, path, 1)
		if err == nil || err.Error() != unsafeWords {
			t.Errorf("editorArgv(%q) = %q, %v; want %s", editor, got, err, unsafeWords)
		}
	}
}

// Red if a setting that cannot be quoted is kept, or a good one is lost.
func TestEditorSetting(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := app.DefaultSettings("linux")
	if s.Editor != "" {
		t.Errorf("default editor = %q", s.Editor)
	}
	for _, bad := range []string{strings.Repeat("a", 256), "a'b", `a\b`, "a!b", "a\nb", "a\tb", "a\x7fb"} {
		s.Editor = bad
		_, err := f.svc.SaveSettings(s, "en")
		if err == nil || !strings.HasPrefix(err.Error(), "[E_INVALID] editor: ") {
			t.Errorf("SaveSettings(editor %q) = %v", bad, err)
		}
	}
	for _, good := range []string{strings.Repeat("a", 255), `code -w "$x"`, "/opt/редактор/vim -u NONE"} {
		s.Editor = good
		must(f.svc.SaveSettings(s, "en"))(t)
		if got := must(newFixtureIn(t, f.dir).svc.Boot("en"))(t).Settings.Editor; got != good {
			t.Errorf("editor read back = %q, want %q", got, good)
		}
	}
}

// --- a machine with stand-in editors ---------------------------------------

// machine runs a command as sshd does, with bin as the whole PATH. Unlike
// realShell it does not wait for the input of a command that has ended, as a
// program in a terminal ends while the keyboard is still there.
func machine(bin, home string, env ...string) execFunc {
	return func(ctx context.Context, ch ssh.Channel, command string) int {
		cmd := exec.CommandContext(ctx, filepath.Join(bin, "sh"), "-c", command)
		cmd.Dir = home
		cmd.Env = append([]string{"PATH=" + bin, "HOME=" + home, "LC_ALL=C", "SHELL=" + bin + "/login"}, env...)
		in, err := cmd.StdinPipe()
		if err != nil {
			return 126
		}
		go func() {
			io.Copy(in, ch)
			in.Close()
		}()
		cmd.Stdout, cmd.Stderr = ch, ch.Stderr()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = time.Second
		err = cmd.Run()
		if exit := new(exec.ExitError); errors.As(err, &exit) {
			return exit.ExitCode()
		}
		if err != nil {
			return 126
		}
		return 0
	}
}

// editorTools is a PATH for the probe, from the machine or all from busybox,
// without any editor but the stand-ins named.
func editorTools(t *testing.T, shell string, editors ...string) string {
	t.Helper()
	target := installed(t)
	if shell != "" {
		multi := target(shell)
		target = func(name string) string {
			// not every busybox has printenv
			if name == "sh" || shell == "busybox" && name != "printenv" {
				return multi
			}
			return installed(t)(name)
		}
	}
	bin := binDir(t, target, "sh", "ls", "tail", "printenv", "cat", "mv", "env", "touch", "timeout")
	for _, e := range editors {
		standIn(t, filepath.Join(bin, e))
	}
	// The login shell of the account, which reads the login file of the test
	// and nothing of this machine.
	script(t, bin+"/login", `[ "$1 $2" = "-l -c" ] || exit 2; [ ! -r "$HOME/.profile" ] || . "$HOME/.profile"; eval "$3"`)
	return bin
}

// standIn is an editor: it writes its name and arguments to $HOME/ran, says
// "editing" and ends with the status it is then given.
func standIn(t *testing.T, path string) {
	t.Helper()
	script(t, path, `{ echo "${0##*/}"; for a; do printf '%s\n' "$a"; done; } >"$HOME/new.$$" && mv "$HOME/new.$$" "$HOME/ran"; `+
		`echo editing; IFS= read -r x; exit ${x:-0}`)
}

// editor is an open editor tab.
type editor struct {
	app.SessionInfo
	att uint64
}

func (f *fixture) edit(id uint64, path string, line int) editor {
	f.t.Helper()
	info, err := f.svc.OpenEditor(id, path, line, 100, 30)
	if err != nil {
		f.t.Fatalf("OpenEditor(%q): %v", path, err)
	}
	att := f.attach(info.ID, 0).Att
	f.waitOutput(info.ID, att, "editing")
	return editor{info, att}
}

// quit ends the stand-in with a status and waits for its tab to be closed.
func (f *fixture) quit(e editor, keys string) app.SessionInfo {
	f.t.Helper()
	check(f.t, f.svc.Write(e.ID, keys))
	eventually(f.t, "the editor to end", func() bool { return f.info(e.ID).State == "closed" })
	return f.info(e.ID)
}

// started is how the last stand-in was run: its name and arguments.
func started(t *testing.T, home string) []string {
	t.Helper()
	return strings.Split(strings.TrimSuffix(string(read(t, filepath.Join(home, "ran"))), "\n"), "\n")
}

func (f *fixture) listed() (out []uint64) {
	f.t.Helper()
	for _, i := range must(f.svc.Sessions())(f.t) {
		out = append(out, i.ID)
	}
	return out
}

// Red if another editor is taken than the setting, VISUAL, EDITOR of the
// machine or of its login files, then the usual ones; or if the value of one of
// them is run by a shell.
func TestOpenEditorFindsTheEditor(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"", "dash", "busybox"} {
		t.Run("sh="+shell, func(t *testing.T) {
			t.Parallel()
			installed(t)(map[bool]string{true: "sh", false: shell}[shell == ""])
			// some busybox shells have their editors built in
			builtin := shell == "busybox" &&
				exec.Command(shell, "sh", "-c", "PATH=/nonexistent; command -v vi || command -v nano").Run() == nil
			for _, c := range []struct {
				name    string
				editors []string
				setting string
				env     []string
				profile string
				want    []string // without the file
				refused string
			}{
				{name: "the setting", editors: []string{"mine", "theirs"}, setting: "mine -x",
					env: []string{"VISUAL=theirs", "EDITOR=theirs"}, want: []string{"mine", "-x"}},
				{name: "VISUAL", editors: []string{"mine", "theirs"}, env: []string{"VISUAL=mine", "EDITOR=theirs"}, want: []string{"mine"}},
				{name: "EDITOR", editors: []string{"mine", "nano"}, env: []string{"EDITOR=mine -w"}, want: []string{"mine", "-w"}},
				{name: "VISUAL of a login file", editors: []string{"mine", "theirs"},
					profile: "export EDITOR=theirs VISUAL=mine", want: []string{"mine"}},
				{name: "EDITOR of a login file that prints", editors: []string{"mine", "nano"},
					profile: "echo welcome\nexport EDITOR='mine -w'\necho", want: []string{"mine", "-w"}},
				{name: "sensible-editor", editors: []string{"sensible-editor", "nano", "vim", "vi"}, want: []string{"sensible-editor"}},
				{name: "nano", editors: []string{"nano", "vim", "vi"}, want: []string{"nano"}},
				{name: "vim", editors: []string{"vim", "vi"}, want: []string{"vim"}},
				{name: "vi", editors: []string{"vi"}, want: []string{"vi"}},
				{name: "none", refused: noEditor},
				{name: "not installed", editors: []string{"nano"}, setting: "gone -w", refused: notThere},
				{name: "a value that looks like commands", editors: []string{"mine"},
					env:  []string{"VISUAL=mine $(touch PWNED) ;touch PWNED * -x"},
					want: []string{"mine", "$(touch", "PWNED)", ";touch", "PWNED", "*", "-x"}},
				{name: "a value that is only a command", env: []string{"VISUAL=$(touch PWNED)"}, refused: notThere},
				{name: "a value that cannot be quoted", editors: []string{"mine"}, env: []string{"EDITOR=mine 'x'"}, refused: unsafeWords},
			} {
				t.Run(c.name, func(t *testing.T) {
					if builtin && c.want != nil && c.env == nil && c.setting == "" && c.profile == "" || builtin && c.name == "none" {
						t.Skip("this busybox has editors built in")
					}
					home := t.TempDir()
					file := filepath.Join(home, "a file.txt")
					write(t, file, "x\n")
					if c.profile != "" {
						write(t, home+"/.profile", c.profile+"\n")
					}
					srv := newFindServer(t, machine(editorTools(t, shell, c.editors...), home, c.env...))
					f := newFixture(t)
					id, _ := srv.sessionOn(f, "a")
					if c.setting != "" {
						s := app.DefaultSettings("linux")
						s.Editor = c.setting
						must(f.svc.SaveSettings(s, "en"))(t)
					}
					if c.refused != "" {
						_, err := f.svc.OpenEditor(id, file, 0, 80, 24)
						if err == nil || err.Error() != c.refused {
							t.Errorf("OpenEditor = %v; want %s", err, c.refused)
						}
						if got := f.listed(); !slices.Equal(got, []uint64{id}) {
							t.Errorf("sessions = %v after a refusal", got)
						}
					} else {
						f.quit(f.edit(id, file, 0), "0\n")
						if got, want := started(t, home), append(c.want, file); !slices.Equal(got, want) {
							t.Errorf("started %q, want %q", got, want)
						}
					}
					notPlanted(t, home)
				})
			}
		})
	}
}

// hostileNames are names a shell would read as more than a name.
var hostileNames = []string{
	"sp ace", "$(touch " + planted + ")", "`touch " + planted + "`", "semi; touch " + planted,
	"a && touch " + planted, `q"uote`, "кирилиця", "-dash", "*", "{a,b}", "~x", "%s", "#x",
}

// Red if a name is split, expanded or run on the way to the editor, the command
// of the look-up holds a value, or the shell of the tab gets anything.
func TestOpenEditorOverSSH(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "ho me ф")
	for _, name := range hostileNames {
		write(t, filepath.Join(root, name), "x\n")
	}
	srv := newFindServer(t, machine(editorTools(t, "", "nano"), root))
	f := newFixture(t)
	id, att := srv.sessionOn(f, "a")
	_, before := f.output(id, att)

	var probes []string
	for _, name := range hostileNames {
		file := filepath.Join(root, name)
		e := f.edit(id, file, 3)
		want := app.SessionInfo{ID: e.ID, Kind: "editor", Name: name, Parent: id, Route: f.info(id).Route, Cols: 100, Rows: 30}
		got := e.SessionInfo
		got.State, got.Att, got.Offset, got.ConfigID, got.Color = "", 0, 0, "", ""
		if got != want {
			t.Errorf("editor session = %+v, want %+v", got, want)
		}
		f.quit(e, "0\n")
		if got, want := started(t, root), []string{"nano", "+3", file}; !slices.Equal(got, want) {
			t.Errorf("started %q, want %q", got, want)
		}
		commands := srv.commands()
		if got, want := commands[len(commands)-1], "'nano' '+3' '"+file+"'"; got != want {
			t.Errorf("command = %q, want %q", got, want)
		}
		probes = append(probes, commands[len(commands)-2])
		check(t, f.svc.CloseSession(e.ID))
	}
	fixedCommand(t, probes, root, "sp ace", planted)
	notPlanted(t, root)
	if _, after := f.output(id, att); string(after) != string(before) {
		t.Errorf("the shell of the tab got %q", after[len(before):])
	}
	srv.locked(func() {
		if srv.logins != 1 {
			t.Errorf("%d logins, want the one of the tab", srv.logins)
		}
	})
}

// Red if the local machine is treated otherwise, or an editor outlives the
// shell it was opened from.
func TestOpenEditorLocally(t *testing.T) {
	home := filepath.Join(t.TempDir(), "ho me ф")
	for _, name := range hostileNames {
		write(t, filepath.Join(home, name), "x\n")
	}
	f, id := local(t, home)
	bin := editorTools(t, "", "vi")
	t.Setenv("PATH", bin)
	t.Setenv("SHELL", bin+"/login")
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	for _, name := range hostileNames {
		file := filepath.Join(home, name)
		e := f.edit(id, file, 2)
		if e.Kind != "editor" || e.Parent != id || e.Name != name {
			t.Errorf("editor session = %+v", e.SessionInfo)
		}
		if got := f.quit(e, "0\r"); got.Reason != "" {
			t.Errorf("reason = %q after status 0", got.Reason)
		}
		if got, want := started(t, home), []string{"vi", "-c", "2", file}; !slices.Equal(got, want) {
			t.Errorf("started %q, want %q", got, want)
		}
		check(t, f.svc.CloseSession(e.ID))
	}
	notPlanted(t, home)

	// an editor that stays, and says which process it is
	script(t, bin+"/vi", `echo $$ >"$HOME/new"; mv "$HOME/new" "$HOME/pid"; echo editing; IFS= read -r x`)
	f.edit(id, filepath.Join(home, "sp ace"), 0)
	pid := startedPid(t, home+"/pid")
	check(t, f.svc.CloseSession(id))
	eventually(t, "the editor to be gone", func() bool { return syscall.Kill(pid, 0) != nil })
	if got := f.listed(); len(got) != 0 {
		t.Errorf("sessions = %v", got)
	}
}

// Red if a file that cannot be edited opens a tab.
func TestOpenEditorOnlyOpensFiles(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	write(t, home+"/ro", "x\n")
	check(t, os.Chmod(home+"/ro", 0o400))
	write(t, home+"/closed", "x\n")
	check(t, os.Chmod(home+"/closed", 0))
	check(t, os.Mkdir(home+"/folder", 0o700))
	srv := newFindServer(t, machine(editorTools(t, "", "nano"), home))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	want := map[string]string{"folder": "[E_IO] this is a folder", "gone": ""}
	if os.Getuid() != 0 {
		want["closed"] = "[E_IO] the file cannot be read by this account"
	}
	for name, message := range want {
		_, err := f.svc.OpenEditor(id, home+"/"+name, 0, 80, 24)
		switch {
		case err == nil:
			t.Errorf("%s was opened", name)
		case message != "" && err.Error() != message:
			t.Errorf("%s: %v, want %s", name, err, message)
		case message == "" && (!strings.HasPrefix(err.Error(), "[E_IO] ls: ") || !strings.Contains(err.Error(), name)):
			t.Errorf("%s: %v, want what ls says", name, err)
		}
	}
	if got := f.listed(); !slices.Equal(got, []uint64{id}) || len(srv.commands()) != len(want) {
		t.Errorf("sessions %v, %d commands", got, len(srv.commands()))
	}
	f.quit(f.edit(id, home+"/ro", 0), "0\n")
}

// Red if a value that cannot be quoted, or a session that cannot run an editor,
// reaches the machine.
func TestOpenEditorRefusals(t *testing.T) {
	t.Parallel()
	srv := newFindServer(t, machine(editorTools(t, "", "nano"), t.TempDir()))
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	refused := func(id uint64, path string, line int, code app.Code, message string) {
		t.Helper()
		_, err := f.svc.OpenEditor(id, path, line, 80, 24)
		wantCode(t, err, code)
		if err != nil && !strings.Contains(err.Error(), "] "+message) {
			t.Errorf("OpenEditor(%q, %d) = %v, want %q", path, line, err, message)
		}
	}
	for _, path := range []string{"", "relative", "~/x", "/a\nb", "/a\x00", "/a\x1bb", "/a\x7f", "/" + strings.Repeat("a", 4096)} {
		refused(id, path, 0, app.CodeInvalid, "path: ")
	}
	for _, path := range []string{"/a'b", `/a\b`, "/a!b"} {
		refused(id, path, 0, app.CodeInvalid, `path: a name with ' \ or ! cannot be opened from here`)
	}
	_, err := f.svc.OpenEditor(id, "/a\ufffdb", 0, 80, 24)
	if err == nil || !strings.HasPrefix(err.Error(), "[E_INVALID] path: ") || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("a name that is not UTF-8: %v", err)
	}
	refused(id, "/x", -1, app.CodeInvalid, "")
	refused(id+100, "/x", 0, app.CodeNotFound, "")
	tunnel := must(f.svc.Connect("a", true, false))(t)
	res := f.attach(tunnel.ID, 0)
	f.drive(tunnel.ID, res.Att, "connected", stdAnswer)
	refused(tunnel.ID, "/x", 0, app.CodeUnsupported, "")
	if n := len(srv.commands()); n != 0 {
		t.Errorf("%d commands reached the server", n)
	}
	must(f.svc.Disconnect(id))(t)
	refused(id, "/x", 0, app.CodeNotConnected, "")
}

// Red if two editors disturb each other, an editor can be searched from or
// connected again, its failure is not said, or closing or disconnecting its
// session leaves it.
func TestEditorTabs(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	write(t, home+"/one", "")
	write(t, home+"/two", "")
	for _, end := range []string{"close", "disconnect", "lost"} {
		t.Run(end, func(t *testing.T) {
			t.Parallel()
			srv := newFindServer(t, machine(editorTools(t, "", "nano"), home))
			f := newFixture(t)
			id, att := srv.sessionOn(f, "a")
			failed := f.edit(id, home+"/one", 0)
			if got := f.quit(failed, "3\n"); got.Reason == "" {
				t.Errorf("no reason after status 3: %+v", got)
			}
			one, two := f.edit(id, home+"/one", 0), f.edit(id, home+"/two", 0)
			if got := f.quit(one, "0\n"); got.Reason != "" || f.info(two.ID).State != "connected" {
				t.Errorf("after the first of two: %+v, the other %+v", got, f.info(two.ID))
			}
			for name, call := range map[string]func() error{
				"FindFiles":   func() error { _, err := f.svc.FindFiles(two.ID, byName("/", "x")); return err },
				"ListFolders": func() error { _, err := f.svc.ListFolders(two.ID, "/"); return err },
				"OpenEditor":  func() error { _, err := f.svc.OpenEditor(two.ID, home+"/one", 0, 80, 24); return err },
			} {
				t.Run(name, func(t *testing.T) { wantCode(t, call(), app.CodeUnsupported) })
			}
			if _, err := f.svc.Reconnect(one.ID); err == nil || f.info(one.ID).State != "closed" {
				t.Errorf("Reconnect of an editor: %v", err)
			}
			switch end {
			case "close":
				check(t, f.svc.CloseSession(id))
				if got := f.listed(); len(got) != 0 {
					t.Errorf("sessions = %v after closing their parent", got)
				}
				eventually(t, "the channel of the editor to close", func() (done bool) {
					srv.locked(func() { done = srv.ended >= len(srv.execs) })
					return done
				})
			case "disconnect":
				must(f.svc.Disconnect(id))(t)
				if got := f.listed(); !slices.Equal(got, []uint64{id}) {
					t.Errorf("sessions = %v after Disconnect, want the parent alone", got)
				}
			case "lost":
				check(t, f.svc.Write(id, "here\r"))
				f.waitOutput(id, att, "you said: here")
				srv.drop()
				eventually(t, "the editor to be lost", func() bool { return f.info(two.ID).State == "closed" })
				if got := f.info(two.ID); got.Reason == "" || got.Parent != id {
					t.Errorf("lost editor = %+v", got)
				}
				check(t, f.svc.CloseSession(id))
				if got := f.listed(); len(got) != 0 {
					t.Errorf("sessions = %v after closing their lost parent", got)
				}
			}
		})
	}
}

// Red if a server that allows no further channel is not said so, or the tab of
// an editor it refused does not say why.
func TestOpenEditorRefusedChannel(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	write(t, home+"/x", "")
	t.Run("for the look-up", func(t *testing.T) {
		t.Parallel()
		srv := newFindServer(t, machine(editorTools(t, "", "nano"), home))
		f := newFixture(t)
		id, _ := srv.sessionOn(f, "a")
		srv.locked(func() { srv.refuse = 100 })
		var err error
		within(t, waitFor, "OpenEditor", func() { _, err = f.svc.OpenEditor(id, home+"/x", 0, 80, 24) })
		if err == nil || !strings.HasPrefix(err.Error(), "[E_IO] the server allows no further channel on this connection: ") {
			t.Errorf("error %v", err)
		}
	})
	t.Run("for the editor", func(t *testing.T) {
		t.Parallel()
		var srv *findServer
		run := machine(editorTools(t, "", "nano"), home)
		srv = newFindServer(t, func(ctx context.Context, ch ssh.Channel, command string) int {
			srv.locked(func() { srv.refuse = 1 })
			return run(ctx, ch, command)
		})
		f := newFixture(t)
		id, _ := srv.sessionOn(f, "a")
		info := must(f.svc.OpenEditor(id, home+"/x", 0, 80, 24))(t)
		f.attach(info.ID, 0)
		eventually(t, "the refused editor", func() bool { return f.info(info.ID).State == "closed" })
		if got := f.info(info.ID); !strings.Contains(got.Reason, refusal) {
			t.Errorf("reason = %q", got.Reason)
		}
	})
}

// Red if closing the tab while the editor is looked for leaves one behind.
func TestOpenEditorOfAClosedTab(t *testing.T) {
	t.Parallel()
	asked := make(chan struct{}, 1)
	srv := newFindServer(t, func(ctx context.Context, ch ssh.Channel, _ string) int {
		asked <- struct{}{}
		<-ctx.Done()
		return 0
	})
	f := newFixture(t)
	id, _ := srv.sessionOn(f, "a")
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.OpenEditor(id, "/x", 0, 80, 24)
		done <- err
	}()
	select {
	case <-asked:
	case err := <-done:
		t.Fatalf("OpenEditor = %v before asking the machine", err)
	case <-time.After(waitFor):
		t.Fatal("the machine was not asked")
	}
	check(t, f.svc.CloseSession(id))
	within(t, waitFor, "OpenEditor to give up", func() {
		if err := <-done; err == nil {
			t.Error("no error for a closed tab")
		}
	})
	if got := f.listed(); len(got) != 0 {
		t.Errorf("sessions = %v", got)
	}
}

// Red if the look-up in a login shell can stay for ever on the machine, or
// timeout is started more than once for it, after its trial.
func TestOpenEditorTimeouts(t *testing.T) {
	t.Parallel()
	for name, profile := range map[string]string{"a quiet login": "", "a login that hangs": "sleep 30"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			write(t, home+"/x", "")
			write(t, home+"/.profile", profile+"\n")
			bin := editorTools(t, "", "nano")
			check(t, os.Remove(bin+"/timeout"))
			script(t, bin+"/timeout", `echo x >>"${0%/*}/timeouts"; exec `+installed(t)("timeout")+` "$@"`)
			check(t, os.Symlink(installed(t)("sleep"), bin+"/sleep"))
			srv := newFindServer(t, machine(bin, home))
			f := newFixture(t)
			id, _ := srv.sessionOn(f, "a")
			var e editor
			start := time.Now()
			e = f.edit(id, home+"/x", 0)
			if d := time.Since(start); d > 9*time.Second {
				t.Errorf("the editor came after %v", d)
			}
			f.quit(e, "0\n")
			if n := strings.Count(string(read(t, bin+"/timeouts")), "x"); n < 1 || n > 2 {
				t.Errorf("timeout was started %d times, want its trial and one use", n)
			}
		})
	}
}

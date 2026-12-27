package repocheck_test

// Desktop integration: what only the text of the files can tell, and the
// installer run against a temporary HOME.

import (
	"bytes"
	"context"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVersionAgrees(t *testing.T) {
	t.Parallel()
	find := func(path, pattern string) string {
		m := regexp.MustCompile(pattern).FindStringSubmatch(code(read(t, path)))
		if m == nil {
			t.Fatalf("no version in %s", path)
		}
		return m[1]
	}
	service := find("internal/app/service.go", `\bVersion\s*=\s*"([^"]*)"`)
	gradle := find(app+"build.gradle", `versionName\s*=?\s*['"]([^'"]*)['"]`)
	if service != gradle {
		t.Errorf("service.go says %q, build.gradle says %q", service, gradle)
	}
	for _, v := range []string{service, gradle} {
		if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
			t.Errorf("version %q is not X.Y.Z", v)
		}
	}
}

func lacks(t *testing.T, path, text string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(text, w) {
			t.Errorf("%s contains %q", path, w)
		}
	}
}

// The GTK build is only compiled by the suite, never run: these pins say that
// the calls which make the tray work are there.
func TestDesktopWiring(t *testing.T) {
	t.Parallel()
	raw := read(t, "desktop.go")
	if !strings.HasPrefix(raw, "//go:build !android && !server\n") {
		t.Error("desktop.go must be constrained to !android && !server")
	}
	d := code(raw)
	contains(t, "desktop.go", d, "desktop.AppID", "ApplicationID", "SingleInstance", "desktop.InstanceID(",
		"OnSecondInstanceLaunch", "SystemTray.New()", "desktop.IconPNG(", "desktop.TrayLabels(",
		"events.Common.WindowClosing", "RegisterHook(", "dbus.SessionBus()", "desktop.TrayReachable(",
		".Hide()", ".Cancel()", ".Quit()", "Browser.OpenURL(",
		`SetLabel("sshdeck")`, `SetTooltip("sshdeck")`, "SetIcon(", "SetMenu(", "OnClick(", "UnMinimise()", "Focus()")
	matches(t, "desktop.go", d, `2\s*\*\s*time\.Second`)
	lacks(t, "desktop.go", d, "AttachWindow", "DisableQuitOnLastWindowClosed", "DisableDefaultSignalHandler",
		"ShouldQuit", "os.Exit", "AddSeparator", "AddCheckbox", "ExitCode", "AdditionalData", "EncryptionKey")

	raw = read(t, "desktop_stub.go")
	if !strings.HasPrefix(raw, "//go:build android || server\n") {
		t.Error("desktop_stub.go must be constrained to android || server")
	}
	lacks(t, "desktop_stub.go", code(raw), "SystemTray", "SingleInstance", "dbus")

	m := code(read(t, "main.go"))
	contains(t, "main.go", m, "OpenURL:", "OnLanguage:", "newShell(", ".options(", ".attach(")
	matches(t, "main.go", m, `Title:\s*windowTitle\b`)
	lacks(t, "main.go", m, "internal/desktop")
	contains(t, "main_android.go", code(read(t, "main_android.go")), "Android.OpenURL(")
	contains(t, "dialogs_server.go", code(read(t, "dialogs_server.go")), "SSHDECK_APP_OPEN_LOG")

	sources, err := filepath.Glob(filepath.Join(root, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range sources {
		name := filepath.Base(p)
		if name != "desktop.go" && !strings.HasSuffix(name, "_test.go") {
			lacks(t, name, code(read(t, name)), "internal/desktop", "godbus/dbus")
		}
	}
	matches(t, "go.mod", read(t, "go.mod"), `(?m)^(require\s+|\t)github\.com/godbus/dbus/v5 v\d+\.\d+\.\d+$`)
}

func TestDesktopPackageImports(t *testing.T) {
	t.Parallel()
	found := 0
	walk(t, "internal/desktop", func(p string) {
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return
		}
		found++
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, p), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path := strings.Trim(im.Path.Value, `"`)
			if strings.Contains(strings.Split(path, "/")[0], ".") && path != "github.com/godbus/dbus/v5" {
				t.Errorf("%s imports %s", p, path)
			}
		}
		lacks(t, p, code(read(t, p)), "SessionBus(")
	})
	if found == 0 {
		t.Error("no sources in internal/desktop")
	}
}

// --- the installer -----------------------------------------------------------

const appID = "io.github.holdemlab.sshdeck"

var iconSizes = []string{"32", "48", "64", "128", "256"}

func desktopEntry(bin string) string {
	return `[Desktop Entry]
Type=Application
Name=sshdeck
GenericName=SSH manager
GenericName[uk]=Менеджер SSH
Comment=SSH sessions, keys and tunnels in tabs
Comment[uk]=SSH-сесії, ключі й тунелі у вкладках
Exec="` + bin + `"
Icon=io.github.holdemlab.sshdeck
Terminal=false
Categories=Network;RemoteAccess;
StartupWMClass=io.github.holdemlab.sshdeck
`
}

// installer is one user: a HOME of its own, and nothing of the real one.
type installer struct {
	t    *testing.T
	home string
	xdg  *string // XDG_DATA_HOME; nil: not set
	data string  // where the files are expected
	bin  string  // an executable to point at, outside HOME
}

func newInstaller(t *testing.T) *installer {
	t.Helper()
	home, xdg := t.TempDir(), t.TempDir()
	i := &installer{t: t, home: home, xdg: &xdg, data: xdg}
	i.bin = i.file(filepath.Join(t.TempDir(), "sshdeck-app"), "", 0o755)
	return i
}

func (i *installer) file(path, content string, mode os.FileMode) string {
	i.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		i.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		i.t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		i.t.Fatal(err)
	}
	return path
}

// run runs the script from HOME, with a strict umask and an environment of its
// own.
func (i *installer) run(args ...string) (stdout, stderr string, exit int) {
	i.t.Helper()
	script, err := filepath.Abs(filepath.Join(root, "scripts", "install-desktop.sh"))
	if err != nil {
		i.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{"-c", `umask 077; exec bash "$@"`, "bash", script}, args...)...)
	cmd.Dir = i.home
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + i.home}
	if i.xdg != nil {
		cmd.Env = append(cmd.Env, "XDG_DATA_HOME="+*i.xdg)
	}
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	var failed *exec.ExitError
	if err != nil && !errors.As(err, &failed) {
		i.t.Fatal(err)
	}
	return out.String(), errs.String(), cmd.ProcessState.ExitCode()
}

func (i *installer) desktopFile() string {
	return filepath.Join(i.data, "applications", appID+".desktop")
}

func (i *installer) icon(size string) string {
	return filepath.Join(i.data, "icons", "hicolor", size+"x"+size, "apps", appID+".png")
}

func (i *installer) six() []string {
	out := []string{i.desktopFile()}
	for _, s := range iconSizes {
		out = append(out, i.icon(s))
	}
	slices.Sort(out)
	return out
}

// written lists what is under HOME and the data directory: files, or with
// dirs everything.
func (i *installer) written(dirs bool) []string {
	i.t.Helper()
	roots := []string{i.home}
	if i.xdg != nil && *i.xdg != "" {
		roots = append(roots, *i.xdg)
	}
	var out []string
	for _, r := range roots {
		err := filepath.WalkDir(r, func(p string, d fs.DirEntry, err error) error {
			if err == nil && p != r && (dirs || !d.IsDir()) {
				out = append(out, p)
			}
			return err
		})
		if err != nil {
			i.t.Fatal(err)
		}
	}
	slices.Sort(out)
	return out
}

func lines(s string) []string {
	out := strings.FieldsFunc(s, func(r rune) bool { return r == '\n' })
	slices.Sort(out)
	return out
}

// install runs a successful installation of bin and checks all it must leave.
func (i *installer) install(bin string) {
	t := i.t
	t.Helper()
	out, errs, exit := i.run("--bin", bin)
	if exit != 0 {
		t.Fatalf("install: exit %d\n%s%s", exit, out, errs)
	}
	if got := lines(out); !slices.Equal(got, i.six()) {
		t.Errorf("install printed %q, want the six paths", got)
	}
	if got := i.written(false); !slices.Equal(got, i.six()) {
		t.Fatalf("files after install:\n got %q\nwant %q", got, i.six())
	}
	for _, p := range i.six() {
		if st, err := os.Stat(p); err != nil {
			t.Error(err)
		} else if st.Mode() != 0o644 {
			t.Errorf("%s: mode %v, want 0644", p, st.Mode())
		}
	}
	entry, err := os.ReadFile(i.desktopFile())
	if err != nil || string(entry) != desktopEntry(bin) {
		t.Errorf(".desktop file:\n%s\nwant:\n%s", entry, desktopEntry(bin))
	}
	for _, s := range iconSizes {
		got, err := os.ReadFile(i.icon(s))
		if err != nil || string(got) != read(t, "build/linux/icons/"+s+".png") {
			t.Errorf("the %s px icon is not a copy of the repository's: %v", s, err)
		}
	}
}

func TestInstallDesktop(t *testing.T) {
	t.Parallel()
	i := newInstaller(t)
	theme := filepath.Join(i.data, "icons", "hicolor")
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.MkdirAll(theme, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(theme, old, old); err != nil {
		t.Fatal(err)
	}
	// files from before are replaced, content and mode
	i.file(i.desktopFile(), "stale", 0o600)
	i.file(i.icon("64"), "stale", 0o600)

	i.install(i.bin)
	if st, err := os.Stat(theme); err != nil || !st.ModTime().After(old.AddDate(1, 0, 0)) {
		t.Errorf("the icon theme directory was not touched: %v", err)
	}
	if validate, err := exec.LookPath("desktop-file-validate"); err == nil {
		if out, err := exec.Command(validate, i.desktopFile()).CombinedOutput(); err != nil {
			t.Errorf("desktop-file-validate: %v\n%s", err, out)
		}
	}
	i.install(i.bin) // again: the same result

	// uninstall removes the six files and nothing else
	neighbours := []string{
		i.file(filepath.Join(i.data, "applications", "other.desktop"), "keep", 0o644),
		i.file(filepath.Join(i.data, "icons", "hicolor", "48x48", "apps", "other.png"), "keep", 0o644),
	}
	slices.Sort(neighbours)
	before := i.written(true)
	out, errs, exit := i.run("--uninstall", "--bin", "/nonexistent/sshdeck-app")
	if exit != 0 {
		t.Fatalf("uninstall: exit %d\n%s%s", exit, out, errs)
	}
	if got := lines(out); !slices.Equal(got, i.six()) {
		t.Errorf("uninstall printed %q, want the six paths", got)
	}
	left := slices.DeleteFunc(before, func(p string) bool { return slices.Contains(i.six(), p) })
	if got := i.written(true); !slices.Equal(got, left) {
		t.Errorf("after uninstall:\n got %q\nwant %q", got, left)
	}
	out, errs, exit = i.run("--uninstall")
	if exit != 0 || strings.Contains(out, appID) {
		t.Errorf("a second uninstall: exit %d %q %q", exit, out, errs)
	}
	if got := i.written(false); !slices.Equal(got, neighbours) {
		t.Errorf("files left = %q", got)
	}
}

func TestInstallDesktopIntoTheDefaultDataDirectory(t *testing.T) {
	t.Parallel()
	empty := ""
	for name, xdg := range map[string]*string{"unset": nil, "empty": &empty} {
		i := newInstaller(t)
		i.xdg, i.data = xdg, filepath.Join(i.home, ".local", "share")
		t.Run("XDG_DATA_HOME "+name, func(t *testing.T) {
			i.t = t
			i.install(i.bin)
		})
	}
}

// A path with a space stays one argument of Exec.
func TestInstallDesktopQuotesTheBinary(t *testing.T) {
	t.Parallel()
	i := newInstaller(t)
	i.install(i.file(filepath.Join(t.TempDir(), "my apps", "sshdeck app"), "", 0o755))
}

func TestInstallDesktopRefuses(t *testing.T) {
	t.Parallel()
	refused := func(t *testing.T, i *installer, want int, args ...string) string {
		t.Helper()
		out, errs, exit := i.run(args...)
		if exit != want {
			t.Errorf("%q: exit %d, want %d\n%s%s", args, exit, want, out, errs)
		}
		if got := i.written(true); len(got) != 0 {
			t.Errorf("%q wrote %q", args, got)
		}
		return errs
	}
	usage := func(t *testing.T, i *installer, args ...string) {
		t.Helper()
		if errs := refused(t, i, 2, args...); !strings.Contains(strings.ToLower(errs), "usage") {
			t.Errorf("%q: no usage line on stderr: %q", args, errs)
		}
	}
	t.Run("usage", func(t *testing.T) {
		t.Parallel()
		i := newInstaller(t)
		i.t = t
		usage(t, i, "--nope")
		usage(t, i, "extra")
		usage(t, i, "--bin")
		usage(t, i, "--bin", i.bin, "--nope")
		usage(t, i, "--uninstall", "--nope")
		// executable and relative to the working directory: only that is wrong
		i.file(filepath.Join(i.home, "rel", "sshdeck-app"), "", 0o755)
		out, errs, exit := i.run("--bin", "rel/sshdeck-app")
		if exit != 2 || len(i.written(false)) != 1 {
			t.Errorf("a relative --bin: exit %d, files %q\n%s%s", exit, i.written(false), out, errs)
		}
	})
	t.Run("characters that cannot be quoted in Exec", func(t *testing.T) {
		t.Parallel()
		for _, c := range []string{`"`, "`", "$", `\`, "%", "\n"} {
			i := newInstaller(t)
			i.t = t
			usage(t, i, "--bin", i.file(filepath.Join(t.TempDir(), "a"+c+"b"), "", 0o755))
		}
	})
	t.Run("no binary to point at", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		i := newInstaller(t)
		i.t = t
		for _, bin := range []string{
			filepath.Join(dir, "missing"),
			i.file(filepath.Join(dir, "plain"), "", 0o644),
			dir,
		} {
			if errs := refused(t, i, 1, "--bin", bin); !strings.Contains(errs, "scripts/build-linux.sh") {
				t.Errorf("--bin %s: stderr does not name scripts/build-linux.sh: %q", bin, errs)
			}
		}
	})
}

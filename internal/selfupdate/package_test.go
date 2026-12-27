// Tests of the update of a copy that the system's package manager installed. The
// machine is a fake System and the release feed is local: nothing here runs a
// tool, asks for a password or replaces the process.
package selfupdate_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/holdemlab/sshdeck-app/internal/selfupdate"
)

const (
	systemExe = "/usr/bin/sshdeck-app"
	debBytes  = "!<arch>\ndebian package\x00\x01"
	rpmBytes  = "\xed\xab\xee\xdbrpm package\x00\x01"
)

var _ selfupdate.System = (*fakeSystem)(nil)

// fakeSystem is a machine: the tools it has, what the package databases answer
// and what pkexec does. The zero value has no tool at all.
type fakeSystem struct {
	tools   []string // paths that are executables
	queries map[string]answer
	pkexec  func(ctx context.Context, file string) ([]byte, int, error)
	execErr error

	mu       sync.Mutex
	touched  int        // calls of any method
	runs     [][]string // name and arguments of every Run
	limits   []time.Duration
	execs    []string
	atExec   []bool // whether the downloaded file still existed at Exec
	lastFile string
}

type answer struct {
	out  string
	exit int
	err  error
}

func (m *fakeSystem) Executable(path string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.touched++
	return slices.Contains(m.tools, path)
}

func (m *fakeSystem) Run(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	m.mu.Lock()
	m.touched++
	m.runs = append(m.runs, append([]string{name}, args...))
	left := time.Duration(-1)
	if d, ok := ctx.Deadline(); ok {
		left = time.Until(d)
	}
	m.limits = append(m.limits, left)
	if name == selfupdate.Pkexec && len(args) > 0 {
		m.lastFile = args[len(args)-1]
		file, run := m.lastFile, m.pkexec
		m.mu.Unlock()
		if run == nil {
			return nil, 0, nil
		}
		return run(ctx, file)
	}
	defer m.mu.Unlock()
	a, ok := m.queries[name]
	if !ok {
		return []byte("not found"), 1, nil
	}
	return []byte(a.out), a.exit, a.err
}

func (m *fakeSystem) Exec(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.touched++
	_, err := os.Stat(m.lastFile)
	m.execs = append(m.execs, path)
	m.atExec = append(m.atExec, err == nil)
	return m.execErr
}

// ran are the calls of one tool.
func (m *fakeSystem) ran(name string) [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out [][]string
	for _, r := range m.runs {
		if r[0] == name {
			out = append(out, r)
		}
	}
	return out
}

// installedAs is a machine where exe belongs to the sshdeck-app package of one
// format and every tool that format needs exists.
func installedAs(format, exe string) *fakeSystem {
	if format == "deb" {
		return &fakeSystem{
			tools:   []string{selfupdate.DpkgQuery, selfupdate.Pkexec, selfupdate.AptGet},
			queries: map[string]answer{selfupdate.DpkgQuery: {out: "sshdeck-app: " + exe + "\n"}},
		}
	}
	return &fakeSystem{
		tools:   []string{selfupdate.Rpm, selfupdate.Pkexec, selfupdate.Dnf},
		queries: map[string]answer{selfupdate.Rpm: {out: "sshdeck-app\n"}},
	}
}

func TestPackageConstants(t *testing.T) {
	t.Parallel()
	const refused = "selfupdate: the administrator's password was not accepted, or the system could not ask for it"
	if got := selfupdate.ErrAuthorization.Error(); got != refused {
		t.Errorf("ErrAuthorization = %q, want %q", got, refused)
	}
	for got, want := range map[string]string{
		selfupdate.PackageName: "sshdeck-app",
		selfupdate.DebAsset:    "sshdeck-app_linux_amd64.deb",
		selfupdate.RpmAsset:    "sshdeck-app_linux_amd64.rpm",
		selfupdate.Pkexec:      "/usr/bin/pkexec",
		selfupdate.DpkgQuery:   "/usr/bin/dpkg-query",
		selfupdate.AptGet:      "/usr/bin/apt-get",
		selfupdate.Rpm:         "/usr/bin/rpm",
		selfupdate.Dnf:         "/usr/bin/dnf",
	} {
		if got != want {
			t.Errorf("constant = %q, want %q", got, want)
		}
	}
}

// The commands are fixed: the only variable part is one path, as one argument.
func TestCommands(t *testing.T) {
	t.Parallel()
	const odd = "/tmp/a dir/$(x);y.pkg"
	for name, c := range map[string]struct{ got, want []string }{
		"deb owner": {selfupdate.OwnerQuery("deb", odd), []string{"/usr/bin/dpkg-query", "--search", odd}},
		"rpm owner": {selfupdate.OwnerQuery("rpm", odd),
			[]string{"/usr/bin/rpm", "--query", "--file", "--queryformat", `%{NAME}\n`, odd}},
		"deb install": {selfupdate.InstallCommand("deb", odd),
			[]string{"/usr/bin/apt-get", "install", "--yes", "--no-remove", "-o", "DPkg::Lock::Timeout=60", odd}},
		"rpm install": {selfupdate.InstallCommand("rpm", odd), []string{"/usr/bin/dnf", "install", "--assumeyes", odd}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s = %q, want %q", name, c.got, c.want)
		}
	}
	for _, format := range []string{"", "apk", "DEB", "zypper"} {
		if q, i := selfupdate.OwnerQuery(format, odd), selfupdate.InstallCommand(format, odd); q != nil || i != nil {
			t.Errorf("format %q: %q, %q; want nil", format, q, i)
		}
	}
}

// --- how a copy updates --------------------------------------------------------

func linuxOptions(exe string, m *fakeSystem) selfupdate.Options {
	return selfupdate.Options{Version: "0.1.0", GOOS: "linux", GOARCH: "amd64", Executable: exe, System: m}
}

func wantMode(t *testing.T, s *selfupdate.Updater, inPlace, byPackage bool) {
	t.Helper()
	// Package first: either method resolves the mode
	if p, i := s.Package(), s.InPlace(); p != byPackage || i != inPlace {
		t.Errorf("InPlace, Package = %v, %v; want %v, %v", i, p, inPlace, byPackage)
	}
}

func TestPackageMode(t *testing.T) {
	t.Parallel()
	both := func() *fakeSystem {
		return &fakeSystem{tools: []string{selfupdate.DpkgQuery, selfupdate.Rpm, selfupdate.Pkexec, selfupdate.AptGet,
			selfupdate.Dnf}, queries: map[string]answer{}}
	}
	without := func(m *fakeSystem, tool string) *fakeSystem {
		m.tools = slices.DeleteFunc(m.tools, func(s string) bool { return s == tool })
		return m
	}

	for name, m := range map[string]*fakeSystem{
		"deb": installedAs("deb", systemExe),
		"rpm": installedAs("rpm", systemExe),
		"rpm, where dpkg knows no owner": func() *fakeSystem {
			m := both()
			m.queries[selfupdate.DpkgQuery] = answer{out: "no path found", exit: 1}
			m.queries[selfupdate.Rpm] = answer{out: "sshdeck-app"}
			return m
		}(),
		"rpm, where dpkg knows another owner": func() *fakeSystem {
			m := both()
			m.queries[selfupdate.DpkgQuery] = answer{out: "other: " + systemExe + "\n"}
			m.queries[selfupdate.Rpm] = answer{out: "sshdeck-app"}
			return m
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newUpdater(t, linuxOptions(systemExe, m))
			wantMode(t, s, true, true)
		})
	}

	// A package's copy never swaps itself, even where it could write.
	for name, c := range map[string]struct{ format, missing string }{
		"deb without pkexec":  {"deb", selfupdate.Pkexec},
		"deb without apt-get": {"deb", selfupdate.AptGet},
		"rpm without pkexec":  {"rpm", selfupdate.Pkexec},
		"rpm without dnf":     {"rpm", selfupdate.Dnf},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			exe := filepath.Join(t.TempDir(), "sshdeck-app")
			m := without(installedAs(c.format, exe), c.missing)
			// the installer of the other format is no substitute
			m.tools = append(m.tools, map[string]string{"deb": selfupdate.Dnf, "rpm": selfupdate.AptGet}[c.format])
			wantMode(t, newUpdater(t, linuxOptions(exe, m)), false, false)
		})
	}

	// Anything but the one expected answer is not ownership: the copy updates
	// itself where it can write.
	for name, c := range map[string]struct {
		tool string
		a    func(exe string) answer
	}{
		"deb: another package": {selfupdate.DpkgQuery, func(e string) answer { return answer{out: "other: " + e} }},
		"deb: a longer name":   {selfupdate.DpkgQuery, func(e string) answer { return answer{out: "sshdeck-app-data: " + e} }},
		"deb: two owners":      {selfupdate.DpkgQuery, func(e string) answer { return answer{out: "other, sshdeck-app: " + e} }},
		"deb: another path":    {selfupdate.DpkgQuery, func(e string) answer { return answer{out: "sshdeck-app: " + e + ".old"} }},
		"deb: a diversion":     {selfupdate.DpkgQuery, func(e string) answer { return answer{out: "diversion by x\nsshdeck-app: " + e} }},
		"deb: a failing query": {selfupdate.DpkgQuery, func(e string) answer { return answer{out: "sshdeck-app: " + e, exit: 1} }},
		"rpm: another package": {selfupdate.Rpm, func(string) answer { return answer{out: "other\n"} }},
		"rpm: a longer name":   {selfupdate.Rpm, func(string) answer { return answer{out: "sshdeck-app-data\n"} }},
		"rpm: two owners":      {selfupdate.Rpm, func(string) answer { return answer{out: "sshdeck-app\nother\n"} }},
		"rpm: a failing query": {selfupdate.Rpm, func(string) answer { return answer{out: "sshdeck-app\n", exit: 1} }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			exe := filepath.Join(t.TempDir(), "sshdeck-app")
			m := both()
			m.queries[c.tool] = c.a(exe)
			wantMode(t, newUpdater(t, linuxOptions(exe, m)), true, false)
			missing := filepath.Join(t.TempDir(), "missing", "sshdeck-app")
			m = both()
			m.queries[c.tool] = c.a(missing)
			wantMode(t, newUpdater(t, linuxOptions(missing, m)), false, false)
		})
	}

	// A database that could not be asked may well own the file: unknown is not
	// "not owned", so nothing is swapped, even where the copy could write.
	for name, c := range map[string]struct {
		tool string
		err  error
	}{
		"dpkg-query not started": {selfupdate.DpkgQuery, os.ErrPermission},
		"dpkg-query timed out":   {selfupdate.DpkgQuery, context.DeadlineExceeded},
		"rpm not started":        {selfupdate.Rpm, os.ErrPermission},
		"rpm timed out":          {selfupdate.Rpm, context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			exe := filepath.Join(t.TempDir(), "sshdeck-app")
			m := both()
			m.queries[c.tool] = answer{exit: -1, err: c.err}
			wantMode(t, newUpdater(t, linuxOptions(exe, m)), false, false)
		})
	}

	// A database is only asked when its tool is there.
	t.Run("without the query tools", func(t *testing.T) {
		t.Parallel()
		m := installedAs("deb", systemExe)
		m.tools = []string{selfupdate.Pkexec, selfupdate.AptGet, selfupdate.Dnf}
		wantMode(t, newUpdater(t, linuxOptions(filepath.Join(t.TempDir(), "sshdeck-app"), m)), true, false)
		if len(m.runs) != 0 {
			t.Errorf("ran %q", m.runs)
		}
	})
}

// New asks nothing; the first use asks once, with the documented command and a
// short deadline.
func TestPackageModeIsResolvedOnce(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"deb", "rpm"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			m := installedAs(format, systemExe)
			s := newUpdater(t, linuxOptions(systemExe, m))
			if m.touched != 0 {
				t.Fatalf("New reached the machine %d times", m.touched)
			}
			for range 3 {
				wantMode(t, s, true, true)
			}
			query := selfupdate.OwnerQuery(format, systemExe)
			if got := m.ran(query[0]); len(got) != 1 || !slices.Equal(got[0], query) {
				t.Errorf("queries = %q, want one %q", got, query)
			}
			for i, left := range m.limits {
				if left <= 0 || left > 5*time.Second {
					t.Errorf("query %q: time to its deadline %v, want at most 5s", m.runs[i], left)
				}
			}
		})
	}
}

// Without Options.Executable it is the running file, with links resolved, that
// the database is asked about.
func TestPackageModeAsksAboutTheRunningFile(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		t.Fatal(err)
	}
	m := installedAs("deb", exe)
	o := linuxOptions("", m)
	wantMode(t, newUpdater(t, o), true, true)
	want := selfupdate.OwnerQuery("deb", exe)
	if got := m.ran(selfupdate.DpkgQuery); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("queries = %q, want %q", got, want)
	}
}

func TestOnlyLinuxAsksThePackageDatabase(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{"android", "windows", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			t.Parallel()
			exe := filepath.Join(t.TempDir(), "sshdeck-app")
			m := installedAs("deb", exe)
			o := linuxOptions(exe, m)
			o.GOOS, o.GOARCH = goos, "arm64"
			if goos == "windows" {
				o.GOARCH = "amd64"
			}
			// a phone never replaces itself, the others do as before
			wantMode(t, newUpdater(t, o), goos != "android", false)
			if len(m.runs) != 0 {
				t.Errorf("ran %q", m.runs)
			}
			if goos == "android" && m.touched != 0 {
				t.Errorf("Android reached the machine %d times", m.touched)
			}
		})
	}
}

// A phone can look for a version and nothing else.
func TestAndroidIsManual(t *testing.T) {
	t.Parallel()
	const apk = "sshdeck-app_android_arm64.apk"
	f := newFeed(t, "v0.2.0")
	f.put(apk, "PK apk")
	f.put(selfupdate.ChecksumAsset, sum("PK apk")+"  "+apk+"\n")
	m := &fakeSystem{}
	o := f.options()
	o.GOOS, o.GOARCH, o.System = "android", "arm64", m
	s, _ := bound(t, o)
	checkVersion(t, s, "0.2.0")
	if installed, err := s.Apply(context.Background()); installed || !errors.Is(err, selfupdate.ErrNotInPlace) {
		t.Errorf("Apply = %v, %v; want false, ErrNotInPlace", installed, err)
	}
	if err := s.Download(context.Background()); !errors.Is(err, selfupdate.ErrNotInPlace) {
		t.Errorf("Download = %v, want ErrNotInPlace", err)
	}
	if m.touched != 0 || slices.Contains(f.asked(), "GET /asset/"+apk) {
		t.Errorf("machine reached %d times, requests %v", m.touched, f.asked())
	}
}

// --- installing ----------------------------------------------------------------

// packageFeed is a release whose packages hold debBytes and rpmBytes.
func packageFeed(t *testing.T) *feed {
	t.Helper()
	f := newFeed(t, "v0.2.0")
	f.put(selfupdate.DebAsset, debBytes)
	f.put(selfupdate.RpmAsset, rpmBytes)
	f.put(selfupdate.ChecksumAsset, sum(debBytes)+"  "+selfupdate.DebAsset+"\n"+sum(rpmBytes)+"  "+selfupdate.RpmAsset+"\n")
	return f
}

// packaged is a bound updater of a copy installed as format.
func packaged(t *testing.T, f *feed, format string) (*selfupdate.Updater, *updater.Updater, *fakeSystem) {
	t.Helper()
	m := installedAs(format, systemExe)
	o := f.options()
	o.Executable, o.System = systemExe, m
	s, u := bound(t, o)
	return s, u, m
}

func gone(t *testing.T, file string) {
	t.Helper()
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Errorf("the download directory %s is still there (%v)", filepath.Dir(file), err)
	}
}

// The one command run as root, and what it is handed.
func TestPackageApply(t *testing.T) {
	t.Parallel()
	for format, c := range map[string]struct{ asset, content string }{
		"deb": {selfupdate.DebAsset, debBytes},
		"rpm": {selfupdate.RpmAsset, rpmBytes},
	} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			f := packageFeed(t)
			f.remove(linuxAsset) // a package copy does not need the portable payload
			s, u, m := packaged(t, f, format)
			var content []byte
			var dirMode, fileMode os.FileMode
			m.pkexec = func(_ context.Context, file string) ([]byte, int, error) {
				var err error
				if content, err = os.ReadFile(file); err != nil {
					t.Error(err)
				}
				if info, err := os.Stat(file); err == nil {
					fileMode = info.Mode().Perm()
				}
				if info, err := os.Stat(filepath.Dir(file)); err == nil {
					dirMode = info.Mode().Perm()
				}
				return []byte("done\n"), 0, nil
			}
			checkVersion(t, s, "0.2.0")
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			installed, err := s.Apply(ctx)
			if !installed || err != nil {
				t.Fatalf("Apply = %v, %v; want true, nil", installed, err)
			}

			file := m.lastFile
			want := append([]string{selfupdate.Pkexec, "--disable-internal-agent"}, selfupdate.InstallCommand(format, file)...)
			runs := m.ran(selfupdate.Pkexec)
			if len(runs) != 1 || !slices.Equal(runs[0], want) {
				t.Fatalf("pkexec calls = %q, want one %q", runs, want)
			}
			if filepath.Base(file) != c.asset || !strings.HasPrefix(filepath.Base(filepath.Dir(file)), "sshdeck-app-update-") ||
				filepath.Dir(filepath.Dir(file)) != filepath.Clean(os.TempDir()) {
				t.Errorf("file = %q, want %s in a new directory of %s", file, c.asset, os.TempDir())
			}
			if string(content) != c.content {
				t.Errorf("the file held %q, want %q", content, c.content)
			}
			if runtime.GOOS != "windows" && (dirMode != 0o700 || fileMode != 0o600) {
				t.Errorf("modes of the directory and the file = %o, %o; want 700, 600", dirMode, fileMode)
			}
			// the window waits for a person: no short deadline on this one
			if left := m.limits[len(m.limits)-1]; left < time.Minute {
				t.Errorf("time to the deadline of pkexec = %v, want that of Apply", left)
			}
			if !slices.Equal(m.execs, []string{systemExe}) || slices.Contains(m.atExec, true) {
				t.Errorf("Exec calls %q with the download still there %v; want one of %q after cleaning up",
					m.execs, m.atExec, systemExe)
			}
			gone(t, file)
			if !slices.Contains(f.asked(), "GET /asset/"+c.asset) || len(f.auth) != 0 {
				t.Errorf("requests %v, authorization %v", f.asked(), f.auth)
			}
			if u.DownloadedPath() != "" {
				t.Errorf("the Wails updater staged %s", u.DownloadedPath())
			}
		})
	}
}

func TestPackageApplyOutcomes(t *testing.T) {
	t.Parallel()
	notStarted := errors.New("fork/exec: no such file")
	noRestart := errors.New("exec format error")
	long := "E: " + strings.Repeat("x", 500)
	for name, c := range map[string]struct {
		out       string
		exit      int
		err       error
		execErr   error
		installed bool
		want      []error // all of them are wrapped
		text      []string
		execs     int
	}{
		"installed":          {installed: true, execs: 1},
		"window dismissed":   {out: "Request dismissed\n", exit: 126},
		"no agent":           {exit: 127, want: []error{selfupdate.ErrAuthorization}},
		"pkexec not started": {exit: -1, err: notStarted, want: []error{selfupdate.ErrAuthorization, notStarted}},
		"context ended":      {exit: -1, err: context.DeadlineExceeded, want: []error{selfupdate.ErrAuthorization, context.DeadlineExceeded}},
		"package manager fails": {out: "Reading lists\nE: broken packages\n\n \n", exit: 100,
			want: []error{selfupdate.ErrInstall}, text: []string{"exit status 100", "E: broken packages"}},
		"silent failure": {exit: 1, want: []error{selfupdate.ErrInstall}, text: []string{"exit status 1"}},
		"a very long line": {out: "first\n" + long + "\n", exit: 1, want: []error{selfupdate.ErrInstall},
			text: []string{"exit status 1", long[:200]}},
		"installed, no restart": {execErr: noRestart, installed: true,
			want: []error{selfupdate.ErrRestart, noRestart}, execs: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _, m := packaged(t, packageFeed(t), "deb")
			m.pkexec = func(context.Context, string) ([]byte, int, error) { return []byte(c.out), c.exit, c.err }
			m.execErr = c.execErr
			checkVersion(t, s, "0.2.0")
			installed, err := s.Apply(context.Background())
			if installed != c.installed {
				t.Errorf("installed = %v, want %v", installed, c.installed)
			}
			if (err != nil) != (len(c.want) != 0) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			for _, want := range c.want {
				if !errors.Is(err, want) {
					t.Errorf("err = %v, want it to wrap %v", err, want)
				}
			}
			for _, text := range c.text {
				if !strings.Contains(fmt.Sprint(err), text) {
					t.Errorf("err = %v, want it to say %q", err, text)
				}
			}
			if got := fmt.Sprint(err); strings.Contains(got, long[:201]) || strings.Contains(got, "Reading lists") ||
				strings.Contains(got, "first") {
				t.Errorf("err holds more than the last line, cut to 200 bytes: %v", err)
			}
			if len(m.execs) != c.execs {
				t.Errorf("Exec calls = %q, want %d", m.execs, c.execs)
			}
			if len(m.ran(selfupdate.Pkexec)) != 1 {
				t.Errorf("pkexec calls = %q", m.ran(selfupdate.Pkexec))
			}
			gone(t, m.lastFile)
		})
	}
}

// The package manager runs as root and cannot be stopped: when it ends with 0
// the update is installed, even if the context ended meanwhile.
func TestPackageApplyFinishedAfterTheContextEnded(t *testing.T) {
	t.Parallel()
	s, _, m := packaged(t, packageFeed(t), "deb")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.pkexec = func(context.Context, string) ([]byte, int, error) {
		cancel()
		return nil, 0, nil
	}
	checkVersion(t, s, "0.2.0")
	if installed, err := s.Apply(ctx); !installed || err != nil {
		t.Errorf("Apply = %v, %v; want true, nil", installed, err)
	}
	if !slices.Equal(m.execs, []string{systemExe}) {
		t.Errorf("Exec calls = %q", m.execs)
	}
}

// --- failing closed ------------------------------------------------------------

func ranNothing(t *testing.T, m *fakeSystem) {
	t.Helper()
	if got := m.ran(selfupdate.Pkexec); len(got) != 0 || len(m.execs) != 0 {
		t.Errorf("pkexec %q, Exec %q; want nothing run", got, m.execs)
	}
}

func TestPackageDigestMismatch(t *testing.T) {
	t.Parallel()
	for name, served := range map[string]string{
		"replaced":          "!<arch>\nmalicious",
		"truncated":         debBytes[:4],
		"extended":          debBytes + "x",
		"empty":             "",
		"the other package": rpmBytes,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := packageFeed(t)
			f.put(selfupdate.DebAsset, served)
			s, _, m := packaged(t, f, "deb")
			checkVersion(t, s, "0.2.0")
			if installed, err := s.Apply(context.Background()); installed || !errors.Is(err, selfupdate.ErrChecksum) {
				t.Errorf("Apply = %v, %v; want false, ErrChecksum", installed, err)
			}
			ranNothing(t, m)
		})
	}
}

// Nothing is left in the temporary directory when nothing is run either.
// Not parallel: the temporary directory is set for the process.
func TestPackageApplyLeavesNoDirectory(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp) // Windows
	for name, c := range map[string]struct {
		change func(*feed)
		ctx    func() context.Context
		text   string
	}{
		"a wrong payload": {change: func(f *feed) { f.put(selfupdate.DebAsset, "other") }},
		"the download fails": {change: func(f *feed) { f.set(func() { delete(f.files, selfupdate.DebAsset) }) },
			text: "selfupdate: download: "},
		"the context has ended": {ctx: func() context.Context {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx
		}, text: "selfupdate: download: "},
	} {
		f := packageFeed(t)
		s, _, m := packaged(t, f, "deb")
		checkVersion(t, s, "0.2.0")
		if c.change != nil {
			c.change(f)
		}
		ctx := context.Background()
		if c.ctx != nil {
			ctx = c.ctx()
		}
		installed, err := s.Apply(ctx)
		if installed || err == nil || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: Apply = %v, %v", name, installed, err)
		}
		ranNothing(t, m)
		if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
			t.Errorf("%s: left %v (%v)", name, left, err)
		}
	}
}

// A release that cannot be verified for this format is not installed, whatever
// else it holds.
func TestPackageUnverifiableRelease(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*feed)
		check  error // nil: any error
		apply  error
	}{
		"no .deb among the other assets": {func(f *feed) { f.remove(selfupdate.DebAsset) }, nil, selfupdate.ErrNoRelease},
		"no SHA256SUMS": {func(f *feed) { f.remove(selfupdate.ChecksumAsset) },
			selfupdate.ErrNoChecksum, selfupdate.ErrNoRelease},
		"no line for the .deb": {func(f *feed) {
			f.put(selfupdate.ChecksumAsset, sum(debBytes)+"  old_"+selfupdate.DebAsset+"\n"+
				sum(rpmBytes)+"  "+selfupdate.RpmAsset+"\n")
		}, selfupdate.ErrNoChecksum, selfupdate.ErrNoRelease},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := packageFeed(t)
			c.change(f)
			s, _, m := packaged(t, f, "deb")
			v, err := s.Check(context.Background())
			if v != "" || err == nil || (c.check != nil && !errors.Is(err, c.check)) {
				t.Fatalf("Check = %q, %v; want an error", v, err)
			}
			if installed, err := s.Apply(context.Background()); installed || !errors.Is(err, c.apply) {
				t.Errorf("Apply = %v, %v; want false, %v", installed, err, c.apply)
			}
			ranNothing(t, m)
		})
	}

	// a digest too short to be a SHA-256 is refused at the latest before the download
	t.Run("a short digest", func(t *testing.T) {
		t.Parallel()
		f := packageFeed(t)
		f.put(selfupdate.ChecksumAsset, "abcd  "+selfupdate.DebAsset+"\n")
		s, _, m := packaged(t, f, "deb")
		_, checkErr := s.Check(context.Background())
		installed, err := s.Apply(context.Background())
		if installed || err == nil || (checkErr == nil && !errors.Is(err, selfupdate.ErrNoChecksum)) {
			t.Errorf("Check %v, Apply = %v, %v; want ErrNoChecksum", checkErr, installed, err)
		}
		ranNothing(t, m)
		if slices.Contains(f.asked(), "GET /asset/"+selfupdate.DebAsset) {
			t.Error("an unverifiable package was downloaded")
		}
	})
}

func TestPackageBeforeACheck(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := installedAs("deb", systemExe)
	unbound := newUpdater(t, linuxOptions(systemExe, m))
	if installed, err := unbound.Apply(ctx); installed || !errors.Is(err, selfupdate.ErrNotBound) {
		t.Errorf("Apply before Bind = %v, %v", installed, err)
	}
	if err := unbound.Download(ctx); !errors.Is(err, selfupdate.ErrNotBound) {
		t.Errorf("Download before Bind = %v", err)
	}
	ranNothing(t, m)

	f := packageFeed(t)
	s, _, m := packaged(t, f, "deb")
	if installed, err := s.Apply(ctx); installed || !errors.Is(err, selfupdate.ErrNoRelease) {
		t.Errorf("Apply before a check = %v, %v; want false, ErrNoRelease", installed, err)
	}
	checkVersion(t, s, "0.2.0")
	// the swap of the portable copy is not for a package's file
	if err := s.Download(ctx); !errors.Is(err, selfupdate.ErrNotInPlace) {
		t.Errorf("Download = %v, want ErrNotInPlace", err)
	}
	f.set(func() { f.tag = "v0.1.0" })
	checkVersion(t, s, "")
	if installed, err := s.Apply(ctx); installed || !errors.Is(err, selfupdate.ErrNoRelease) {
		t.Errorf("Apply with nothing newer = %v, %v; want false, ErrNoRelease", installed, err)
	}
	ranNothing(t, m)
	if slices.Contains(f.asked(), "GET /asset/"+selfupdate.DebAsset) {
		t.Error("the package was downloaded")
	}
}

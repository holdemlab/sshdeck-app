package repocheck_test

// The release and build scripts, run for real in a temporary copy of the
// repository with fake tools on PATH: nothing is built, tagged or uploaded and
// nothing leaves the machine.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// sandbox is a temporary repository root with scripts and fake tools.
type sandbox struct {
	t    *testing.T
	root string
	log  string // one line per call of a fake: "name args"
}

func newSandbox(t *testing.T, scripts ...string) *sandbox {
	t.Helper()
	s := &sandbox{t: t, root: t.TempDir()}
	s.log = filepath.Join(t.TempDir(), "calls.log")
	for _, name := range scripts {
		s.write("scripts/"+name, read(t, "scripts/"+name))
	}
	return s
}

func (s *sandbox) write(path, content string) {
	s.t.Helper()
	full := filepath.Join(s.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

// fake is a tool that logs its call and then runs body.
func (s *sandbox) fake(name, body string) {
	s.t.Helper()
	s.write("fakes/"+name, "#!/bin/sh\necho \""+name+" $*\" >>\"$FAKE_LOG\"\n"+body+"\n")
}

func (s *sandbox) run(env []string, script string, args ...string) (stdout, stderr string, exit int) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{filepath.Join("scripts", script)}, args...)...)
	cmd.Dir = s.root
	cmd.Env = append([]string{"PATH=" + filepath.Join(s.root, "fakes") + ":/usr/bin:/bin", "HOME=" + s.root,
		"FAKE_LOG=" + s.log, "FAKE_ROOT=" + s.root}, env...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	var failed *exec.ExitError
	if err != nil && !errors.As(err, &failed) {
		s.t.Fatal(err)
	}
	return out.String(), errs.String(), cmd.ProcessState.ExitCode()
}

// calls are the logged calls of the fakes whose line starts with prefix.
func (s *sandbox) calls(prefix string) []string {
	s.t.Helper()
	b, err := os.ReadFile(s.log)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" && strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return out
}

// files are the paths under the sandbox root.
func (s *sandbox) files() []string {
	s.t.Helper()
	var out []string
	err := filepath.WalkDir(s.root, func(p string, d fs.DirEntry, err error) error {
		out = append(out, p)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// --- publish-release.sh ------------------------------------------------------

var assets = []string{
	"sshdeck-app_darwin_universal.dmg", "sshdeck-app_darwin_universal.zip", "sshdeck-app_linux_amd64.deb",
	"sshdeck-app_linux_amd64.rpm", "sshdeck-app_linux_amd64.tar.gz", "sshdeck-app_windows_amd64.zip",
	"sshdeck-app_windows_amd64_setup.exe", "update_linux_amd64", "update_windows_amd64.exe",
} // in byte order, the order of SHA256SUMS

// release is a sandbox with the nine assets in dist, a fake gh and a fake git
// for auto-tag.sh.
func release(t *testing.T) *sandbox {
	t.Helper()
	s := newSandbox(t, "publish-release.sh", "auto-tag.sh")
	for _, a := range assets {
		s.write("dist/"+a, "content of "+a)
	}
	s.write("dist/notes.txt", "not an asset")
	s.fake("gh", `case "$1 $2" in
"release view") exit "${FAKE_VIEW:-1}" ;;
"release upload") exit "${FAKE_UPLOAD:-0}" ;;
esac`)
	s.fake("git", `case "$1" in
tag) printf '%s' "$FAKE_TAGS" ;;
log) case "$*" in *%s*) echo "$FAKE_SUBJECT" ;; esac ;;
rev-parse) case "$*" in *--show-toplevel*) echo "$FAKE_ROOT" ;; *) echo 0123456789abcdef ;; esac ;;
esac`)
	return s
}

func (s *sandbox) publish(env []string, args ...string) (output string, exit int) {
	s.t.Helper()
	out, errs, code := s.run(append([]string{"GH_TOKEN=test-token"}, env...), "publish-release.sh", args...)
	return out + errs, code
}

func (s *sandbox) sums() string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.root, "dist", "SHA256SUMS"))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(b)
}

func wantSums() string {
	var b strings.Builder
	for _, a := range assets {
		fmt.Fprintf(&b, "%x  %s\n", sha256.Sum256([]byte("content of "+a)), a)
	}
	return b.String()
}

// uploaded checks that there was one upload of the ten files, and nothing else.
func (s *sandbox) uploaded(tag string) {
	s.t.Helper()
	up := s.calls("gh release upload ")
	if len(up) != 1 {
		s.t.Fatalf("uploads = %v", up)
	}
	args := strings.Fields(up[0])[3:]
	if args[0] != tag || !slices.Contains(args, "--clobber") {
		s.t.Errorf("upload = %v", args)
	}
	var names []string
	for _, a := range args[1:] {
		if a != "--clobber" {
			names = append(names, filepath.Base(a))
		}
	}
	if want := sorted(append(slices.Clone(assets), "SHA256SUMS")); !slices.Equal(sorted(names), want) {
		s.t.Errorf("uploaded %v\nwant %v", names, want)
	}
}

func TestPublishUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{}, {"0.2.0"}, {"0.2.0", "dist", "extra"}, {"v0.2.0", "dist"}, {"0.2", "dist"}, {"0.2.0-rc1", "dist"},
		{"0.2.0; echo x", "dist"}, {"", "dist"},
	} {
		t.Run(strings.Join(args, ","), func(t *testing.T) {
			t.Parallel()
			s := release(t)
			if out, code := s.publish(nil, args...); code != 2 {
				t.Errorf("exit %d, want 2: %s", code, out)
			}
			if got := s.calls("gh "); len(got) != 0 {
				t.Errorf("gh was called: %v", got)
			}
			if _, err := os.Stat(filepath.Join(s.root, "dist", "SHA256SUMS")); err == nil {
				t.Error("SHA256SUMS was written")
			}
		})
	}
}

func TestPublishMissingAssets(t *testing.T) {
	t.Parallel()
	s := release(t)
	missing := []string{"sshdeck-app_darwin_universal.dmg", "update_windows_amd64.exe"}
	for _, m := range missing {
		if err := os.Remove(filepath.Join(s.root, "dist", m)); err != nil {
			t.Fatal(err)
		}
	}
	out, code := s.publish(nil, "0.2.0", "dist")
	if code != 1 {
		t.Errorf("exit %d, want 1: %s", code, out)
	}
	contains(t, "output", out, missing...)
	if got := s.calls("gh "); len(got) != 0 {
		t.Errorf("gh was called: %v", got)
	}
}

func TestPublishDryRun(t *testing.T) {
	t.Parallel()
	s := release(t)
	s.write("dist/SHA256SUMS", "stale\n")
	out, _, code := s.run([]string{"DRY_RUN=1"}, "publish-release.sh", "0.2.0", "dist") // no GH_TOKEN
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	contains(t, "output", out, append([]string{"would publish v0.2.0", "SHA256SUMS"}, assets...)...)
	lacks(t, "output", out, "notes.txt")
	if got := s.calls("gh "); len(got) != 0 {
		t.Errorf("gh was called: %v", got)
	}
	if got := s.sums(); got != wantSums() {
		t.Errorf("SHA256SUMS:\n%s\nwant:\n%s", got, wantSums())
	}
}

func TestPublishNewRelease(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ version, tags, subject string }{
		"the first release": {"0.1.0", "", "feat: everything"},
		"a feature":         {"0.2.0", "v0.1.0\n", "feat: more"},
		"a fix":             {"0.1.1", "v0.1.0\n", "fix(update): less"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := release(t)
			outer := filepath.Join(s.root, "outer_output")
			s.write("outer_output", "")
			out, code := s.publish([]string{"FAKE_TAGS=" + c.tags, "FAKE_SUBJECT=" + c.subject, "GITHUB_OUTPUT=" + outer},
				c.version, "dist")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, out)
			}
			create := s.calls("gh release create v" + c.version + " ")
			if len(create) != 1 {
				t.Fatalf("gh calls = %v", s.calls("gh "))
			}
			all := s.calls("gh ")
			if slices.Index(all, create[0]) > slices.Index(all, s.calls("gh release upload ")[0]) {
				t.Errorf("uploaded before the release exists: %v", all)
			}
			s.uploaded("v" + c.version)
			if got := s.sums(); got != wantSums() {
				t.Errorf("SHA256SUMS:\n%s", got)
			}
			if b, err := os.ReadFile(outer); err != nil || len(b) != 0 {
				t.Errorf("the step's GITHUB_OUTPUT was written: %q %v", b, err)
			}
		})
	}
}

// Tags cannot be moved: a re-run of the job only uploads what failed.
func TestPublishExistingRelease(t *testing.T) {
	t.Parallel()
	s := release(t)
	out, code := s.publish([]string{"FAKE_VIEW=0", "FAKE_TAGS=v0.2.0\n"}, "0.2.0", "dist")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if got := s.calls("gh release create"); len(got) != 0 {
		t.Errorf("created again: %v", got)
	}
	s.uploaded("v0.2.0")
}

func TestPublishFailures(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		env     []string
		uploads int
	}{
		"another tag than asked": {[]string{"FAKE_TAGS="}, 0},
		"no release is due":      {[]string{"FAKE_TAGS=v0.1.0\n", "FAKE_SUBJECT=docs: words"}, 0},
		"the upload fails":       {[]string{"FAKE_VIEW=0", "FAKE_UPLOAD=1"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := release(t)
			if out, code := s.publish(c.env, "0.2.0", "dist"); code != 1 {
				t.Errorf("exit %d, want 1: %s", code, out)
			}
			if got := s.calls("gh release upload"); len(got) != c.uploads {
				t.Errorf("uploads = %v", got)
			}
		})
	}
}

// --- package.sh --------------------------------------------------------------

// packaging is a sandbox for package.sh with build tools that do nothing.
func packaging(t *testing.T) *sandbox {
	t.Helper()
	s := newSandbox(t, "package.sh", "build-linux.sh")
	for _, tool := range []string{"go", "npm", "makensis", "lipo", "codesign", "ditto", "xattr"} {
		s.fake(tool, "exit 0")
	}
	return s
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

func TestPackageUsage(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		env  []string
		args []string
	}{
		"no target":      {[]string{"VERSION=1.2.3"}, nil},
		"unknown target": {[]string{"VERSION=1.2.3"}, []string{"android"}},
		"two targets":    {[]string{"VERSION=1.2.3"}, []string{"linux", "windows"}},
		"no version":     {nil, []string{"linux"}},
		"empty version":  {[]string{"VERSION="}, []string{"windows"}},
		"short version":  {[]string{"VERSION=1.2"}, []string{"linux"}},
		"v prefix":       {[]string{"VERSION=v1.2.3"}, []string{"darwin"}},
		"injection":      {[]string{"VERSION=1.2.3 -X main.x=y"}, []string{"linux"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := packaging(t)
			before := s.files()
			_, errs, code := s.run(c.env, "package.sh", c.args...)
			if code != 2 || !strings.Contains(errs, "usage") {
				t.Errorf("exit %d, stderr %q; want 2 and the usage", code, errs)
			}
			if got := s.files(); !slices.Equal(got, before) {
				t.Errorf("something was written: %v", got)
			}
			if got := s.calls(""); len(got) != 0 {
				t.Errorf("tools ran: %v", got)
			}
		})
	}
}

// Exit code 3: a tool or the host is missing, and the last line says which.
func TestPackageMissingTools(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"linux", "windows"} {
		t.Run(target+" without the CLI", func(t *testing.T) {
			t.Parallel()
			s := packaging(t)
			_, errs, code := s.run([]string{"VERSION=1.2.3"}, "package.sh", target)
			if code != 3 || !strings.Contains(lastLine(errs), "install-wails3.sh") {
				t.Errorf("exit %d, stderr %q", code, errs)
			}
		})
	}
	t.Run("darwin on Linux", func(t *testing.T) {
		t.Parallel()
		s := packaging(t)
		s.write(".tools/bin/wails3", "#!/bin/sh\n")
		_, errs, code := s.run([]string{"VERSION=1.2.3"}, "package.sh", "darwin")
		if code != 3 || !strings.Contains(strings.ToLower(lastLine(errs)), "mac") {
			t.Errorf("exit %d, stderr %q", code, errs)
		}
	})
	t.Run("windows without makensis", func(t *testing.T) {
		t.Parallel()
		if _, err := exec.LookPath("makensis"); err == nil {
			t.Skip("makensis is installed")
		}
		s := packaging(t)
		s.write(".tools/bin/wails3", "#!/bin/sh\n")
		if err := os.Remove(filepath.Join(s.root, "fakes", "makensis")); err != nil {
			t.Fatal(err)
		}
		_, errs, code := s.run([]string{"VERSION=1.2.3"}, "package.sh", "windows")
		if code != 3 || !strings.Contains(lastLine(errs), "makensis") {
			t.Errorf("exit %d, stderr %q", code, errs)
		}
	})
}

// --- build-linux.sh ----------------------------------------------------------

func TestBuildLinuxVersion(t *testing.T) {
	t.Parallel()
	const stamp = "-ldflags=-w -s -X github.com/holdemlab/sshdeck-app/internal/app.Version=1.2.3 "
	for name, c := range map[string]struct {
		env  []string
		want string
	}{
		"stamped":   {[]string{"VERSION=1.2.3"}, stamp},
		"unstamped": {nil, "-ldflags=-w -s -o "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := packaging(t)
			if _, errs, code := s.run(c.env, "build-linux.sh"); code != 0 {
				t.Fatalf("exit %d: %s", code, errs)
			}
			build := s.calls("go build ")
			if len(build) != 1 || !strings.Contains(build[0], c.want) {
				t.Errorf("go build calls = %v, want %q", build, c.want)
			}
		})
	}
	for _, v := range []string{"1.2", "v1.2.3", "1.2.3 -X main.x=y", "1.2.3;true", "latest"} {
		t.Run("refused "+v, func(t *testing.T) {
			t.Parallel()
			s := packaging(t)
			_, errs, code := s.run([]string{"VERSION=" + v}, "build-linux.sh")
			if code != 2 || !strings.Contains(errs, "usage") {
				t.Errorf("exit %d, stderr %q; want 2 and the usage", code, errs)
			}
			if got := s.calls(""); len(got) != 0 {
				t.Errorf("something was built: %v", got)
			}
		})
	}
}

// --- test.sh -----------------------------------------------------------------

// runner is a sandbox for test.sh whose tools only log.
func runner(t *testing.T, gofmt string) *sandbox {
	t.Helper()
	all := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(root, "scripts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		all[e.Name()] = true
	}
	s := newSandbox(t, slices.Sorted(maps.Keys(all))...)
	s.write("frontend/package.json", "{}")
	for _, tool := range []string{"go", "npm", "python3"} {
		s.fake(tool, "exit 0")
	}
	s.fake("gofmt", "printf '"+gofmt+"'")
	return s
}

func passed(out string) []string {
	var lanes []string
	for _, l := range strings.Split(out, "\n") {
		if name, ok := strings.CutPrefix(l, "PASS "); ok {
			lanes = append(lanes, name)
		}
	}
	return lanes
}

func TestRunnerLanes(t *testing.T) {
	t.Parallel()
	s := runner(t, `frontend/node_modules/x/y.go\n`) // not ours
	out, errs, code := s.run(nil, "test.sh")
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errs)
	}
	if got := strings.Join(passed(out), " "); got != "static go web cross native e2e" {
		t.Errorf("all ran %q", got)
	}
	contains(t, "calls", strings.Join(s.calls("go "), "\n"), "go mod tidy -diff")
	lacks(t, "calls", strings.Join(s.calls("go "), "\n"), "govulncheck")
	contains(t, "test.sh", read(t, "scripts/test.sh"), "parallel static go web", "parallel cross native e2e",
		"bash -n", "sh -n scripts/auto-tag.sh", ".github/workflows/ci.yml")
}

func TestRunnerStaticFails(t *testing.T) {
	t.Parallel()
	s := runner(t, `internal/app/bad.go\n`)
	out, errs, code := s.run(nil, "test.sh", "static")
	if code != 1 || !strings.Contains(out, "FAIL static") || !strings.Contains(out+errs, "internal/app/bad.go") {
		t.Errorf("exit %d: %s%s", code, out, errs)
	}
}

func TestRunnerVuln(t *testing.T) {
	t.Parallel()
	s := runner(t, "")
	out, errs, code := s.run(nil, "test.sh", "vuln")
	if code != 0 || strings.Join(passed(out), " ") != "vuln" {
		t.Fatalf("exit %d: %s%s", code, out, errs)
	}
	want := []string{"go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 . ./internal/..."}
	if got := s.calls("go "); !slices.Equal(got, want) {
		t.Errorf("calls = %v", got)
	}
}

func TestRunnerUsage(t *testing.T) {
	t.Parallel()
	s := runner(t, "")
	_, errs, code := s.run(nil, "test.sh", "everything")
	if code != 2 || !strings.Contains(errs, "[all|static|go|web|cross|native|e2e|android|vuln]") {
		t.Errorf("exit %d, stderr %q", code, errs)
	}
	if got := s.calls(""); len(got) != 0 {
		t.Errorf("tools ran: %v", got)
	}
}

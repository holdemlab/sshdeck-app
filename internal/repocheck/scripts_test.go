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
	"regexp"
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

const apk = "sshdeck-app_android_arm64.apk"

// wantSums is SHA256SUMS of the nine assets, after those given first.
func wantSums(first ...string) string {
	var b strings.Builder
	for _, a := range append(first, assets...) {
		fmt.Fprintf(&b, "%x  %s\n", sha256.Sum256([]byte("content of "+a)), a)
	}
	return b.String()
}

// uploaded checks that there was one upload of the nine assets, the extra ones
// and SHA256SUMS, and nothing else.
func (s *sandbox) uploaded(tag string, extra ...string) {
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
	if want := sorted(append(append(slices.Clone(assets), extra...), "SHA256SUMS")); !slices.Equal(sorted(names), want) {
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

// The APK is optional: with it there are eleven files, without it the release
// says so and goes out with ten.
func TestPublishAndroidAPK(t *testing.T) {
	t.Parallel()
	const notice = "no Android APK in this release"
	for name, present := range map[string]bool{"with": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := release(t)
			var extra []string
			if present {
				extra = []string{apk}
				s.write("dist/"+apk, "content of "+apk)
			}
			env := []string{"GH_TOKEN=test-token", "FAKE_TAGS=v0.2.0\n", "FAKE_VIEW=0"}
			out, errs, code := s.run(env, "publish-release.sh", "0.2.0", "dist")
			if code != 0 {
				t.Fatalf("exit %d: %s%s", code, out, errs)
			}
			if strings.Contains(errs, notice) == present {
				t.Errorf("stderr = %q", errs)
			}
			s.uploaded("v0.2.0", extra...)
			if got := s.sums(); got != wantSums(extra...) {
				t.Errorf("SHA256SUMS:\n%s\nwant:\n%s", got, wantSums(extra...))
			}
			dry, _, code := s.run([]string{"DRY_RUN=1"}, "publish-release.sh", "0.2.0", "dist")
			if code != 0 || strings.Contains(dry, apk) != present {
				t.Errorf("dry run: exit %d, %q", code, dry)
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
		"no target":           {[]string{"VERSION=1.2.3"}, nil},
		"unknown target":      {[]string{"VERSION=1.2.3"}, []string{"ios"}},
		"android, no version": {nil, []string{"android"}},
		"two targets":         {[]string{"VERSION=1.2.3"}, []string{"linux", "windows"}},
		"no version":          {nil, []string{"linux"}},
		"empty version":       {[]string{"VERSION="}, []string{"windows"}},
		"short version":       {[]string{"VERSION=1.2"}, []string{"linux"}},
		"v prefix":            {[]string{"VERSION=v1.2.3"}, []string{"darwin"}},
		"injection":           {[]string{"VERSION=1.2.3 -X main.x=y"}, []string{"linux"}},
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

// --- build-android.sh --------------------------------------------------------

// droid is a sandbox for build-android.sh with an SDK, an NDK and a Gradle that
// only make the files the script looks for.
func droid(t *testing.T) (*sandbox, []string) {
	t.Helper()
	s := newSandbox(t, "build-android.sh")
	s.fake("go", "exit 0")
	s.fake("npm", "exit 0")
	s.write("ndk/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android21-clang", "#!/bin/sh\n")
	s.write("build/android/gradlew", `#!/bin/sh
echo "gradlew $*" >>"$FAKE_LOG"
mkdir -p app/build/outputs/apk/release app/build/outputs/apk/debug
echo apk >app/build/outputs/apk/release/app-release.apk
echo apk >app/build/outputs/apk/debug/app-debug.apk`)
	for _, dir := range []string{"sdk", "jdk"} {
		s.write(dir+"/keep", "")
	}
	return s, []string{"ANDROID_HOME=" + filepath.Join(s.root, "sdk"), "ANDROID_NDK_HOME=" + filepath.Join(s.root, "ndk"),
		"JAVA_HOME=" + filepath.Join(s.root, "jdk")}
}

func TestBuildAndroidVersion(t *testing.T) {
	t.Parallel()
	const unset = "-" // VERSION is not in the environment at all
	const stamped = "-ldflags=-w -s -X github.com/holdemlab/sshdeck-app/internal/app.Version="
	for name, c := range map[string]struct {
		version, ldflags, gradle string
		args                     []string
	}{
		"unstamped":      {unset, "-ldflags=-w -s -o ", "gradlew --quiet assembleRelease", nil},
		"empty is unset": {"", "-ldflags=-w -s -o ", "gradlew --quiet assembleRelease", nil},
		"stamped": {"1.2.3", stamped + "1.2.3 -o ",
			"gradlew --quiet -PappVersionName=1.2.3 -PappVersionCode=1002003 assembleRelease", nil},
		"stamped debug": {"0.10.7", stamped + "0.10.7 -o ",
			"gradlew --quiet -PappVersionName=0.10.7 -PappVersionCode=10007 assembleDebug", []string{"--debug"}},
		"the largest": {"2099.999.999", stamped + "2099.999.999 -o ",
			"gradlew --quiet -PappVersionName=2099.999.999 -PappVersionCode=2099999999 assembleRelease", nil},
		"leading zeros are decimal": {"1.08.09", stamped + "1.08.09 -o ",
			"gradlew --quiet -PappVersionName=1.08.09 -PappVersionCode=1008009 assembleRelease", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, env := droid(t)
			if c.version != unset {
				env = append(env, "VERSION="+c.version)
			}
			out, errs, code := s.run(env, "build-android.sh", c.args...)
			if code != 0 {
				t.Fatalf("exit %d: %s%s", code, out, errs)
			}
			if build := s.calls("go build "); len(build) != 1 || !strings.Contains(build[0], c.ldflags) {
				t.Errorf("go build calls = %v, want %q", build, c.ldflags)
			}
			if got := s.calls("gradlew "); !slices.Equal(got, []string{c.gradle}) {
				t.Errorf("gradle calls = %v, want %q", got, c.gradle)
			}
		})
	}
	// the version is checked before anything, the SDK included
	for _, v := range []string{"1.2", "v1.2.3", "1.2.3-rc1", "1.2.3 -X main.x=y", "1.2.3;true", "latest",
		"1.1000.0", "1.0.1000", "2100.0.0"} {
		t.Run("refused "+v, func(t *testing.T) {
			t.Parallel()
			s, _ := droid(t)
			before := s.files()
			_, errs, code := s.run([]string{"VERSION=" + v, "ANDROID_HOME=" + filepath.Join(s.root, "none")},
				"build-android.sh")
			if code != 2 || !strings.Contains(errs, "usage") {
				t.Errorf("exit %d, stderr %q; want 2 and the usage", code, errs)
			}
			if got := s.calls(""); len(got) != 0 || !slices.Equal(s.files(), before) {
				t.Errorf("something ran or was written: %v", got)
			}
		})
	}
}

// --- package.sh android ------------------------------------------------------

var digest = strings.Repeat("0123456789abcdef", 4)

const storePassword, keyPassword = "store-secret-1", "key-secret-2"

// signer is the output of apksigner for one signer.
func signer(n int, sha256 string) string {
	return fmt.Sprintf("Signer #%d certificate DN: CN=x\nSigner #%[1]d certificate SHA-256 digest: %s\n"+
		"Signer #%[1]d certificate SHA-1 digest: 00ff\nSigner #%[1]d public key SHA-256 digest: %s\n",
		n, sha256, strings.Repeat("f", 64))
}

// badging is the first lines of "aapt2 dump badging".
func badging(version string) string {
	return "package: name='io.github.holdemlab.sshdeck' versionCode='1002003' versionName='" + version +
		"' platformBuildVersionName='16'\nminSdkVersion:'35'\n"
}

const debugAPK = "the debug-signed apk"

// signable is a sandbox for package.sh android: a built APK, a fake apksigner
// and aapt2, and an environment with everything the signing needs. Whatever
// could build something only logs that it ran. There is no wails3 CLI.
func signable(t *testing.T) (*sandbox, map[string]string) {
	t.Helper()
	s := newSandbox(t, "package.sh")
	for _, tool := range []string{"go", "npm", "gradle"} {
		s.fake(tool, "exit 0")
	}
	s.write("scripts/build-android.sh", `echo "build-android" >>"$FAKE_LOG"`)
	s.write("build/android/gradlew", "#!/bin/sh\necho gradlew >>\"$FAKE_LOG\"\n")
	s.write("bin/sshdeck.apk", debugAPK)
	s.write("release.keystore", "key")
	// 9 sorts after 36 as text: the newest version is meant
	for _, tool := range []string{"apksigner", "aapt2"} {
		s.write("sdk/build-tools/9.0.0/"+tool, "#!/bin/sh\necho old-"+tool+" >>\"$FAKE_LOG\"\nexit 1\n")
	}
	s.write("sdk/build-tools/36.0.0/aapt2", `#!/bin/sh
echo "aapt2 $*" >>"$FAKE_LOG"
cat "$FAKE_ROOT/badging"
exit "${FAKE_AAPT:-0}"`)
	// signing writes a marked copy to --out; verifying keeps what it was shown
	s.write("sdk/build-tools/36.0.0/apksigner", `#!/bin/sh
echo "apksigner $*" >>"$FAKE_LOG"
for last; do :; done
if [ "$1" = sign ]; then
  printf '%s %s' "$ANDROID_KEYSTORE_PASSWORD" "$ANDROID_KEY_PASSWORD" >"$FAKE_ROOT/passwords"
  out=
  while [ $# -gt 1 ]; do
    [ "$1" = --out ] && out=$2
    shift
  done
  { printf 'signed: '; cat "$last"; } >"$out"
  exit "${FAKE_SIGN:-0}"
fi
cat "$last" >"$FAKE_ROOT/verified"
cat "$FAKE_ROOT/certs"
exit "${FAKE_VERIFY:-0}"`)
	s.write("certs", signer(1, digest))
	s.write("badging", badging("1.2.3"))
	colons := []string{}
	for i := 0; i < len(digest); i += 2 {
		colons = append(colons, strings.ToUpper(digest[i:i+2]))
	}
	return s, map[string]string{
		"VERSION": "1.2.3", "ANDROID_HOME": filepath.Join(s.root, "sdk"), "TMPDIR": t.TempDir(),
		"ANDROID_KEYSTORE_FILE":     filepath.Join(s.root, "release.keystore"),
		"ANDROID_KEYSTORE_PASSWORD": storePassword, "ANDROID_KEY_ALIAS": "sshdeck", "ANDROID_KEY_PASSWORD": keyPassword,
		"ANDROID_CERT_SHA256": strings.Join(colons, ":"), // as keytool prints it
	}
}

// android runs package.sh android. No password may show in the output or in a
// command line, and nothing may stay in the temporary directory.
func (s *sandbox) android(env map[string]string) (stdout, stderr string, exit int) {
	s.t.Helper()
	var list []string
	for name, v := range env {
		list = append(list, name+"="+v)
	}
	stdout, stderr, exit = s.run(list, "package.sh", "android")
	for _, secret := range []string{storePassword, keyPassword} {
		if strings.Contains(stdout+stderr+strings.Join(s.calls(""), "\n"), secret) {
			s.t.Error("a password is in the output or in a command line")
		}
	}
	if left, err := os.ReadDir(env["TMPDIR"]); err != nil || len(left) != 0 {
		s.t.Errorf("left in the temporary directory: %v (%v)", left, err)
	}
	return stdout, stderr, exit
}

func (s *sandbox) content(path string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(s.root, path))
	return string(b), err == nil
}

// It signs the APK that was built, and builds nothing.
func TestPackageAndroid(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*sandbox, map[string]string){
		"as keytool prints the digest": func(*sandbox, map[string]string) {},
		"a plain digest":               func(_ *sandbox, env map[string]string) { env["ANDROID_CERT_SHA256"] = digest },
		"one signer named twice":       func(s *sandbox, _ map[string]string) { s.write("certs", signer(1, digest)+signer(2, digest)) },
		"the SDK in the home directory": func(s *sandbox, env map[string]string) {
			delete(env, "ANDROID_HOME")
			if err := os.MkdirAll(filepath.Join(s.root, "Android"), 0o755); err != nil {
				s.t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(s.root, "sdk"), filepath.Join(s.root, "Android", "Sdk")); err != nil {
				s.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, env := signable(t)
			change(s, env)
			out, errs, code := s.android(env)
			if code != 0 {
				t.Fatalf("exit %d: %s%s", code, out, errs)
			}
			if out != "dist/"+apk+"\n" {
				t.Errorf("stdout = %q, want the one path", out)
			}
			calls := s.calls("")
			if len(calls) != 3 || calls[0] != "aapt2 dump badging bin/sshdeck.apk" {
				t.Fatalf("calls = %q, want the version check, sign and verify", calls)
			}
			sign := regexp.MustCompile("^apksigner sign --ks " + regexp.QuoteMeta(env["ANDROID_KEYSTORE_FILE"]) +
				" --ks-key-alias sshdeck --ks-pass env:ANDROID_KEYSTORE_PASSWORD --key-pass env:ANDROID_KEY_PASSWORD" +
				` --out (\S+) bin/sshdeck\.apk$`).FindStringSubmatch(calls[1])
			if sign == nil {
				t.Fatalf("sign call = %q", calls[1])
			}
			if !strings.HasPrefix(sign[1], env["TMPDIR"]+"/") {
				t.Errorf("signed into %q, want the temporary directory", sign[1])
			}
			if want := "apksigner verify --print-certs " + sign[1]; calls[2] != want {
				t.Errorf("verify call = %q, want %q", calls[2], want)
			}
			// apksigner reads the passwords from its environment
			if got, _ := s.content("passwords"); got != storePassword+" "+keyPassword {
				t.Error("apksigner did not get the passwords in its environment")
			}
			const signed = "signed: " + debugAPK
			for path, want := range map[string]string{"verified": signed, "dist/" + apk: signed, "bin/sshdeck.apk": debugAPK} {
				if got, _ := s.content(path); got != want {
					t.Errorf("%s = %q, want %q", path, got, want)
				}
			}
			if info, err := os.Stat(filepath.Join(s.root, "dist", apk)); err != nil || info.Mode().Perm() != 0o644 {
				t.Errorf("mode of the APK: %v %v", info, err)
			}
		})
	}
}

// Without the APK, the whole key or the tools nothing is signed or written.
func TestPackageAndroidMissing(t *testing.T) {
	t.Parallel()
	variable := func(name, value string) func(*sandbox, map[string]string) {
		return func(_ *sandbox, env map[string]string) { env[name] = value }
	}
	without := func(path string) func(*sandbox, map[string]string) {
		return func(s *sandbox, _ map[string]string) {
			if err := os.Remove(filepath.Join(s.root, path)); err != nil {
				s.t.Fatal(err)
			}
		}
	}
	type missing struct {
		change func(*sandbox, map[string]string)
		name   string
	}
	cases := map[string]missing{
		"no APK": {without("bin/sshdeck.apk"), "bin/sshdeck.apk: run scripts/build-android.sh"},
		// the newest build tools count, not an older directory that has the tool
		"no apksigner": {without("sdk/build-tools/36.0.0/apksigner"), "apksigner"},
		"no aapt2":     {without("sdk/build-tools/36.0.0/aapt2"), "aapt2"},
		"no SDK":       {variable("ANDROID_HOME", "/nonexistent"), "apksigner"},
	}
	for name, c := range map[string]struct{ variable, value string }{
		"no keystore":             {"ANDROID_KEYSTORE_FILE", ""},
		"a keystore not there":    {"ANDROID_KEYSTORE_FILE", "/nonexistent/release.keystore"},
		"a directory as keystore": {"ANDROID_KEYSTORE_FILE", "."},
		"no store password":       {"ANDROID_KEYSTORE_PASSWORD", ""},
		"no alias":                {"ANDROID_KEY_ALIAS", ""},
		"no key password":         {"ANDROID_KEY_PASSWORD", ""},
		"no digest":               {"ANDROID_CERT_SHA256", ""},
		"a short digest":          {"ANDROID_CERT_SHA256", digest[1:]},
		"a long digest":           {"ANDROID_CERT_SHA256", digest + "0"},
		"not hex":                 {"ANDROID_CERT_SHA256", "g" + digest[1:]},
	} {
		cases[name] = missing{variable(c.variable, c.value), c.variable}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, env := signable(t)
			c.change(s, env)
			before := s.files()
			out, errs, code := s.android(env)
			if code != 3 || lastLine(errs) != "missing "+c.name || out != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 3 and %q", code, out, errs, "missing "+c.name)
			}
			if got := s.calls(""); len(got) != 0 || !slices.Equal(s.files(), before) {
				t.Errorf("something ran or was written: %v", got)
			}
		})
	}
}

// Whatever fails, no APK is in dist: neither an earlier one nor the debug-signed
// input.
func TestPackageAndroidFailures(t *testing.T) {
	t.Parallel()
	const refused = "the signed APK does not have the expected certificate"
	const stale = "bin/sshdeck.apk is not version 1.2.3"
	other := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		certs, badging string
		env            map[string]string
		stderr         string
		signed         bool // whether it got as far as signing
	}{
		"aapt2 fails":               {env: map[string]string{"FAKE_AAPT": "1"}},
		"an older build":            {badging: badging("0.1.0"), stderr: stale},
		"a longer version":          {badging: badging("1.2.30"), stderr: stale},
		"a look-alike version":      {badging: badging("1x2x3"), stderr: stale},
		"the version on other line": {badging: badging("0.1.0") + "other: versionName='1.2.3'\n", stderr: stale},
		"no package line":           {badging: "versionName='1.2.3'\n", stderr: stale},
		"signing fails":             {env: map[string]string{"FAKE_SIGN": "1"}, signed: true},
		"not verified":              {env: map[string]string{"FAKE_VERIFY": "1"}, signed: true},
		"another key":               {certs: signer(1, other), stderr: refused, signed: true},
		"a second signer":           {certs: signer(1, digest) + signer(2, other), stderr: refused, signed: true},
		"unsigned":                  {certs: "DOES NOT VERIFY\n", stderr: refused, signed: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, env := signable(t)
			s.write("dist/"+apk, "an earlier APK")
			if c.certs != "" {
				s.write("certs", c.certs)
			}
			if c.badging != "" {
				s.write("badging", c.badging)
			}
			maps.Copy(env, c.env)
			out, errs, code := s.android(env)
			if code != 1 || out != "" || !strings.Contains(errs, c.stderr) {
				t.Errorf("exit %d, stdout %q, stderr %q; want 1 and %q", code, out, errs, c.stderr)
			}
			if got, ok := s.content("dist/" + apk); ok {
				t.Errorf("an APK is left in dist: %q", got)
			}
			if got := s.calls("apksigner sign "); (len(got) == 1) != c.signed {
				t.Errorf("sign calls = %v", got)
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

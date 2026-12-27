package repocheck_test

// CI, the release tag, the packaging assets, the wiring of the self-update and
// the documents: what only the text of the files can tell.

import (
	"crypto/sha256"
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type object = map[string]any

type workflow struct {
	On          object
	Permissions map[string]string
	Concurrency object
	Name        string
	Jobs        map[string]job
}

type job struct {
	RunsOn      string `yaml:"runs-on"`
	Needs       any
	If          string
	Timeout     int `yaml:"timeout-minutes"`
	Permissions any
	Outputs     map[string]string
	Env         object
	Steps       []step
}

type step struct {
	Uses string
	Run  string
	Env  object
	With object
}

func ci(t *testing.T) (string, workflow) {
	t.Helper()
	raw := read(t, ".github/workflows/ci.yml")
	var w workflow
	if err := yaml.Unmarshal([]byte(raw), &w); err != nil {
		t.Fatal(err)
	}
	return raw, w
}

func list(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, e := range v {
			out = append(out, fmt.Sprint(e))
		}
		return out
	}
	return nil
}

func sorted(s []string) []string { return slices.Sorted(slices.Values(s)) }

func (j job) runs() string {
	var b strings.Builder
	for _, s := range j.Steps {
		b.WriteString(s.Run + "\n")
	}
	return b.String()
}

func (j job) using(action string) (step, bool) {
	for _, s := range j.Steps {
		if strings.HasPrefix(s.Uses, action+"@") {
			return s, true
		}
	}
	return step{}, false
}

const gate = "version static go web desktop e2e vuln windows package-linux package-windows package-macos"

func TestCIWorkflow(t *testing.T) {
	t.Parallel()
	raw, w := ci(t)
	// The newest patch of the minor version that go.mod names.
	line := regexp.MustCompile(`(?m)^go (\d+\.\d+)\.\d+$`).FindStringSubmatch(read(t, "go.mod"))
	if line == nil || line[1] != "1.26" {
		t.Fatalf("go line of go.mod = %v, want 1.26.x", line)
	}
	setups := 0
	if w.Name != "CI" {
		t.Errorf("name = %q", w.Name)
	}
	if got := sorted(slices.Collect(maps.Keys(w.On))); !slices.Equal(got, []string{"pull_request", "push", "workflow_dispatch"}) {
		t.Errorf("on = %v", got)
	}
	for _, event := range []string{"pull_request", "push"} {
		m, _ := w.On[event].(object)
		if !slices.Equal(list(m["branches"]), []string{"master"}) {
			t.Errorf("on.%s.branches = %v", event, m["branches"])
		}
	}
	if !maps.Equal(w.Permissions, map[string]string{"contents": "read"}) {
		t.Errorf("permissions = %v", w.Permissions)
	}
	if got := w.Concurrency["group"]; got != "ci-${{ github.event_name }}-${{ github.event.pull_request.number || github.ref }}" {
		t.Errorf("concurrency.group = %v", got)
	}
	if got := w.Concurrency["cancel-in-progress"]; got != "${{ github.event_name == 'pull_request' }}" {
		t.Errorf("concurrency.cancel-in-progress = %v: releases on master are never cancelled", got)
	}

	jobs := map[string]struct{ runner, needs string }{
		"version": {"ubuntu-24.04", ""}, "static": {"ubuntu-24.04", ""}, "go": {"ubuntu-24.04", ""},
		"web": {"ubuntu-24.04", ""}, "desktop": {"ubuntu-24.04", "web"}, "e2e": {"ubuntu-24.04", "web"},
		"vuln": {"ubuntu-24.04", ""}, "windows": {"windows-latest", ""},
		"package-linux": {"ubuntu-24.04", "version"}, "package-windows": {"ubuntu-24.04", "version"},
		"package-macos": {"macos-latest", "version"},
		"checks":        {"ubuntu-24.04", gate}, "release": {"ubuntu-24.04", "checks version"},
	}
	if got, want := sorted(slices.Collect(maps.Keys(w.Jobs))), sorted(slices.Collect(maps.Keys(jobs))); !slices.Equal(got, want) {
		t.Fatalf("jobs = %v\nwant   %v", got, want)
	}
	for name, want := range jobs {
		j := w.Jobs[name]
		if j.RunsOn != want.runner {
			t.Errorf("%s runs on %q, want %q", name, j.RunsOn, want.runner)
		}
		if got := sorted(list(j.Needs)); !slices.Equal(got, sorted(strings.Fields(want.needs))) {
			t.Errorf("%s needs %v, want %s", name, got, want.needs)
		}
		if j.Timeout <= 0 {
			t.Errorf("%s has no timeout-minutes", name)
		}
		if name != "release" && j.Permissions != nil && strings.Contains(fmt.Sprint(j.Permissions), "write") {
			t.Errorf("%s has write permissions: %v", name, j.Permissions)
		}
		for _, s := range j.Steps {
			// a value from the event in a script is a script injection
			if strings.Contains(s.Run, "${{") {
				t.Errorf("%s: ${{ }} inside run: %q", name, s.Run)
			}
			if strings.HasPrefix(s.Uses, "actions/setup-go@") {
				setups++
				// a string: an unquoted 1.30 would be read as 1.3
				if s.With["go-version"] != line[1] || s.With["check-latest"] != true || s.With["go-version-file"] != nil {
					t.Errorf("%s: setup-go %v, want go-version %q with check-latest", name, s.With, line[1])
				}
			}
			if strings.HasPrefix(s.Uses, "actions/setup-node@") && (fmt.Sprint(s.With["node-version"]) != "24" ||
				s.With["cache"] != "npm" || s.With["cache-dependency-path"] != "frontend/package-lock.json") {
				t.Errorf("%s: setup-node %v", name, s.With)
			}
		}
	}
	if setups == 0 {
		t.Error("no setup-go step")
	}
	lacks(t, "ci.yml", raw, "secrets.", "pull_request_target")
}

func TestCIJobsRunTheLanes(t *testing.T) {
	t.Parallel()
	_, w := ci(t)
	for name, wanted := range map[string][]string{
		"static": {"bash scripts/test.sh static"},
		"go":     {"bash scripts/test.sh go"},
		"web":    {"bash scripts/test.sh web"},
		"desktop": {"libgtk-4-dev", "libwebkitgtk-6.0-dev", "pkg-config", "bash scripts/test.sh cross",
			"bash scripts/test.sh native"},
		"e2e":     {"npm ci", "bash scripts/test.sh e2e"},
		"vuln":    {"libwebkitgtk-6.0-dev", "frontend/dist/index.html", "bash scripts/test.sh vuln"},
		"windows": {"go vet ./internal/selfupdate/", "go test -count=1 ./internal/selfupdate/"},
		"package-linux": {"libwebkitgtk-6.0-dev", "bash scripts/install-wails3.sh", "bash scripts/package.sh linux",
			"dpkg-deb --contents", "usr/bin/sshdeck-app"},
		"package-windows": {"nsis", "bash scripts/install-wails3.sh", "bash scripts/package.sh windows"},
		"package-macos": {"bash scripts/install-wails3.sh", "go test -count=1 ./internal/selfupdate/",
			"bash scripts/package.sh darwin"},
	} {
		contains(t, "ci.yml job "+name, w.Jobs[name].runs(), wanted...)
	}
	if r := w.Jobs["desktop"].runs(); strings.Index(r, "test.sh cross") > strings.Index(r, "test.sh native") {
		t.Error("desktop runs cross before native")
	}
}

func TestCIArtifacts(t *testing.T) {
	t.Parallel()
	_, w := ci(t)
	with := func(jobName, action string) object {
		t.Helper()
		s, ok := w.Jobs[jobName].using(action)
		if !ok {
			t.Fatalf("%s does not use %s", jobName, action)
		}
		return s.With
	}
	path := func(o object) string { return strings.TrimSuffix(fmt.Sprint(o["path"]), "/") }
	up := with("web", "actions/upload-artifact")
	if up["name"] != "frontend-dist" || path(up) != "frontend/dist" {
		t.Errorf("web uploads %v", up)
	}
	for _, name := range []string{"desktop", "e2e"} {
		if d := with(name, "actions/download-artifact"); d["name"] != "frontend-dist" || path(d) != "frontend/dist" {
			t.Errorf("%s downloads %v", name, d)
		}
	}
	for jobName, artifact := range map[string]string{
		"package-linux": "dist-linux", "package-windows": "dist-windows", "package-macos": "dist-macos",
	} {
		a := with(jobName, "actions/upload-artifact")
		if a["name"] != artifact || path(a) != "dist" || fmt.Sprint(a["retention-days"]) != "7" {
			t.Errorf("%s uploads %v", jobName, a)
		}
		env := []string{fmt.Sprint(w.Jobs[jobName].Env["VERSION"])}
		for _, s := range w.Jobs[jobName].Steps {
			env = append(env, fmt.Sprint(s.Env["VERSION"]))
		}
		if !slices.Contains(env, "${{ needs.version.outputs.version }}") {
			t.Errorf("%s gets no VERSION from the version job", jobName)
		}
	}
	d := with("release", "actions/download-artifact")
	if d["pattern"] != "dist-*" || d["merge-multiple"] != true || path(d) != "dist" {
		t.Errorf("release downloads %v", d)
	}
}

func TestCIVersionGateAndRelease(t *testing.T) {
	t.Parallel()
	raw, w := ci(t)
	flat := func(s string) string {
		s = strings.Join(strings.Fields(s), " ")
		return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "${{"), "}}"))
	}

	v := w.Jobs["version"]
	if co, ok := v.using("actions/checkout"); !ok || fmt.Sprint(co.With["fetch-depth"]) != "0" {
		t.Error("version needs all commits and tags")
	}
	if v.Outputs["release"] == "" || v.Outputs["version"] == "" {
		t.Errorf("version outputs = %v", v.Outputs)
	}
	contains(t, "ci.yml job version", v.runs(), "scripts/auto-tag.sh", "release=", "version=", "0.0.0")
	contains(t, "ci.yml", raw, "DRY_RUN", "refs/heads/master", "holdemlab/sshdeck-app")

	c := w.Jobs["checks"]
	if flat(c.If) != "always()" {
		t.Errorf("checks if = %q", c.If)
	}
	contains(t, "ci.yml job checks", c.runs(), `jq -e 'all(.[]; .result == "success")'`)
	contains(t, "ci.yml", raw, "toJSON(needs)")

	r := w.Jobs["release"]
	want := "github.repository == 'holdemlab/sshdeck-app' && github.event_name == 'push' && " +
		"github.ref == 'refs/heads/master' && needs.version.outputs.release == 'true'"
	if flat(r.If) != want {
		t.Errorf("release if = %q\nwant %q", r.If, want)
	}
	if got := fmt.Sprint(r.Permissions); got != "map[contents:write]" {
		t.Errorf("release permissions = %s", got)
	}
	if co, ok := r.using("actions/checkout"); !ok || fmt.Sprint(co.With["fetch-depth"]) != "0" {
		t.Error("release needs all commits and tags")
	}
	contains(t, "ci.yml job release", r.runs(), "bash scripts/publish-release.sh", `"$VERSION" dist`)
	contains(t, "ci.yml", raw, "GH_TOKEN: ${{ github.token }}")
}

func TestAutoTagIsTheTemplate(t *testing.T) {
	t.Parallel()
	want, _, _ := strings.Cut(read(t, "internal/repocheck/testdata/auto-tag.sha256"), " ")
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(read(t, "scripts/auto-tag.sh")))); got != want {
		t.Error("scripts/auto-tag.sh differs from the release-ci template")
	}
	info, err := os.Stat(filepath.Join(root, "scripts/auto-tag.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&0o100 == 0 {
		t.Error("scripts/auto-tag.sh is not executable")
	}
}

// --- the packaging assets ----------------------------------------------------

var productVersion = regexp.MustCompile(`\b\d+\.\d+\.\d+\b`)

func TestLinuxDesktopEntry(t *testing.T) {
	t.Parallel()
	lines := func(s string) []string {
		return sorted(slices.DeleteFunc(strings.Split(s, "\n"), func(l string) bool { return l == "" || l[0] == '#' }))
	}
	want := lines(strings.Replace(desktopEntry("sshdeck-app"), `Exec="sshdeck-app"`, "Exec=sshdeck-app", 1))
	got := lines(read(t, "build/linux/"+appID+".desktop"))
	if !slices.Equal(got, want) {
		t.Errorf("desktop entry:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestNfpm(t *testing.T) {
	t.Parallel()
	raw := read(t, "build/linux/nfpm/nfpm.yaml")
	contains(t, "nfpm.yaml", raw, `version: "@VERSION@"`)
	if productVersion.MatchString(raw) {
		t.Error("nfpm.yaml holds a literal product version")
	}
	type extra struct {
		Depends []string
		Scripts object
	}
	var p struct {
		Name, Arch, License, Homepage, Maintainer string
		extra                                     `yaml:",inline"`
		Overrides                                 map[string]extra
		Contents                                  []struct{ Src, Dst string }
	}
	if err := yaml.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string][2]string{
		"name": {p.Name, "sshdeck-app"}, "arch": {p.Arch, "amd64"}, "license": {p.License, "MIT"},
		"homepage": {p.Homepage, "https://github.com/holdemlab/sshdeck-app"}, "maintainer": {p.Maintainer, "holdemlab"},
	} {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	for format, want := range map[string][]string{
		"deb": {"libgtk-4-1", "libwebkitgtk-6.0-4"}, "rpm": {"gtk4", "webkitgtk6.0"},
	} {
		got := p.Depends
		if o := p.Overrides[format].Depends; o != nil {
			got = o
		}
		if !slices.Equal(sorted(got), want) {
			t.Errorf("%s depends = %v, want %v", format, got, want)
		}
		if p.Overrides[format].Scripts != nil {
			t.Errorf("%s has maintainer scripts", format)
		}
	}
	if p.Scripts != nil {
		t.Error("nfpm.yaml has maintainer scripts")
	}

	want := []string{"/usr/bin/sshdeck-app", "/usr/share/applications/" + appID + ".desktop", "/usr/share/doc/sshdeck-app/LICENSE"}
	for _, s := range iconSizes {
		want = append(want, "/usr/share/icons/hicolor/"+s+"x"+s+"/apps/"+appID+".png")
	}
	var got []string
	for _, c := range p.Contents {
		got = append(got, c.Dst)
		if filepath.Base(c.Src) == "sshdeck-app" {
			continue // the built binary
		}
		if _, err := os.Stat(filepath.Join(root, c.Src)); err != nil {
			t.Errorf("contents src %q: %v", c.Src, err)
		}
	}
	if !slices.Equal(sorted(got), sorted(want)) {
		t.Errorf("contents = %v\nwant %v", sorted(got), sorted(want))
	}
}

func TestWindowsAssets(t *testing.T) {
	t.Parallel()
	contains(t, "icon.ico", read(t, "build/windows/icon.ico")[:4], "\x00\x00\x01\x00")
	info := read(t, "build/windows/info.json")
	contains(t, "info.json", info, "@VERSION@", `"sshdeck"`, `"holdemlab"`)
	if productVersion.MatchString(info) {
		t.Error("info.json holds a literal product version")
	}
	contains(t, "wails.exe.manifest", read(t, "build/windows/wails.exe.manifest"), "asInvoker")

	project := read(t, "build/windows/nsis/project.nsi")
	tools := read(t, "build/windows/nsis/wails_tools.nsh")
	live := regexp.MustCompile(`(?m)^\s*[#;].*$`)
	both := live.ReplaceAllString(project+"\n"+tools, "")
	matches(t, "the NSIS scripts", both, `!define\s+INFO_PROJECTNAME\s+"sshdeck-app"`, `!define\s+INFO_PRODUCTNAME\s+"sshdeck"`,
		`!define\s+INFO_COMPANYNAME\s+"holdemlab"`)
	if regexp.MustCompile(`!define\s+INFO_PRODUCTVERSION\s+"?\d`).MatchString(both) {
		t.Error("a literal product version in the NSIS scripts: it comes from -DINFO_PRODUCTVERSION")
	}
	contains(t, "project.nsi", project, `"/oname=LICENSE.txt" "..\..\..\LICENSE"`, "wails_tools.nsh",
		`$LOCALAPPDATA\Programs\`, "wails.webview2runtime", "$SMPROGRAMS", "$DESKTOP", "wails.writeUninstaller")
	// file associations and protocols are empty macros or not there at all
	lacks(t, "wails_tools.nsh", live.ReplaceAllString(tools, ""), "!insertmacro APP_ASSOCIATE ",
		"!insertmacro CUSTOM_PROTOCOL_ASSOCIATE ")
}

func TestDarwinAssets(t *testing.T) {
	t.Parallel()
	contains(t, "icons.icns", read(t, "build/darwin/icons.icns")[:4], "icns")
	plist := read(t, "build/darwin/Info.plist")
	for key, value := range map[string]string{
		"CFBundleExecutable": "sshdeck-app", "CFBundleIdentifier": appID, "CFBundleName": "sshdeck",
		"CFBundleShortVersionString": "@VERSION@", "CFBundleVersion": "@VERSION@",
		"LSMinimumSystemVersion": "12.0", "CFBundleIconFile": "icons",
	} {
		matches(t, "Info.plist", plist, `<key>`+key+`</key>\s*<string>`+regexp.QuoteMeta(value)+`(\.icns)?</string>`)
	}
	if productVersion.MatchString(plist) {
		t.Error("Info.plist holds a literal product version")
	}
}

func TestPackagingHasNoGoOrTaskfiles(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"build/linux", "build/windows", "build/darwin"} {
		walk(t, dir, func(p string) {
			if strings.HasSuffix(p, ".go") || strings.HasPrefix(filepath.Base(p), "Taskfile") {
				t.Errorf("%s: packaging is bash scripts", p)
			}
		})
	}
}

// --- the self-update wiring --------------------------------------------------

func TestUpdateWiring(t *testing.T) {
	t.Parallel()
	m := code(read(t, "main.go"))
	contains(t, "main.go", m, "github.com/wailsapp/wails/v3/pkg/updater", "newUpdate()", "Update:")
	// the swap helper is served before anything touches the data directory
	matches(t, "main.go", m, `func main\(\) \{\s*updater\.HandleHelperMode\(\)`,
		`var windowTitle\s*=\s*"sshdeck - v"\s*\+\s*app\.Version`,
		`running\.Store\(wails\)\s*bindUpdate\(wails\)`)
	lacks(t, "main.go", m, "const windowTitle", "internal/desktop")

	raw := read(t, "update.go")
	if !strings.HasPrefix(raw, "//go:build !android && !server\n") {
		t.Error("update.go must be constrained to !android && !server")
	}
	contains(t, "update.go", code(raw), "func newUpdate() (app.Updater, func(*application.App))", "selfupdate.New(",
		"app.Version", ".Bind(", ".Updater", "return nil,", "log.Printf")
	lacks(t, "update.go", code(raw), "internal/desktop", "godbus")
	for _, name := range []string{"main_android.go", "dialogs_server.go"} {
		contains(t, name, code(read(t, name)), "func newUpdate() (app.Updater, func(*application.App))")
	}
	lacks(t, "main_android.go", code(read(t, "main_android.go")), "selfupdate")

	// on Windows and macOS closing always hides to the tray
	matches(t, "desktop.go", code(read(t, "desktop.go")),
		`runtime\.GOOS\s*!=\s*"linux"\s*\{\s*w\.Hide\(\)\s*e\.Cancel\(\)\s*return`)
}

// The service knows nothing about the updater's implementation, and the other
// way round.
func TestSelfUpdateBoundary(t *testing.T) {
	t.Parallel()
	for dir, banned := range map[string]string{
		"internal/selfupdate": "github.com/holdemlab/sshdeck-app/internal/app",
		"internal/app":        "github.com/holdemlab/sshdeck-app/internal/selfupdate",
	} {
		found := 0
		walk(t, dir, func(p string) {
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return
			}
			found++
			f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, p), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, im := range f.Imports {
				if strings.Trim(im.Path.Value, `"`) == banned {
					t.Errorf("%s imports %s", p, banned)
				}
			}
		})
		if found == 0 {
			t.Error("no sources in " + dir)
		}
	}
}

// What a test cannot observe without waiting for minutes: the download has no
// total timeout, nothing runs in the background and no key or token is built in.
func TestSelfUpdateConfiguration(t *testing.T) {
	t.Parallel()
	s := code(read(t, "internal/selfupdate/selfupdate.go"))
	contains(t, "selfupdate.go", s, "updater.WindowNone", "http.DefaultTransport", "ResponseHeaderTimeout", ".Clone()")
	lacks(t, "selfupdate.go", s, "CheckInterval", "PublicKey", "Token:", "Prerelease:", "CheckAndInstall")
}

func TestPageNamesTheDesktopPlatforms(t *testing.T) {
	t.Parallel()
	matches(t, "BackupDialog.js", read(t, "frontend/src/components/BackupDialog.js"),
		`windows:\s*'Windows'`, `darwin:\s*'macOS'`)
}

// --- the documents -----------------------------------------------------------

func TestReadmeInstallAndUpdates(t *testing.T) {
	t.Parallel()
	readme := read(t, "README.md")
	section := func(name string) string {
		_, s, found := strings.Cut(readme, "\n## "+name+"\n")
		if !found {
			t.Fatalf("README.md has no section %q", name)
		}
		s, _, _ = strings.Cut(s, "\n## ")
		return strings.Join(strings.Fields(s), " ")
	}
	install := section("Install")
	contains(t, "README.md, Install", install, "sshdeck-app_linux_amd64.tar.gz", "sshdeck-app_linux_amd64.deb",
		"sshdeck-app_linux_amd64.rpm", "sshdeck-app_windows_amd64.zip", "sshdeck-app_windows_amd64_setup.exe",
		"sshdeck-app_darwin_universal.zip", "sshdeck-app_darwin_universal.dmg", "2.39", "WebView2", "macOS 12")
	flat := strings.Join(strings.Fields(readme), " ")
	contains(t, "README.md", flat, "SmartScreen", "xattr -dr com.apple.quarantine", "https://github.com/holdemlab/sshdeck-core")
	lacks(t, "README.md", flat, "](../sshdeck-core")
	contains(t, "README.md, Updates", section("Updates"), "Check for updates", "api.github.com", "SHA256SUMS", "signature")
}

func TestContributingAndChangelog(t *testing.T) {
	t.Parallel()
	c := read(t, "CONTRIBUTING.md")
	_, w := ci(t)
	for name := range w.Jobs {
		if name != "checks" && name != "version" {
			contains(t, "CONTRIBUTING.md", c, "`"+name+"`")
		}
	}
	contains(t, "CONTRIBUTING.md", c, "bash scripts/test.sh", "Conventional Commits", "`feat: …`", "`fix: …`", "`perf: …`",
		"`revert: …`", "BREAKING CHANGE:", "major", "minor", "patch", "v0.1.0", "LICENSE",
		"Go 1.26", "Node 24")
	for _, scope := range []string{"app", "page", "desktop", "android", "update", "ci", "build"} {
		contains(t, "CONTRIBUTING.md", c, "`"+scope+"`")
	}
	log := read(t, "CHANGELOG.md")
	contains(t, "CHANGELOG.md", log, "## 0.1.0", "First public release", "Semantic Versioning", "CONTRIBUTING.md",
		"https://github.com/holdemlab/sshdeck-app/releases")
}

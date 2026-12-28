package repocheck_test

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestServicePackageImports(t *testing.T) {
	t.Parallel()
	const own = "github.com/holdemlab/"
	walk(t, "internal/app", func(p string) {
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, p), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			path := strings.Trim(im.Path.Value, `"`)
			std := !strings.Contains(strings.Split(path, "/")[0], ".")
			// the backup format's key derivation and cipher
			sealing := p == filepath.Join("internal", "app", "backup.go") &&
				(path == "golang.org/x/crypto/argon2" || path == "golang.org/x/crypto/chacha20poly1305")
			// the code pages of a search in all encodings
			pages := path == "golang.org/x/text/encoding" || path == "golang.org/x/text/encoding/charmap"
			if !std && !sealing && !pages && path != "golang.org/x/crypto/ssh" && path != "gopkg.in/yaml.v3" && !strings.HasPrefix(path, own+"sshdeck-core/") {
				t.Errorf("%s imports %s", p, path)
			}
		}
	})
}

func TestGoMod(t *testing.T) {
	t.Parallel()
	mod := read(t, "go.mod")
	// Wails goes together with its page runtime; Dependabot moves the others
	matches(t, "go.mod", mod,
		`(?m)^module github\.com/holdemlab/sshdeck-app$`, `(?m)^go 1\.26\.0$`,
		`github\.com/holdemlab/sshdeck-core v\d+\.\d+\.\d+`, `github\.com/wailsapp/wails/v3 v3\.2\.0`,
		`golang\.org/x/crypto v\d+\.\d+\.\d+`, `golang\.org/x/sys v\d+\.\d+\.\d+`, `golang\.org/x/term v\d+\.\d+\.\d+`,
		`github\.com/godbus/dbus/v5 v\d+\.\d+\.\d+`, `gopkg\.in/yaml\.v3 v\d+\.\d+\.\d+`,
		`golang\.org/x/text v\d+\.\d+\.\d+`)
	// a clean checkout (CI, a contributor) has no sibling directory to replace with
	if regexp.MustCompile(`(?m)^\s*replace\b`).MatchString(mod) {
		t.Error("go.mod must not contain a replace directive")
	}
	// CI takes the newest patch of Go; a toolchain line would pin one
	if regexp.MustCompile(`(?m)^\s*toolchain\b`).MatchString(mod) {
		t.Error("go.mod must not contain a toolchain line")
	}
}

func TestMainPackage(t *testing.T) {
	t.Parallel()
	m := read(t, "main.go")
	contains(t, "main.go", m, "//go:embed all:frontend/dist")
	a := read(t, "main_android.go")
	contains(t, "main_android.go", a, "//go:build android", "application.RegisterAndroidMain(main)",
		"DelayStop", "KeepAliveMinGap", "events.Android.ActivityStopped", "DetachAll")
	o := read(t, "main_other.go")
	contains(t, "main_other.go", o, "//go:build !android", "config.DefaultPath")
}

func TestFrontendManifest(t *testing.T) {
	t.Parallel()
	var p struct {
		Type            string
		Private         bool
		Scripts         map[string]string
		Dependencies    map[string]string
		DevDependencies map[string]string
	}
	if err := json.Unmarshal([]byte(read(t, "frontend/package.json")), &p); err != nil {
		t.Fatal(err)
	}
	if p.Type != "module" || !p.Private {
		t.Error("type must be module and private true")
	}
	for name, deps := range map[string]struct {
		got  map[string]string
		want string
	}{
		"dependencies":    {p.Dependencies, "@wailsio/runtime @xterm/addon-fit @xterm/addon-search @xterm/xterm htm preact"},
		"devDependencies": {p.DevDependencies, "@playwright/test vite"},
	} {
		for _, w := range strings.Fields(deps.want) {
			if deps.got[w] == "" {
				t.Errorf("%s lacks %s", name, w)
			}
		}
		if len(deps.got) != len(strings.Fields(deps.want)) {
			t.Errorf("%s = %v", name, deps.got)
		}
	}
	if p.Dependencies["@wailsio/runtime"] != "3.2.0" {
		t.Errorf("@wailsio/runtime = %q", p.Dependencies["@wailsio/runtime"])
	}
	for k, v := range map[string]string{
		"build":  "vite build --mode production",
		"test":   `node --test "tests/*.test.js"`,
		"uitest": "playwright test -c uitest/playwright.config.mjs",
	} {
		if p.Scripts[k] != v {
			t.Errorf("script %s = %q, want %q", k, p.Scripts[k], v)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "frontend/package-lock.json")); err != nil {
		t.Error("package-lock.json locks the versions: ", err)
	}
	matches(t, "index.html", read(t, "frontend/index.html"), `id="app"`, `viewport-fit=cover`)
}

var shellComment = regexp.MustCompile(`(?m)(^|\s)#.*$`)

func script(t *testing.T, name string) string {
	t.Helper()
	raw := read(t, "scripts/"+name)
	contains(t, name, raw, "set -euo pipefail")
	s := shellComment.ReplaceAllString(raw, "$1")
	if strings.Contains(s, "./...") {
		t.Errorf("%s uses ./...", name)
	}
	if regexp.MustCompile(`export\s+CGO_ENABLED`).MatchString(s) {
		t.Errorf("%s exports CGO_ENABLED", name)
	}
	return s
}

func TestBuildScripts(t *testing.T) {
	t.Parallel()
	linux, droid := script(t, "build-linux.sh"), script(t, "build-android.sh")
	contains(t, "build-linux.sh", linux, "-tags production", "-trimpath", "-buildvcs=false", "-w -s", "bin/sshdeck-app", "run build")
	contains(t, "build-android.sh", droid, "-buildmode=c-shared", "production,android", "android,debug", "aarch64-linux-android21-clang",
		"libwails.so", "assembleRelease", "assembleDebug", "bin/sshdeck.apk", "ANDROID_HOME", "ANDROID_NDK_HOME", "JAVA_HOME",
		"exit 3", "--install", "--debug", "adb install -r", "io.github.holdemlab.sshdeck/com.wails.app.MainActivity")
	server := regexp.MustCompile(`-tags[ =]["']?[\w,]*\bserver\b`)
	for name, s := range map[string]string{"build-linux.sh": linux, "build-android.sh": droid} {
		if server.MatchString(s) {
			t.Errorf("%s uses the server tag", name)
		}
	}
	// version stamping and the release scripts
	const stamp = "-X github.com/holdemlab/sshdeck-app/internal/app.Version="
	contains(t, "build-linux.sh", linux, stamp, "VERSION")
	contains(t, "build-android.sh", droid, stamp, "VERSION", "-PappVersionName=", "-PappVersionCode=")
	pkg := script(t, "package.sh")
	contains(t, "package.sh", pkg, stamp, "VERSION", "-tags production", "-trimpath", "-buildvcs=false", "-w -s", "-H windowsgui",
		".tools/bin/wails3", "scripts/install-wails3.sh", "scripts/build-linux.sh", "mktemp -d", "trap", ".syso", "dist/",
		"update_linux_amd64", "sshdeck-app_linux_amd64.tar.gz", "sshdeck-app_linux_amd64", "--owner=0", "--group=0", "tool package",
		"update_windows_amd64.exe", "sshdeck-app_windows_amd64.zip", "sshdeck-app_windows_amd64_setup.exe", "LICENSE.txt",
		"CGO_ENABLED=0", "generate syso", "generate webview2bootstrapper", "makensis", "-DWAILS_INSTALL_SCOPE=user",
		"-DREQUEST_EXECUTION_LEVEL=user", "-DINFO_PRODUCTVERSION=", "-DARG_WAILS_AMD64_BINARY=",
		"sshdeck-app_darwin_universal.zip", "dmg", "lipo", "xattr -cr", "codesign --force --deep --sign -",
		"codesign --verify --deep --strict", "--keepParent", "MACOSX_DEPLOYMENT_TARGET=12.0")
	contains(t, "package.sh", pkg, "scripts/build-android.sh", "apksigner", "verify --print-certs", "ANDROID_CERT_SHA256",
		"dump badging", "env:ANDROID_KEYSTORE_PASSWORD", "env:ANDROID_KEY_PASSWORD",
		"sshdeck-app_android_arm64.apk")
	matches(t, "package.sh", pkg, `\bdeb\b`, `\brpm\b`)
	if server.MatchString(pkg) {
		t.Error("package.sh uses the server tag")
	}
	publish := script(t, "publish-release.sh")
	contains(t, "publish-release.sh", publish, "SHA256SUMS", "DRY_RUN", "scripts/auto-tag.sh", "GITHUB_OUTPUT", "--clobber",
		"gh release view", "gh release upload")
	dev := script(t, "dev-server.sh")
	contains(t, "dev-server.sh", dev, "-tags server", "CGO_ENABLED=0", "SSHDECK_APP_DIR", ".tools/dev-data")
	wails := script(t, "install-wails3.sh")
	version := regexp.MustCompile(`wails/v3 (v[\d.]+)`).FindStringSubmatch(read(t, "go.mod"))
	if version == nil {
		t.Fatal("no wails version in go.mod")
	}
	contains(t, "install-wails3.sh", wails, "cmd/wails3@"+version[1], ".tools/bin")
	inst := script(t, "install-desktop.sh")
	contains(t, "install-desktop.sh", inst, "XDG_DATA_HOME", "io.github.holdemlab.sshdeck", "--uninstall", "bin/sshdeck-app")
	lacks(t, "install-desktop.sh", inst, "sudo", "xdg-", "update-desktop-database", "gtk-update-icon-cache", "curl", "wget")
}

func TestGitignore(t *testing.T) {
	t.Parallel()
	lines := map[string]bool{}
	for _, l := range strings.Split(read(t, ".gitignore"), "\n") {
		lines[strings.Trim(strings.TrimSpace(l), "/")] = true
	}
	for _, w := range []string{".tools", ".test-logs", "bin", "frontend/node_modules", "frontend/dist", "frontend/uitest/test-results",
		"build/android/app/build", "build/android/.gradle", "build/android/app/src/main/jniLibs",
		"dist", "*.syso", "build/windows/nsis/MicrosoftEdgeWebview2Setup.exe",
		"*.keystore", "*.jks", "*.p12"} {
		if !lines[w] {
			t.Errorf(".gitignore lacks %s/", w)
		}
	}
}

func TestReadme(t *testing.T) {
	t.Parallel()
	readme := read(t, "README.md")
	contains(t, "README.md", readme, "scripts/test.sh", "build-linux.sh", "build-android.sh", "sshdeck-app", "--debug",
		"Desktop integration", "install-desktop.sh", "--uninstall",
		"SHA256SUMS", "SmartScreen", "Gatekeeper", "CONTRIBUTING.md", "Check for updates")
	flat := strings.Join(strings.Fields(readme), " ")
	lacks(t, "README.md", flat, "a confirmation when the Linux window is closed")
	_, missing, found := strings.Cut(flat, "## Not in this version")
	if !found {
		t.Fatal("README.md has no section \"Not in this version\"")
	}
	missing, _, _ = strings.Cut(missing, " ## ")
	contains(t, "README.md, not in this version", missing, "a confirmation when the app is quit while sessions are connected",
		"notarized", "background update checks", "arm64")
	lacks(t, "README.md, not in this version", missing, "tray", ".desktop", "packaging")
}

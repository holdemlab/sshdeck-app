//go:build e2e

// Package e2e_test boots the real app in Wails server mode (no GTK, no SDK).
// On Linux that needs CGO_ENABLED=0.
package e2e_test

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const service = "github.com/holdemlab/sshdeck-app/internal/app.Service"

var (
	buildOnce sync.Once
	buildDir  string
	buildOut  []byte
	buildErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		os.RemoveAll(buildDir)
	}
	os.Exit(code)
}

// binary builds the server-mode app once per run.
func binary(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat("../frontend/dist/index.html"); err != nil {
		t.Fatalf("frontend/dist is missing: run bash scripts/test.sh web first: %v", err)
	}
	buildOnce.Do(func() {
		if buildDir, buildErr = os.MkdirTemp("", "sshdeck-e2e-bin-*"); buildErr != nil {
			return
		}
		cmd := exec.Command("go", "build", "-tags", "server", "-o", filepath.Join(buildDir, "sshdeck-app"), ".")
		cmd.Dir = ".."
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		buildOut, buildErr = cmd.CombinedOutput()
	})
	if buildErr != nil {
		t.Fatalf("go build -tags server: %v\n%s", buildErr, buildOut)
	}
	return filepath.Join(buildDir, "sshdeck-app")
}

// env is the environment of a child process confined to home.
func env(home string, extra ...string) []string {
	out := []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"), "LANG=C", "LC_ALL=C", "SHELL=/bin/sh",
	}
	return append(out, extra...)
}

func TestServerModeSmoke(t *testing.T) {
	t.Parallel()
	bin := binary(t)
	home := t.TempDir()
	source := filepath.Join(home, ".config", "sshdeck", "sessions.yaml")
	const sourceYAML = "sessions:\n  - name: from-tui\n    host: tui.example\n"
	if err := os.MkdirAll(filepath.Dir(source), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte(sourceYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()

	var logs bytes.Buffer
	cmd := exec.Command(bin)
	cmd.Dir = home
	cmd.Env = env(home, "WAILS_SERVER_PORT="+port)
	cmd.Stdout, cmd.Stderr = &logs, &logs
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		cmd.Process.Kill() // only the process started above
		<-exited
		if t.Failed() {
			t.Logf("app output:\n%s", logs.String())
		}
	})

	base := "http://localhost:" + port
	client := &http.Client{Timeout: 5 * time.Second}
	get := func(path string) (int, string, error) {
		res, err := client.Get(base + path)
		if err != nil {
			return 0, "", err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		return res.StatusCode, string(b), err
	}
	deadline := time.After(20 * time.Second)
	for {
		code, body, err := get("/health")
		if err == nil {
			if code != 200 {
				t.Fatalf("/health = %d %q", code, body)
			}
			break
		}
		select {
		case <-exited:
			t.Fatal("the app exited during startup")
		case <-deadline:
			t.Fatalf("/health never answered: %v", err)
		case <-time.After(25 * time.Millisecond):
		}
	}
	if code, body, err := get("/"); err != nil || code != 200 || !strings.Contains(body, `id="app"`) {
		t.Fatalf("GET / = %d %v %q", code, err, body)
	}

	checkFonts(t, get)

	call := func(method, args string) (int, string) {
		req := `{"object":0,"method":0,"args":{"call-id":"smoke-` + method + `","methodName":"` +
			service + "." + method + `","args":` + args + `}}`
		res, err := client.Post(base+"/wails/runtime", "application/json", strings.NewReader(req))
		if err != nil {
			t.Fatalf("call %s: %v", method, err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	code, body := call("Boot", `["en-US"]`)
	var boot struct {
		Platform, Version, ImportOffer string
		Developer, ProjectURL          string
		LocalShell                     bool
	}
	if err := json.Unmarshal([]byte(body), &boot); code != 200 || err != nil {
		t.Fatalf("Boot = %d %s", code, body)
	}
	if boot.Platform != "linux" || boot.Version != "0.1.0" || boot.ImportOffer != source || !boot.LocalShell {
		t.Errorf("Boot = %+v", boot)
	}
	if boot.Developer != "holdemlab" || boot.ProjectURL != "https://github.com/holdemlab/sshdeck-app" {
		t.Errorf("developer %q, projectUrl %q", boot.Developer, boot.ProjectURL)
	}
	if code, body := call("ImportSessions", `[]`); code != 200 || !strings.Contains(body, "from-tui") {
		t.Errorf("ImportSessions = %d %s", code, body)
	}
	if b, err := os.ReadFile(source); err != nil || string(b) != sourceYAML {
		t.Errorf("the TUI's file changed: %v", err)
	}
	if st, err := os.Stat(filepath.Join(home, ".config", "sshdeck-app")); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("data directory: %v %v", st, err)
	}
	if code, body := call("Write", `[999,"x"]`); code == 200 || !strings.Contains(body, "[E_NOT_FOUND]") {
		t.Errorf("Write to an unknown session = %d %s", code, body)
	}
	for _, method := range []string{"ServiceShutdown", "NoSuchMethod"} {
		if code, body := call(method, `[]`); code == 200 {
			t.Errorf("%s must be refused: %s", method, body)
		}
	}

	err = filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if p != source && !strings.HasPrefix(p, filepath.Join(home, ".config", "sshdeck-app")+"/") {
			t.Errorf("written outside the data directory: %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// checkFonts: the built-in fonts and their licences are served by the binary as
// the repository holds them, and the built style sheet names each font.
func checkFonts(t *testing.T, get func(string) (int, string, error)) {
	t.Helper()
	_, index, err := get("/")
	if err != nil {
		t.Fatal(err)
	}
	href := regexp.MustCompile(`href="(/assets/[^"]+\.css)"`).FindStringSubmatch(index)
	if href == nil {
		t.Fatalf("no style sheet in the page: %q", index)
	}
	code, css, err := get(href[1])
	if err != nil || code != 200 {
		t.Fatalf("GET %s = %d %v", href[1], code, err)
	}
	var names []string
	for _, family := range []string{"FiraCode", "IBMPlexMono", "JetBrainsMono", "SourceCodePro"} {
		for _, face := range []string{"-Regular.woff2", "-Bold.woff2"} {
			if !strings.Contains(css, "/fonts/"+family+face) {
				t.Errorf("the built CSS does not name /fonts/%s%s", family, face)
			}
			names = append(names, family+face)
		}
		names = append(names, family+"-OFL.txt")
	}
	for _, name := range names {
		want, err := os.ReadFile("../frontend/public/fonts/" + name)
		if err != nil {
			t.Error(err)
			continue
		}
		if code, body, err := get("/fonts/" + name); err != nil || code != 200 || body != string(want) {
			t.Errorf("GET /fonts/%s = %d, %d bytes, %v; want the %d bytes of the file", name, code, len(body), err, len(want))
		}
	}
}

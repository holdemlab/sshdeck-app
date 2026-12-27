//go:build server

package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMainRerun runs main again in a living process, as Android does when it
// re-creates the activity. It is one function because a process has only one
// first run.
func TestMainRerun(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()

	home := t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_STATE_HOME": filepath.Join(home, ".state"),
		"SSHDECK_APP_DIR": "", "SSH_AUTH_SOCK": "", "SHELL": "/bin/sh", "LANG": "C", "LC_ALL": "C",
		"WAILS_SERVER_PORT": port, "WAILS_SERVER_HOST": "", "FRONTEND_DEVSERVER_URL": "",
	} {
		t.Setenv(k, v)
	}

	base := "http://localhost:" + port
	client := &http.Client{Timeout: 5 * time.Second}
	health := func() (int, error) {
		res, err := client.Get(base + "/health")
		if err != nil {
			return 0, err
		}
		res.Body.Close()
		return res.StatusCode, nil
	}
	call := func(method, args string) string {
		t.Helper()
		req := `{"object":0,"method":0,"args":{"call-id":"rerun-` + method + `","methodName":` +
			`"github.com/holdemlab/sshdeck-app/internal/app.Service.` + method + `","args":` + args + `}}`
		res, err := client.Post(base+"/wails/runtime", "application/json", strings.NewReader(req))
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s = %d %s", method, res.StatusCode, b)
		}
		return string(b)
	}

	go main()
	deadline := time.After(20 * time.Second)
	for {
		if code, err := health(); err == nil && code == http.StatusOK {
			break
		}
		select {
		case <-deadline:
			t.Fatal("/health never answered")
		case <-time.After(25 * time.Millisecond):
		}
	}

	type session struct {
		ID    uint64 `json:"id"`
		State string `json:"state"`
	}
	var opened session
	if err := json.Unmarshal([]byte(call("OpenLocal", "[]")), &opened); err != nil || opened.ID == 0 {
		t.Fatalf("OpenLocal: %+v %v", opened, err)
	}
	t.Cleanup(func() { call("CloseSession", "["+strconv.FormatUint(opened.ID, 10)+"]") })
	listed := func() []session {
		var all []session
		if err := json.Unmarshal([]byte(call("Sessions", "[]")), &all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	connected := time.After(10 * time.Second)
	for {
		if all := listed(); len(all) == 1 && all[0].State == "connected" {
			break
		}
		select {
		case <-connected:
			t.Fatalf("the local shell never connected: %+v", listed())
		case <-time.After(10 * time.Millisecond):
		}
	}

	for _, which := range []string{"second", "third"} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			main()
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("%s main() did not return within 1s", which)
		}
		if code, err := health(); err != nil || code != http.StatusOK {
			t.Fatalf("/health after the %s main() = %d %v", which, code, err)
		}
		if all := listed(); len(all) != 1 || all[0] != (session{opened.ID, "connected"}) {
			t.Fatalf("sessions after the %s main() = %+v", which, all)
		}
	}
}

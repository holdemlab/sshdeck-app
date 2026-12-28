//go:build e2e

package e2e_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/sshtest"
)

const uiPassword = "ui-Pa55word-never-on-disk"

// findAnswer plays the server of a file search: the folder, the flags, the
// expression, a pair of letters and the name pattern come on standard input,
// and the pattern picks what the server says.
func findAnswer(ch ssh.Channel) uint32 {
	in, _ := io.ReadAll(ch)
	lines := strings.Split(strings.TrimSuffix(string(in), "\n"), "\n")
	dir, pattern := lines[0], strings.TrimPrefix(lines[len(lines)-1], "n")
	if pattern == "*posix*" {
		return 127
	}
	io.WriteString(ch, "\n=sshdeck-find=\n") // the script says that it runs
	status := 0
	switch pattern {
	case "*many*":
		for i := range 1001 {
			fmt.Fprintf(ch, "/srv/many/%d\n", i)
		}
	case "*locked*":
		io.WriteString(ch, "/srv/open/locked\nfind: '/srv/closed': Permission denied\n")
		status = 1
	case "*nothing*":
	case "*denied*":
		io.WriteString(ch, "find: '/srv/closed': Permission denied\n")
		status = 1
	default:
		fmt.Fprintf(ch, "%s/%s\n", dir, strings.Trim(pattern, "*"))
	}
	fmt.Fprintf(ch, "=%d\n", status)
	return 0
}

// echoShell is sshtest's echo shell plus an answer to the key install command
// and to a file search.
func echoShell() sshtest.ShellFunc {
	var mu sync.Mutex
	have := map[string]bool{}
	return func(ch ssh.Channel, pty sshtest.Pty, command string, resize <-chan sshtest.Pty) uint32 {
		if !strings.HasPrefix(command, "sh -c '") {
			return sshtest.EchoShell(ch, pty, command, resize)
		}
		if strings.Contains(command, "find $H") {
			return findAnswer(ch)
		}
		line, _ := io.ReadAll(ch)
		mu.Lock()
		defer mu.Unlock()
		if have[string(line)] {
			io.WriteString(ch, "EXISTS\n")
		} else {
			have[string(line)] = true
			io.WriteString(ch, "ADDED\n")
		}
		return 0
	}
}

// What a full-screen program switches on: the alternate screen, application
// cursor keys, mouse reporting (SGR) and bracketed paste.
const fullScreen = "\x1b[?1049h\x1b[?1h\x1b[?1000h\x1b[?1006h\x1b[?2004hfullscreen"

// What a program asks a terminal: device attributes, status, cursor position,
// a mode, a colour and a setting. xterm answers each.
const queries = "\x1b[c\x1b[>c\x1b[5n\x1b[6n\x1b[?2004$p\x1b]10;?\x07\x1bP$qm\x1b\\"

// hexShell prints every byte it receives in hex. A lone Ctrl+N makes it act as
// a full-screen program, a lone Ctrl+O ends it with a failure status. A lone
// Ctrl+P has focus reports on while it prints about 300 KiB, a lone Ctrl+Q
// asks the queries.
func hexShell(ch ssh.Channel, _ sshtest.Pty, _ string, _ <-chan sshtest.Pty) uint32 {
	io.WriteString(ch, "ready\r\n")
	buf := make([]byte, 256)
	for {
		n, err := ch.Read(buf)
		if err != nil {
			return 0
		}
		switch string(buf[:n]) {
		case "\x0e":
			io.WriteString(ch, fullScreen)
		case "\x0f":
			return 7
		case "\x10":
			io.WriteString(ch, "\x1b[?1004h"+strings.Repeat(strings.Repeat("filler ", 11)+"\r\n", 4000)+"\x1b[?1004lprobe-done")
		case "\x11":
			io.WriteString(ch, queries+"asked")
		default:
			io.WriteString(ch, hex.EncodeToString(buf[:n]))
		}
	}
}

// silent accepts connections and never says anything.
func silent(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	return ln.Addr().String()
}

// TestUI runs the browser tests (frontend/uitest) against the server-mode app
// with the installed Google Chrome. Each browser test starts its own app
// process with its own data directory; the SSH servers are shared.
func TestUI(t *testing.T) {
	if os.Getenv("UI") == "skip" {
		t.Skip("UI=skip")
	}
	t.Parallel()
	bin := binary(t)
	if _, err := exec.LookPath("google-chrome"); err != nil {
		if _, err := exec.LookPath("google-chrome-stable"); err != nil {
			t.Fatal("Google Chrome is not installed; the browser tests need it (UI=skip leaves the UI unverified)")
		}
	}
	const cli = "node_modules/@playwright/test/cli.js"
	if _, err := os.Stat("../frontend/" + cli); err != nil {
		t.Fatalf("@playwright/test is not installed (bash scripts/test.sh web): %v", err)
	}

	servers := map[string]sshtest.ShellFunc{"ECHO_ADDR": echoShell(), "HEX_ADDR": hexShell}
	extra := []string{"APP_BIN=" + bin, "SSH_PASSWORD=" + uiPassword, "SILENT_ADDR=" + silent(t),
		"PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1"}
	for name, shell := range servers {
		s := sshtest.Start(t, &sshtest.Server{Passwords: map[string]string{"demo": uiPassword}, Shell: shell})
		extra = append(extra, name+"="+s.Addr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", cli, "test", "-c", "uitest/playwright.config.mjs")
	cmd.Dir = "../frontend"
	// A temporary HOME: the user's Chrome profile is never touched.
	cmd.Env = env(t.TempDir(), extra...)
	// Interrupt lets Playwright stop its browsers and app processes.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("playwright: %v\n%s", err, out)
	}
	if testing.Verbose() {
		t.Logf("%s", out)
	}
}

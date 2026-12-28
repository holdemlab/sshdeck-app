package app_test

// Shared helpers. Tests run in parallel unless they set the process-wide
// language or environment, or listen on a port that was just closed.
// Every wait is bounded and waits on a condition.

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/sshtest"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

const waitFor = 10 * time.Second

// recorder is the Emit sink of one service.
type recorder struct {
	mu      sync.Mutex
	events  []app.SessionEvent
	bad     []string
	changed chan struct{}
	onEvent func(app.SessionEvent) // called without the lock
}

func newRecorder() *recorder { return &recorder{changed: make(chan struct{})} }

func (r *recorder) emit(name string, data any) {
	ev, ok := data.(app.SessionEvent)
	r.mu.Lock()
	if name != app.EventName || !ok {
		r.bad = append(r.bad, fmt.Sprintf("Emit(%q, %T)", name, data))
	} else {
		r.events = append(r.events, ev)
	}
	close(r.changed)
	r.changed = make(chan struct{})
	hook := r.onEvent
	r.mu.Unlock()
	if ok && hook != nil {
		hook(ev)
	}
}

func (r *recorder) setHook(f func(app.SessionEvent)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onEvent = f
}

func (r *recorder) snapshot() ([]app.SessionEvent, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]app.SessionEvent(nil), r.events...), r.changed
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

// of returns the events of one attachment.
func (r *recorder) of(id, att uint64) []app.SessionEvent {
	all, _ := r.snapshot()
	var out []app.SessionEvent
	for _, e := range all {
		if e.ID == id && e.Att == att {
			out = append(out, e)
		}
	}
	return out
}

func (r *recorder) wait(t *testing.T, what string, done func([]app.SessionEvent) bool) {
	t.Helper()
	deadline := time.After(waitFor)
	for {
		events, changed := r.snapshot()
		if done(events) {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("timed out waiting for %s; %s", what, summary(events))
		}
	}
}

func summary(events []app.SessionEvent) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d events, last:", len(events))
	for _, e := range events[max(0, len(events)-8):] {
		fmt.Fprintf(&b, "\n  id=%d att=%d %s off=%d len=%d", e.ID, e.Att, e.Kind, e.Offset, len(e.Data))
		if e.Info != nil {
			fmt.Fprintf(&b, " state=%s reason=%q", e.Info.State, e.Info.Reason)
		}
		if e.Prompt != nil {
			fmt.Fprintf(&b, " prompt=%q", e.Prompt.Text)
		}
	}
	return b.String()
}

// eventually polls a condition that no event announces.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// within fails when f does not return in d.
func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return within %v", what, d)
	}
}

type fixture struct {
	t    *testing.T
	svc  *app.Service
	dir  string
	ev   *recorder
	opts app.Options
	// handled holds the prompts already answered or canceled. They stay in
	// the event log, and ids are unique within a service.
	handled map[uint64]bool
}

// newFixture builds a service over a fresh data directory. The page's first
// call, Boot("en"), is left to the tests that care about it.
func newFixture(t *testing.T, mods ...func(*app.Options)) *fixture {
	t.Helper()
	return newFixtureIn(t, filepath.Join(t.TempDir(), "data"), mods...)
}

func newFixtureIn(t *testing.T, dir string, mods ...func(*app.Options)) *fixture {
	t.Helper()
	ev := newRecorder()
	opts := app.Options{Dir: dir, Platform: "linux", Emit: ev.emit}
	for _, m := range mods {
		m(&opts)
	}
	svc, err := app.New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		if err := svc.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown: %v", err)
		}
		ev.mu.Lock()
		defer ev.mu.Unlock()
		if len(ev.bad) > 0 {
			t.Errorf("bad emits: %v", ev.bad)
		}
	})
	return &fixture{t: t, svc: svc, dir: opts.Dir, ev: ev, opts: opts, handled: map[uint64]bool{}}
}

func (f *fixture) path(name ...string) string {
	return filepath.Join(append([]string{f.dir}, name...)...)
}

func wantCode(t *testing.T, err error, code app.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("got no error, want %s", code)
	}
	var e *app.Error
	if !errors.As(err, &e) {
		t.Fatalf("error %T %v is not an *app.Error", err, err)
	}
	if e.Code != code {
		t.Fatalf("code = %s (%v), want %s", e.Code, err, code)
	}
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// --- SSH servers -----------------------------------------------------------

const password = "pw-Sup3r-s3cret"

func newServer(t *testing.T, shell sshtest.ShellFunc) *sshtest.Server {
	t.Helper()
	return sshtest.Start(t, &sshtest.Server{Passwords: map[string]string{"demo": password, "jumper": password}, Shell: shell})
}

func hostPort(t *testing.T, addr string) (string, int) {
	t.Helper()
	h, p, err := net.SplitHostPort(addr)
	check(t, err)
	n, err := strconv.Atoi(p)
	check(t, err)
	return h, n
}

// freePort returns a port nothing listens on just now. It is below those that a
// system gives out by itself, which another test could get before it is used.
func freePort(t *testing.T) int {
	t.Helper()
	for range 100 {
		port := 20000 + rand.IntN(12000)
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			ln.Close()
			return port
		}
	}
	t.Fatal("no free port")
	return 0
}

// feedShell prints what the test sends on feed; it ends when the client goes.
func feedShell(feed <-chan []byte) sshtest.ShellFunc {
	return func(ch ssh.Channel, _ sshtest.Pty, _ string, _ <-chan sshtest.Pty) uint32 {
		gone := make(chan struct{})
		go func() { io.Copy(io.Discard, ch); close(gone) }()
		for {
			select {
			case b := <-feed:
				if _, err := ch.Write(b); err != nil {
					return 1
				}
			case <-gone:
				return 0
			}
		}
	}
}

// pattern is n bytes whose content depends on the position, so that lost or
// repeated chunks show.
func pattern(n int) []byte {
	b := make([]byte, n+4)
	for i := 0; i < n; i += 4 {
		binary.BigEndian.PutUint32(b[i:], uint32(i))
	}
	return b[:n]
}

// --- sessions --------------------------------------------------------------

// add saves a session that points at srv.
func (f *fixture) add(name string, srv *sshtest.Server, mods ...func(*app.SessionEdit)) string {
	f.t.Helper()
	host, port := hostPort(f.t, srv.Addr)
	e := app.SessionEdit{Name: name, Host: host, Port: port, User: "demo"}
	for _, m := range mods {
		m(&e)
	}
	_, err := f.svc.SaveSession(e)
	check(f.t, err)
	if e.Folder != "" {
		return e.Folder + "/" + name
	}
	return name
}

func (f *fixture) connect(configID string) app.SessionInfo {
	f.t.Helper()
	info, err := f.svc.Connect(configID, false, false)
	check(f.t, err)
	return info
}

func (f *fixture) attach(id, have uint64) app.AttachResult {
	f.t.Helper()
	res, err := f.svc.Attach(id, have)
	check(f.t, err)
	return res
}

// drive answers the prompts of one attachment until the session reaches
// state. answer returns the reply to a prompt; with nil, any prompt that was
// not already handled fails the test.
func (f *fixture) drive(id, att uint64, state string, answer func(app.Prompt) string) (app.SessionInfo, []app.Prompt) {
	f.t.Helper()
	var (
		seen []app.Prompt
		info app.SessionInfo
	)
	for {
		var next *app.Prompt
		f.ev.wait(f.t, "state "+state+" or a prompt", func([]app.SessionEvent) bool {
			for _, e := range f.ev.of(id, att) {
				if e.Kind == "prompt" && e.Prompt != nil && !f.handled[e.Prompt.ID] {
					next = e.Prompt
					return true
				}
				if e.Kind == "state" && e.Info != nil && e.Info.State == state {
					info = *e.Info
					return true
				}
			}
			return false
		})
		if next == nil {
			return info, seen
		}
		f.handled[next.ID] = true
		seen = append(seen, *next)
		if len(seen) > 10 {
			f.t.Fatalf("too many prompts: %+v", seen)
		}
		if answer == nil {
			f.t.Fatalf("unexpected prompt %+v", *next)
		}
		if err := f.svc.Answer(id, next.ID, answer(*next)); err != nil {
			f.t.Fatalf("Answer: %v", err)
		}
	}
}

// stdAnswer trusts the host key and types the password.
func stdAnswer(p app.Prompt) string {
	if p.Kind == "hostkey" {
		return "yes"
	}
	return password
}

// open connects, attaches and logs in.
func (f *fixture) open(configID string) (app.SessionInfo, uint64) {
	f.t.Helper()
	info := f.connect(configID)
	res := f.attach(info.ID, 0)
	connected, _ := f.drive(info.ID, res.Att, "connected", stdAnswer)
	return connected, res.Att
}

// output joins the output of one attachment and checks it is contiguous.
func (f *fixture) output(id, att uint64) (from uint64, data []byte) {
	f.t.Helper()
	first := true
	for _, e := range f.ev.of(id, att) {
		if e.Kind != "output" {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(e.Data)
		check(f.t, err)
		if len(b) == 0 || len(b) > app.MaxChunk {
			f.t.Fatalf("output event of %d bytes", len(b))
		}
		if first {
			from, first = e.Offset, false
		}
		if e.Offset != from+uint64(len(data)) {
			f.t.Fatalf("output is not contiguous: offset %d after %d+%d", e.Offset, from, len(data))
		}
		data = append(data, b...)
	}
	return from, data
}

func (f *fixture) waitOutput(id, att uint64, substr string) {
	f.t.Helper()
	f.ev.wait(f.t, fmt.Sprintf("output %q", substr), func([]app.SessionEvent) bool {
		_, data := f.output(id, att)
		return bytes.Contains(data, []byte(substr))
	})
}

func (f *fixture) info(id uint64) app.SessionInfo {
	f.t.Helper()
	all, err := f.svc.Sessions()
	check(f.t, err)
	for _, i := range all {
		if i.ID == id {
			return i
		}
	}
	f.t.Fatalf("session %d is not listed in %+v", id, all)
	return app.SessionInfo{}
}

// autoAck acknowledges everything as a page that renders at once would.
func (f *fixture) autoAck() {
	f.ev.setHook(func(e app.SessionEvent) {
		if e.Kind != "output" {
			return
		}
		b, _ := base64.StdEncoding.DecodeString(e.Data)
		go f.svc.Ack(e.ID, e.Att, e.Offset+uint64(len(b)))
	})
}

// --- files -----------------------------------------------------------------

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	check(t, err)
	return b
}

func write(t *testing.T, path, content string) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0o700))
	check(t, os.WriteFile(path, []byte(content), 0o600))
}

func wantMode(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	st, err := os.Stat(path)
	check(t, err)
	if st.Mode().Perm() != mode {
		t.Errorf("%s has mode %o, want %o", path, st.Mode().Perm(), mode)
	}
}

// files lists the regular files under dir, relative to it.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	check(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return nil
	}))
	return out
}

func itoa(n int) string { return strconv.Itoa(n) }

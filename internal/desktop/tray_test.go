package desktop_test

// TrayReachable against a private dbus-daemon with a watcher of our own: the
// user's session bus and tray are never touched.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/holdemlab/sshdeck-app/internal/desktop"
)

const (
	watcherName = "org.kde.StatusNotifierWatcher"
	watcherPath = dbus.ObjectPath("/StatusNotifierWatcher")
	hostProp    = "IsStatusNotifierHostRegistered"
	itemsProp   = "RegisteredStatusNotifierItems"
	item        = "/StatusNotifierItem"
	busWait     = 10 * time.Second
)

// privateBus starts a session bus with no services of its own and returns its
// address.
func privateBus(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Fatalf("this test needs the dbus-daemon tool: %v", err)
	}
	dir, err := os.MkdirTemp("", "bus") // short: a socket path has a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	conf := filepath.Join(dir, "bus.conf")
	err = os.WriteFile(conf, []byte(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:dir=`+dir+`</listen>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("dbus-daemon", "--config-file="+conf, "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	line := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(out).ReadString('\n')
		line <- strings.TrimSpace(s)
	}()
	select {
	case address := <-line:
		if address == "" {
			t.Fatal("dbus-daemon printed no address")
		}
		return address
	case <-time.After(busWait):
		t.Fatal("dbus-daemon printed no address in time")
		return ""
	}
}

func connect(t *testing.T, address string, opts ...dbus.ConnOption) *dbus.Conn {
	t.Helper()
	conn, err := dbus.Connect(address, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func own(t *testing.T, conn *dbus.Conn, name string) {
	t.Helper()
	reply, err := conn.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName(%s) = %v %v", name, reply, err)
	}
}

// watcher plays org.kde.StatusNotifierWatcher.
type watcher struct {
	mu    sync.Mutex
	props map[string]any // a missing property is an error
	stall chan struct{}  // when set, no answer until it is closed
}

func (w *watcher) get(iface, name string) (dbus.Variant, *dbus.Error) {
	w.mu.Lock()
	stall := w.stall
	v, ok := w.props[name]
	w.mu.Unlock()
	if stall != nil {
		<-stall
	}
	if !ok || iface != watcherName {
		return dbus.Variant{}, dbus.MakeFailedError(errors.New("no such property"))
	}
	return dbus.MakeVariant(v), nil
}

func (w *watcher) set(host, items any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.props = map[string]any{}
	if host != nil {
		w.props[hostProp] = host
	}
	if items != nil {
		w.props[itemsProp] = items
	}
}

func startWatcher(t *testing.T, address string) *watcher {
	t.Helper()
	w := &watcher{}
	conn := connect(t, address)
	if err := conn.ExportMethodTable(map[string]any{"Get": w.get}, watcherPath, "org.freedesktop.DBus.Properties"); err != nil {
		t.Fatal(err)
	}
	own(t, conn, watcherName)
	return w
}

func reachable(t *testing.T, conn *dbus.Conn) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), busWait)
	defer cancel()
	return desktop.TrayReachable(ctx, conn)
}

// without a bus
func TestTrayReachableWithoutAConnection(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	if desktop.TrayReachable(ctx, nil) {
		t.Error("a nil connection is reachable")
	}
	cancel()
	if desktop.TrayReachable(ctx, nil) {
		t.Error("a nil connection with a cancelled context is reachable")
	}
}

func TestTrayReachable(t *testing.T) {
	t.Parallel()
	address := privateBus(t)

	var mu sync.Mutex
	var reads []dbus.Flags
	app := connect(t, address, dbus.WithOutgoingInterceptor(func(m *dbus.Message) {
		if member, _ := m.Headers[dbus.FieldMember].Value().(string); member == "Get" {
			mu.Lock()
			defer mu.Unlock()
			reads = append(reads, m.Flags)
		}
	}))
	other := connect(t, address)
	us, them := app.Names()[0], other.Names()[0]

	if reachable(t, app) {
		t.Fatal("reachable with no watcher on the bus")
	}

	w := startWatcher(t, address)
	ours := []string{us + item}
	cases := []struct {
		name  string
		host  any
		items any
		want  bool
	}{
		{"our item by its path", true, ours, true},
		{"our item by the bus name alone", true, []string{us}, true},
		{"ours among others", true, []string{them + item, "org.example.Mail", us + item}, true},
		{"no host", false, ours, false},
		{"the host property is a string", "true", ours, false},
		{"the host property is a number", int32(1), ours, false},
		{"no host property", nil, ours, false},
		{"no items property", true, nil, false},
		{"nothing listed", true, []string{}, false},
		{"only another connection's item", true, []string{them + item}, false},
		{"our name is only a prefix of the entry", true, []string{us + "3" + item}, false},
		{"our name followed by something else", true, []string{us + "x"}, false},
		{"our name inside the entry", true, []string{"x" + us}, false},
		{"the items are one string", true, us + item, false},
		{"the items are numbers", true, []int32{1}, false},
	}
	for _, c := range cases {
		w.set(c.host, c.items)
		if got := reachable(t, app); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	// asking the question starts nobody
	mu.Lock()
	if len(reads) == 0 {
		t.Error("no property was read with Properties.Get")
	}
	for _, f := range reads {
		if f&dbus.FlagNoAutoStart == 0 {
			t.Errorf("a read without the no-auto-start flag: %v", f)
			break
		}
	}
	mu.Unlock()
	// and takes no name. godbus lists the unique name a second time once the bus
	// has announced it, so only the other names count.
	if names := app.Names(); slices.ContainsFunc(names, func(n string) bool { return n != us }) {
		t.Errorf("names after the calls = %q", names)
	}

	w.set(true, ours)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if desktop.TrayReachable(ctx, app) {
		t.Error("reachable with a cancelled context")
	}
}

// Its own bus: the connection here owns a second name.
func TestTrayReachableByAWellKnownName(t *testing.T) {
	t.Parallel()
	address := privateBus(t)
	w := startWatcher(t, address)
	app := connect(t, address)
	const name = "org.kde.StatusNotifierItem-4242-1"
	own(t, app, name)
	for _, entry := range []string{name, name + item} {
		w.set(true, []string{entry})
		// godbus learns the name from a signal that may come a moment later
		deadline := time.Now().Add(busWait)
		for !reachable(t, app) {
			if time.Now().After(deadline) {
				t.Fatalf("an item listed as %q was never found", entry)
			}
			<-time.After(5 * time.Millisecond)
		}
	}
}

// A watcher that does not answer must not hang the close of the window.
func TestTrayReachableStopsWithItsContext(t *testing.T) {
	t.Parallel()
	address := privateBus(t)
	w := startWatcher(t, address)
	app := connect(t, address)
	w.set(true, []string{app.Names()[0] + item})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	w.mu.Lock()
	w.stall = release
	w.mu.Unlock()

	done := make(chan bool, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	go func() { done <- desktop.TrayReachable(ctx, app) }()
	select {
	case got := <-done:
		if got {
			t.Error("reachable without an answer")
		}
	case <-time.After(busWait):
		t.Fatal("TrayReachable did not return when its context ended")
	}
}

// Red if the icon guard asks for a tray host, or takes another name for the
// tray item of this process. No watcher runs on this bus.
func TestTrayItemRegistered(t *testing.T) {
	t.Parallel()
	if desktop.TrayItemRegistered(nil) {
		t.Error("registered without a connection")
	}
	address := privateBus(t)
	ours := fmt.Sprintf("org.kde.StatusNotifierItem-%d-", os.Getpid())
	app, other := connect(t, address), connect(t, address)
	own(t, other, ours+"2") // another connection's name is not this one's
	for _, name := range []string{
		"org.example.Mail",
		fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid()+1),
		fmt.Sprintf("org.kde.StatusNotifierItem-%d0-1", os.Getpid()),
		"x." + ours + "1",
	} {
		own(t, app, name)
		eventually(t, name, func() bool { return slices.Contains(app.Names(), name) })
		if desktop.TrayItemRegistered(app) {
			t.Errorf("registered with the names %q", app.Names())
		}
	}
	own(t, app, ours+"1")
	eventually(t, "the tray item's name", func() bool { return desktop.TrayItemRegistered(app) })
}

// godbus learns a name from a signal that may come a moment later.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(busWait)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		<-time.After(5 * time.Millisecond)
	}
}

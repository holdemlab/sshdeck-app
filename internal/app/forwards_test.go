package app_test

import (
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/holdemlab/sshdeck-core/tunnel"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func describe(t *testing.T, spec string) string {
	t.Helper()
	sp, err := tunnel.Parse(spec)
	check(t, err)
	return sp.Describe()
}

func echoListener(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	check(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func one(t *testing.T, list []app.ForwardInfo) app.ForwardInfo {
	t.Helper()
	if len(list) != 1 {
		t.Fatalf("forwards = %+v", list)
	}
	return list[0]
}

// Not parallel: a process that another test starts at that moment keeps a port
// that was just closed in use, and this test listens on such ports.
func TestForwardLifecycle(t *testing.T) {
	f := newFixture(t)
	dest, local := echoListener(t), freePort(t)
	spec := fmt.Sprintf("L %d:127.0.0.1:%d", local, dest)
	id := f.add("a", newServer(t, nil), func(e *app.SessionEdit) { e.Forwards = []string{spec} })
	info := f.connect(id)
	if got := one(t, must(f.svc.Forwards(info.ID))(t)); got.State != "off" || !got.Wanted || got.Kind != "L" || got.Public {
		t.Errorf("before connecting: %+v", got)
	}
	res := f.attach(info.ID, 0)
	f.drive(info.ID, res.Att, "connected", stdAnswer)

	var got app.ForwardInfo
	eventually(t, "listening", func() bool { got = one(t, must(f.svc.Forwards(info.ID))(t)); return got.State == "listening" })
	sp, err := tunnel.Parse(spec)
	check(t, err)
	if got.Spec != sp.String() || got.Describe != sp.Describe() || got.Error != "" || got.Addr == "" {
		t.Errorf("forward = %+v", got)
	}

	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", local))
	check(t, err)
	defer c.Close()
	c.SetDeadline(time.Now().Add(waitFor))
	_, err = c.Write([]byte("through"))
	check(t, err)
	buf := make([]byte, 7)
	_, err = io.ReadFull(c, buf)
	check(t, err)
	eventually(t, "counters of the open connection", func() bool {
		g := one(t, must(f.svc.Forwards(info.ID))(t))
		return g.Active == 1 && g.Total == 1
	})
	// the core adds a connection's bytes when its copy ends
	check(t, c.Close())
	eventually(t, "counters after the connection closed", func() bool {
		g := one(t, must(f.svc.Forwards(info.ID))(t))
		return g.Active == 0 && g.Total == 1 && g.Bytes > 0
	})

	_, err = f.svc.AddForward(info.ID, spec, false)
	wantCode(t, err, app.CodeExists)
	_, err = f.svc.AddForward(info.ID, "garbage", false)
	wantCode(t, err, app.CodeInvalid)
	_, err = f.svc.ToggleForward(info.ID, "garbage")
	wantCode(t, err, app.CodeInvalid)
	_, err = f.svc.RemoveForward(info.ID, "garbage")
	wantCode(t, err, app.CodeInvalid)
	_, err = f.svc.ToggleForward(info.ID, "D 1")
	wantCode(t, err, app.CodeNotFound)
	_, err = f.svc.RemoveForward(info.ID, "D 1")
	wantCode(t, err, app.CodeNotFound)

	if g := one(t, must(f.svc.ToggleForward(info.ID, got.Spec))(t)); g.State != "off" || g.Wanted {
		t.Errorf("toggled off: %+v", g)
	}
	if g := one(t, must(f.svc.ToggleForward(info.ID, got.Spec))(t)); g.State != "listening" || !g.Wanted {
		t.Errorf("toggled on: %+v", g)
	}

	two := must(f.svc.AddForward(info.ID, fmt.Sprintf("D %d", freePort(t)), false))(t)
	if len(two) != 2 || two[0].Kind != "L" || two[1].Kind != "D" || two[1].State != "listening" {
		t.Errorf("creation order: %+v", two)
	}
	if left := one(t, must(f.svc.RemoveForward(info.ID, got.Spec))(t)); left.Kind != "D" {
		t.Errorf("left %+v", left)
	}
	if l := must(f.svc.RemoveForward(info.ID, two[1].Spec))(t); l == nil || len(l) != 0 {
		t.Errorf("empty list = %#v, want [] not null", l)
	}
}

func TestFailedForwardIsListedNotAnError(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	info, _ := f.open(f.add("a", newServer(t, nil)))
	busy := echoListener(t)
	list, err := f.svc.AddForward(info.ID, fmt.Sprintf("L %d:localhost:1", busy), false)
	check(t, err)
	if g := one(t, list); g.State != "failed" || g.Error == "" {
		t.Errorf("forward = %+v", g)
	}
	list, err = f.svc.ToggleForward(info.ID, list[0].Spec)
	check(t, err)
	if g := one(t, list); g.State != "failed" {
		t.Errorf("retried: %+v", g)
	}
}

func TestForwardEventReachesThePage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	info, att := f.open(f.add("a", newServer(t, nil)))
	busy := echoListener(t)
	must(f.svc.AddForward(info.ID, fmt.Sprintf("L %d:localhost:1", busy), false))(t)
	f.ev.wait(t, "a forward event", func([]app.SessionEvent) bool {
		for _, e := range f.ev.of(info.ID, att) {
			if e.Kind == "forward" {
				return e.Spec != "" && e.Text != "" && e.Failed
			}
		}
		return false
	})
}

// 192.0.2.1 (TEST-NET-1) counts as public and can never be bound, so no test
// opens a port to the network.
// Not parallel, for the reason above TestForwardLifecycle.
func TestPublicForwardsNeedConfirmation(t *testing.T) {
	f := newFixture(t)
	srv := newServer(t, nil)
	specs := []string{
		fmt.Sprintf("L 0.0.0.0:%d:localhost:80", freePort(t)),
		"D 192.0.2.1:1080",
	}
	id := f.add("pub", srv, func(e *app.SessionEdit) { e.Forwards = specs })
	_, err := f.svc.Connect(id, false, false)
	wantCode(t, err, app.CodeConfirmPublic)
	want := describe(t, specs[0]) + ", " + describe(t, specs[1])
	if !strings.HasSuffix(err.Error(), "] "+want) {
		t.Errorf("message = %q, want %q", err, want)
	}
	if all := must(f.svc.Sessions())(t); len(all) != 0 {
		t.Fatalf("a refused Connect opened a session: %+v", all)
	}

	ok := f.add("allowed", srv, func(e *app.SessionEdit) { e.Forwards = []string{"D 192.0.2.1:1081"} })
	info, err := f.svc.Connect(ok, false, true)
	check(t, err)
	res := f.attach(info.ID, 0)
	f.drive(info.ID, res.Att, "connected", stdAnswer)
	if g := one(t, must(f.svc.Forwards(info.ID))(t)); !g.Public {
		t.Errorf("forward = %+v", g)
	}

	for _, spec := range []string{specs[0], "D 192.0.2.1:1082", "L [::]:1083:localhost:80", "L example.invalid:1084:localhost:80"} {
		_, err := f.svc.AddForward(info.ID, spec, false)
		if app.CodeOf(err) != app.CodeConfirmPublic || !strings.Contains(err.Error(), describe(t, spec)) {
			t.Errorf("AddForward(%q) = %v, want E_CONFIRM_PUBLIC with the description", spec, err)
		}
	}
	list, err := f.svc.AddForward(info.ID, "D 192.0.2.1:1085", true)
	check(t, err)
	if len(list) != 2 {
		t.Errorf("forwards = %+v", list)
	}
	// loopback addresses, and remote forwards, need no confirmation
	for _, spec := range []string{
		fmt.Sprintf("L localhost:%d:localhost:80", freePort(t)),
		fmt.Sprintf("L 127.0.0.2:%d:localhost:80", freePort(t)),
		fmt.Sprintf("D [::1]:%d", freePort(t)),
		fmt.Sprintf("R 0.0.0.0:%d:localhost:80", freePort(t)),
	} {
		list, err := f.svc.AddForward(info.ID, spec, false)
		if err != nil {
			t.Errorf("AddForward(%q): %v", spec, err)
			continue
		}
		if last := list[len(list)-1]; last.Public {
			t.Errorf("%q is marked public: %+v", spec, last)
		}
	}
}

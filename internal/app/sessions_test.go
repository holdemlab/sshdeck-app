package app_test

import (
	"io"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/sshtest"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func TestConnectAttachAndEventOrder(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	srv := newServer(t, nil)
	must(f.svc.SaveFolder(app.FolderEdit{Name: "prod", Color: "red"}))(t)
	id := f.add("web-01", srv, func(e *app.SessionEdit) { e.Folder = "prod" })

	info := f.connect(id)
	if info.ID == 0 || info.Kind != "shell" || info.Name != "web-01" || info.ConfigID != "prod/web-01" ||
		info.Route != "demo@127.0.0.1" || info.Cols != 80 || info.Rows != 24 || info.Color != "red" || info.Att != 0 {
		t.Errorf("Connect = %+v", info)
	}
	res := f.attach(info.ID, 0)
	if res.Att != 1 || res.Info.Att != 1 || res.Info.ID != info.ID {
		t.Errorf("Attach = %+v; the first attachment number is 1", res)
	}
	connected, prompts := f.drive(info.ID, res.Att, "connected", stdAnswer)
	if connected.Att != res.Att || len(prompts) != 2 {
		t.Fatalf("connected %+v prompts %+v", connected, prompts)
	}
	if p := prompts[0]; p.Kind != "hostkey" || !p.Echo || !strings.Contains(p.Text, "SHA256:") {
		t.Errorf("host key prompt = %+v", p)
	}
	if p := prompts[1]; p.Kind != "secret" || p.Echo || !strings.Contains(p.Text, "password") {
		t.Errorf("password prompt = %+v", p)
	}
	f.waitOutput(info.ID, res.Att, "welcome xterm-256color 80x24")
	events := f.ev.of(info.ID, res.Att)
	if events[0].Kind != "state" || events[0].ReplayFrom == nil || *events[0].ReplayFrom != 0 {
		t.Errorf("first event = %+v", events[0])
	}
	for _, e := range events[1:] {
		if e.ReplayFrom != nil {
			t.Errorf("replayFrom on a later event: %+v", e)
		}
	}
	if !strings.Contains(string(read(t, f.path("known_hosts"))), "ssh-ed25519") {
		t.Error("the accepted host key is not in Dir/known_hosts")
	}
	wantMode(t, f.path("known_hosts"), 0o600)

	check(t, f.svc.Write(info.ID, "hello\r"))
	f.waitOutput(info.ID, res.Att, "you said: hello")
	check(t, f.svc.Resize(info.ID, 100, 30))
	eventually(t, "the new size on the server", func() bool {
		return slices.ContainsFunc(srv.SizeList(), func(p sshtest.Pty) bool { return p.Width == 100 && p.Height == 30 })
	})
	if got := f.info(info.ID); got.Cols != 100 || got.Rows != 30 || got.State != "connected" || got.Att != res.Att {
		t.Errorf("Sessions = %+v", got)
	}

	// the second connection asks no host key
	second := f.connect(id)
	if second.ID <= info.ID {
		t.Errorf("ids %d then %d", info.ID, second.ID)
	}
	res2 := f.attach(second.ID, 0)
	_, prompts = f.drive(second.ID, res2.Att, "connected", stdAnswer)
	for _, p := range prompts {
		if p.Kind == "hostkey" {
			t.Errorf("asked again: %+v", p)
		}
	}
	all := must(f.svc.Sessions())(t)
	if len(all) != 2 || all[0].ID != info.ID || all[1].ID != second.ID {
		t.Errorf("Sessions = %+v", all)
	}
}

func TestPendingPromptSurvivesWithoutAPage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	info := f.connect(f.add("a", newServer(t, nil)))
	var pending *app.Prompt
	eventually(t, "a pending prompt while detached", func() bool { pending = f.info(info.ID).Prompt; return pending != nil })
	if pending.Kind != "hostkey" || f.info(info.ID).State != "connecting" || f.info(info.ID).Att != 0 {
		t.Errorf("info = %+v", f.info(info.ID))
	}
	res := f.attach(info.ID, 0)
	if res.Info.Prompt == nil || res.Info.Prompt.ID != pending.ID {
		t.Errorf("Attach info prompt = %+v", res.Info.Prompt)
	}
	f.drive(info.ID, res.Att, "connected", stdAnswer)
}

func TestStaleAndCanceledPrompts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	info := f.connect(f.add("a", newServer(t, nil)))
	var p *app.Prompt
	eventually(t, "a prompt", func() bool { p = f.info(info.ID).Prompt; return p != nil })
	wantCode(t, f.svc.Answer(info.ID, p.ID+100, "yes"), app.CodeNoPrompt)
	wantCode(t, f.svc.CancelPrompt(info.ID, p.ID+100), app.CodeNoPrompt)
	res := f.attach(info.ID, 0)
	check(t, f.svc.CancelPrompt(info.ID, p.ID))
	f.handled[p.ID] = true // Attach delivered it before it was canceled
	closed, _ := f.drive(info.ID, res.Att, "closed", nil)
	if closed.Reason != "" {
		t.Errorf("reason after cancel = %q", closed.Reason)
	}
	wantCode(t, f.svc.Answer(info.ID, p.ID, "yes"), app.CodeNoPrompt)
}

func TestConnectionFailures(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	srv := newServer(t, nil)

	t.Run("wrong password", func(t *testing.T) {
		info := f.connect(f.add("wrong", srv))
		res := f.attach(info.ID, 0)
		closed, _ := f.drive(info.ID, res.Att, "closed", func(p app.Prompt) string {
			if p.Kind == "hostkey" {
				return "yes"
			}
			return "not-it"
		})
		if !strings.Contains(closed.Reason, "authentication failed") {
			t.Errorf("reason = %q", closed.Reason)
		}
		wantCode(t, f.svc.Write(info.ID, "x"), app.CodeNotConnected)
	})
	t.Run("closed port", func(t *testing.T) {
		must(f.svc.SaveSession(app.SessionEdit{Name: "dead", Host: "127.0.0.1", Port: freePort(t), User: "demo"}))(t)
		info := f.connect("dead")
		f.attach(info.ID, 0)
		eventually(t, "closed", func() bool { return f.info(info.ID).State == "closed" })
		if f.info(info.ID).Reason == "" {
			t.Error("no reason")
		}
	})
}

func TestConnectErrors(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, err := f.svc.Connect("no/such", false, false)
	wantCode(t, err, app.CodeNotFound)
	must(f.svc.SaveSession(app.SessionEdit{Name: "a", Host: "h", Jump: "j:notaport"}))(t)
	_, err = f.svc.Connect("a", false, false)
	wantCode(t, err, app.CodeInvalid)
	if all := must(f.svc.Sessions())(t); len(all) != 0 {
		t.Errorf("sessions = %+v", all)
	}
}

func TestUnknownSessionID(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	const id = 999
	for name, err := range map[string]error{
		"Attach":       second(f.svc.Attach(id, 0)),
		"Detach":       f.svc.Detach(id),
		"Write":        f.svc.Write(id, "x"),
		"Resize":       f.svc.Resize(id, 80, 24),
		"Answer":       f.svc.Answer(id, 1, "x"),
		"CancelPrompt": f.svc.CancelPrompt(id, 1),
		"Reconnect":    second(f.svc.Reconnect(id)),
		"Disconnect":   second(f.svc.Disconnect(id)),
		"CloseSession": f.svc.CloseSession(id),
		"Forwards":     second(f.svc.Forwards(id)),
		"AddForward":   second(f.svc.AddForward(id, "L 1:localhost:2", false)),
		"Toggle":       second(f.svc.ToggleForward(id, "L 1:localhost:2")),
		"Remove":       second(f.svc.RemoveForward(id, "L 1:localhost:2")),
		"InstallKey":   second(f.svc.InstallKey(id, "/nope")),
	} {
		if app.CodeOf(err) != app.CodeNotFound {
			t.Errorf("%s: %v, want E_NOT_FOUND", name, err)
		}
	}
	check(t, f.svc.Ack(id, 1, 1))
	check(t, f.svc.DetachAll())
}

func second[T any](_ T, err error) error { return err }

func TestInputLimits(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	sink := func(ch ssh.Channel, _ sshtest.Pty, _ string, _ <-chan sshtest.Pty) uint32 {
		io.Copy(io.Discard, ch)
		return 0
	}
	info, _ := f.open(f.add("a", newServer(t, sink)))
	check(t, f.svc.Write(info.ID, strings.Repeat("a", app.MaxWrite)))
	wantCode(t, f.svc.Write(info.ID, strings.Repeat("a", app.MaxWrite+1)), app.CodeInvalid)
	for _, size := range [][2]int{{0, 24}, {80, 0}, {1001, 24}} {
		wantCode(t, f.svc.Resize(info.ID, size[0], size[1]), app.CodeInvalid)
	}
}

func TestDisconnectReconnectClose(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	srv := newServer(t, nil)
	info, att := f.open(f.add("a", srv))
	_, err := f.svc.Reconnect(info.ID)
	wantCode(t, err, app.CodeBusy)

	check(t, f.svc.Write(info.ID, "exit\r"))
	closed, _ := f.drive(info.ID, att, "closed", nil)
	if closed.Reason != "" {
		t.Errorf("reason after exit = %q", closed.Reason)
	}
	again := must(f.svc.Reconnect(info.ID))(t)
	if again.ID != info.ID || again.State == "closed" {
		t.Errorf("Reconnect = %+v", again)
	}
	res := f.attach(info.ID, 0)
	f.drive(info.ID, res.Att, "connected", stdAnswer)

	dis := must(f.svc.Disconnect(info.ID))(t)
	if dis.State != "closed" || dis.Reason != "" || dis.Att != res.Att {
		t.Errorf("Disconnect = %+v; it must stay attached", dis)
	}
	f.drive(info.ID, res.Att, "closed", nil) // the final state still arrives
	must(f.svc.Disconnect(info.ID))(t)

	check(t, f.svc.CloseSession(info.ID))
	if all := must(f.svc.Sessions())(t); len(all) != 0 {
		t.Errorf("sessions = %+v", all)
	}
	wantCode(t, f.svc.CloseSession(info.ID), app.CodeNotFound)
}

func TestReconnectFollowsTheTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first, other := newServer(t, nil), newServer(t, nil)
	info, _ := f.open(f.add("a", first))
	must(f.svc.Disconnect(info.ID))(t)

	// changed and renamed: the fresh entry is used and ConfigID follows
	host, port := hostPort(t, other.Addr)
	must(f.svc.SaveSession(app.SessionEdit{OldID: "a", Folder: "dir", Name: "b", Host: host, Port: port, User: "jumper"}))(t)
	if got := f.info(info.ID).ConfigID; got != "dir/b" {
		t.Errorf("configId after rename = %q", got)
	}
	must(f.svc.SaveFolder(app.FolderEdit{OldPath: "dir", Name: "dir2"}))(t)
	if got := f.info(info.ID).ConfigID; got != "dir2/b" {
		t.Errorf("configId after folder rename = %q", got)
	}
	r := must(f.svc.Reconnect(info.ID))(t)
	if r.Route != "jumper@127.0.0.1" {
		t.Errorf("route = %q", r.Route)
	}
	res := f.attach(info.ID, 0)
	f.drive(info.ID, res.Att, "connected", stdAnswer)
	if len(other.LoginList()) != 1 {
		t.Errorf("logins on the new server: %v", other.LoginList())
	}
	must(f.svc.Disconnect(info.ID))(t)

	// broken: nothing changes
	must(f.svc.SaveSession(app.SessionEdit{OldID: "dir2/b", Folder: "dir2", Name: "b", Host: host, Port: port, Jump: "x:bad"}))(t)
	_, err := f.svc.Reconnect(info.ID)
	wantCode(t, err, app.CodeInvalid)
	if got := f.info(info.ID); got.State != "closed" || got.Route != "jumper@127.0.0.1" {
		t.Errorf("after a failed reconnect: %+v", got)
	}

	// deleted: the stored spec is reused
	must(f.svc.DeleteSession("dir2/b"))(t)
	r = must(f.svc.Reconnect(info.ID))(t)
	if r.Route != "jumper@127.0.0.1" {
		t.Errorf("route = %q", r.Route)
	}
	res = f.attach(info.ID, 0)
	f.drive(info.ID, res.Att, "connected", stdAnswer)
}

func TestDeletingAnEntryLeavesItsSessionRunning(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	info, att := f.open(f.add("a", newServer(t, nil)))
	must(f.svc.DeleteSession("a"))(t)
	check(t, f.svc.Write(info.ID, "still\r"))
	f.waitOutput(info.ID, att, "you said: still")
}

func TestJumpHost(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	jump, target := newServer(t, nil), newServer(t, nil)
	f.add("gate", jump, func(e *app.SessionEdit) { e.User = "jumper" })
	info, att := f.open(f.add("far", target, func(e *app.SessionEdit) { e.Jump = "gate" }))
	if info.Route != "jumper@127.0.0.1 → demo@127.0.0.1" {
		t.Errorf("route = %q", info.Route)
	}
	f.waitOutput(info.ID, att, "welcome")
	if len(jump.LoginList()) != 1 || len(target.LoginList()) != 1 {
		t.Errorf("logins: %v %v", jump.LoginList(), target.LoginList())
	}
}

func TestTunnelOnly(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.add("a", newServer(t, nil), func(e *app.SessionEdit) { e.Command = "never" })
	info, err := f.svc.Connect(id, true, false)
	check(t, err)
	if info.Kind != "tunnel" {
		t.Errorf("kind = %q", info.Kind)
	}
	res := f.attach(info.ID, 0)
	f.drive(info.ID, res.Att, "connected", stdAnswer)
	if _, data := f.output(info.ID, res.Att); len(data) != 0 {
		t.Errorf("output of a tunnel session: %q", data)
	}
}

// Not parallel: sets SHELL and HOME.
func TestOpenLocal(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", t.TempDir())
	f := newFixture(t)
	info := must(f.svc.OpenLocal())(t)
	if info.Kind != "local" || info.Name != "local" || info.ConfigID != "" {
		t.Errorf("OpenLocal = %+v", info)
	}
	res := f.attach(info.ID, 0)
	f.drive(info.ID, res.Att, "connected", nil)
	check(t, f.svc.Write(info.ID, "echo mark-$((6*7))\n"))
	f.waitOutput(info.ID, res.Att, "mark-42")
	_, err := f.svc.Forwards(info.ID)
	wantCode(t, err, app.CodeUnsupported)
	_, err = f.svc.AddForward(info.ID, "D 1080", false)
	wantCode(t, err, app.CodeUnsupported)
	must(f.svc.Disconnect(info.ID))(t)
	r := must(f.svc.Reconnect(info.ID))(t)
	if r.Kind != "local" {
		t.Errorf("Reconnect = %+v", r)
	}
}

// connFrom is where the newest connection attempt begins in the output.
func TestConnFromMarksTheNewestAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	info, att := f.open(f.add("a", newServer(t, nil)))
	if info.ConnFrom != 0 {
		t.Errorf("connFrom = %d after Connect", info.ConnFrom)
	}
	var want uint64
	for cycle := range 2 {
		word := "cycle" + itoa(cycle)
		check(t, f.svc.Write(info.ID, word+"\r"))
		f.waitOutput(info.ID, att, "you said: "+word)

		// rejected: the session is live
		_, err := f.svc.Reconnect(info.ID)
		wantCode(t, err, app.CodeBusy)
		if got := f.info(info.ID).ConnFrom; got != want {
			t.Errorf("connFrom = %d after a rejected Reconnect, want %d", got, want)
		}

		dis := must(f.svc.Disconnect(info.ID))(t)
		if dis.Offset <= want || dis.ConnFrom != want {
			t.Fatalf("Disconnect: offset %d connFrom %d, previous connFrom %d", dis.Offset, dis.ConnFrom, want)
		}
		f.drive(info.ID, att, "closed", nil)
		want = dis.Offset
		mark := f.ev.count()

		if got := must(f.svc.Reconnect(info.ID))(t).ConnFrom; got != want {
			t.Errorf("Reconnect: connFrom = %d, want %d", got, want)
		}
		res := f.attach(info.ID, 0)
		att = res.Att
		f.drive(info.ID, att, "connected", stdAnswer)
		if got := f.info(info.ID).ConnFrom; res.Info.ConnFrom != want || got != want {
			t.Errorf("Attach %d, Sessions %d, want %d", res.Info.ConnFrom, got, want)
		}
		events, _ := f.ev.snapshot()
		states := 0
		for _, e := range events[mark:] {
			if e.ID != info.ID || e.Kind != "state" || e.Info.State == "closed" {
				continue
			}
			states++
			if e.Info.ConnFrom != want {
				t.Errorf("%s event: connFrom = %d, want %d", e.Info.State, e.Info.ConnFrom, want)
			}
		}
		if states == 0 {
			t.Error("no state event of the new attempt")
		}
	}
}

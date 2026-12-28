package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// fed opens a session whose output the test controls.
func fed(t *testing.T) (*fixture, app.SessionInfo, uint64, chan<- []byte) {
	t.Helper()
	f := newFixture(t)
	feed := make(chan []byte, 4)
	info, att := f.open(f.add("feed", newServer(t, feedShell(feed))))
	return f, info, att, feed
}

// produced waits until the core has taken n bytes of output.
func (f *fixture) produced(id uint64, n int) {
	f.t.Helper()
	eventually(f.t, "output offset", func() bool { return f.info(id).Offset == uint64(n) })
}

func (f *fixture) replayFrom(id, att uint64) uint64 {
	f.t.Helper()
	var from uint64
	f.ev.wait(f.t, "the first state of the attachment", func([]app.SessionEvent) bool {
		ev := f.ev.of(id, att)
		if len(ev) == 0 {
			return false
		}
		if ev[0].Kind != "state" || ev[0].ReplayFrom == nil {
			f.t.Fatalf("first event of an attachment = %+v", ev[0])
		}
		from = *ev[0].ReplayFrom
		return true
	})
	return from
}

// waitLen waits for n bytes of output and returns everything so far. It only
// decodes the last chunk while waiting.
func (f *fixture) waitLen(id, att uint64, n int) []byte {
	f.t.Helper()
	f.ev.wait(f.t, "replayed output", func([]app.SessionEvent) bool {
		var first, last *app.SessionEvent
		events := f.ev.of(id, att)
		for i := range events {
			if events[i].Kind == "output" {
				if first == nil {
					first = &events[i]
				}
				last = &events[i]
			}
		}
		if first == nil {
			return false
		}
		b, err := base64.StdEncoding.DecodeString(last.Data)
		check(f.t, err)
		return int(last.Offset-first.Offset)+len(b) >= n
	})
	_, data := f.output(id, att)
	return data
}

func TestResumeDeliversExactlyTheMissingBytes(t *testing.T) {
	t.Parallel()
	f, info, att, feed := fed(t)
	feed <- []byte("0123456789")
	f.waitOutput(info.ID, att, "0123456789")
	check(t, f.svc.DetachAll())
	if got := f.info(info.ID); got.Att != 0 {
		t.Errorf("att after DetachAll = %d", got.Att)
	}
	feed <- []byte("abcdefghij")
	f.produced(info.ID, 20)

	for _, c := range []struct {
		have, from uint64
		want       string
	}{
		{10, 10, "abcdefghij"},
		{7, 7, "789abcdefghij"}, // inside a chunk: trimmed
		{0, 0, "0123456789abcdefghij"},
		{999, 0, "0123456789abcdefghij"}, // beyond the end: from the buffer start
	} {
		res := f.attach(info.ID, c.have)
		if res.Att <= att {
			t.Fatalf("attachment numbers must grow: %d after %d", res.Att, att)
		}
		att = res.Att
		if res.Info.Offset != 20 || res.Info.State != "connected" {
			t.Errorf("Attach info = %+v", res.Info)
		}
		if from := f.replayFrom(info.ID, att); from != c.from {
			t.Errorf("have %d: replayFrom = %d, want %d", c.have, from, c.from)
		}
		data := f.waitLen(info.ID, att, len(c.want))
		from, _ := f.output(info.ID, att)
		if string(data) != c.want || from != c.from {
			t.Errorf("have %d: got %q from %d, want %q from %d", c.have, data, from, c.want, c.from)
		}
	}

	// have == end: nothing is replayed
	res := f.attach(info.ID, 20)
	if from := f.replayFrom(info.ID, res.Att); from != 20 {
		t.Errorf("replayFrom = %d", from)
	}
	feed <- []byte("K")
	if got := f.waitLen(info.ID, res.Att, 1); string(got) != "K" {
		t.Errorf("after have=end: %q", got)
	}
}

func TestReplayBeyondTheBuffer(t *testing.T) {
	t.Parallel()
	f, info, _, feed := fed(t)
	check(t, f.svc.Detach(info.ID))
	check(t, f.svc.Detach(info.ID)) // idempotent
	all := pattern(app.ReplayBytes + 300_000)
	feed <- all
	f.produced(info.ID, len(all))
	f.autoAck()
	res := f.attach(info.ID, 5)
	want := uint64(len(all) - app.ReplayBytes)
	if from := f.replayFrom(info.ID, res.Att); from != want {
		t.Fatalf("replayFrom = %d, want %d", from, want)
	}
	data := f.waitLen(info.ID, res.Att, app.ReplayBytes)
	if !bytes.Equal(data, all[want:]) {
		t.Error("the replayed bytes differ")
	}
}

func TestRetiredAttachmentGoesSilent(t *testing.T) {
	t.Parallel()
	for name, retire := range map[string]func(*fixture, uint64){
		"replaced": func(f *fixture, id uint64) { f.attach(id, 0) },
		"detached": func(f *fixture, id uint64) { check(f.t, f.svc.Detach(id)) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, info, att, feed := fed(t)
			retire(f, info.ID)
			n := len(f.ev.of(info.ID, att))
			feed <- []byte("later")
			f.produced(info.ID, 5)
			res := f.attach(info.ID, 0) // a barrier: the new observer has the bytes
			f.waitLen(info.ID, res.Att, 5)
			if extra := len(f.ev.of(info.ID, att)) - n; extra > 1 {
				t.Errorf("%d events from the retired attachment", extra)
			}
		})
	}
}

// emitted waits until output stops growing and returns its size.
func (f *fixture) stalled(id, att uint64, atLeast int) int {
	f.t.Helper()
	f.waitLen(id, att, atLeast)
	f.quiet()
	_, data := f.output(id, att)
	return len(data)
}

// quiet waits until nothing has been emitted for 300 ms (a negative check).
func (f *fixture) quiet() {
	f.t.Helper()
	deadline := time.After(waitFor)
	for {
		_, changed := f.ev.snapshot()
		select {
		case <-changed:
		case <-time.After(300 * time.Millisecond):
			return
		case <-deadline:
			f.t.Fatal("events never stopped")
		}
	}
}

func TestFlowControl(t *testing.T) {
	t.Parallel()
	f, info, att, feed := fed(t)
	all := pattern(2 << 20)
	feed <- all

	n := f.stalled(info.ID, att, app.HighWater)
	if n < app.HighWater || n > app.HighWater+app.MaxChunk {
		t.Fatalf("unacknowledged output = %d bytes, want %d..%d", n, app.HighWater, app.HighWater+app.MaxChunk)
	}
	for _, e := range f.ev.of(info.ID, att) {
		if e.Kind == "output" {
			raw, err := json.Marshal(e)
			check(t, err)
			if len(raw) >= 8192 {
				t.Fatalf("event JSON of %d bytes", len(raw))
			}
		}
	}

	// stale and unknown acknowledgements do nothing
	check(t, f.svc.Ack(info.ID, att+1000, uint64(n)))
	check(t, f.svc.Ack(info.ID+1000, att, uint64(n)))
	f.quiet()
	if _, data := f.output(info.ID, att); len(data) != n {
		t.Fatalf("a stale Ack released output: %d -> %d", n, len(data))
	}

	// a too large offset counts as "everything sent" and no more
	check(t, f.svc.Ack(info.ID, att, 1<<62))
	m := f.stalled(info.ID, att, n+app.HighWater)
	if m > n+app.HighWater+app.MaxChunk {
		t.Fatalf("after an oversized Ack: %d bytes past the first %d", m-n, n)
	}

	// acknowledging as it arrives delivers everything, in order
	f.autoAck()
	check(t, f.svc.Ack(info.ID, att, uint64(m)))
	data := f.waitLen(info.ID, att, len(all))
	if !bytes.Equal(data, all) {
		t.Error("output differs from what the server printed")
	}
}

func TestNoCallBlocksOnAStalledPage(t *testing.T) {
	t.Parallel()
	calls := map[string]func(*fixture, uint64){
		"DetachAll":    func(f *fixture, id uint64) { check(f.t, f.svc.DetachAll()) },
		"Detach":       func(f *fixture, id uint64) { check(f.t, f.svc.Detach(id)) },
		"Attach":       func(f *fixture, id uint64) { f.attach(id, 0) },
		"CloseSession": func(f *fixture, id uint64) { check(f.t, f.svc.CloseSession(id)) },
		"Disconnect":   func(f *fixture, id uint64) { must(f.svc.Disconnect(id))(f.t) },
		"Shutdown":     func(f *fixture, id uint64) { check(f.t, f.svc.ServiceShutdown()) },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, info, att, feed := fed(t)
			feed <- pattern(2 << 20)
			f.stalled(info.ID, att, app.HighWater)
			within(t, 5*time.Second, name, func() { call(f, info.ID) })
		})
	}
}

func TestDisconnectStillDeliversTheFinalState(t *testing.T) {
	t.Parallel()
	f, info, att, feed := fed(t)
	feed <- pattern(2 << 20)
	f.stalled(info.ID, att, app.HighWater)
	must(f.svc.Disconnect(info.ID))(t)
	f.autoAck()
	_, data := f.output(info.ID, att)
	check(t, f.svc.Ack(info.ID, att, uint64(len(data))))
	f.drive(info.ID, att, "closed", nil)
}

func TestOneStalledPageDoesNotStallOthers(t *testing.T) {
	t.Parallel()
	f, info, att, feed := fed(t)
	feed <- pattern(2 << 20)
	f.stalled(info.ID, att, app.HighWater)
	other, att2 := f.open(f.add("echo", newServer(t, nil)))
	check(t, f.svc.Write(other.ID, "ping\r"))
	f.waitOutput(other.ID, att2, "you said: ping")
}

// Red if a page that attaches later gets cleared output back, if the cleared
// offset moves back or past the output, or if a page loses what it lacks.
func TestClearOutput(t *testing.T) {
	t.Parallel()
	f, info, att, feed := fed(t)
	feed <- []byte("0123456789")
	f.waitOutput(info.ID, att, "0123456789")

	replay := func(have, from uint64, want string) {
		t.Helper()
		res := f.attach(info.ID, have)
		att = res.Att
		if got := f.replayFrom(info.ID, att); got != from {
			t.Fatalf("have %d: replayFrom = %d, want %d", have, got, from)
		}
		if want == "" {
			return
		}
		data := f.waitLen(info.ID, att, len(want))
		if got, _ := f.output(info.ID, att); string(data) != want || got != from {
			t.Errorf("have %d: got %q from %d, want %q from %d", have, data, got, want, from)
		}
	}
	check(t, f.svc.ClearOutput(info.ID, 4))
	replay(0, 4, "456789")
	replay(7, 7, "789") // what the page lacks above the offset is as before
	replay(999, 4, "456789")
	check(t, f.svc.ClearOutput(info.ID, 2))
	check(t, f.svc.ClearOutput(info.ID, 0))
	replay(0, 4, "456789")

	// beyond the output produced: only what there is now is forgotten
	check(t, f.svc.ClearOutput(info.ID, 1<<60))
	replay(0, 10, "")
	feed <- []byte("abc")
	f.waitOutput(info.ID, att, "abc")
	replay(0, 10, "abc")

	wantCode(t, f.svc.ClearOutput(999, 0), app.CodeNotFound)
	check(t, f.svc.CloseSession(info.ID))
	wantCode(t, f.svc.ClearOutput(info.ID, 1), app.CodeNotFound)
}

// Red if the cleared offset wins over the start of the retained output.
func TestClearOutputBelowTheBuffer(t *testing.T) {
	t.Parallel()
	f, info, att, feed := fed(t)
	feed <- []byte("0123456789")
	f.waitOutput(info.ID, att, "0123456789")
	check(t, f.svc.ClearOutput(info.ID, 5))
	check(t, f.svc.Detach(info.ID))
	all := pattern(app.ReplayBytes + 300_000)
	feed <- all
	f.produced(info.ID, 10+len(all))
	f.autoAck()
	res := f.attach(info.ID, 0)
	if from, want := f.replayFrom(info.ID, res.Att), uint64(10+len(all)-app.ReplayBytes); from != want {
		t.Errorf("replayFrom = %d, want %d", from, want)
	}
}

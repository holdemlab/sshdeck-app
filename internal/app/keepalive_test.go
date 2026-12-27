package app_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

type fakeKeepAlive struct {
	mu     sync.Mutex
	starts [][2]string
	stops  int
}

func (k *fakeKeepAlive) Start(title, text string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.starts = append(k.starts, [2]string{title, text})
}
func (k *fakeKeepAlive) Stop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.stops++
}
func (k *fakeKeepAlive) startList() [][2]string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([][2]string(nil), k.starts...)
}
func (k *fakeKeepAlive) counts() [2]int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return [2]int{len(k.starts), k.stops}
}

func TestKeepAliveFollowsLiveSessions(t *testing.T) {
	t.Parallel()
	ka := &fakeKeepAlive{}
	f := newFixture(t, func(o *app.Options) { o.KeepAlive = ka })
	srv := newServer(t, nil)
	a, _ := f.open(f.add("a", srv))
	b, _ := f.open(f.add("b", srv))
	if got := ka.counts(); got != [2]int{1, 0} {
		t.Fatalf("two live sessions: starts/stops = %v", got)
	}
	if got := ka.startList()[0]; got != [2]string{"sshdeck", "SSH sessions are active"} {
		t.Errorf("Start(%q)", got)
	}
	must(f.svc.Disconnect(a.ID))(t)
	if got := ka.counts(); got != [2]int{1, 0} {
		t.Fatalf("one live session: %v", got)
	}
	check(t, f.svc.CloseSession(b.ID))
	eventually(t, "keep-alive stop", func() bool { return ka.counts() == [2]int{1, 1} })

	// a reconnect starts it again; shutdown stops it
	must(f.svc.Reconnect(a.ID))(t)
	eventually(t, "second start", func() bool { return ka.counts() == [2]int{2, 1} })
	check(t, f.svc.ServiceShutdown())
	eventually(t, "stop at shutdown", func() bool { return ka.counts() == [2]int{2, 2} })
	check(t, f.svc.ServiceShutdown())
	if got := ka.counts(); got != [2]int{2, 2} {
		t.Errorf("second shutdown: %v", got)
	}
}

const gap = 150 * time.Millisecond

type calls struct {
	starts, stops atomic.Int32
	stopped       chan time.Time
}

func delayed(d time.Duration) (*calls, app.KeepAlive) {
	c := &calls{stopped: make(chan time.Time, 1000)}
	return c, app.DelayStop(
		func(string, string) { c.starts.Add(1) },
		func() { c.stops.Add(1); c.stopped <- time.Now() }, d)
}

func (c *calls) waitStop(t *testing.T) time.Time {
	t.Helper()
	select {
	case at := <-c.stopped:
		return at
	case <-time.After(5 * time.Second):
		t.Fatal("stop never ran")
		return time.Time{}
	}
}

// quiet waits past the gap, so that a wrongly scheduled stop would have run.
func (c *calls) quiet() int32 {
	time.Sleep(2 * gap)
	return c.stops.Load()
}

func TestDelayStop(t *testing.T) {
	t.Parallel()
	t.Run("start at once, early stop deferred", func(t *testing.T) {
		t.Parallel()
		c, ka := delayed(gap)
		started := time.Now()
		ka.Start("a", "b")
		if c.starts.Load() != 1 {
			t.Fatal("Start was not forwarded at once")
		}
		within(t, gap, "Stop", ka.Stop)
		if at := c.waitStop(t); at.Sub(started) < gap {
			t.Errorf("stop ran %v after Start", at.Sub(started))
		}
		if n := c.quiet(); n != 1 {
			t.Errorf("stop ran %d times", n)
		}
	})
	t.Run("after the gap", func(t *testing.T) {
		t.Parallel()
		c, ka := delayed(gap)
		ka.Start("a", "b")
		time.Sleep(gap + 20*time.Millisecond)
		ka.Stop()
		if n := c.stops.Load(); n != 1 {
			t.Errorf("stop ran %d times when Stop returned", n)
		}
	})
	t.Run("start cancels a waiting stop", func(t *testing.T) {
		t.Parallel()
		c, ka := delayed(gap)
		ka.Start("old", "")
		ka.Stop()
		ka.Start("new", "")
		if n := c.quiet(); n != 0 {
			t.Errorf("a cancelled stop ran %d times", n)
		}
	})
	t.Run("gap counts from the latest start", func(t *testing.T) {
		t.Parallel()
		c, ka := delayed(gap)
		ka.Start("old", "")
		ka.Stop()
		time.Sleep(gap / 2)
		latest := time.Now()
		ka.Start("new", "")
		ka.Stop()
		if at := c.waitStop(t); at.Sub(latest) < gap {
			t.Errorf("stop ran %v after the latest Start", at.Sub(latest))
		}
	})
	t.Run("redundant stop", func(t *testing.T) {
		t.Parallel()
		c, ka := delayed(gap)
		ka.Stop()
		if n := c.quiet(); n != 0 {
			t.Fatalf("Stop without Start ran stop %d times", n)
		}
		ka.Start("a", "b")
		ka.Stop()
		ka.Stop()
		c.waitStop(t)
		ka.Stop()
		if n := c.quiet(); n != 1 {
			t.Errorf("stop ran %d times", n)
		}
	})
	t.Run("concurrent", func(t *testing.T) {
		t.Parallel()
		c, ka := delayed(time.Millisecond)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for range 50 {
					ka.Start("a", "b")
					ka.Stop()
				}
			})
		}
		wg.Wait()
		eventually(t, "a final stop", func() bool { return c.stops.Load() > 0 })
	})
}

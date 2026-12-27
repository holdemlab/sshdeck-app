package app

import (
	"sync"
	"time"

	"github.com/holdemlab/sshdeck-core/i18n"
)

// KeepAlive keeps the process running while sessions are live.
type KeepAlive interface {
	Start(title, text string)
	Stop()
}

// DelayStop returns a KeepAlive that forwards Start at once and never runs
// stop sooner than gap after the latest Start. Android crashes an app that
// stops a foreground service which has not finished starting. start and stop
// must not call back into the returned KeepAlive.
func DelayStop(start func(title, text string), stop func(), gap time.Duration) KeepAlive {
	return &delayStop{start: start, stop: stop, gap: gap}
}

type delayStop struct {
	start func(title, text string)
	stop  func()
	gap   time.Duration

	mu         sync.Mutex // held while start and stop run
	running    bool       // a Start has not been followed by Stop
	startedAt  time.Time
	generation int // of the latest Start
}

func (d *delayStop) Start(title, text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.generation++ // cancels a scheduled stop
	d.running = true
	d.start(title, text)
	d.startedAt = time.Now()
}

func (d *delayStop) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.running {
		return
	}
	d.running = false
	wait := d.gap - time.Since(d.startedAt)
	if wait <= 0 {
		d.stop()
		return
	}
	generation := d.generation
	time.AfterFunc(wait, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if generation == d.generation {
			d.stop()
		}
	})
}

// liveness turns the core's live count into KeepAlive calls. The count arrives
// with core locks held, so it is only recorded there and a goroutine of its own
// talks to the platform.
type liveness struct {
	ka   KeepAlive
	wake chan struct{} // buffered: at most one pending look at live
	quit chan struct{}
	done chan struct{}
	once sync.Once

	mu   sync.Mutex
	live int
}

func newLiveness(ka KeepAlive) *liveness {
	l := &liveness{ka: ka, wake: make(chan struct{}, 1), quit: make(chan struct{}), done: make(chan struct{})}
	if ka == nil {
		close(l.done)
	} else {
		go l.run()
	}
	return l
}

func (l *liveness) set(n int) {
	l.mu.Lock()
	l.live = n
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *liveness) run() {
	defer close(l.done)
	running := false
	for {
		select {
		case <-l.wake:
		case <-l.quit:
			if running {
				l.ka.Stop()
			}
			return
		}
		l.mu.Lock()
		live := l.live
		l.mu.Unlock()
		switch {
		case live > 0 && !running:
			text := "SSH sessions are active"
			if i18n.Current() == i18n.UK {
				text = "Активні SSH-сесії"
			}
			l.ka.Start("sshdeck", text)
			running = true
		case live == 0 && running:
			l.ka.Stop()
			running = false
		}
	}
}

// close stops the keep-alive if it runs and ends the goroutine.
func (l *liveness) close() {
	l.once.Do(func() { close(l.quit) })
	<-l.done
}

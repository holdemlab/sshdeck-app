package app_test

// The check for a newer release at start, what is remembered of it, who is told
// and the setting that turns it off.

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func checks(u *fakeUpdater) (n int) {
	for _, call := range u.made() {
		if call == "Check" {
			n++
		}
	}
	return n
}

// heard records what OnUpdate was told.
type heard struct {
	mu  sync.Mutex
	got []string
}

func (v *heard) add(version string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.got = append(v.got, version)
}

func (v *heard) all() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.got)
}

func watched(t *testing.T, u *fakeUpdater, v *heard) *fixture {
	t.Helper()
	return newFixture(t, func(o *app.Options) { o.Update, o.OnUpdate = u, v.add })
}

func auto(t *testing.T, s *app.Service) app.UpdateInfo {
	t.Helper()
	got, err := s.AutoCheckUpdate()
	if err != nil {
		t.Errorf("AutoCheckUpdate: %v", err)
	}
	return got
}

var newer = app.UpdateInfo{Available: true, Version: "0.2.0", InPlace: true, Package: true}

// Red if the start check runs more than once, runs from Boot or answers
// otherwise than a manual check.
func TestAutoCheckUpdateOnce(t *testing.T) {
	t.Parallel()
	u := &fakeUpdater{inPlace: true, byPackage: true, version: "0.2.0"}
	f := updating(t, u)
	must(f.svc.Boot("en"))(t)
	if n := checks(u); n != 0 {
		t.Fatalf("Boot made %d checks", n)
	}
	for range 2 {
		if got := auto(t, f.svc); got != newer {
			t.Errorf("AutoCheckUpdate = %+v, want %+v", got, newer)
		}
	}
	if n := checks(u); n != 1 {
		t.Errorf("%d checks, want 1", n)
	}
	if len(u.left) != 1 || !near(u.left[0], app.UpdateCheckTimeout) {
		t.Errorf("time left to the deadline of Check = %v", u.left)
	}
	if slices.Contains(u.made(), "Apply") {
		t.Error("a check installed something")
	}
	manual := must(f.svc.CheckUpdate())(t)
	if manual != newer {
		t.Errorf("CheckUpdate = %+v", manual)
	}
}

// Red if a second page starts a check of its own or gets no answer while the
// first check runs.
func TestAutoCheckUpdateConcurrentCallersWait(t *testing.T) {
	t.Parallel()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	u := &fakeUpdater{inPlace: true, byPackage: true, version: "0.2.0", onCheck: func() {
		once.Do(func() { close(entered) })
		<-release
	}}
	f := updating(t, u)
	const callers = 4
	answers := make(chan app.UpdateInfo, callers)
	call := func() {
		got, err := f.svc.AutoCheckUpdate()
		if err != nil {
			t.Errorf("AutoCheckUpdate: %v", err)
		}
		answers <- got
	}
	go call()
	select {
	case <-entered:
	case <-time.After(waitFor):
		t.Fatal("the updater was never reached")
	}
	for range callers - 1 {
		go call()
	}
	early := 0
	select {
	case got := <-answers:
		early = 1
		t.Errorf("answered %+v while the first check runs", got)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	for range callers - early {
		select {
		case got := <-answers:
			if got != newer {
				t.Errorf("AutoCheckUpdate = %+v, want %+v", got, newer)
			}
		case <-time.After(waitFor):
			t.Fatal("a caller never got an answer")
		}
	}
	if n := checks(u); n != 1 {
		t.Errorf("%d checks, want 1", n)
	}
}

// Red if the check runs with the setting off, or later because it was turned
// on, or if a build without an updater reports an error.
func TestAutoCheckUpdateSkipped(t *testing.T) {
	t.Parallel()
	t.Run("turned off", func(t *testing.T) {
		t.Parallel()
		u, v := &fakeUpdater{inPlace: true, version: "0.2.0"}, &heard{}
		f := watched(t, u, v)
		s := app.DefaultSettings("linux")
		s.CheckUpdates = false
		must(f.svc.SaveSettings(s, "en"))(t)
		if got := auto(t, f.svc); got != (app.UpdateInfo{}) {
			t.Errorf("AutoCheckUpdate = %+v", got)
		}
		s.CheckUpdates = true // the first call of the process has decided
		must(f.svc.SaveSettings(s, "en"))(t)
		if got := auto(t, f.svc); got != (app.UpdateInfo{}) {
			t.Errorf("after turning it on: %+v", got)
		}
		if n := checks(u); n != 0 || len(v.all()) != 0 {
			t.Errorf("%d checks, told %q", n, v.all())
		}
	})
	t.Run("no updater", func(t *testing.T) {
		t.Parallel()
		v := &heard{}
		f := newFixture(t, func(o *app.Options) { o.OnUpdate = v.add })
		if got := auto(t, f.svc); got != (app.UpdateInfo{}) || len(v.all()) != 0 {
			t.Errorf("AutoCheckUpdate = %+v, told %q", got, v.all())
		}
	})
	t.Run("another operation holds the updater", func(t *testing.T) {
		t.Parallel()
		entered, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		u := &fakeUpdater{inPlace: true, byPackage: true, version: "0.2.0", onCheck: func() {
			once.Do(func() {
				close(entered)
				<-release
			})
		}}
		f := updating(t, u)
		manual := make(chan error, 1)
		go func() {
			_, err := f.svc.CheckUpdate()
			manual <- err
		}()
		select {
		case <-entered:
		case <-time.After(waitFor):
			t.Fatal("the updater was never reached")
		}
		within(t, waitFor, "AutoCheckUpdate", func() {
			if got := auto(t, f.svc); got != (app.UpdateInfo{}) {
				t.Errorf("AutoCheckUpdate = %+v", got)
			}
		})
		if n := checks(u); n != 1 {
			t.Errorf("%d checks while the updater was held", n)
		}
		close(release)
		check(t, <-manual)
		if got := auto(t, f.svc); got != newer {
			t.Errorf("after the manual check: %+v", got)
		}
	})
}

// Red if a manual check during the start check is refused or takes the start
// check's answer for its own, or if an installation no longer is refused.
func TestCheckUpdateWaitsForTheStartCheck(t *testing.T) {
	t.Parallel()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	u := &fakeUpdater{inPlace: true, byPackage: true, version: "0.2.0", onCheck: func() {
		once.Do(func() {
			close(entered)
			<-release
		})
	}}
	f := updating(t, u)
	started := make(chan struct{})
	go func() {
		defer close(started)
		auto(t, f.svc)
	}()
	select {
	case <-entered:
	case <-time.After(waitFor):
		t.Fatal("the updater was never reached")
	}
	within(t, waitFor, "InstallUpdate", func() { wantCode(t, f.svc.InstallUpdate(), app.CodeBusy) })

	type answer struct {
		info app.UpdateInfo
		err  error
	}
	manual := make(chan answer, 1)
	go func() {
		info, err := f.svc.CheckUpdate()
		manual <- answer{info, err}
	}()
	select {
	case got := <-manual:
		close(release)
		t.Fatalf("CheckUpdate = %+v, %v while the start check runs; want it to wait", got.info, got.err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case got := <-manual:
		if got.err != nil || got.info != newer {
			t.Errorf("CheckUpdate = %+v, %v", got.info, got.err)
		}
	case <-time.After(waitFor):
		t.Fatal("CheckUpdate never returned")
	}
	<-started
	if n := checks(u); n != 2 {
		t.Errorf("%d checks, want 2", n)
	}
}

// Red if a failure at start reaches the page, is told to the shell or is
// tried again, or if a later failure drops what was known.
func TestAutoCheckUpdateFailure(t *testing.T) {
	t.Parallel()
	t.Run("at start", func(t *testing.T) {
		t.Parallel()
		u, v := &fakeUpdater{inPlace: true, checkErr: errors.New("offline")}, &heard{}
		f := watched(t, u, v)
		for range 2 {
			if got := auto(t, f.svc); got != (app.UpdateInfo{}) {
				t.Errorf("AutoCheckUpdate = %+v", got)
			}
		}
		if n := checks(u); n != 1 || len(v.all()) != 0 {
			t.Errorf("%d checks, told %q", n, v.all())
		}
	})
	t.Run("of a later manual check", func(t *testing.T) {
		t.Parallel()
		u, v := &fakeUpdater{inPlace: true, byPackage: true, version: "0.2.0"}, &heard{}
		f := watched(t, u, v)
		auto(t, f.svc)
		u.checkErr = errors.New("offline")
		_, err := f.svc.CheckUpdate()
		wantCode(t, err, app.CodeIO)
		if got := auto(t, f.svc); got != newer {
			t.Errorf("AutoCheckUpdate = %+v, want the last successful answer", got)
		}
		if got := v.all(); !slices.Equal(got, []string{"0.2.0"}) {
			t.Errorf("told %q", got)
		}
	})
}

// Red if the shell is not told after a check, or if a manual check does not
// replace what the start check found.
func TestUpdateIsToldAndRemembered(t *testing.T) {
	t.Parallel()
	u, v := &fakeUpdater{inPlace: true, byPackage: true}, &heard{}
	f := watched(t, u, v)
	if got := auto(t, f.svc); got.Available {
		t.Errorf("up to date: %+v", got)
	}
	u.version = "0.2.0"
	must(f.svc.CheckUpdate())(t)
	if got := auto(t, f.svc); got != newer {
		t.Errorf("after a manual check: %+v", got)
	}
	u.version = ""
	none := must(f.svc.CheckUpdate())(t)
	if got := auto(t, f.svc); got != none {
		t.Errorf("after a check that finds none: %+v, want %+v", got, none)
	}
	if got, want := v.all(), []string{"", "0.2.0", ""}; !slices.Equal(got, want) {
		t.Errorf("told %q, want %q", got, want)
	}
	if n := checks(u); n != 3 {
		t.Errorf("%d checks, want 3", n)
	}
}

// Red if OnUpdate is called with the update lock or a service lock held.
func TestOnUpdateMayCallBack(t *testing.T) {
	t.Parallel()
	var svc *app.Service
	nested, calls := false, 0
	onUpdate := func(string) {
		calls++
		if nested {
			return
		}
		nested = true
		defer func() { nested = false }()
		if _, err := svc.Boot("en"); err != nil {
			t.Errorf("Boot: %v", err)
		}
		if err := svc.ForgetSecrets(); err != nil {
			t.Errorf("ForgetSecrets: %v", err)
		}
		if got, err := svc.AutoCheckUpdate(); err != nil || got.Version != "0.2.0" {
			t.Errorf("AutoCheckUpdate = %+v, %v", got, err)
		}
		if _, err := svc.CheckUpdate(); err != nil {
			t.Errorf("CheckUpdate: %v", err)
		}
	}
	u := &fakeUpdater{inPlace: true, version: "0.2.0"}
	f := newFixture(t, func(o *app.Options) { o.Update, o.OnUpdate = u, onUpdate })
	svc = f.svc
	within(t, waitFor, "the checks", func() {
		auto(t, svc)
		if _, err := svc.CheckUpdate(); err != nil {
			t.Errorf("CheckUpdate: %v", err)
		}
	})
	if calls != 4 {
		t.Errorf("OnUpdate was called %d times, want 4", calls)
	}
}

// Red if an older file or backup turns the check off, or "off" is lost.
func TestCheckUpdatesInFilesAndBackups(t *testing.T) {
	t.Parallel()
	load := func(dir string) bool {
		return must(newFixtureIn(t, dir).svc.Boot("en"))(t).Settings.CheckUpdates
	}
	for _, platform := range []string{"linux", "android", "windows", "darwin"} {
		if !app.DefaultSettings(platform).CheckUpdates {
			t.Errorf("%s: off by default", platform)
		}
	}
	if !load(dirWith(t, map[string]string{"settings.yaml": "font_size: 20\n"})) {
		t.Error("a file without check_updates turns the check off")
	}

	src := newDevice(t, freshDir(t))
	off := app.DefaultSettings("linux")
	off.CheckUpdates = false
	must(src.svc.SaveSettings(off, "en"))(t)
	if load(src.dir) || !strings.Contains(string(read(t, src.path("settings.yaml"))), "check_updates: false") {
		t.Error("off was not saved")
	}
	dst := newDevice(t, freshDir(t))
	dst.restore(src.export(false), "replace")
	if load(dst.dir) {
		t.Error("off was lost in a backup")
	}
	p := plainPayload(t)
	delete(p.Settings, "checkUpdates")
	dst.restore(sealed(t, p), "replace")
	if !load(dst.dir) {
		t.Error("a backup without checkUpdates turns the check off")
	}
}

package app_test

// Checking for a newer release, installing it and opening the release page.

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

const releasesURL = projectURL + "/releases/latest"

var _ = &app.Version // a variable, so that -ldflags -X can stamp it

func TestUpdateConstants(t *testing.T) {
	t.Parallel()
	if app.ReleasesURL != releasesURL || app.UpdateCheckTimeout != 30*time.Second || app.UpdateApplyTimeout != 15*time.Minute {
		t.Errorf("ReleasesURL %q, UpdateCheckTimeout %v, UpdateApplyTimeout %v",
			app.ReleasesURL, app.UpdateCheckTimeout, app.UpdateApplyTimeout)
	}
}

// fakeUpdater records its calls and their contexts.
type fakeUpdater struct {
	inPlace   bool
	byPackage bool
	version   string
	checkErr  error
	applyErr  error
	dismissed bool   // the password window was closed: Apply returns false, nil
	restart   bool   // Apply returns true together with applyErr
	onCheck   func() // called without the lock
	onApply   func()

	mu    sync.Mutex
	calls []string
	ctxs  []context.Context
	left  []time.Duration // time to the deadline of each context, at the call
}

func (u *fakeUpdater) record(name string, ctx context.Context) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls = append(u.calls, name)
	if ctx == nil {
		return
	}
	u.ctxs = append(u.ctxs, ctx)
	left := time.Duration(-1)
	if d, ok := ctx.Deadline(); ok {
		left = time.Until(d)
	}
	u.left = append(u.left, left)
}

func (u *fakeUpdater) made() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.calls)
}

func (u *fakeUpdater) InPlace() bool { u.record("InPlace", nil); return u.inPlace }

func (u *fakeUpdater) Package() bool { u.record("Package", nil); return u.byPackage }

func (u *fakeUpdater) Check(ctx context.Context) (string, error) {
	u.record("Check", ctx)
	if u.onCheck != nil {
		u.onCheck()
	}
	return u.version, u.checkErr
}

func (u *fakeUpdater) Apply(ctx context.Context) (bool, error) {
	u.record("Apply", ctx)
	if u.onApply != nil {
		u.onApply()
	}
	return u.restart || (!u.dismissed && u.applyErr == nil), u.applyErr
}

func updating(t *testing.T, u *fakeUpdater) *fixture {
	t.Helper()
	return newFixture(t, func(o *app.Options) { o.Update = u })
}

// near reports whether a deadline that was left away is the timeout, allowing
// for the time the call itself took.
func near(left, timeout time.Duration) bool { return left > timeout-10*time.Second && left <= timeout }

func TestWithoutAnUpdater(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if must(f.svc.Boot("en"))(t).CanUpdate {
		t.Error("CanUpdate without an updater")
	}
	_, err := f.svc.CheckUpdate()
	wantCode(t, err, app.CodeUnsupported)
	wantCode(t, f.svc.InstallUpdate(), app.CodeUnsupported)
}

func TestBootCanUpdate(t *testing.T) {
	t.Parallel()
	u := &fakeUpdater{}
	if !must(updating(t, u).svc.Boot("en"))(t).CanUpdate {
		t.Error("CanUpdate is false with an updater")
	}
	if got := u.made(); slices.Contains(got, "Check") || slices.Contains(got, "Apply") {
		t.Errorf("starting and booting called %v: nothing is checked unasked", got)
	}
}

func TestCheckUpdate(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		version            string
		inPlace, byPackage bool
		want               app.UpdateInfo
	}{
		"up to date":         {"", true, false, app.UpdateInfo{InPlace: true}},
		"up to date, manual": {"", false, false, app.UpdateInfo{}},
		"newer":              {"0.2.0", true, false, app.UpdateInfo{Available: true, Version: "0.2.0", InPlace: true}},
		"newer, manual":      {"0.2.0", false, false, app.UpdateInfo{Available: true, Version: "0.2.0"}},
		"newer, a package": {"0.2.0", true, true,
			app.UpdateInfo{Available: true, Version: "0.2.0", InPlace: true, Package: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			u := &fakeUpdater{version: c.version, inPlace: c.inPlace, byPackage: c.byPackage}
			got, err := updating(t, u).svc.CheckUpdate()
			check(t, err)
			if got != c.want {
				t.Errorf("CheckUpdate = %+v, want %+v", got, c.want)
			}
			if slices.Contains(u.made(), "Apply") {
				t.Error("a check installed something")
			}
			if len(u.left) != 1 || !near(u.left[0], app.UpdateCheckTimeout) {
				t.Errorf("time left to the deadline of Check = %v", u.left)
			}
		})
	}
}

// A closed password window is no failure: the page knows the code and says
// nothing.
func TestInstallUpdateDismissed(t *testing.T) {
	t.Parallel()
	u := &fakeUpdater{inPlace: true, byPackage: true, version: "0.2.0", dismissed: true}
	f := updating(t, u)
	for range 2 { // nothing stays locked
		err := f.svc.InstallUpdate()
		wantCode(t, err, app.CodeCanceled)
		var e *app.Error
		if errors.As(err, &e) && e.Msg != "the password window was dismissed" {
			t.Errorf("message = %q", e.Msg)
		}
	}
	if got := u.made(); !slices.Equal(got, []string{"InPlace", "Check", "Apply", "InPlace", "Check", "Apply"}) {
		t.Errorf("calls = %v", got)
	}
}

func TestCheckUpdateFails(t *testing.T) {
	t.Parallel()
	cause := errors.New("offline")
	u := &fakeUpdater{checkErr: cause}
	f := updating(t, u)
	for range 2 { // a failure leaves nothing locked
		_, err := f.svc.CheckUpdate()
		wantCode(t, err, app.CodeIO)
		if !errors.Is(err, cause) {
			t.Errorf("err = %v, want it to wrap the cause", err)
		}
	}
}

func TestInstallUpdate(t *testing.T) {
	t.Parallel()
	u := &fakeUpdater{inPlace: true, version: "0.2.0"}
	check(t, updating(t, u).svc.InstallUpdate())
	if got := u.made(); !slices.Equal(got, []string{"InPlace", "Check", "Apply"}) {
		t.Fatalf("calls = %v", got)
	}
	if u.ctxs[0] != u.ctxs[1] {
		t.Error("Check and Apply must run under one context")
	}
	if !near(u.left[1], app.UpdateApplyTimeout) {
		t.Errorf("time left to the deadline of Apply = %v", u.left[1])
	}
}

func TestInstallUpdateRefusals(t *testing.T) {
	t.Parallel()
	cause := errors.New("broken")
	for name, c := range map[string]struct {
		u      *fakeUpdater
		code   app.Code
		cause  error
		called []string // besides InPlace
	}{
		"manual copy": {&fakeUpdater{version: "0.2.0"}, app.CodeUnsupported, nil, nil},
		"check fails": {&fakeUpdater{inPlace: true, checkErr: cause}, app.CodeIO, cause, []string{"Check"}},
		"nothing new": {&fakeUpdater{inPlace: true}, app.CodeNotFound, nil, []string{"Check"}},
		"apply fails": {&fakeUpdater{inPlace: true, version: "0.2.0", applyErr: cause}, app.CodeIO, cause, []string{"Check", "Apply"}},
		"installed, no restart": {&fakeUpdater{inPlace: true, version: "0.2.0", applyErr: cause, restart: true},
			app.CodeIO, cause, []string{"Check", "Apply"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := updating(t, c.u)
			for range 2 { // a refusal leaves nothing locked
				err := f.svc.InstallUpdate()
				wantCode(t, err, c.code)
				if c.cause != nil && !errors.Is(err, c.cause) {
					t.Errorf("err = %v, want it to wrap the cause", err)
				}
			}
			got := slices.DeleteFunc(c.u.made(), func(s string) bool { return s == "InPlace" })
			if want := append(slices.Clone(c.called), c.called...); !slices.Equal(got, want) {
				t.Errorf("calls = %v, want %v", got, want)
			}
		})
	}
}

// Checking and installing exclude each other: the updater is not safe for
// concurrent use.
func TestUpdateBusy(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(*app.Service) error{
		"while checking":   func(s *app.Service) error { _, err := s.CheckUpdate(); return err },
		"while installing": (*app.Service).InstallUpdate,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			block := func() {
				once.Do(func() {
					close(entered)
					<-release
				})
			}
			u := &fakeUpdater{inPlace: true, version: "0.2.0"}
			if name == "while checking" {
				u.onCheck = block
			} else {
				u.onApply = block
			}
			f := updating(t, u)
			first := make(chan error, 1)
			go func() { first <- start(f.svc) }()
			select {
			case <-entered:
			case <-time.After(waitFor):
				t.Fatal("the updater was never reached")
			}
			before := u.made()
			within(t, waitFor, "the refused calls", func() {
				_, err := f.svc.CheckUpdate()
				wantCode(t, err, app.CodeBusy)
				wantCode(t, f.svc.InstallUpdate(), app.CodeBusy)
			})
			if got := u.made(); !slices.Equal(got, before) {
				t.Errorf("a refused call reached the updater: %v after %v", got, before)
			}
			close(release)
			select {
			case err := <-first:
				check(t, err)
			case <-time.After(waitFor):
				t.Fatal("the first call never returned")
			}
			_, err := f.svc.CheckUpdate()
			check(t, err)
		})
	}
}

// The updater may take long or come back into the service.
func TestUpdateHoldsNoServiceLock(t *testing.T) {
	t.Parallel()
	var svc *app.Service
	nested := 0
	back := func() {
		if _, err := svc.Boot("en"); err != nil {
			t.Errorf("Boot from the updater: %v", err)
		}
		if err := svc.ForgetSecrets(); err != nil {
			t.Errorf("ForgetSecrets from the updater: %v", err)
		}
		nested++
	}
	f := updating(t, &fakeUpdater{inPlace: true, version: "0.2.0", onCheck: back, onApply: back})
	svc = f.svc
	within(t, waitFor, "CheckUpdate and InstallUpdate", func() {
		if _, err := svc.CheckUpdate(); err != nil {
			t.Errorf("CheckUpdate: %v", err)
		}
		if err := svc.InstallUpdate(); err != nil {
			t.Errorf("InstallUpdate: %v", err)
		}
	})
	if nested != 3 {
		t.Errorf("the updater came back %d times, want 3", nested)
	}
}

func TestOpenRelease(t *testing.T) {
	t.Parallel()
	t.Run("without an opener", func(t *testing.T) {
		t.Parallel()
		wantCode(t, newFixture(t).svc.OpenRelease(), app.CodeUnsupported)
	})
	t.Run("opens the release page and nothing else, once", func(t *testing.T) {
		t.Parallel()
		var got []string
		f := newFixture(t, func(o *app.Options) {
			o.OpenURL = func(url string) error { got = append(got, url); return nil }
		})
		check(t, f.svc.OpenRelease())
		if !slices.Equal(got, []string{releasesURL}) {
			t.Errorf("opened %q", got)
		}
	})
	t.Run("a failing opener", func(t *testing.T) {
		t.Parallel()
		cause := errors.New("no browser")
		f := newFixture(t, func(o *app.Options) { o.OpenURL = func(string) error { return cause } })
		err := f.svc.OpenRelease()
		wantCode(t, err, app.CodeIO)
		if !errors.Is(err, cause) {
			t.Errorf("err = %v, want it to wrap the cause", err)
		}
	})
	t.Run("holds no lock while opening", func(t *testing.T) {
		t.Parallel()
		var svc *app.Service
		f := newFixture(t, func(o *app.Options) {
			o.OpenURL = func(string) error {
				if _, err := svc.Boot("en"); err != nil {
					return err
				}
				return svc.ForgetSecrets()
			}
		})
		svc = f.svc
		within(t, waitFor, "OpenRelease", func() {
			if err := svc.OpenRelease(); err != nil {
				t.Errorf("OpenRelease: %v", err)
			}
		})
	})
}

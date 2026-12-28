package app

import (
	"context"
	"time"
)

// Updater finds and installs a newer release. Implementations need not be safe
// for concurrent use.
type Updater interface {
	InPlace() bool                                         // this copy can install an update itself
	Package() bool                                         // it does so through the system's package manager, which asks for an administrator's password
	Check(ctx context.Context) (version string, err error) // "" = up to date; else X.Y.Z without "v"
	// Apply downloads, verifies and installs the release of the last Check, then
	// restarts. false, nil: the password window was dismissed and nothing changed.
	Apply(ctx context.Context) (installed bool, err error)
}

// UpdateInfo is the result of a check for a newer release.
type UpdateInfo struct {
	Available bool   `json:"available"`
	Version   string `json:"version"` // "" when not available
	InPlace   bool   `json:"inPlace"`
	Package   bool   `json:"package"`
}

// CheckUpdate looks for a newer release.
func (s *Service) CheckUpdate() (UpdateInfo, error) {
	info, err := func() (UpdateInfo, error) {
		s.starting.RLock() // waits for the check at start instead of being refused
		defer s.starting.RUnlock()
		return s.checkUpdate()
	}()
	if err == nil {
		s.tellUpdate(info.Version)
	}
	return info, err
}

// AutoCheckUpdate is the check at start. The first call in a process looks for
// a newer release if the build can update and the setting is on; a failure is
// swallowed. Every call returns the newest known answer, or nothing while the
// setting is off, and never an error.
func (s *Service) AutoCheckUpdate() (UpdateInfo, error) {
	on := s.currentSettings().CheckUpdates
	var checked *UpdateInfo
	s.startOnce.Do(func() { // the callers that come meanwhile wait here
		if !on || !s.starting.TryLock() { // another check is running
			return
		}
		defer s.starting.Unlock()
		if info, err := s.checkUpdate(); err == nil {
			checked = &info
		}
	})
	if checked != nil {
		s.tellUpdate(checked.Version) // outside the Once: the program may call back
	}
	if found := s.found.Load(); on && found != nil {
		return *found, nil
	}
	return UpdateInfo{}, nil
}

// checkUpdate asks the updater and remembers its answer.
func (s *Service) checkUpdate() (UpdateInfo, error) {
	ctx, done, err := s.beginUpdate(UpdateCheckTimeout)
	if err != nil {
		return UpdateInfo{}, err
	}
	defer done()
	version, err := s.opts.Update.Check(ctx)
	if err != nil {
		return UpdateInfo{}, wrap(CodeIO, err)
	}
	info := UpdateInfo{Available: version != "", Version: version, InPlace: s.opts.Update.InPlace(),
		Package: s.opts.Update.Package()}
	s.found.Store(&info)
	return info, nil
}

// tellUpdate is called with no lock held: the program may call back.
func (s *Service) tellUpdate(version string) {
	if s.opts.OnUpdate != nil {
		s.opts.OnUpdate(version)
	}
}

// InstallUpdate installs the latest release and restarts the app, which ends
// every session. It checks again, so that it never installs from a stale answer.
func (s *Service) InstallUpdate() error {
	ctx, done, err := s.beginUpdate(UpdateApplyTimeout)
	if err != nil {
		return err
	}
	defer done()
	if !s.opts.Update.InPlace() {
		return errf(CodeUnsupported, "this copy cannot replace itself")
	}
	version, err := s.opts.Update.Check(ctx)
	if err != nil {
		return wrap(CodeIO, err)
	}
	if version == "" {
		return errf(CodeNotFound, "there is no newer version")
	}
	installed, err := s.opts.Update.Apply(ctx)
	if err != nil {
		return wrap(CodeIO, err)
	}
	if !installed {
		return errf(CodeCanceled, "the password window was dismissed") // the page shows no error
	}
	return nil
}

// OpenRelease opens ReleasesURL in the system browser.
func (s *Service) OpenRelease() error {
	if s.opts.OpenURL == nil {
		return errf(CodeUnsupported, "no browser to open the address with")
	}
	if err := s.opts.OpenURL(ReleasesURL); err != nil {
		return wrap(CodeIO, err)
	}
	return nil
}

// beginUpdate takes the updater for one operation; done gives it back.
func (s *Service) beginUpdate(timeout time.Duration) (ctx context.Context, done func(), err error) {
	if s.opts.Update == nil {
		return nil, nil, errf(CodeUnsupported, "this build cannot update itself")
	}
	if !s.updateMu.TryLock() {
		return nil, nil, errf(CodeBusy, "an update operation is already running")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	return ctx, func() {
		cancel()
		s.updateMu.Unlock()
	}, nil
}

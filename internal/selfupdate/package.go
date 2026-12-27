package selfupdate

// The update of a copy that the system's package manager installed: the new
// package is downloaded and verified, pkexec asks for an administrator's
// password and runs the package manager, and the process starts anew.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The package, its release assets and the tools that handle it.
const (
	PackageName = "sshdeck-app"
	DebAsset    = "sshdeck-app_linux_amd64.deb"
	RpmAsset    = "sshdeck-app_linux_amd64.rpm"
	Pkexec      = "/usr/bin/pkexec"
	DpkgQuery   = "/usr/bin/dpkg-query"
	AptGet      = "/usr/bin/apt-get"
	Rpm         = "/usr/bin/rpm"
	Dnf         = "/usr/bin/dnf"
)

var (
	// ErrChecksum means that the downloaded package is not the released one.
	ErrChecksum = errors.New("selfupdate: the downloaded package does not match its checksum")
	// ErrAuthorization means that pkexec did not authorise the installation, for
	// example on a desktop without a polkit agent.
	ErrAuthorization = errors.New("selfupdate: the administrator's password was not accepted, or the system could not ask for it")
	// ErrInstall means that the package manager failed.
	ErrInstall = errors.New("selfupdate: the package manager did not install the update")
	// ErrRestart means that the update is in place but the old version still runs.
	ErrRestart = errors.New("selfupdate: the update is installed, but sshdeck could not restart itself")
)

const (
	queryTimeout = 5 * time.Second
	// the exit status of pkexec when the password window is dismissed, or the
	// user is not allowed
	pkexecDismissed = 126
	pkexecFailed    = 127
	outputLimit     = 200 // bytes of the package manager's last line in an error
)

// OwnerQuery is the command that asks a package database who owns exe.
func OwnerQuery(format, exe string) []string {
	switch format {
	case "deb":
		return []string{DpkgQuery, "--search", exe}
	case "rpm":
		return []string{Rpm, "--query", "--file", "--queryformat", `%{NAME}\n`, exe}
	}
	return nil
}

// InstallCommand is the command pkexec runs to install file. Neither form
// removes other packages: apt is told not to, dnf does not without being asked.
func InstallCommand(format, file string) []string {
	switch format {
	case "deb":
		return []string{AptGet, "install", "--yes", "--no-remove", "-o", "DPkg::Lock::Timeout=60", file}
	case "rpm":
		return []string{Dnf, "install", "--assumeyes", file}
	}
	return nil
}

// Package reports whether this copy updates through the system's package
// manager, which asks for an administrator's password.
func (s *Updater) Package() bool {
	s.resolve()
	return s.format != ""
}

// resolve finds out once how this copy is installed. Only Linux has system
// packages.
func (s *Updater) resolve() {
	if s.resolved {
		return
	}
	s.resolved = true
	if s.opts.GOOS != "linux" {
		return
	}
	s.exe = s.opts.Executable
	if s.exe == "" {
		exe, err := os.Executable()
		if err == nil {
			exe, err = filepath.EvalSymlinks(exe)
		}
		if err != nil {
			return
		}
		s.exe = exe
	}
	for _, p := range []struct{ format, query, owner, installer, asset string }{
		{"deb", DpkgQuery, PackageName + ": " + s.exe, AptGet, DebAsset},
		{"rpm", Rpm, PackageName, Dnf, RpmAsset},
	} {
		if !s.opts.System.Executable(p.query) {
			continue
		}
		owns, err := s.answers(OwnerQuery(p.format, s.exe), p.owner)
		if err != nil {
			// unknown is not "not owned": the copy is left to the user
			log.Printf("selfupdate: asking the package database: %v", err)
			s.owned = true
			return
		}
		if !owns {
			continue
		}
		s.owned = true
		if s.opts.System.Executable(Pkexec) && s.opts.System.Executable(p.installer) {
			s.format, s.asset = p.format, p.asset
		}
		return
	}
}

// answers reports whether the query succeeds and says exactly want. err means
// that there is no answer: the tool did not start or ran out of time.
func (s *Updater) answers(query []string, want string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	out, exit, err := s.opts.System.Run(ctx, query[0], query[1:]...)
	return err == nil && exit == 0 && strings.TrimSpace(string(out)) == want, err
}

// applyPackage installs the new package and replaces the process with the new
// program.
func (s *Updater) applyPackage(ctx context.Context) (installed bool, err error) {
	// the download is gone when this returns, before the process is replaced
	if installed, err = s.installPackage(ctx); !installed {
		return false, err
	}
	if err := s.opts.System.Exec(s.exe); err != nil {
		return true, fmt.Errorf("%w: %w", ErrRestart, err)
	}
	return true, nil
}

func (s *Updater) installPackage(ctx context.Context) (installed bool, err error) {
	release := s.release
	if release == nil {
		return false, ErrNoRelease
	}
	v := release.Verification
	if v == nil || v.DigestAlgo != "sha256" || len(v.Digest) != sha256.Size {
		return false, ErrNoChecksum
	}
	// a new directory only this user may enter, so that no other user can swap
	// the file between the check and the installation
	dir, err := os.MkdirTemp("", "sshdeck-app-update-*")
	if err != nil {
		return false, fmt.Errorf("selfupdate: %w", err)
	}
	defer func() {
		if e := os.RemoveAll(dir); e != nil {
			log.Printf("selfupdate: removing the download: %v", e)
		}
	}()

	file := filepath.Join(dir, s.asset)
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false, fmt.Errorf("selfupdate: %w", err)
	}
	hash := sha256.New()
	err = s.provider.Download(ctx, release, io.MultiWriter(f, hash), nil)
	if err = errors.Join(err, f.Close()); err != nil {
		return false, fmt.Errorf("selfupdate: download: %w", err)
	}
	if !bytes.Equal(hash.Sum(nil), v.Digest) {
		return false, ErrChecksum
	}

	// without the flag pkexec may ask on the terminal the app was started from
	args := append([]string{"--disable-internal-agent"}, InstallCommand(s.format, file)...)
	out, exit, err := s.opts.System.Run(ctx, Pkexec, args...)
	switch {
	case err != nil:
		return false, fmt.Errorf("%w: %w", ErrAuthorization, err)
	case exit == 0:
		return true, nil
	case exit == pkexecDismissed:
		return false, nil
	case exit == pkexecFailed:
		return false, ErrAuthorization
	}
	return false, fmt.Errorf("%w: exit status %d: %s", ErrInstall, exit, lastLine(out))
}

// lastLine is the last line of the output that says something, cut short.
func lastLine(out []byte) string {
	line := strings.TrimSpace(string(out))
	line = strings.TrimSpace(line[strings.LastIndexByte(line, '\n')+1:])
	if len(line) > outputLimit {
		line = strings.ToValidUTF8(line[:outputLimit], "")
	}
	return line
}

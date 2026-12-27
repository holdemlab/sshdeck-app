//go:build server

package main

// The fake updater of the server build, which the browser tests drive with
// $SSHDECK_APP_UPDATE.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Not parallel: the environment is process-wide.
func TestServerUpdateOff(t *testing.T) {
	for _, v := range []string{"", "self", "manual", "auto:0.2.0", ":0.2.0", "self:abc", "self:v0.2.0", "self:0.2",
		"manual:0.2.0:x", "Self:0.2.0", "0.2.0", "package", "dismiss:v0.2.0", "failed:0.2.0", "Package:0.2.0"} {
		t.Setenv("SSHDECK_APP_UPDATE", v)
		u, bind := newUpdate()
		if u != nil { // a true nil interface, never a typed nil
			t.Errorf("SSHDECK_APP_UPDATE=%q gives an updater %#v", v, u)
		}
		if bind == nil {
			t.Fatalf("SSHDECK_APP_UPDATE=%q: no bind function", v)
		}
		bind(nil)
	}
}

func TestServerUpdate(t *testing.T) {
	log := filepath.Join(t.TempDir(), "opened.log")
	ctx := context.Background()
	modes := []struct {
		name              string
		inPlace, byPacket bool
	}{
		{"self", true, false},
		{"manual", false, false},
		{"package", true, true},
		{"dismiss", true, true},
		{"fail", true, true},
	}
	for _, m := range modes {
		for _, version := range []string{"0.2.0", ""} {
			env := m.name + ":" + version
			t.Setenv("SSHDECK_APP_UPDATE", env)
			t.Setenv("SSHDECK_APP_OPEN_LOG", log)
			u, bind := newUpdate()
			if u == nil {
				t.Fatalf("%s: no updater", env)
			}
			bind(nil)
			if v, err := u.Check(ctx); err != nil || v != version || u.InPlace() != m.inPlace || u.Package() != m.byPacket {
				t.Errorf("%s: Check = %q, %v; InPlace %v, Package %v", env, v, err, u.InPlace(), u.Package())
			}
		}
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Error("checking wrote the log")
	}

	for _, c := range []struct {
		mode, log, failure string
		installed          bool
	}{
		{"self", "update 0.2.0\n", "", true},
		{"package", "update 0.2.0\n", "", true},
		{"dismiss", "", "", false},
		{"fail", "", "the package manager failed", false},
	} {
		path := filepath.Join(t.TempDir(), "opened.log")
		t.Setenv("SSHDECK_APP_UPDATE", c.mode+":0.2.0")
		t.Setenv("SSHDECK_APP_OPEN_LOG", path)
		u, _ := newUpdate()
		installed, err := u.Apply(ctx)
		failure := ""
		if err != nil {
			failure = err.Error()
		}
		if installed != c.installed || failure != c.failure {
			t.Errorf("%s: Apply = %v, %v", c.mode, installed, err)
		}
		if b, err := os.ReadFile(path); string(b) != c.log || (c.log == "") != os.IsNotExist(err) {
			t.Errorf("%s: log = %q, %v", c.mode, b, err)
		}
	}

	t.Setenv("SSHDECK_APP_UPDATE", "self:0.2.0")
	t.Setenv("SSHDECK_APP_OPEN_LOG", "")
	u, _ := newUpdate()
	if installed, err := u.Apply(ctx); !installed || err != nil {
		t.Errorf("Apply without a log = %v, %v", installed, err)
	}
}

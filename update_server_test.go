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
		"manual:0.2.0:x", "Self:0.2.0", "0.2.0"} {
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
	for _, c := range []struct {
		env, version string
		inPlace      bool
	}{
		{"self:0.2.0", "0.2.0", true},
		{"manual:0.2.0", "0.2.0", false},
		{"self:", "", true},
		{"manual:", "", false},
	} {
		t.Setenv("SSHDECK_APP_UPDATE", c.env)
		t.Setenv("SSHDECK_APP_OPEN_LOG", log)
		u, bind := newUpdate()
		if u == nil {
			t.Fatalf("%s: no updater", c.env)
		}
		bind(nil)
		if v, err := u.Check(ctx); err != nil || v != c.version || u.InPlace() != c.inPlace {
			t.Errorf("%s: Check = %q, %v; InPlace %v", c.env, v, err, u.InPlace())
		}
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Error("checking wrote the log")
	}

	t.Setenv("SSHDECK_APP_UPDATE", "self:0.2.0")
	u, _ := newUpdate()
	if err := u.Apply(ctx); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if b, err := os.ReadFile(log); err != nil || string(b) != "update 0.2.0\n" {
		t.Errorf("log = %q, %v", b, err)
	}
	t.Setenv("SSHDECK_APP_OPEN_LOG", "")
	u, _ = newUpdate()
	if err := u.Apply(ctx); err != nil {
		t.Errorf("Apply without a log: %v", err)
	}
}

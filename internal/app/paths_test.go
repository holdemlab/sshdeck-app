package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/holdemlab/sshdeck-core/config"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// Not parallel: they change the environment.
func TestDataDir(t *testing.T) {
	base := t.TempDir()

	t.Run("env absolute is cleaned", func(t *testing.T) {
		t.Setenv("SSHDECK_APP_DIR", base+"/a//b/../c/")
		if got := must(app.DataDir())(t); got != base+"/a/c" {
			t.Errorf("DataDir = %q", got)
		}
	})
	t.Run("env relative", func(t *testing.T) {
		t.Setenv("SSHDECK_APP_DIR", "rel/dir")
		if d, err := app.DataDir(); err == nil {
			t.Errorf("DataDir = %q, want an error", d)
		}
	})
	t.Run("default creates nothing", func(t *testing.T) {
		cfg := filepath.Join(base, "cfg")
		t.Setenv("XDG_CONFIG_HOME", cfg)
		if got := must(app.DataDir())(t); got != filepath.Join(cfg, "sshdeck-app") {
			t.Errorf("DataDir = %q", got)
		}
		if _, err := os.Stat(cfg); !os.IsNotExist(err) {
			t.Error("DataDir created something")
		}
	})
	t.Run("relative config home", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "relative")
		if d, err := app.DataDir(); err == nil {
			t.Errorf("DataDir = %q, want an error", d)
		}
	})
}

func TestNewRejectsBadOptions(t *testing.T) {
	t.Parallel()
	tui, err := config.Dir()
	check(t, err)
	emit := func(string, any) {}
	ok := filepath.Join(t.TempDir(), "d")
	for name, o := range map[string]app.Options{
		"relative dir":     {Dir: "data", Emit: emit},
		"empty dir":        {Emit: emit},
		"nil emit":         {Dir: ok},
		"platform":         {Dir: ok, Emit: emit, Platform: "plan9"},
		"TUI dir":          {Dir: tui, Emit: emit},
		"TUI dir, unclean": {Dir: tui + "/./", Emit: emit},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := app.New(o)
			wantCode(t, err, app.CodeInvalid)
		})
	}
}

// The desktop builds of Windows and macOS start too.
func TestNewAcceptsTheDesktopPlatforms(t *testing.T) {
	t.Parallel()
	for _, platform := range []string{"windows", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, func(o *app.Options) { o.Platform = platform })
			if b := must(f.svc.Boot("en"))(t); b.Platform != platform {
				t.Errorf("Boot.Platform = %q, want %q", b.Platform, platform)
			}
		})
	}
}

func TestNewCreatesOnlyTheDataDir(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	f := newFixtureIn(t, filepath.Join(parent, "data"))
	wantMode(t, f.dir, 0o700)
	if got := files(t, parent); len(got) != 0 {
		t.Errorf("New created %v", got)
	}
	entries, err := os.ReadDir(f.dir)
	check(t, err)
	if len(entries) != 0 {
		t.Errorf("data directory is not empty: %v", entries)
	}
}

func TestNewReportsAnUncreatableDir(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	write(t, file, "x")
	_, err := app.New(app.Options{Dir: filepath.Join(file, "d"), Emit: func(string, any) {}})
	wantCode(t, err, app.CodeIO)
}

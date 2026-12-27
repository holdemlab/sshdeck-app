package app_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// source is a sessions.yaml of "sshdeck", with an old mtime to detect writes.
func source(t *testing.T, content string) (string, func()) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions.yaml")
	write(t, path, content)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	check(t, os.Chtimes(path, old, old))
	return path, func() {
		t.Helper()
		st, err := os.Stat(path)
		check(t, err)
		if !st.ModTime().Equal(old) || !bytes.Equal(read(t, path), []byte(content)) {
			t.Error("the import source was changed")
		}
		if got := files(t, dir); len(got) != 1 {
			t.Errorf("files next to the source: %v", got)
		}
	}
}

func withImport(path, platform string) func(*app.Options) {
	return func(o *app.Options) { o.ImportPath, o.Platform = path, platform }
}

func TestImportSessions(t *testing.T) {
	t.Parallel()
	path, untouched := source(t, sample)
	f := newFixture(t, withImport(path, "linux"))
	if b := must(f.svc.Boot("en"))(t); b.ImportOffer != path {
		t.Fatalf("importOffer = %q", b.ImportOffer)
	}
	tr := must(f.svc.ImportSessions())(t)
	if len(tr.Root.Folders) != 1 || len(tr.Root.Sessions) != 1 {
		t.Errorf("tree = %+v", tr.Root)
	}
	wantMode(t, f.path("sessions.yaml"), 0o600)
	if _, ok := f.config().Find("prod/web/web-02"); !ok {
		t.Error("the copy lacks a session")
	}
	if b := must(f.svc.Boot("en"))(t); b.ImportOffer != "" {
		t.Error("offered again")
	}
	_, err := f.svc.ImportSessions()
	wantCode(t, err, app.CodeExists)
	untouched()
}

func TestImportRefusals(t *testing.T) {
	t.Parallel()
	good, untouched := source(t, sample)
	bad, badUntouched := source(t, "folders: [")
	empty, emptyUntouched := source(t, "")
	missing := filepath.Join(t.TempDir(), "none.yaml")
	for name, c := range map[string]struct {
		path, platform string
		code           app.Code // "" when the call may succeed
		offer          bool
	}{
		"android":  {good, "android", app.CodeUnsupported, false},
		"disabled": {"", "linux", app.CodeUnsupported, false},
		"bad":      {bad, "linux", app.CodeConfig, false},
		"empty":    {empty, "linux", "", false},
		"missing":  {missing, "linux", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, withImport(c.path, c.platform))
			if b := must(f.svc.Boot("en"))(t); (b.ImportOffer != "") != c.offer {
				t.Errorf("importOffer = %q", b.ImportOffer)
			}
			if c.code != "" {
				_, err := f.svc.ImportSessions()
				wantCode(t, err, c.code)
				if _, err := os.Stat(f.path("sessions.yaml")); !os.IsNotExist(err) {
					t.Error("sessions.yaml was written")
				}
			}
		})
	}
	untouched()
	badUntouched()
	emptyUntouched()
}

func TestNoImportOfferIntoANonEmptyTree(t *testing.T) {
	t.Parallel()
	path, _ := source(t, sample)
	f := newFixture(t, withImport(path, "linux"))
	must(f.svc.SaveFolder(app.FolderEdit{Name: "mine"}))(t)
	if b := must(f.svc.Boot("en"))(t); b.ImportOffer != "" {
		t.Errorf("importOffer = %q", b.ImportOffer)
	}
	_, err := f.svc.ImportSessions()
	wantCode(t, err, app.CodeExists)
}

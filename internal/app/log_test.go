package app_test

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// Red if a session name reaches the file name with anything but the allowed
// characters, uncut, or not at all.
func TestLogName(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.Local)
	for name, part := range map[string]string{
		"web-01.prod_A":          "web-01.prod_A",
		"сервер 1":               "_______1",
		"a/b":                    "a_b",
		"../../x":                ".._.._x",
		`..\..\x`:                ".._.._x",
		"/etc/passwd":            "_etc_passwd",
		"c:\x00\n*?":             "c_____",
		"":                       "session",
		strings.Repeat("a", 80):  strings.Repeat("a", 64),
		strings.Repeat("ї", 100): strings.Repeat("_", 64),
	} {
		got := app.LogName(name, at)
		if want := "sshdeck-" + part + "-20260304-050607.log"; got != want {
			t.Errorf("LogName(%q) = %q, want %q", name, got, want)
		}
		if got != filepath.Base(got) || strings.ContainsAny(got, `/\`) {
			t.Errorf("LogName(%q) = %q leaves the directory", name, got)
		}
	}
}

// Red if the file gets another name or other bytes than the session's, or if a
// hostile session name gets out of the save directory.
func TestSaveLog(t *testing.T) {
	t.Parallel()
	d := newDevice(t, freshDir(t))
	srv := newServer(t, nil)
	text := "ready\nдруга\x1b[31m\n\n$(rm -rf ~)\n"
	for name, part := range map[string]string{"web-01": "web-01", "сервер 1": "_______1", `..\..\x`: ".._.._x", "..": ".."} {
		info := d.connect(d.add(name, srv))
		got := must(d.svc.SaveLog(info.ID, text))(t)
		if !regexp.MustCompile(`^sshdeck-` + regexp.QuoteMeta(part) + `-\d{8}-\d{6}\.log$`).MatchString(got) {
			t.Errorf("%q: name %q", name, got)
		}
		if d.name != got || string(d.saved) != text {
			t.Errorf("%q: the dialog got %q with %q", name, d.name, d.saved)
		}
	}
}

// Red if a refusal has another code, or if something is offered to the dialog
// before the refusal.
func TestSaveLogRefusals(t *testing.T) {
	t.Parallel()
	d := newDevice(t, freshDir(t))
	_, err := d.svc.SaveLog(999, "x")
	wantCode(t, err, app.CodeNotFound)

	id := d.connect(d.add("a", newServer(t, nil))).ID
	_, err = d.svc.SaveLog(id, strings.Repeat("x", app.MaxLogBytes+1))
	wantCode(t, err, app.CodeInvalid)
	if err != nil && !strings.Contains(err.Error(), "text: more than 33554432 bytes") {
		t.Errorf("oversized: %v", err)
	}
	if d.name != "" {
		t.Errorf("a refused text reached the dialog as %q", d.name)
	}
	must(d.svc.SaveLog(id, strings.Repeat("x", app.MaxLogBytes)))(t)
	if len(d.saved) != app.MaxLogBytes {
		t.Errorf("saved %d bytes", len(d.saved))
	}

	// known_hosts comes from the connection, at a time of its own
	stored := func(dir string) []string {
		return slices.DeleteFunc(slices.Clone(files(t, dir)), func(name string) bool { return strings.HasPrefix(name, "known_hosts") })
	}
	for _, c := range []struct {
		save func(string, []byte) (bool, error)
		code app.Code
	}{
		{nil, app.CodeUnsupported},
		{func(string, []byte) (bool, error) { return false, nil }, app.CodeCanceled},
		{func(string, []byte) (bool, error) { return false, errors.New("disk full") }, app.CodeIO},
	} {
		f := newFixture(t, func(o *app.Options) { o.SaveFile = c.save })
		info := f.connect(f.add("a", newServer(t, nil)))
		before := stored(f.dir)
		_, err := f.svc.SaveLog(info.ID, "secret output")
		wantCode(t, err, c.code)
		if after := stored(f.dir); !slices.Equal(before, after) {
			t.Errorf("%s: files %v, then %v", c.code, before, after)
		}
	}
}

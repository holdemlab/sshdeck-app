package app_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

const goldenScheme = "testdata/scheme.conf"

func TestImportSchemeFile(t *testing.T) {
	t.Parallel()
	_, err := newFixture(t).svc.ImportSchemeFile()
	wantCode(t, err, app.CodeUnsupported)
	if app.MaxSchemeFile != app.MaxKeyFile {
		t.Errorf("MaxSchemeFile = %d", app.MaxSchemeFile)
	}

	p := &picker{}
	f := newFixture(t, func(o *app.Options) { o.PickFile = p.pick })
	src := t.TempDir()
	file := func(name, content string) string {
		path := filepath.Join(src, name)
		write(t, path, content)
		return path
	}
	text := "## name: Ніч\r\nbackground #101010\ninclude other.conf\n"
	full := strings.Repeat("#", app.MaxSchemeFile)

	for _, c := range []struct {
		what, path string
		err        error
		code       app.Code // "" for success
		text       string
	}{
		{what: "a file", path: file("night.conf", text), text: text},
		{what: "the largest", path: file("full.conf", full), text: full},
		{what: "too large", path: file("big.conf", full+"#"), code: app.CodeInvalid},
		{what: "not UTF-8", path: file("latin.conf", "background #000000 \xff\n"), code: app.CodeInvalid},
		{what: "a NUL byte", path: file("nul.conf", "background #000000\x00\n"), code: app.CodeInvalid},
		{what: "a directory", path: src, code: app.CodeIO},
		{what: "a missing file", path: filepath.Join(src, "missing"), code: app.CodeIO},
		{what: "nothing chosen", code: app.CodeCanceled},
		{what: "a failed picker", err: os.ErrPermission, code: app.CodeIO},
	} {
		p.mu.Lock()
		p.path, p.err, p.cleanups = c.path, c.err, 0
		p.mu.Unlock()
		got, err := f.svc.ImportSchemeFile()
		if c.code == "" {
			check(t, err)
			if got.Name != filepath.Base(c.path) || got.Text != c.text {
				t.Errorf("%s: name %q, %d bytes", c.what, got.Name, len(got.Text))
			}
		} else {
			var e *app.Error
			if !errors.As(err, &e) || e.Code != c.code {
				t.Errorf("%s: error %v, want %s", c.what, err, c.code)
			}
			if c.code == app.CodeInvalid && !strings.Contains(err.Error(), "] file: ") {
				t.Errorf("%s: %v names no field", c.what, err)
			}
			if got != (app.SchemeFile{}) {
				t.Errorf("%s: a result with the error", c.what)
			}
		}
		p.mu.Lock()
		if c.path != "" && p.cleanups != 1 {
			t.Errorf("%s: cleanup ran %d times", c.what, p.cleanups)
		}
		p.mu.Unlock()
	}
}

// saveDialog records what the service asks to save.
type saveDialog struct {
	names []string
	data  []byte
	no    bool
	err   error
}

func (d *saveDialog) save(name string, data []byte) (bool, error) {
	d.names, d.data = append(d.names, name), data
	return !d.no && d.err == nil, d.err
}

func exported() app.TermScheme {
	return app.TermScheme{ID: "user-1", Name: "My scheme (v.2)", Category: "dark", Colors: colourSet(colourNames)}
}

// The bytes of an exported file are the contract with kitty.
func TestExportSchemeGolden(t *testing.T) {
	t.Parallel()
	d := &saveDialog{}
	f := newFixture(t, func(o *app.Options) { o.SaveFile = d.save })
	want, err := os.ReadFile(goldenScheme)
	check(t, err)

	// the id of the entry does not matter
	for _, id := range []string{"user-1", "", "../x"} {
		v := exported()
		v.ID = id
		got := must(f.svc.ExportScheme(v))(t)
		if got != (app.SavedFile{Name: "My_scheme__v.2_.conf", Saved: true}) {
			t.Errorf("result = %+v", got)
		}
		if string(d.data) != string(want) {
			t.Errorf("content:\n%s\nwant:\n%s", d.data, want)
		}
	}
}

func TestExportSchemeFileName(t *testing.T) {
	t.Parallel()
	d := &saveDialog{}
	f := newFixture(t, func(o *app.Options) { o.SaveFile = d.save })
	for name, want := range map[string]string{
		"../x":                  ".._x.conf",
		`a\b:c*d`:               "a_b_c_d.conf",
		"Ніч 1":                 "____1.conf",
		"Night-Owl_2.0":         "Night-Owl_2.0.conf",
		strings.Repeat("я", 40): strings.Repeat("_", 40) + ".conf",
		`<img src=x onerror=1>`: "_img_src_x_onerror_1_.conf",
	} {
		v := exported()
		v.Name = name
		if got := must(f.svc.ExportScheme(v))(t); got.Name != want || d.names[len(d.names)-1] != want {
			t.Errorf("%q: %q, want %q", name, got.Name, want)
		}
		if !strings.HasPrefix(string(d.data), "## name: "+name+"\n\n") {
			t.Errorf("%q: header %q", name, strings.SplitN(string(d.data), "\n", 2)[0])
		}
	}
}

// The page cannot choose the bytes of the file: only a valid scheme is written.
func TestExportSchemeRefusesBadValues(t *testing.T) {
	t.Parallel()
	d := &saveDialog{}
	f := newFixture(t, func(o *app.Options) { o.SaveFile = d.save })
	set := func(key, value string) func(*app.TermScheme) {
		return func(v *app.TermScheme) { v.Colors = maps.Clone(v.Colors); v.Colors[key] = value }
	}
	for what, spoil := range map[string]func(*app.TermScheme){
		"no name":           func(v *app.TermScheme) { v.Name = "" },
		"a long name":       func(v *app.TermScheme) { v.Name = strings.Repeat("a", app.MaxLookName+1) },
		"a second line":     func(v *app.TermScheme) { v.Name = "x\ninclude /etc/passwd" },
		"a carriage return": func(v *app.TermScheme) { v.Name = "x\ry" },
		"a padded name":     func(v *app.TermScheme) { v.Name = " x" },
		"no category":       func(v *app.TermScheme) { v.Category = "" },
		"no colours":        func(v *app.TermScheme) { v.Colors = nil },
		"a missing colour":  func(v *app.TermScheme) { delete(v.Colors, "color15") },
		"an extra key":      set("include", "#000000"),
		"a word":            set("background", "red"),
		"a second setting":  set("color1", "#000000\nshell sh"),
	} {
		v := exported()
		spoil(&v)
		got, err := f.svc.ExportScheme(v)
		var e *app.Error
		if !errors.As(err, &e) || e.Code != app.CodeInvalid || !strings.Contains(err.Error(), "] scheme: ") {
			t.Errorf("%s: error %v", what, err)
		}
		if got != (app.SavedFile{}) {
			t.Errorf("%s: result %+v", what, got)
		}
	}
	if len(d.names) != 0 {
		t.Errorf("saved %v", d.names)
	}
}

func TestExportSchemeWaysToSave(t *testing.T) {
	t.Parallel()
	_, err := newFixture(t).svc.ExportScheme(exported())
	wantCode(t, err, app.CodeUnsupported)

	var offered []string
	offer := func(name string, data []byte) string {
		offered = append(offered, name, string(data))
		return "/backup/once"
	}
	got := must(newFixture(t, func(o *app.Options) { o.Offer = offer }).svc.ExportScheme(exported()))(t)
	if got != (app.SavedFile{Name: "My_scheme__v.2_.conf", Fetch: "/backup/once"}) {
		t.Errorf("offered = %+v", got)
	}
	want, err := os.ReadFile(goldenScheme)
	check(t, err)
	if len(offered) != 2 || offered[0] != got.Name || offered[1] != string(want) {
		t.Errorf("offer got %q", offered)
	}

	// the save dialog comes first
	d := &saveDialog{}
	f := newFixture(t, func(o *app.Options) { o.SaveFile, o.Offer = d.save, offer })
	if got := must(f.svc.ExportScheme(exported()))(t); !got.Saved || got.Fetch != "" || len(offered) != 2 {
		t.Errorf("with both = %+v", got)
	}
	d.no = true
	_, err = f.svc.ExportScheme(exported())
	wantCode(t, err, app.CodeCanceled)
	d.err = os.ErrPermission
	_, err = f.svc.ExportScheme(exported())
	wantCode(t, err, app.CodeIO)
}

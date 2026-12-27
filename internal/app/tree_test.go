package app_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/holdemlab/sshdeck-core/config"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func (f *fixture) config() *config.Config {
	f.t.Helper()
	c, err := config.Load(f.path("sessions.yaml"))
	check(f.t, err)
	return c
}

func seeded(t *testing.T, yaml string) *fixture {
	t.Helper()
	dir := t.TempDir()
	write(t, dir+"/sessions.yaml", yaml)
	return newFixtureIn(t, dir)
}

const sample = `user: rootuser
folders:
  - name: prod
    user: deploy
    color: red
    fill: blue
    folders:
      - name: web
        port: 2200
        sessions:
          - name: web-01
            host: 10.0.0.1
            fill: green
            forwards: ["L 8080:localhost:80"]
            note: first
          - name: web-02
            host: 10.0.0.2
            port: 22
            color: none
    sessions:
      - name: bastion
        host: bastion.example
        user: jump
      - name: db
        host: db.internal
        jump: prod/bastion
sessions:
  - name: home
    host: home.example
    jump: prod/web/web-01
`

func TestTreeConversion(t *testing.T) {
	t.Parallel()
	f := seeded(t, sample)
	tr := must(f.svc.Tree())(t)
	if tr.Error != "" || tr.Root.Name != "" || len(tr.Root.Path) != 0 || tr.Root.JumpUsers != 0 {
		t.Fatalf("root = %+v error %q", tr.Root, tr.Error)
	}
	prod := tr.Root.Folders[0]
	web := prod.Folders[0]
	if prod.Name != "prod" || !reflect.DeepEqual(web.Path, []string{"prod", "web"}) || web.Color != "red" || prod.Defaults.User != "deploy" {
		t.Errorf("prod = %+v web = %+v", prod, web)
	}
	// prod is used by db (bastion) and home (web-01) as a jump
	if prod.JumpUsers != 2 || web.JumpUsers != 1 {
		t.Errorf("jumpUsers prod %d web %d", prod.JumpUsers, web.JumpUsers)
	}
	w1, w2 := web.Sessions[0], web.Sessions[1]
	if w1.ID != "prod/web/web-01" || w1.Name != "web-01" || w1.Target != "deploy@10.0.0.1:2200" || w1.Color != "red" ||
		w1.Note != "first" || w1.JumpUsers != 1 || w1.Defaults != (app.Defaults{}) ||
		!reflect.DeepEqual(w1.Forwards, []string{"L 8080:localhost:80"}) {
		t.Errorf("web-01 = %+v", w1)
	}
	if w2.Target != "deploy@10.0.0.2" || w2.Color != "" || w2.Defaults.Color != "none" {
		t.Errorf("web-02 = %+v (port 22 is not shown, colour none is empty)", w2)
	}
	if got := tr.Root.Sessions[0].Target; got != "rootuser@home.example" {
		t.Errorf("home target = %q", got)
	}
	if prod.Sessions[0].Name != "bastion" || prod.Sessions[1].Name != "db" {
		t.Error("sessions are not in file order")
	}
	raw, err := json.Marshal(tr)
	check(t, err)
	if strings.Contains(string(raw), "null") {
		t.Errorf("tree JSON has null: %s", raw)
	}
}

func TestTreeTargetWithoutUser(t *testing.T) {
	t.Parallel()
	f := seeded(t, "sessions:\n  - name: a\n    host: h.example\n")
	if got := must(f.svc.Tree())(t).Root.Sessions[0].Target; got != "h.example" {
		t.Errorf("target = %q", got)
	}
}

func TestSaveSessionCreates(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	tr := must(f.svc.SaveSession(app.SessionEdit{Folder: "prod/web", Name: "  web-01 ", Host: " 10.0.0.1 ", User: "u", Port: 2022,
		Jump: "j@h", Identity: "~/k", Color: "Orange", Command: "top", Forwards: []string{"", "L 8080:localhost:80", "   "}, Note: "n"}))(t)
	s := tr.Root.Folders[0].Folders[0].Sessions[0]
	if s.ID != "prod/web/web-01" || s.Host != "10.0.0.1" || s.Command != "top" || s.Note != "n" || s.Color != "peach" ||
		!reflect.DeepEqual(s.Forwards, []string{"L 8080:localhost:80"}) ||
		s.Defaults != (app.Defaults{User: "u", Port: 2022, Jump: "j@h", Identity: "~/k", Color: "peach"}) {
		t.Errorf("session = %+v", s)
	}
	wantMode(t, f.path("sessions.yaml"), 0o600)
	if _, ok := f.config().Find("prod/web/web-01"); !ok {
		t.Error("sessions.yaml lacks the session")
	}
}

func TestSaveSessionMoveAndRename(t *testing.T) {
	t.Parallel()
	f := seeded(t, sample)
	tr := must(f.svc.SaveSession(app.SessionEdit{OldID: "prod/web/web-01", Folder: "stage", Name: "w1", Host: "10.0.0.9"}))(t)
	c := f.config()
	if _, ok := c.Find("prod/web/web-01"); ok {
		t.Error("the old entry is still there")
	}
	moved, ok := c.Find("stage/w1")
	if !ok || moved.Fill != "green" {
		t.Errorf("moved entry = %+v, fill must survive", moved)
	}
	if home, _ := c.Find("home"); home.Jump != "stage/w1" {
		t.Errorf("jump reference = %q, want stage/w1", home.Jump)
	}
	if len(tr.Root.Folders) != 2 {
		t.Errorf("folders = %d", len(tr.Root.Folders))
	}
	// editing in place keeps the position and the fill
	must(f.svc.SaveSession(app.SessionEdit{OldID: "stage/w1", Folder: "stage", Name: "w1", Host: "10.0.0.10"}))(t)
	if got, _ := f.config().Find("stage/w1"); got.Host != "10.0.0.10" || got.Fill != "green" {
		t.Errorf("edited = %+v", got)
	}
}

func TestSaveSessionErrorsWriteNothing(t *testing.T) {
	t.Parallel()
	f := seeded(t, sample)
	before := read(t, f.path("sessions.yaml"))
	ok := app.SessionEdit{Name: "x", Host: "h"}
	for _, c := range []struct {
		name, field string
		code        app.Code
		mod         func(*app.SessionEdit)
	}{
		{"empty name", "name", app.CodeInvalid, func(e *app.SessionEdit) { e.Name = "  " }},
		{"slash in name", "name", app.CodeInvalid, func(e *app.SessionEdit) { e.Name = "a/b" }},
		{"empty host", "host", app.CodeInvalid, func(e *app.SessionEdit) { e.Host = " " }},
		{"negative port", "port", app.CodeInvalid, func(e *app.SessionEdit) { e.Port = -1 }},
		{"big port", "port", app.CodeInvalid, func(e *app.SessionEdit) { e.Port = 65536 }},
		{"colour", "color", app.CodeInvalid, func(e *app.SessionEdit) { e.Color = "plaid" }},
		{"forward", "forwards", app.CodeInvalid, func(e *app.SessionEdit) { e.Forwards = []string{"nonsense"} }},
		{"order: name first", "name", app.CodeInvalid, func(e *app.SessionEdit) { e.Name, e.Host = "", "" }},
		{"order: host before port", "host", app.CodeInvalid, func(e *app.SessionEdit) { e.Host, e.Port = "", -1 }},
		{"missing old", "", app.CodeNotFound, func(e *app.SessionEdit) { e.OldID = "no/such" }},
		{"duplicate create", "", app.CodeExists, func(e *app.SessionEdit) { e.Name = "home" }},
		{"duplicate move", "", app.CodeExists, func(e *app.SessionEdit) { e.OldID, e.Name, e.Folder = "home", "db", "prod" }},
		{"duplicate rename", "", app.CodeExists, func(e *app.SessionEdit) { e.OldID, e.Name, e.Folder = "prod/db", "bastion", "prod" }},
	} {
		e := ok
		c.mod(&e)
		_, err := f.svc.SaveSession(e)
		if app.CodeOf(err) != c.code {
			t.Errorf("%s: %v, want %s", c.name, err, c.code)
			continue
		}
		if c.field != "" && !strings.Contains(err.Error(), "] "+c.field+": ") {
			t.Errorf("%s: message %q does not name %s", c.name, err, c.field)
		}
	}
	if !bytes.Equal(before, read(t, f.path("sessions.yaml"))) {
		t.Error("a failed SaveSession changed sessions.yaml")
	}
}

func TestDeleteSession(t *testing.T) {
	t.Parallel()
	f := seeded(t, sample)
	must(f.svc.DeleteSession("prod/db"))(t)
	if _, ok := f.config().Find("prod/db"); ok {
		t.Error("still there")
	}
	_, err := f.svc.DeleteSession("prod/db")
	wantCode(t, err, app.CodeNotFound)
}

func TestSaveFolderCreatesAPath(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	must(f.svc.SaveFolder(app.FolderEdit{Name: " lab // test ", Color: "Orange"}))(t)
	c := f.config()
	lab, test := c.FolderAt([]string{"lab"}), c.FolderAt([]string{"lab", "test"})
	if lab == nil || test == nil || lab.Defaults != (config.Defaults{}) || test.Defaults != (config.Defaults{Color: "peach"}) {
		t.Fatalf("lab %+v test %+v; only the last folder gets the colour", lab, test)
	}
	_, err := f.svc.SaveFolder(app.FolderEdit{Name: "lab/test"})
	wantCode(t, err, app.CodeExists)
	must(f.svc.SaveFolder(app.FolderEdit{Name: "lab/my  lab/"}))(t)
	if f.config().FolderAt([]string{"lab", "my  lab"}) == nil {
		t.Error("spaces inside a name are kept")
	}

	s := seeded(t, sample)
	must(s.svc.SaveFolder(app.FolderEdit{Name: "prod/new", Color: "blue"}))(t)
	prod := s.config().FolderAt([]string{"prod"})
	if prod.User != "deploy" || prod.Color != "red" || prod.Fill != "blue" || len(prod.Sessions) != 2 {
		t.Errorf("an existing parent changed: %+v", prod)
	}
}

const folderWithSettings = `folders:
  - name: corp
    user: deploy
    port: 2222
    jump: a@bastion
    identity: ~/.ssh/corp
    color: red
    fill: blue
    sessions:
      - name: web
        host: web.example
sessions:
  - name: home
    host: h
    jump: corp/web
`

// The form has no user, port, jump or key any more: an edit must keep them.
func TestSaveFolderKeepsSettings(t *testing.T) {
	t.Parallel()
	f := seeded(t, folderWithSettings)
	must(f.svc.SaveFolder(app.FolderEdit{OldPath: "corp", Name: "corp", Color: "red"}))(t)
	before := string(read(t, f.path("sessions.yaml")))
	must(f.svc.SaveFolder(app.FolderEdit{OldPath: "corp", Name: "corp", Color: "green"}))(t)
	if got := string(read(t, f.path("sessions.yaml"))); got != strings.Replace(before, "color: red", "color: green", 1) {
		t.Errorf("more than the colour changed:\n%s", got)
	}

	// rename and move, with a new parent
	must(f.svc.SaveFolder(app.FolderEdit{OldPath: "corp", Name: "org/eu/corp2", Color: "green"}))(t)
	c := f.config()
	moved := c.FolderAt([]string{"org", "eu", "corp2"})
	want := config.Defaults{User: "deploy", Port: 2222, Jump: "a@bastion", Identity: "~/.ssh/corp", Color: "green", Fill: "blue"}
	if c.FolderAt([]string{"corp"}) != nil || moved == nil || moved.Defaults != want || len(moved.Sessions) != 1 {
		t.Fatalf("moved = %+v", moved)
	}
	if parent := c.FolderAt([]string{"org"}); parent.Defaults != (config.Defaults{}) {
		t.Errorf("a new parent has settings: %+v", parent.Defaults)
	}
	if home, _ := c.Find("home"); home.Jump != "org/eu/corp2/web" {
		t.Errorf("jump reference = %q", home.Jump)
	}
}

func TestSaveFolderErrors(t *testing.T) {
	t.Parallel()
	f := seeded(t, sample)
	before := read(t, f.path("sessions.yaml"))
	for name, c := range map[string]struct {
		e    app.FolderEdit
		code app.Code
	}{
		"empty name":     {app.FolderEdit{Name: " "}, app.CodeInvalid},
		"only slashes":   {app.FolderEdit{Name: " / / "}, app.CodeInvalid},
		"colour":         {app.FolderEdit{Name: "a", Color: "plaid"}, app.CodeInvalid},
		"exists":         {app.FolderEdit{Name: "prod/web"}, app.CodeExists},
		"missing old":    {app.FolderEdit{OldPath: "nope", Name: "a"}, app.CodeNotFound},
		"onto another":   {app.FolderEdit{OldPath: "prod/web", Name: "prod"}, app.CodeExists},
		"into itself":    {app.FolderEdit{OldPath: "prod", Name: "prod/web/prod"}, app.CodeInvalid},
		"onto a session": {app.FolderEdit{OldPath: "prod/web", Name: "prod/db"}, app.CodeInvalid},
	} {
		if _, err := f.svc.SaveFolder(c.e); app.CodeOf(err) != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	if _, err := f.svc.SaveFolder(app.FolderEdit{Name: "//"}); err == nil || !strings.Contains(err.Error(), "name") {
		t.Errorf("error = %v", err)
	}
	if string(read(t, f.path("sessions.yaml"))) != string(before) {
		t.Error("a failed SaveFolder changed sessions.yaml")
	}
}

func TestDeleteFolder(t *testing.T) {
	t.Parallel()
	f := seeded(t, sample)
	_, err := f.svc.DeleteFolder("")
	wantCode(t, err, app.CodeInvalid)
	_, err = f.svc.DeleteFolder("prod/none")
	wantCode(t, err, app.CodeNotFound)
	tr := must(f.svc.DeleteFolder("prod"))(t)
	if len(tr.Root.Folders) != 0 || len(tr.Root.Sessions) != 1 {
		t.Errorf("tree = %+v", tr.Root)
	}
}

func TestBrokenTreeIsNeverOverwritten(t *testing.T) {
	t.Parallel()
	const broken = "folders:\n  - name: [\n"
	f := seeded(t, broken)
	tr, err := f.svc.Tree()
	check(t, err)
	if tr.Error == "" || len(tr.Root.Folders)+len(tr.Root.Sessions) != 0 {
		t.Errorf("tree = %+v", tr)
	}
	b := must(f.svc.Boot("en"))(t)
	if b.Tree.Error == "" {
		t.Error("Boot hides the tree error")
	}
	for name, call := range map[string]func() error{
		"SaveSession":   func() error { _, err := f.svc.SaveSession(app.SessionEdit{Name: "a", Host: "h"}); return err },
		"DeleteSession": func() error { _, err := f.svc.DeleteSession("a"); return err },
		"SaveFolder":    func() error { _, err := f.svc.SaveFolder(app.FolderEdit{Name: "a"}); return err },
		"DeleteFolder":  func() error { _, err := f.svc.DeleteFolder("a"); return err },
		"Connect":       func() error { _, err := f.svc.Connect("a", false, false); return err },
		"UseKey":        func() error { _, err := f.svc.UseKey("a", "/nope"); return err },
	} {
		err := call()
		// UseKey may report the unknown key before it reads the tree.
		if name == "UseKey" && app.CodeOf(err) == app.CodeNotFound {
			continue
		}
		if app.CodeOf(err) != app.CodeConfig {
			t.Errorf("%s: %v, want E_CONFIG", name, err)
		}
	}
	if string(read(t, f.path("sessions.yaml"))) != broken {
		t.Error("the broken file was overwritten")
	}
}

func TestSaveFailureIsIO(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	check(t, os.Chmod(f.dir, 0o500))
	defer os.Chmod(f.dir, 0o700)
	_, err := f.svc.SaveSession(app.SessionEdit{Name: "a", Host: "h"})
	wantCode(t, err, app.CodeIO)
}

func TestSetCollapsed(t *testing.T) {
	t.Parallel()
	f := seeded(t, sample)
	check(t, f.svc.SetCollapsed("prod/web", true))
	check(t, f.svc.SetCollapsed("unknown/path", true))
	st, err := config.LoadState(f.path("state.yaml"))
	check(t, err)
	if len(st.Collapsed) != 2 {
		t.Errorf("state = %+v", st)
	}
	prod := must(f.svc.Tree())(t).Root.Folders[0]
	if prod.Collapsed || !prod.Folders[0].Collapsed {
		t.Errorf("collapsed: prod %v web %v", prod.Collapsed, prod.Folders[0].Collapsed)
	}
	check(t, f.svc.SetCollapsed("prod/web", false))
	if must(f.svc.Tree())(t).Root.Folders[0].Folders[0].Collapsed {
		t.Error("still collapsed")
	}
}

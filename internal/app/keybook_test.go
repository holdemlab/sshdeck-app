package app_test

// The names of keys and keys.yaml, which holds them beside the list of key
// files used where they lie.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

type bookEntry struct {
	Path   string `yaml:"path"`
	Name   string `yaml:"name,omitempty"`
	Linked bool   `yaml:"linked,omitempty"`
}

type book struct {
	Keys []bookEntry `yaml:"keys"`
}

func bookYAML(t *testing.T, entries ...bookEntry) string {
	t.Helper()
	data, err := yaml.Marshal(book{entries})
	check(t, err)
	return string(data)
}

// readBook reads keys.yaml strictly: it has no other fields than these.
func readBook(t *testing.T, dir string) []bookEntry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "keys.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	check(t, err)
	var b book
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	check(t, d.Decode(&b))
	return b.Keys
}

// others is the data directory without keys.yaml.
func others(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := snapshot(t, dir)
	delete(out, "keys.yaml")
	return out
}

func TestRenameKey(t *testing.T) {
	t.Parallel()
	linked, identity := keyFile(t, "id_linked"), keyFile(t, "id_identity")
	dir := dirWith(t, map[string]string{
		"settings.yaml": "identities: [\"" + identity + "\"]\n",
		"sessions.yaml": "sessions:\n  - name: a\n    host: h\n    identity: " + linked + "\n",
	})
	write(t, dir+"/keys.yaml", bookYAML(t, bookEntry{Path: linked, Linked: true}))
	f := newFixtureIn(t, dir)
	k := must(f.svc.GenerateKey("work", ""))(t)
	before := others(t, f.dir)
	userFiles := fileState(t, linked) + fileState(t, identity)
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"work", "id_linked", "id_identity"}) {
		t.Fatalf("Keys = %v", got) // the store, then the list, then the identities
	}

	for path, name := range map[string]string{k.Path: "Робочий", linked: "prod", identity: "особистий"} {
		keys := must(f.svc.RenameKey(path, name))(t)
		if i := slices.IndexFunc(keys, func(k app.KeyInfo) bool { return k.Path == path }); i < 0 || keys[i].Name != name {
			t.Errorf("RenameKey(%s) = %+v", path, keys)
		}
	}
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"Робочий", "prod", "особистий"}) {
		t.Errorf("Keys = %v", got)
	}
	if got := f.keyOf(identity); got.Linked || got.Managed || !got.Default {
		t.Errorf("a named identity stays what it was: %+v", got)
	}
	want := []bookEntry{{Path: "@keys/work", Name: "Робочий"}, {Path: identity, Name: "особистий"}, {Path: linked, Name: "prod", Linked: true}}
	got := readBook(t, f.dir)
	byPath := func(a, b bookEntry) int { return strings.Compare(a.Path, b.Path) }
	slices.SortFunc(got, byPath)
	slices.SortFunc(want, byPath)
	if !slices.Equal(got, want) {
		t.Errorf("keys.yaml = %+v, want %+v", got, want)
	}
	wantMode(t, f.path("keys.yaml"), 0o600)
	if after := others(t, f.dir); !maps.Equal(before, after) {
		t.Error("a rename changed more than keys.yaml")
	}
	if fileState(t, linked)+fileState(t, identity) != userFiles {
		t.Error("a rename touched a file of the user")
	}

	// the names are read back by another service
	again := newFixtureIn(t, f.dir)
	if got := names(must(again.svc.Keys())(t)); !slices.Equal(got, []string{"Робочий", "prod", "особистий"}) {
		t.Errorf("after a restart: %v", got)
	}
	// deleting a key forgets its name
	must(f.svc.DeleteKey(k.Path))(t)
	for _, e := range readBook(t, f.dir) {
		if e.Path == "@keys/work" {
			t.Errorf("the entry of a deleted key stayed: %+v", e)
		}
	}
}

func TestKeyNameRule(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	k := must(f.svc.GenerateKey("work", ""))(t)
	for _, bad := range []string{"", "   ", strings.Repeat("я", 65), "a\nb", "a\tb", "a\x00b", "a\u202eb", "a\u200bb",
		"a\u00a0b", "a\xffb"} {
		_, err := f.svc.RenameKey(k.Path, bad)
		if app.CodeOf(err) != app.CodeInvalid || !strings.HasPrefix(err.Error(), "[E_INVALID] name: ") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	wantNoFile(t, f.path("keys.yaml"))
	for name, want := range map[string]string{
		"prod": "prod", "Прод сервер (№1)": "Прод сервер (№1)", "  padded  ": "padded",
		strings.Repeat("я", 64): strings.Repeat("я", 64), "a/b.pub": "a/b.pub", "x": "x",
	} {
		must(f.svc.RenameKey(k.Path, name))(t)
		if got := f.keyOf(k.Path).Name; got != want {
			t.Errorf("%q: listed as %q", name, got)
		}
	}
	for _, path := range []string{"", "work", "/etc/passwd", f.path("keys", "work.pub"), f.path("settings.yaml")} {
		_, err := f.svc.RenameKey(path, "n")
		wantCode(t, err, app.CodeNotFound)
	}
}

func TestKeyNamesAreUnique(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	a := must(f.svc.GenerateKey("a", ""))(t)
	b := must(f.svc.GenerateKey("b", ""))(t)
	must(f.svc.RenameKey(a.Path, "Прод"))(t)
	for _, taken := range []string{"прод", "ПРОД", "  Прод "} {
		_, err := f.svc.RenameKey(b.Path, taken)
		wantCode(t, err, app.CodeExists)
	}
	must(f.svc.RenameKey(a.Path, "ПРОД"))(t) // its own name in another case
	must(f.svc.RenameKey(b.Path, "a"))(t)    // the file name of a renamed key is free

	must(f.svc.RenameKey(a.Path, "prod"))(t)
	_, err := f.svc.GenerateKey("Prod", "")
	wantCode(t, err, app.CodeExists)
	_, err = f.svc.ImportKey("prod", privateKey(t))
	wantCode(t, err, app.CodeExists)
	if got := files(t, f.path("keys")); !slices.Equal(got, []string{"a", "a.pub", "b", "b.pub"}) {
		t.Errorf("store = %v", got)
	}
	// no name given: the standard file name is used, whatever the labels say
	must(f.svc.RenameKey(a.Path, "id_ed25519"))(t)
	if k := must(f.svc.GenerateKey("", ""))(t); k.Path != f.path("keys", "id_ed25519") {
		t.Errorf("key = %+v", k)
	}
}

// A name left behind by a key that is gone does not go to a new key.
func TestStaleKeyName(t *testing.T) {
	t.Parallel()
	source := keyFile(t, "work")
	for name, add := range map[string]func(*fixture) app.KeyInfo{
		"generated": func(f *fixture) app.KeyInfo { return must(f.svc.GenerateKey("work", ""))(f.t) },
		"pasted":    func(f *fixture) app.KeyInfo { return must(f.svc.ImportKey("work", privateKey(f.t)))(f.t) },
		"copied": func(f *fixture) app.KeyInfo {
			must(f.svc.PickKeyFile())(f.t)
			return must(f.svc.AddKeyFile("work", true))(f.t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := dirWith(t, map[string]string{"keys.yaml": bookYAML(t, bookEntry{Path: "@keys/work", Name: "old name"})})
			f := newFixtureIn(t, dir, func(o *app.Options) {
				o.PickFile = func() (string, func(), error) { return source, nil, nil }
			})
			if k := add(f); k.Name != "work" || f.keyOf(k.Path).Name != "work" {
				t.Errorf("key = %+v", k)
			}
		})
	}
}

// Data written before keys.yaml existed loads as it did.
func TestNoKeyBook(t *testing.T) {
	t.Parallel()
	identity := keyFile(t, "id_identity")
	dir := dirWith(t, map[string]string{
		"settings.yaml": "identities: [\"" + identity + "\"]\n", "keys/work": privateKey(t),
	})
	f := newFixtureIn(t, dir)
	if got := must(f.svc.Boot("en"))(t).Warnings; len(got) != 0 {
		t.Errorf("warnings = %q", got)
	}
	keys := must(f.svc.Keys())(t)
	if got := names(keys); !slices.Equal(got, []string{"work", "id_identity"}) || keys[0].Linked || keys[1].Linked {
		t.Errorf("Keys = %+v", keys)
	}
	wantNoFile(t, f.path("keys.yaml"))
}

func TestUnreadableKeyBook(t *testing.T) {
	t.Parallel()
	const text = "keys: [\n"
	f := newFixtureIn(t, dirWith(t, map[string]string{"keys.yaml": text, "keys/work": privateKey(t)}))
	b := must(f.svc.Boot("en"))(t)
	if len(b.Warnings) != 1 || !strings.HasPrefix(b.Warnings[0], "keys.yaml: ") {
		t.Errorf("warnings = %q", b.Warnings)
	}
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"work"}) {
		t.Errorf("Keys = %v", got)
	}
	if string(read(t, f.path("keys.yaml"))) != text {
		t.Error("a damaged file was rewritten without a change of a name")
	}
	must(f.svc.RenameKey(f.path("keys", "work"), "prod"))(t)
	if got := readBook(t, f.dir); !slices.Equal(got, []bookEntry{{Path: "@keys/work", Name: "prod"}}) {
		t.Errorf("keys.yaml = %+v", got)
	}
}

// A bad entry costs only itself.
func TestDamagedKeyBookEntries(t *testing.T) {
	t.Parallel()
	good, unnamed := keyFile(t, "good"), keyFile(t, "badname")
	rel := keyFile(t, "rel")
	unclean := filepath.Dir(rel) + "/./rel"
	// an unknown field is ignored
	text := bookYAML(t,
		bookEntry{Path: good, Name: "prod", Linked: true},
		bookEntry{Path: good, Name: "second", Linked: true},
		bookEntry{Path: "relative/key", Name: "r", Linked: true},
		bookEntry{Path: unclean, Name: "u", Linked: true},
		bookEntry{Path: "@keys/../x", Name: "x"},
		bookEntry{Path: "@keys/work", Name: "linked store key", Linked: true},
		bookEntry{Path: unnamed, Name: "a\nb", Linked: true},
		bookEntry{Path: "/nowhere/neither"},
	) + "future: 1\n"
	f := newFixtureIn(t, dirWith(t, map[string]string{"keys.yaml": text, "keys/work": privateKey(t)}))
	b := must(f.svc.Boot("en"))(t)
	if len(b.Warnings) != 1 || !strings.HasPrefix(b.Warnings[0], "keys.yaml: ") ||
		!strings.Contains(b.Warnings[0], "damaged entries were dropped") {
		t.Errorf("warnings = %q", b.Warnings)
	}
	keys := must(f.svc.Keys())(t)
	if got := names(keys); !slices.Equal(got, []string{"work", "prod", "badname"}) {
		t.Fatalf("Keys = %+v", keys)
	}
	must(f.svc.RenameKey(good, "stage"))(t)
	want := []bookEntry{{Path: good, Name: "stage", Linked: true}, {Path: unnamed, Linked: true}}
	if got := readBook(t, f.dir); !slices.Equal(got, want) {
		t.Errorf("keys.yaml = %+v, want %+v", got, want)
	}
}

func TestKeyBookLimit(t *testing.T) {
	t.Parallel()
	entries := make([]bookEntry, 300)
	for i := range entries {
		entries[i] = bookEntry{Path: fmt.Sprintf("/nowhere/k%03d", i), Linked: true}
	}
	p := &picker{bare: true}
	f := newFixtureIn(t, dirWith(t, map[string]string{"keys.yaml": bookYAML(t, entries...), "keys/work": privateKey(t)}),
		func(o *app.Options) { o.PickFile = p.pick })
	if got := must(f.svc.Boot("en"))(t).Warnings; len(got) != 1 {
		t.Errorf("warnings = %q", got)
	}
	if got := len(must(f.svc.Keys())(t)); got != 1+app.MaxKeyEntries || app.MaxKeyEntries != 256 {
		t.Errorf("%d keys, limit %d", got, app.MaxKeyEntries)
	}
	f.pickKey(p, keyFile(t, "more"))
	_, err := f.svc.AddKeyFile("more", false)
	wantPrefix(t, err, app.CodeInvalid, "keys")
	_, err = f.svc.RenameKey(f.path("keys", "work"), "w")
	wantPrefix(t, err, app.CodeInvalid, "keys")
	must(f.svc.RenameKey("/nowhere/k000", "kept"))(t) // it has its entry already
}

// The name stored for a path is suggested when its file is added.
func TestSuggestionIsTheStoredName(t *testing.T) {
	t.Parallel()
	identity := keyFile(t, "id_identity")
	p := &picker{bare: true}
	f := newFixtureIn(t, dirWith(t, map[string]string{"settings.yaml": "identities: [\"" + identity + "\"]\n"}),
		func(o *app.Options) { o.PickFile = p.pick })
	must(f.svc.RenameKey(identity, "особистий"))(t)
	if got := f.pickKey(p, identity); got.Name != "особистий" || got.Existing != nil {
		t.Errorf("PickKeyFile = %+v", got)
	}
	k := must(f.svc.AddKeyFile("особистий", false))(t)
	if !k.Linked || k.Name != "особистий" {
		t.Errorf("key = %+v", k)
	}
	if got := readBook(t, f.dir); !slices.Equal(got, []bookEntry{{Path: identity, Name: "особистий", Linked: true}}) {
		t.Errorf("keys.yaml = %+v", got)
	}
}

// A listed path inside the app's own keys folder, as a backup of another data
// directory can leave: gone, it can be taken off the list; there, it is a key
// of the store and listed once.
func TestListedPathInsideTheStore(t *testing.T) {
	t.Parallel()
	dir := dirWith(t, map[string]string{"keys/here": privateKey(t)})
	here, gone := filepath.Join(dir, "keys", "here"), filepath.Join(dir, "keys", "gone")
	write(t, dir+"/keys.yaml", bookYAML(t,
		bookEntry{Path: here, Linked: true},
		bookEntry{Path: gone, Name: "old", Linked: true},
	))
	f := newFixtureIn(t, dir)
	keys := must(f.svc.Keys())(t)
	if len(keys) != 2 || keys[0].Path != here || !keys[0].Managed || keys[0].Linked ||
		keys[1].Path != gone || !keys[1].Missing {
		t.Fatalf("Keys = %+v", keys)
	}
	must(f.svc.RenameKey(gone, "older"))(t)
	for _, k := range must(f.svc.DeleteKey(gone))(t) {
		if k.Path == gone {
			t.Errorf("still listed: %+v", k)
		}
	}
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"here"}) {
		t.Errorf("Keys = %v", got)
	}
	for _, e := range readBook(t, f.dir) {
		if e.Path == gone || e.Path == "@keys/gone" {
			t.Errorf("the entry stayed: %+v", e)
		}
	}
}

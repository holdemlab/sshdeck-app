package app_test

// Names of keys and the list of key files used in place, in a backup.

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// backupSource has a named stored key, two keys used in place (one of them named
// by a session), a named identity and a session key outside the app.
type backupSource struct {
	d                              *device
	stored, used, spare, id, other string
}

func newBackupSource(t *testing.T) backupSource {
	t.Helper()
	s := backupSource{used: keyFile(t, "id_used"), spare: keyFile(t, "id_spare"), id: keyFile(t, "id_identity"),
		other: keyFile(t, "id_other")}
	s.d = newDevice(t, dirWith(t, map[string]string{"settings.yaml": "identities: [\"" + s.id + "\"]\n"}))
	s.d.p.bare = true
	s.stored = must(s.d.svc.GenerateKey("work", ""))(t).Path
	must(s.d.svc.RenameKey(s.stored, "прод"))(t)
	s.d.link(s.d.p, s.used, "stage")
	s.d.link(s.d.p, s.spare, "spare")
	must(s.d.svc.RenameKey(s.id, "mine"))(t)
	for name, identity := range map[string]string{"a": s.stored, "b": s.used, "c": s.other} {
		must(s.d.svc.SaveSession(app.SessionEdit{Name: name, Host: "h", Identity: identity}))(t)
	}
	return s
}

func (s backupSource) book() []payloadEntry {
	return []payloadEntry{
		{Path: "@keys/work", Name: "прод"},
		{Path: s.used, Name: "stage", Linked: true},
		{Path: s.spare, Name: "spare", Linked: true},
		{Path: s.id, Name: "mine"},
	}
}

// Names travel with or without the private keys. With them, a file outside the
// app is named like a key of the store; without, its path stays.
func TestExportCarriesKeyNames(t *testing.T) {
	t.Parallel()
	for name, withKeys := range map[string]bool{"with keys": true, "without keys": false} {
		t.Run(name, func(t *testing.T) {
			src := newBackupSource(t)
			before := snapshot(t, src.d.dir)
			user := fileState(t, src.used) + fileState(t, src.spare)
			res := must(src.d.svc.ExportBackup(passphrase, withKeys))(t)
			inside := unseal(t, src.d.saved)
			got := slices.Clone(inside.KeyBook)
			byPath := func(a, b payloadEntry) int { return strings.Compare(a.Path, b.Path) }
			want := src.book()
			// the two used in place, the identity and the session's own, each once
			keys, external := 0, 4
			if withKeys {
				keys, external = 5, 0
				want = []payloadEntry{
					{Path: "@keys/work", Name: "прод"},
					{Path: "@keys/id_used", Name: "stage", Linked: true},
					{Path: "@keys/id_spare", Name: "spare", Linked: true},
					{Path: "@keys/id_identity", Name: "mine"},
				}
			}
			slices.SortFunc(got, byPath)
			slices.SortFunc(want, byPath)
			if !slices.Equal(got, want) {
				t.Errorf("keyBook = %+v, want %+v", got, want)
			}
			if res.ExternalKeys != external || res.Keys != keys || len(inside.Keys) != keys {
				t.Errorf("result %+v, %d keys in the file", res, len(inside.Keys))
			}
			if !maps.Equal(before, snapshot(t, src.d.dir)) || fileState(t, src.used)+fileState(t, src.spare) != user {
				t.Error("an export changed a file")
			}
		})
	}
}

func TestExportWithoutNamesHasAnEmptyKeyBook(t *testing.T) {
	t.Parallel()
	d := newDevice(t, freshDir(t))
	must(d.svc.GenerateKey("work", ""))(t)
	if got := unseal(t, d.export(true)).KeyBook; got == nil || len(got) != 0 {
		t.Errorf("keyBook = %#v, want []", got)
	}
}

func TestRestoreKeyNames(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"merge", "replace"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			src := newBackupSource(t)
			data := src.d.export(true)

			fresh := newDevice(t, freshDir(t))
			p := fresh.unlock(data)
			slices.Sort(p.Keys)
			if !slices.Equal(p.Keys, []string{"id_other", "mine", "spare", "stage", "прод"}) || len(p.MissingKeys) != 0 ||
				p.ExternalKeys != 0 {
				t.Errorf("preview = %+v", p)
			}
			must(fresh.svc.ImportBackup(mode, false))(t)
			for file, name := range map[string]string{"work": "прод", "id_used": "stage", "id_spare": "spare",
				"id_identity": "mine", "id_other": "id_other"} {
				if k := fresh.keyOf(fresh.path("keys", file)); k.Name != name || !k.Managed || k.Linked {
					t.Errorf("stored key = %+v, want the name %q", k, name)
				}
			}

			// a different "work" is here: the imported key is renamed, its name follows
			busy := newDevice(t, dirWith(t, map[string]string{"keys/work": privateKey(t)}))
			busy.restore(data, mode)
			if got := busy.keyOf(busy.path("keys", "work_2")).Name; got != "прод" {
				t.Errorf("renamed key = %q", got)
			}
			if got := busy.keyOf(busy.path("keys", "work")).Name; got != "work" {
				t.Errorf("own key = %q", got)
			}
		})
	}
}

func TestRestoreWithoutTheKeys(t *testing.T) {
	t.Parallel()
	src := newBackupSource(t)
	data := src.d.export(false)

	fresh := newDevice(t, freshDir(t))
	if p := fresh.unlock(data); len(p.Keys) != 0 || !slices.Equal(p.MissingKeys, []string{"прод"}) {
		t.Errorf("preview = %+v", p)
	}
	r := must(fresh.svc.ImportBackup("merge", false))(t)
	if !slices.Equal(r.MissingKeys, []string{"прод"}) {
		t.Errorf("result = %+v", r)
	}
	// entries with paths arrive on the same platform
	for path, name := range map[string]string{src.used: "stage", src.spare: "spare"} {
		if k := fresh.keyOf(path); k.Name != name || !k.Linked || k.Missing {
			t.Errorf("linked key = %+v", k)
		}
	}
	// no name waits for a stored key that is not here
	if k := must(fresh.svc.GenerateKey("work", ""))(t); k.Name != "work" {
		t.Errorf("key = %+v", k)
	}

	// a stored key that is here takes the name
	has := newDevice(t, dirWith(t, map[string]string{"keys/work": privateKey(t)}))
	has.restore(data, "merge")
	if got := has.keyOf(has.path("keys", "work")).Name; got != "прод" {
		t.Errorf("name = %q", got)
	}
}

func TestRestoreLinkedEntries(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.KeyBook = []payloadEntry{
		{Path: "/nowhere/id_gone", Name: "gone", Linked: true},
		{Path: "relative/id", Name: "relative", Linked: true},
		{Path: "/nowhere/./unclean", Name: "unclean", Linked: true},
	}
	d := newDevice(t, freshDir(t))
	d.restore(sealed(t, p), "merge")
	keys := must(d.svc.Keys())(t)
	if len(keys) != 1 || keys[0].Name != "gone" || !keys[0].Linked || !keys[0].Missing {
		t.Errorf("Keys = %+v", keys)
	}

	for _, platform := range []string{"windows", "darwin", "android"} {
		p.Platform = platform
		other := newDevice(t, freshDir(t))
		other.restore(sealed(t, p), "merge")
		if keys := must(other.svc.Keys())(t); len(keys) != 0 {
			t.Errorf("from %s: %+v", platform, keys)
		}
	}
}

// What the device has wins; a name it uses already is not given twice.
func TestRestoreKeyNamesMerge(t *testing.T) {
	t.Parallel()
	here := keyFile(t, "id_here")
	for _, mode := range []string{"merge", "replace"} {
		t.Run(mode, func(t *testing.T) {
			d := newDevice(t, dirWith(t, map[string]string{
				"keys.yaml": bookYAML(t, bookEntry{Path: here, Name: "Prod", Linked: true}),
			}))
			p := plainPayload(t)
			p.KeyBook = []payloadEntry{
				{Path: here, Name: "from the file", Linked: true},
				{Path: "/nowhere/id_other", Name: "PROD", Linked: true},
				{Path: "/nowhere/id_label", Name: "prod"}, // left with no name and no use
			}
			d.restore(sealed(t, p), mode)
			if got := names(must(d.svc.Keys())(t)); !slices.Equal(got, []string{"Prod", "id_other"}) {
				t.Errorf("Keys = %v", got)
			}
			want := []bookEntry{{Path: here, Name: "Prod", Linked: true}, {Path: "/nowhere/id_other", Linked: true}}
			if got := readBook(t, d.dir); !slices.Equal(got, want) {
				t.Errorf("keys.yaml = %+v", got)
			}
		})
	}
}

// A name left behind here does not go to a key that the import creates.
func TestRestoreDropsAStaleKeyName(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "work", Private: privateKey(t)}}
	d := newDevice(t, dirWith(t, map[string]string{
		"keys.yaml": bookYAML(t, bookEntry{Path: "@keys/work", Name: "old name"}),
	}))
	d.restore(sealed(t, p), "merge")
	if got := d.keyOf(d.path("keys", "work")).Name; got != "work" {
		t.Errorf("name = %q", got)
	}
}

// A backup of v0.4.0 has no list of keys, and none appears.
func TestRestoreWithoutKeyBook(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "work", Private: privateKey(t)}}
	d := newDevice(t, freshDir(t))
	d.restore(sealed(t, p), "replace")
	if got := names(must(d.svc.Keys())(t)); !slices.Equal(got, []string{"work"}) {
		t.Errorf("Keys = %v", got)
	}
	wantNoFile(t, d.path("keys.yaml"))
}

func TestInvalidKeyBookInABackup(t *testing.T) {
	t.Parallel()
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": "sessions:\n  - name: here\n    host: h\n"}))
	before := snapshot(t, d.dir)
	many := make([]payloadEntry, app.MaxKeyEntries+1)
	for i := range many {
		many[i] = payloadEntry{Path: filepath.Join("/nowhere", itoa(i)), Linked: true}
	}
	for name, entries := range map[string][]payloadEntry{
		"too many":      many,
		"empty path":    {{Name: "a", Linked: true}},
		"repeated path": {{Path: "/nowhere/a", Linked: true}, {Path: "/nowhere/a", Linked: true}},
		"key name ../x": {{Path: "@keys/../x", Name: "a"}},
		"control":       {{Path: "/nowhere/a", Name: "a\nb", Linked: true}},
		"bidi":          {{Path: "/nowhere/a", Name: "a\u202eb", Linked: true}},
		"long name":     {{Path: "/nowhere/a", Name: strings.Repeat("a", 65), Linked: true}},
	} {
		t.Run(name, func(t *testing.T) {
			p := plainPayload(t)
			p.KeyBook = entries
			check(t, d.open(sealed(t, p)))
			_, err := d.svc.UnlockBackup(passphrase)
			wantCode(t, err, app.CodeBackup)
		})
	}
	if !maps.Equal(before, snapshot(t, d.dir)) {
		t.Error("the data directory changed")
	}
}

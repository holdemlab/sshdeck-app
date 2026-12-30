package app_test

// A key of a backup whose bytes the device already has is used where it is
// instead of being written into the app again.

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holdemlab/sshdeck-core/config"
)

// sameDevice is a device with a key of each kind, one session naming its key
// below ~, and a backup of it with the keys.
func sameDevice(t *testing.T) (src outsideSource, home string, data []byte) {
	t.Helper()
	src = newOutsideSource(t)
	abs, tilde := homeDir(t)
	home = filepath.Join(abs, "id_home")
	write(t, home, privateKey(t))
	write(t, src.d.path("sessions.yaml"), string(read(t, src.d.path("sessions.yaml")))+
		"  - name: home\n    host: h\n    identity: "+tilde+"/id_home\n")
	return src, home, src.d.export(true)
}

func userFiles(t *testing.T, src outsideSource, home string) (out string) {
	t.Helper()
	for _, path := range []string{src.linked, src.session, src.inDefault, home} {
		out += fileState(t, path)
	}
	return out
}

func TestAddBackupOfThisDevice(t *testing.T) {
	t.Parallel()
	src, home, data := sameDevice(t)
	before, user := snapshot(t, src.d.dir), userFiles(t, src, home)
	r := src.d.restore(data, "merge")
	if r.Sessions != 0 || r.Renamed != 0 || r.Keys != 0 || len(r.MissingKeys) != 0 {
		t.Errorf("result = %+v, want nothing added", r)
	}
	if after := snapshot(t, src.d.dir); !maps.Equal(before, after) {
		t.Errorf("the data directory changed: %v\n%s", slices.Sorted(maps.Keys(after)), after["sessions.yaml"])
	}
	if userFiles(t, src, home) != user {
		t.Error("a file of the user changed")
	}
}

func TestReplaceWithBackupOfThisDevice(t *testing.T) {
	t.Parallel()
	src, home, data := sameDevice(t)
	d := src.d
	stored, listed, user := files(t, d.path("keys")), must(d.svc.Keys())(t), userFiles(t, src, home)
	r := d.restore(data, "replace")
	if r.Keys != 0 || r.Renamed != 0 || len(r.MissingKeys) != 0 {
		t.Errorf("result = %+v, want no key written", r)
	}
	if got := files(t, d.path("keys")); !slices.Equal(got, stored) {
		t.Errorf("store = %v, want %v", got, stored)
	}
	c := d.config()
	for id, want := range map[string]string{"top": src.linked, "lab/s": src.session, "lab/t": src.stored, "home": home} {
		if got := filepath.Clean(config.ExpandHome(identityOf(c, id))); got != want {
			t.Errorf("%s uses %q, want %q", id, got, want)
		}
	}
	if got := must(d.svc.Boot("en"))(t).Settings.Identities; !slices.Equal(got, []string{src.inDefault}) {
		t.Errorf("identities = %v", got)
	}
	if got := must(d.svc.Keys())(t); !slices.Equal(got, listed) {
		t.Errorf("Keys = %+v\nwant %+v", got, listed)
	}
	if userFiles(t, src, home) != user {
		t.Error("a file of the user changed")
	}
}

// The store under another name, a file of the key list, one a folder names and
// one the settings name. What the list says about a file stays; a file it does
// not have takes the name and the mark of the backup.
func TestImportUsesKnownKeys(t *testing.T) {
	t.Parallel()
	keys := map[string]string{"a": privateKey(t), "b": privateKey(t), "c": privateKey(t), "d": privateKey(t)}
	outside := t.TempDir()
	linked, inFolder, inSettings := filepath.Join(outside, "linked"), filepath.Join(outside, "folder"),
		filepath.Join(outside, "settings")
	// trailing newlines do not make another key
	write(t, linked, keys["b"]+"\n\n")
	write(t, inFolder, strings.TrimRight(keys["c"], "\n"))
	write(t, inSettings, keys["d"])
	d := newDevice(t, dirWith(t, map[string]string{
		"keys/other":    keys["a"],
		"keys.yaml":     bookYAML(t, bookEntry{Path: linked, Name: "mine", Linked: true}),
		"sessions.yaml": "folders:\n  - name: here\n    identity: " + inFolder + "\n",
		"settings.yaml": "identities: [\"" + inSettings + "\"]\n",
	}))
	p := plainPayload(t)
	for _, name := range []string{"a", "b", "c", "d"} {
		p.Keys = append(p.Keys, payloadKey{Name: name, Private: keys[name]})
	}
	p.Sessions = sessionsWith("@keys/a", "@keys/b", "@keys/c", "@keys/d")
	p.KeyBook = []payloadEntry{{Path: "@keys/a", Name: "A"}, {Path: "@keys/b", Name: "B"},
		{Path: "@keys/c", Name: "C", Linked: true}, {Path: "@keys/d", Name: "D"}}

	r := d.restore(sealed(t, p), "merge")
	if r.Keys != 0 || r.Sessions != 4 || len(r.MissingKeys) != 0 {
		t.Errorf("result = %+v, want no key written", r)
	}
	if got := files(t, d.path("keys")); !slices.Equal(got, []string{"other"}) {
		t.Errorf("store = %v", got)
	}
	c := d.config()
	for i, want := range []string{d.path("keys", "other"), linked, inFolder, inSettings} {
		if got := identityOf(c, "s"+itoa(i)); got != want {
			t.Errorf("s%d uses %q, want %q", i, got, want)
		}
	}
	want := []bookEntry{{Path: linked, Name: "mine", Linked: true}, {Path: "@keys/other", Name: "A"},
		{Path: inFolder, Name: "C", Linked: true}, {Path: inSettings, Name: "D"}}
	if got := readBook(t, d.dir); !slices.Equal(got, want) {
		t.Errorf("keys.yaml = %+v, want %+v", got, want)
	}
}

// The store comes before the key list, the key list before what sessions name.
func TestImportKnownKeyOrder(t *testing.T) {
	t.Parallel()
	private := privateKey(t)
	for name, inStore := range map[string]bool{"store first": true, "list before sessions": false} {
		t.Run(name, func(t *testing.T) {
			named, linked := keyFile(t, "named"), keyFile(t, "linked")
			write(t, named, private)
			write(t, linked, private)
			have := map[string]string{
				"keys.yaml":     bookYAML(t, bookEntry{Path: linked, Linked: true}),
				"sessions.yaml": sessionsWith(named),
			}
			if inStore {
				have["keys/held"] = private
			}
			d := newDevice(t, dirWith(t, have))
			want := linked
			if inStore {
				want = d.path("keys", "held")
			}
			p := plainPayload(t)
			p.Keys = []payloadKey{{Name: "k", Private: private}}
			p.Sessions = "sessions:\n  - name: new\n    host: n\n    identity: \"@keys/k\"\n"
			if r := d.restore(sealed(t, p), "merge"); r.Keys != 0 {
				t.Errorf("result = %+v", r)
			}
			if got := identityOf(d.config(), "new"); got != want {
				t.Errorf("new uses %q, want %q", got, want)
			}
		})
	}
}

// A picked folder gets the files, whatever the device has.
func TestUnpackKnownKeys(t *testing.T) {
	t.Parallel()
	src, _, data := sameDevice(t)
	d, picker := unpackDevice(t, src.d.dir)
	folder := userFolder(t, nil)
	d.unlock(data)
	d.choose(picker, folder)
	r := must(d.svc.ImportBackup("merge", true))(t)
	want := []string{"id_default", "id_home", "id_linked", "id_linked.pub", "id_session", "work", "work.pub"}
	if got := files(t, folder); r.Keys != 5 || r.KeysFolder != folder || !slices.Equal(got, want) {
		t.Errorf("result = %+v, folder %v", r, got)
	}
}

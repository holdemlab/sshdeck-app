package app_test

// Key files outside the app in a backup: what is read, under which name it
// travels and where it lands in the app's own folder.

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"github.com/holdemlab/sshdeck-core/config"

	"github.com/holdemlab/sshdeck-app/internal/app"
	"github.com/holdemlab/sshdeck-app/internal/testenv"
)

// sessionsWith is a sessions.yaml with one session per identity: s0, s1, …
func sessionsWith(identities ...string) string {
	out := "sessions:\n"
	for i, id := range identities {
		out += "  - name: s" + itoa(i) + "\n    host: h\n    identity: \"" + id + "\"\n"
	}
	return out
}

// homeDir is a new directory below HOME, as an absolute and as a ~ path.
func homeDir(t *testing.T) (abs, tilde string) {
	t.Helper()
	abs, err := os.MkdirTemp(testenv.Home(), "keys-*")
	check(t, err)
	t.Cleanup(func() { os.RemoveAll(abs) })
	return abs, "~/" + filepath.Base(abs)
}

func privates(keys []payloadKey) map[string]string {
	out := map[string]string{}
	for _, k := range keys {
		out[k.Name] = k.Private
	}
	return out
}

func treeOf(t *testing.T, text string) *config.Config {
	t.Helper()
	var c config.Config
	check(t, yaml.Unmarshal([]byte(text), &c))
	return &c
}

func identityOf(c *config.Config, id string) string {
	s, _ := c.Find(id)
	return s.Identity
}

// paddedKey is a private key file of exactly size bytes.
func paddedKey(t *testing.T, size int) string {
	t.Helper()
	key := privateKey(t)
	return key + strings.Repeat("\n", size-len(key))
}

// pubLine is a valid public half with a comment.
func pubLine(t *testing.T, comment string) string {
	t.Helper()
	pub, err := ssh.NewPublicKey(edKey(t))
	check(t, err)
	return strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pub)), "\n") + " " + comment + "\n"
}

// outsideSource has a key of the store (the folder's identity), a key used in
// place (the root's), a session's own key file and one only the settings name.
type outsideSource struct {
	d                                  *device
	stored, linked, session, inDefault string
	private                            map[string]string // by the name in the backup
}

func newOutsideSource(t *testing.T) outsideSource {
	t.Helper()
	s := outsideSource{linked: keyFile(t, "id_linked"), session: keyFile(t, "id_session"), inDefault: keyFile(t, "id_default")}
	write(t, s.linked+".pub", pubLine(t, "me@linked"))
	dir := dirWith(t, map[string]string{
		"settings.yaml": "identities: [\"" + s.inDefault + "\"]\n",
		"keys.yaml":     bookYAML(t, bookEntry{Path: s.linked, Name: "prod", Linked: true}),
	})
	s.d = newDevice(t, dir)
	s.stored = must(s.d.svc.GenerateKey("work", ""))(t).Path
	must(s.d.svc.RenameKey(s.stored, "прод"))(t)
	must(s.d.svc.RenameKey(s.inDefault, "mine"))(t)
	write(t, s.d.path("sessions.yaml"), "identity: "+s.linked+"\nfolders:\n  - name: lab\n    identity: "+s.stored+
		"\n    sessions:\n      - name: s\n        host: h\n        identity: "+s.session+
		"\n      - name: t\n        host: h\nsessions:\n  - name: top\n    host: h\n")
	s.private = map[string]string{"work": string(read(t, s.stored)), "id_linked": string(read(t, s.linked)),
		"id_session": string(read(t, s.session)), "id_default": string(read(t, s.inDefault))}
	return s
}

func TestExportOutsideKeys(t *testing.T) {
	t.Parallel()
	home, tilde := homeDir(t)
	named := filepath.Join(home, "id_home")
	write(t, named, privateKey(t))
	linked, inRoot, inFolder, inSettings := keyFile(t, "id_linked"), keyFile(t, "id_root"), keyFile(t, "id_folder"),
		keyFile(t, "id_settings")
	for _, path := range []string{linked, named, inSettings} {
		write(t, path+".pub", "public half of "+filepath.Base(path)+"\n")
	}
	dir := dirWith(t, map[string]string{
		"settings.yaml": "identities: [\"" + inSettings + "\"]\n",
		"keys.yaml":     bookYAML(t, bookEntry{Path: linked, Name: "prod", Linked: true}),
		"sessions.yaml": "identity: " + inRoot + "\nfolders:\n  - name: lab\n    identity: " + inFolder +
			"\n    sessions:\n      - name: s\n        host: h\n        identity: " + tilde + "/id_home\n",
	})
	d := newDevice(t, dir)
	all := []string{linked, named, inRoot, inFolder, inSettings}
	state := func() (out string) {
		for _, path := range all {
			out += fileState(t, path)
		}
		return out
	}
	before, user := snapshot(t, dir), state()

	res := must(d.svc.ExportBackup(passphrase, true))(t)
	if res.Keys != 5 || res.ExternalKeys != 0 {
		t.Errorf("result = %+v, want 5 keys and none left out", res)
	}
	p := unseal(t, d.saved) // checks the header of version 1 by itself
	want := map[string]payloadKey{}
	for _, path := range all {
		name := filepath.Base(path)
		k := payloadKey{Name: name, Private: string(read(t, path))}
		if data, err := os.ReadFile(path + ".pub"); err == nil {
			k.Public = string(data)
		}
		want[name] = k
	}
	got := map[string]payloadKey{}
	for _, k := range p.Keys {
		got[k.Name] = k
	}
	if p.Format != 1 || len(p.Keys) != 5 || !maps.Equal(got, want) {
		t.Errorf("format %d, keys %v", p.Format, slices.Sorted(maps.Keys(got)))
	}
	// every name is one the store accepts, so that an older app can restore it
	valid := regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	for name := range got {
		if !valid.MatchString(name) || strings.HasSuffix(name, ".pub") {
			t.Errorf("key name %q", name)
		}
	}
	c := treeOf(t, p.Sessions)
	if c.Identity != "@keys/id_root" || c.FolderAt([]string{"lab"}).Identity != "@keys/id_folder" ||
		identityOf(c, "lab/s") != "@keys/id_home" {
		t.Errorf("sessions:\n%s", p.Sessions)
	}
	if ids, ok := p.Settings["identities"].([]any); !ok || len(ids) != 1 || ids[0] != "@keys/id_settings" {
		t.Errorf("identities = %v", p.Settings["identities"])
	}
	if !slices.Equal(p.KeyBook, []payloadEntry{{Path: "@keys/id_linked", Name: "prod", Linked: true}}) {
		t.Errorf("keyBook = %+v", p.KeyBook)
	}
	raw, err := json.Marshal(p)
	check(t, err)
	for _, path := range append(all, dir) {
		if strings.Contains(string(raw), filepath.Dir(path)) {
			t.Errorf("the payload holds a path below %s", filepath.Dir(path))
		}
	}
	if strings.Contains(string(raw), tilde) {
		t.Errorf("the payload holds a path below %s", tilde)
	}
	if !maps.Equal(before, snapshot(t, dir)) || state() != user {
		t.Error("an export changed a file")
	}
}

// Keys with one file name get numbers: first the key list, then the sessions,
// then the settings; a name of the store is not given away.
func TestExportSameFileName(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		store bool
		want  []string
	}{
		"free":               {false, []string{"id_x", "id_x_2", "id_x_3", "id_x_4"}},
		"taken in the store": {true, []string{"id_x_2", "id_x_3", "id_x_4", "id_x_5"}},
	} {
		t.Run(name, func(t *testing.T) {
			paths := []string{keyFile(t, "id_x"), keyFile(t, "id_x"), keyFile(t, "id_x"), keyFile(t, "id_x")}
			files := map[string]string{
				"keys.yaml": bookYAML(t, bookEntry{Path: paths[0], Linked: true}, bookEntry{Path: paths[1], Linked: true}),
				// the first linked key is named here too and keeps its name
				"sessions.yaml": sessionsWith(paths[2], paths[0]),
				"settings.yaml": "identities: [\"" + paths[3] + "\"]\n",
			}
			want := map[string]string{}
			if c.store {
				files["keys/id_x"] = privateKey(t)
				want["id_x"] = files["keys/id_x"]
			}
			for i, path := range paths {
				want[c.want[i]] = string(read(t, path))
			}
			d := newDevice(t, dirWith(t, files))
			p := unseal(t, d.export(true))
			if !maps.Equal(privates(p.Keys), want) || len(p.Keys) != len(want) {
				t.Errorf("names = %v", slices.Sorted(maps.Keys(privates(p.Keys))))
			}
			tree := treeOf(t, p.Sessions)
			if identityOf(tree, "s0") != "@keys/"+c.want[2] || identityOf(tree, "s1") != "@keys/"+c.want[0] {
				t.Errorf("sessions:\n%s", p.Sessions)
			}
		})
	}
}

func TestExportOneKeyWrittenInSeveralWays(t *testing.T) {
	t.Parallel()
	home, tilde := homeDir(t)
	write(t, filepath.Join(home, "my key.pem"), privateKey(t))
	abs := home + "/my key.pem"
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": sessionsWith(tilde+"/my key.pem", abs, home+"/./my key.pem")}))
	res := must(d.svc.ExportBackup(passphrase, true))(t)
	p := unseal(t, d.saved)
	if res.Keys != 1 || res.ExternalKeys != 0 || len(p.Keys) != 1 || p.Keys[0].Name != "my_key.pem" {
		t.Fatalf("result %+v, keys %v", res, slices.Sorted(maps.Keys(privates(p.Keys))))
	}
	c := treeOf(t, p.Sessions)
	for _, id := range []string{"s0", "s1", "s2"} {
		if got := identityOf(c, id); got != "@keys/my_key.pem" {
			t.Errorf("%s = %q", id, got)
		}
	}
}

// What cannot be read as a key stays out, keeps its reference and is counted.
func TestExportLeavesOut(t *testing.T) {
	t.Parallel()
	const marker = "content of a file that is no key"
	_, tilde := homeDir(t)
	junk, large, limit := keyFile(t, "junk"), keyFile(t, "large"), keyFile(t, "limit")
	write(t, junk, marker)
	write(t, large, paddedKey(t, app.MaxKeyFile+1))
	write(t, limit, paddedKey(t, app.MaxKeyFile))
	write(t, limit+".pub", strings.Repeat("x", app.MaxKeyFile+1))
	other := keyFile(t, "other")
	check(t, os.Mkdir(other+".pub", 0o700))
	left := []string{"/nowhere/id_gone", tilde + "/id_missing", junk, large, t.TempDir()}
	d := newDevice(t, dirWith(t, map[string]string{
		"sessions.yaml": sessionsWith(append(slices.Clone(left), limit, other)...),
		"keys.yaml":     bookYAML(t, bookEntry{Path: "/nowhere/id_linked", Name: "gone", Linked: true}),
	}))
	// the built-in default identities do not exist here and are not counted
	res := must(d.svc.ExportBackup(passphrase, true))(t)
	if res.Keys != 2 || res.ExternalKeys != len(left)+1 {
		t.Errorf("result = %+v, want 2 keys and %d left out", res, len(left)+1)
	}
	p := unseal(t, d.saved)
	if len(p.Keys) != 2 || p.Keys[0].Public != "" || p.Keys[1].Public != "" {
		t.Errorf("an unusable public half went along: %d keys", len(p.Keys))
	}
	c := treeOf(t, p.Sessions)
	for i, want := range left {
		if got := identityOf(c, "s"+itoa(i)); got != want {
			t.Errorf("reference %q became %q", want, got)
		}
	}
	if !slices.Equal(p.KeyBook, []payloadEntry{{Path: "/nowhere/id_linked", Name: "gone", Linked: true}}) {
		t.Errorf("keyBook = %+v", p.KeyBook)
	}
	raw, err := json.Marshal(p)
	check(t, err)
	if strings.Contains(string(raw), marker) {
		t.Error("a file that is no key was put into the backup")
	}

	fresh := newDevice(t, freshDir(t))
	if got := fresh.unlock(d.saved); got.ExternalKeys != len(left)+1 || len(got.Keys) != 2 || len(got.MissingKeys) != 0 {
		t.Errorf("preview = %+v", got)
	}
}

func TestExportWithNoFreeName(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for i := 2; i <= 99; i++ {
		files["keys/id_x_"+itoa(i)] = "taken"
	}
	files["keys/id_x"] = "taken"
	path := keyFile(t, "id_x")
	files["sessions.yaml"] = sessionsWith(path)
	d := newDevice(t, dirWith(t, files))
	res := must(d.svc.ExportBackup(passphrase, true))(t)
	p := unseal(t, d.saved)
	if res.Keys != 0 || res.ExternalKeys != 1 || len(p.Keys) != 0 || identityOf(treeOf(t, p.Sessions), "s0") != path {
		t.Errorf("result = %+v\n%s", res, p.Sessions)
	}
}

func TestExportTooLarge(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	text := paddedKey(t, app.MaxKeyFile)
	var ids []string
	for i := range 70 {
		ids = append(ids, filepath.Join(dir, "k"+itoa(i)))
		write(t, ids[i], text)
		write(t, ids[i]+".pub", strings.Repeat("\n", app.MaxKeyFile))
	}
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": sessionsWith(ids...)}))
	_, err := d.svc.ExportBackup(passphrase, true)
	wantCode(t, err, app.CodeInvalid)
	if d.saved != nil {
		t.Error("a backup that cannot be read back was saved")
	}
	d.export(false)
}

func TestRestoreOutsideKeysIntoTheApp(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"merge", "replace"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			src := newOutsideSource(t)
			data := src.d.export(true)
			d := newDevice(t, freshDir(t))
			preview := d.unlock(data)
			slices.Sort(preview.Keys)
			if !slices.Equal(preview.Keys, []string{"id_session", "mine", "prod", "прод"}) || preview.ExternalKeys != 0 ||
				len(preview.MissingKeys) != 0 {
				t.Errorf("preview = %+v", preview)
			}
			r := must(d.svc.ImportBackup(mode, false))(t)
			if r.Keys != 4 || r.KeysFolder != "" || len(r.MissingKeys) != 0 {
				t.Errorf("result = %+v", r)
			}
			for file, private := range src.private {
				path := d.path("keys", file)
				if string(read(t, path)) != private {
					t.Errorf("keys/%s differs", file)
				}
				wantMode(t, path, 0o600)
			}
			if string(read(t, d.path("keys", "id_linked.pub"))) != string(read(t, src.linked+".pub")) {
				t.Error("the public half did not travel")
			}
			c := d.config()
			for id, file := range map[string]string{"top": "id_linked", "lab/s": "id_session", "lab/t": "work"} {
				if got := identityOf(c, id); got != d.path("keys", file) {
					t.Errorf("%s uses %q, want keys/%s", id, got, file)
				}
			}
			for file, name := range map[string]string{"work": "прод", "id_linked": "prod", "id_session": "id_session",
				"id_default": "mine"} {
				k := d.keyOf(d.path("keys", file))
				if k.Name != name || !k.Managed || k.Linked || k.Default != (mode == "replace" && file == "id_default") {
					t.Errorf("key = %+v", k)
				}
			}
			settings := must(d.svc.Boot("en"))(t).Settings.Identities
			want := app.DefaultSettings("linux").Identities
			if mode == "replace" {
				want = []string{d.path("keys", "id_default")}
			}
			if !slices.Equal(settings, want) {
				t.Errorf("identities = %v, want %v", settings, want)
			}
		})
	}
}

// An entry of the key list for a key in the file may be marked as used in
// place, as an export of such a key writes it.
func TestRestoreLinkedStoreEntry(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "work", Private: privateKey(t)}}
	p.KeyBook = []payloadEntry{{Path: "@keys/work", Name: "prod", Linked: true}, {Path: "@keys/absent", Name: "a", Linked: true}}
	d := newDevice(t, freshDir(t))
	if got := d.unlock(sealed(t, p)); !slices.Equal(got.Keys, []string{"prod"}) {
		t.Errorf("preview = %+v", got)
	}
	must(d.svc.ImportBackup("merge", false))(t)
	if k := d.keyOf(d.path("keys", "work")); k.Name != "prod" || !k.Managed || k.Linked {
		t.Errorf("key = %+v", k)
	}
	if got := readBook(t, d.dir); !slices.Equal(got, []bookEntry{{Path: "@keys/work", Name: "prod"}}) {
		t.Errorf("keys.yaml = %+v", got)
	}
}

package app_test

// A backup is not trusted: what it may put into a folder of the user's, which
// paths it may add to the key list, and what on this device must not stop an
// import. Only names and bytes are checked; nothing is run.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// unpack restores a backup with these keys, one session each, into folder.
func unpack(t *testing.T, folder string, keys ...payloadKey) (*device, app.ImportResult) {
	t.Helper()
	p := plainPayload(t)
	p.Keys = keys
	var ids []string
	for _, k := range keys {
		ids = append(ids, "@keys/"+k.Name)
	}
	p.Sessions = sessionsWith(ids...)
	d, picker := unpackDevice(t, freshDir(t))
	d.unlock(sealed(t, p))
	d.choose(picker, folder)
	return d, must(d.svc.ImportBackup("merge", true))(t)
}

// wantIdentities checks that session s0, s1, … uses that file of dir.
func wantIdentities(t *testing.T, d *device, dir string, names ...string) {
	t.Helper()
	c := d.config()
	for i, name := range names {
		if got := identityOf(c, "s"+itoa(i)); got != filepath.Join(dir, name) {
			t.Errorf("s%d uses %q, want %s", i, got, name)
		}
	}
}

func TestUnpackKeepsOutOfNamesSSHReads(t *testing.T) {
	t.Parallel()
	names := []string{"Config", "AUTHORIZED_KEYS", "authorized_keys2", "known_hosts", "Known_Hosts2", "environment", "rc",
		"config.bak", "my_config"}
	var keys []payloadKey
	var finals []string
	for i, name := range names {
		keys = append(keys, payloadKey{Name: name, Private: privateKey(t)})
		if i < 7 {
			name += "_2"
		}
		finals = append(finals, name)
	}
	folder := userFolder(t, nil)
	d, _ := unpack(t, folder, keys...)
	want := slices.Sorted(slices.Values(finals))
	if got := files(t, folder); !slices.Equal(got, want) {
		t.Errorf("folder = %v, want %v", got, want)
	}
	wantIdentities(t, d, folder, finals...)

	// the app's own folder is read by nothing else
	own := newDevice(t, freshDir(t))
	p := plainPayload(t)
	p.Keys = keys[:1]
	own.restore(sealed(t, p), "merge")
	if got := files(t, own.path("keys")); !slices.Equal(got, []string{"Config"}) {
		t.Errorf("store = %v", got)
	}
}

// surrounded is key as a hostile file, or openssl, would wrap it: text before
// and after, another header and a second block.
func surrounded(t *testing.T, key string) string {
	t.Helper()
	block, _ := pem.Decode([]byte(key))
	if block.Headers == nil {
		block.Headers = map[string]string{}
	}
	block.Headers["Comment"] = "Match exec \"false\""
	return "Bag Attributes\n    Match exec \"false\"\n" + string(pem.EncodeToMemory(block)) + "ProxyCommand false\n" + key
}

func TestUnpackWritesOnlyTheKey(t *testing.T) {
	t.Parallel()
	clean := privateKey(t)
	oldPEM, _ := encryptedPEM(t)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	check(t, err)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "test", []byte("phrase"))
	check(t, err)
	locked := string(pem.EncodeToMemory(block))

	folder := userFolder(t, nil)
	unpack(t, folder, payloadKey{Name: "wrapped", Private: surrounded(t, clean)},
		payloadKey{Name: "old", Private: oldPEM}, payloadKey{Name: "locked", Private: locked})
	for name, want := range map[string]string{"wrapped": clean, "old": oldPEM, "locked": locked} {
		if got := string(read(t, filepath.Join(folder, name))); got != want {
			t.Errorf("%s was written as\n%q\nwant\n%q", name, got, want)
		}
	}
	for _, name := range []string{"old", "locked"} {
		if _, err := ssh.ParsePrivateKeyWithPassphrase(read(t, filepath.Join(folder, name)), []byte("phrase")); err != nil {
			t.Errorf("%s no longer opens: %v", name, err)
		}
	}

	// the app's own folder keeps the bytes
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "wrapped", Private: surrounded(t, privateKey(t)), Public: "any text\n"}}
	d := newDevice(t, freshDir(t))
	d.restore(sealed(t, p), "merge")
	if string(read(t, d.path("keys", "wrapped"))) != p.Keys[0].Private ||
		string(read(t, d.path("keys", "wrapped.pub"))) != "any text\n" {
		t.Error("the app's folder does not have the bytes of the backup")
	}
}

// The same key with or without text around it is the same key.
func TestUnpackFindsTheSameKey(t *testing.T) {
	t.Parallel()
	a, b := privateKey(t), privateKey(t)
	wrapped := "Bag Attributes\n" + b
	folder := userFolder(t, map[string]string{"a": a, "b": wrapped})
	d, r := unpack(t, folder, payloadKey{Name: "a", Private: surrounded(t, a)}, payloadKey{Name: "b", Private: wrapped})
	if r.Keys != 0 || !slices.Equal(files(t, folder), []string{"a", "b"}) || string(read(t, filepath.Join(folder, "b"))) != wrapped {
		t.Errorf("result = %+v, folder %v", r, files(t, folder))
	}
	wantIdentities(t, d, folder, "a", "b")
}

func TestUnpackPublicHalf(t *testing.T) {
	t.Parallel()
	line := pubLine(t, "me@host")
	bare := strings.TrimSuffix(pubLine(t, "x"), " x\n") + "\n"
	cases := map[string]struct {
		public string
		kept   bool
	}{
		"comment":    {line, true},
		"nocomment":  {bare, true},
		"options":    {"command=\"false\" " + line, false},
		"twolines":   {line + line, false},
		"textbefore": {"Match exec \"false\"\n" + line, false},
		"textafter":  {line + "Match exec \"false\"\n", false},
		"notakey":    {"Match exec \"false\"\n", false},
		"badbase64":  {"ssh-ed25519 !!!! me@host\n", false},
	}
	var keys []payloadKey
	for name, c := range cases {
		keys = append(keys, payloadKey{Name: name, Private: privateKey(t), Public: c.public})
	}
	folder := userFolder(t, nil)
	unpack(t, folder, keys...)
	for name, c := range cases {
		data, err := os.ReadFile(filepath.Join(folder, name+".pub"))
		switch {
		case !c.kept && !os.IsNotExist(err):
			t.Errorf("%s: a public half was written: %q %v", name, data, err)
		case c.kept && strings.TrimSuffix(string(data), "\n") != strings.TrimSuffix(c.public, "\n"):
			t.Errorf("%s: written %q, want %q (%v)", name, data, c.public, err)
		}
		if _, err := os.Stat(filepath.Join(folder, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// addTwice exports this device and adds the backup to it, twice over.
func addTwice(t *testing.T, d *device) {
	t.Helper()
	before := snapshot(t, d.dir)
	for range 2 {
		r := d.restore(d.export(true), "merge")
		if r.Sessions != 0 || r.Renamed != 0 || r.Keys != 0 {
			t.Errorf("result = %+v, want nothing added", r)
		}
		if after := snapshot(t, d.dir); !maps.Equal(before, after) {
			t.Fatalf("the data directory changed:\n%s", after["sessions.yaml"])
		}
	}
}

// One key file written below ~ in some places and as an absolute path in others.
func TestAddOwnBackupWithOneKeyWrittenTwoWays(t *testing.T) {
	t.Parallel()
	home, tilde := homeDir(t)
	abs := filepath.Join(home, "id")
	write(t, abs, privateKey(t))
	short := tilde + "/id"
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": "identity: " + abs + `
folders:
  - name: lab
    identity: ` + short + `
    sessions:
      - name: inherits
        host: h
      - name: own
        host: h
        identity: ` + short + `
sessions:
  - name: absolute
    host: h
    identity: ` + abs + `
  - name: short
    host: h
    identity: ` + short + `
  - name: inherits
    host: h
`}))
	addTwice(t, d)
}

// A stored copy and two files of the user's with the same bytes, each in use.
func TestAddOwnBackupWithCopiesOfAKey(t *testing.T) {
	t.Parallel()
	private := privateKey(t)
	original, other := keyFile(t, "id"), keyFile(t, "other")
	write(t, original, private)
	write(t, other, private)
	dir := dirWith(t, map[string]string{"keys/id": private})
	write(t, filepath.Join(dir, "sessions.yaml"), "folders:\n  - name: lab\n    identity: "+original+
		"\n    sessions:\n      - name: inherits\n        host: h\n      - name: copy\n        host: h\n        identity: "+
		filepath.Join(dir, "keys", "id")+"\n"+sessionsWith(original, filepath.Join(dir, "keys", "id"), other))
	addTwice(t, newDevice(t, dir))
}

// An entry of the store that cannot be read stops no import; its name is taken.
func TestImportPastUnreadableStoreEntries(t *testing.T) {
	t.Parallel()
	d := newDevice(t, dirWith(t, map[string]string{"keys/locked": privateKey(t)}))
	check(t, os.Symlink(filepath.Join(t.TempDir(), "nothing"), d.path("keys", "dangling")))
	check(t, os.Symlink(t.TempDir(), d.path("keys", "folder")))
	want := []string{"dangling", "folder"}
	if os.Geteuid() > 0 { // root reads anything
		check(t, os.Chmod(d.path("keys", "locked"), 0))
		want = append(want, "locked")
	}
	d.restore(sealed(t, plainPayload(t)), "merge") // no keys at all

	p := plainPayload(t)
	var ids []string
	for _, name := range want {
		p.Keys = append(p.Keys, payloadKey{Name: name, Private: privateKey(t)})
		ids = append(ids, "@keys/"+name)
	}
	p.Sessions = sessionsWith(ids...)
	if r := d.restore(sealed(t, p), "replace"); r.Keys != len(want) {
		t.Errorf("result = %+v", r)
	}
	for i := range want {
		want[i] += "_2"
	}
	wantIdentities(t, d, d.path("keys"), want...)
}

// Names that differ only in case are one file on Windows and macOS.
func TestKeyNamesIgnoreCase(t *testing.T) {
	t.Parallel()
	t.Run("export", func(t *testing.T) {
		path := keyFile(t, "id")
		d := newDevice(t, dirWith(t, map[string]string{"keys/ID": privateKey(t), "sessions.yaml": sessionsWith(path)}))
		got := slices.Sorted(maps.Keys(privates(unseal(t, d.export(true)).Keys)))
		if !slices.Equal(got, []string{"ID", "id_2"}) {
			t.Errorf("names = %v", got)
		}
	})
	t.Run("within a backup, into the app", func(t *testing.T) {
		p := plainPayload(t)
		p.Keys = []payloadKey{{Name: "ID", Private: privateKey(t)}, {Name: "id", Private: privateKey(t)}}
		p.Sessions = sessionsWith("@keys/ID", "@keys/id")
		d := newDevice(t, freshDir(t))
		d.restore(sealed(t, p), "merge")
		if got := files(t, d.path("keys")); !slices.Equal(got, []string{"ID", "id_2"}) {
			t.Errorf("store = %v", got)
		}
		wantIdentities(t, d, d.path("keys"), "ID", "id_2")
	})
	t.Run("against the store", func(t *testing.T) {
		p := plainPayload(t)
		p.Keys = []payloadKey{{Name: "id", Private: privateKey(t)}}
		p.Sessions = sessionsWith("@keys/id")
		d := newDevice(t, dirWith(t, map[string]string{"keys/ID": privateKey(t)}))
		d.restore(sealed(t, p), "merge")
		wantIdentities(t, d, d.path("keys"), "id_2")
	})
	t.Run("against a picked folder", func(t *testing.T) {
		folder := userFolder(t, map[string]string{"Spare": privateKey(t)})
		d, _ := unpack(t, folder, payloadKey{Name: "spare", Private: privateKey(t)},
			payloadKey{Name: "SPARE", Private: privateKey(t)})
		wantIdentities(t, d, folder, "spare_2", "SPARE_3")
	})
}

func TestImportSkipsNetworkPaths(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	for _, path := range []string{`//server/share/a`, `\\server\share\b`, `/\server\share\c`, `\/server/share/d`} {
		p.KeyBook = append(p.KeyBook, payloadEntry{Path: path, Linked: true})
	}
	p.KeyBook = append(p.KeyBook, payloadEntry{Path: "/nowhere/id", Linked: true})
	d := newDevice(t, freshDir(t))
	d.restore(sealed(t, p), "merge")
	if got := readBook(t, d.dir); !slices.Equal(got, []bookEntry{{Path: "/nowhere/id", Linked: true}}) {
		t.Errorf("keys.yaml = %+v", got)
	}
}

//go:build unix

package app_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

// A listed path that became a pipe must not block the list.
func TestKeyFileThatBecameAPipe(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	path := keyFile(t, "id")
	f.link(p, path, "prod")
	check(t, os.Remove(path))
	check(t, syscall.Mkfifo(path, 0o600))
	// frees a reader that is stuck, so that a failure does not hang the run
	t.Cleanup(func() {
		if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
	})
	var keys []app.KeyInfo
	var err error
	within(t, waitFor, "Keys", func() { keys, err = f.svc.Keys() })
	check(t, err)
	if len(keys) != 1 || !keys[0].Missing {
		t.Errorf("Keys = %+v", keys)
	}
}

// A keys.yaml that is there but cannot be read holds names and listed files
// that a write would lose and a backup would leave out: every call that needs
// it refuses before it changes anything.
func TestKeyBookThatCannotBeRead(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of any mode")
	}
	payload := plainPayload(t)
	payload.Keys = []payloadKey{{Name: "imported", Private: privateKey(t)}}
	backup := sealed(t, payload)

	type stand struct {
		d                    *device
		stored, linked, next string
	}
	for name, call := range map[string]func(stand) error{
		"AddKeyFile in place": func(s stand) error { return second(s.d.svc.AddKeyFile("new", false)) },
		"AddKeyFile as copy":  func(s stand) error { return second(s.d.svc.AddKeyFile("new", true)) },
		"RenameKey":           func(s stand) error { return second(s.d.svc.RenameKey(s.stored, "new")) },
		"DeleteKey stored":    func(s stand) error { return second(s.d.svc.DeleteKey(s.stored)) },
		"DeleteKey linked":    func(s stand) error { return second(s.d.svc.DeleteKey(s.linked)) },
		"GenerateKey":         func(s stand) error { return second(s.d.svc.GenerateKey("new", "")) },
		"ImportKey":           func(s stand) error { return second(s.d.svc.ImportKey("new", privateKey(s.d.t))) },
		"ExportBackup":        func(s stand) error { return second(s.d.svc.ExportBackup(passphrase, true)) },
		"ImportBackup merge":  func(s stand) error { return second(s.d.svc.ImportBackup("merge", false)) },
		"ImportBackup replace": func(s stand) error {
			return second(s.d.svc.ImportBackup("replace", false))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := stand{d: newDevice(t, freshDir(t)), linked: keyFile(t, "id_linked"), next: keyFile(t, "id_next")}
			s.d.p.bare = true
			s.stored = must(s.d.svc.GenerateKey("work", ""))(t).Path
			must(s.d.svc.SetKeyDefault(s.stored, true))(t)
			must(s.d.svc.RenameKey(s.stored, "prod"))(t)
			s.d.link(s.d.p, s.linked, "stage")
			// what the call works on waits before the file becomes unreadable
			s.d.unlock(backup)
			s.d.pickKey(s.d.p, s.next)
			before := snapshot(t, s.d.dir)
			book := s.d.path("keys.yaml")
			check(t, os.Chmod(book, 0))

			err := call(s)
			if app.CodeOf(err) != app.CodeIO {
				t.Errorf("error = %v, want %s", err, app.CodeIO)
			}
			if s.d.saved != nil {
				t.Error("a backup was saved without the names and the listed files")
			}
			st, err := os.Stat(book)
			if err != nil || st.Mode().Perm() != 0 {
				t.Errorf("keys.yaml was replaced or removed (%v)", err)
			}
			check(t, os.Chmod(book, 0o600))
			if after := snapshot(t, s.d.dir); !maps.Equal(before, after) {
				t.Errorf("the data directory changed: files before %v, after %v",
					slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
			}
		})
	}
}

func TestKeysWithAKeyBookThatCannotBeRead(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of any mode")
	}
	identity := keyFile(t, "id_identity")
	dir := dirWith(t, map[string]string{
		"settings.yaml": "identities: [\"" + identity + "\"]\n",
		"keys.yaml":     bookYAML(t, bookEntry{Path: "@keys/work", Name: "prod"}),
		"keys/work":     privateKey(t),
	})
	check(t, os.Chmod(dir+"/keys.yaml", 0))
	f := newFixtureIn(t, dir)
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"work", "id_identity"}) {
		t.Errorf("Keys = %v", got)
	}
}

// An export does not open a pipe, as a key or as its public half.
func TestExportSkipsPipes(t *testing.T) {
	t.Parallel()
	pipe, key := filepath.Join(t.TempDir(), "pipe"), keyFile(t, "id")
	for _, path := range []string{pipe, key + ".pub"} {
		check(t, syscall.Mkfifo(path, 0o600))
		t.Cleanup(func() {
			if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				w.Close()
			}
		})
	}
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": sessionsWith(pipe, key)}))
	var res app.ExportResult
	var err error
	within(t, waitFor, "ExportBackup", func() { res, err = d.svc.ExportBackup(passphrase, true) })
	check(t, err)
	if res.Keys != 1 || res.ExternalKeys != 1 {
		t.Errorf("result = %+v", res)
	}
	if got := unseal(t, d.saved).Keys; len(got) != 1 || got[0].Public != "" {
		t.Errorf("keys = %+v", got)
	}
}

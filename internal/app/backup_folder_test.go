package app_test

// Keys of a backup unpacked into a folder the user chose with the system
// dialog: what is accepted as one, what is written there and what never is.

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

type folderPicker struct {
	mu     sync.Mutex
	path   string
	err    error
	calls  int
	during func() // runs while the dialog is open
}

func (p *folderPicker) pick() (string, error) {
	p.mu.Lock()
	path, err, during := p.path, p.err, p.during
	p.calls++
	p.mu.Unlock()
	if during != nil {
		during()
	}
	return path, err
}

func (p *folderPicker) answer(path string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.path, p.err = path, err
}

func unpackDevice(t *testing.T, dir string) (*device, *folderPicker) {
	t.Helper()
	p := &folderPicker{}
	return newDevice(t, dir, func(o *app.Options) { o.PickFolder = p.pick }), p
}

// choose picks folder for the unlocked backup.
func (d *device) choose(p *folderPicker, folder string) {
	d.t.Helper()
	p.answer(folder, nil)
	if got := must(d.svc.PickBackupFolder())(d.t); got.Path != filepath.Clean(folder) {
		d.t.Fatalf("PickBackupFolder = %+v, want %s", got, filepath.Clean(folder))
	}
}

// userFolder is a folder of the user's own with these files.
func userFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "keys of mine")
	check(t, os.Mkdir(folder, 0o755))
	check(t, os.Chmod(folder, 0o755))
	for name, text := range files {
		write(t, filepath.Join(folder, name), text)
	}
	return folder
}

// withKey is a backup with one stored key, "work", used by a session.
func withKey(t *testing.T) []byte {
	t.Helper()
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "work", Private: privateKey(t), Public: pubLine(t, "theirs")}}
	p.Sessions = sessionsWith("@keys/work")
	return sealed(t, p)
}

func TestBootCanPickFolder(t *testing.T) {
	t.Parallel()
	if must(newFixture(t).svc.Boot("en"))(t).CanPickFolder {
		t.Error("canPickFolder without a dialog")
	}
	d, _ := unpackDevice(t, freshDir(t))
	if !must(d.svc.Boot("en"))(t).CanPickFolder {
		t.Error("canPickFolder = false with a dialog")
	}
}

func TestPickBackupFolderRefusals(t *testing.T) {
	t.Parallel()
	none := newDevice(t, freshDir(t))
	none.unlock(withKey(t))
	_, err := none.svc.PickBackupFolder()
	wantCode(t, err, app.CodeUnsupported)

	d, p := unpackDevice(t, freshDir(t))
	good := userFolder(t, nil)
	p.answer(good, nil)
	_, err = d.svc.PickBackupFolder()
	wantCode(t, err, app.CodeNotFound)
	check(t, d.open(withKey(t)))
	_, err = d.svc.PickBackupFolder() // not unlocked yet
	wantCode(t, err, app.CodeNotFound)
	if p.calls != 0 {
		t.Error("the dialog opened with no backup to unpack")
	}

	must(d.svc.UnlockBackup(passphrase))(t)
	d.choose(p, good+"/./")
	p.answer("", errors.New("no dialog"))
	_, err = d.svc.PickBackupFolder()
	wantCode(t, err, app.CodeIO)
	p.answer("", nil)
	_, err = d.svc.PickBackupFolder()
	wantCode(t, err, app.CodeCanceled)

	file := filepath.Join(t.TempDir(), "file")
	write(t, file, "x")
	check(t, os.MkdirAll(d.path("keys"), 0o700))
	check(t, os.MkdirAll(d.path("sub"), 0o700))
	links := t.TempDir()
	check(t, os.Symlink(d.dir, filepath.Join(links, "data")))
	check(t, os.Symlink(d.path("sub"), filepath.Join(links, "sub")))
	for name, path := range map[string]string{
		"relative":                     "testdata",
		"missing":                      filepath.Join(links, "missing"),
		"a file":                       file,
		"the data directory":           d.dir,
		"the data directory, unclean":  d.dir + "/sub/..",
		"the store":                    d.path("keys"),
		"inside the data directory":    d.path("sub"),
		"a link to the data directory": filepath.Join(links, "data"),
		"a link into it":               filepath.Join(links, "sub"),
	} {
		p.answer(path, nil)
		_, err := d.svc.PickBackupFolder()
		if app.CodeOf(err) != app.CodeInvalid || !strings.HasPrefix(err.Error(), "[E_INVALID] folder: ") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// the folder chosen before these is still the one
	r := must(d.svc.ImportBackup("merge", true))(t)
	if r.KeysFolder != good || !slices.Equal(files(t, good), []string{"work", "work.pub"}) {
		t.Errorf("result = %+v", r)
	}
}

// A name that only starts like the data directory is another folder.
func TestPickBackupFolderBesideTheDataDirectory(t *testing.T) {
	t.Parallel()
	d, p := unpackDevice(t, freshDir(t))
	sibling := d.dir + "-unpacked"
	check(t, os.Mkdir(sibling, 0o700))
	d.unlock(withKey(t))
	d.choose(p, sibling)
}

func TestDataDirectoryBehindASymlink(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target, link := filepath.Join(base, "target"), filepath.Join(base, "link")
	check(t, os.MkdirAll(filepath.Join(target, "keys"), 0o700))
	check(t, os.Symlink(target, link))
	d, p := unpackDevice(t, link)
	d.unlock(withKey(t))
	for _, path := range []string{target, link, filepath.Join(target, "keys"), filepath.Join(link, "keys")} {
		p.answer(path, nil)
		_, err := d.svc.PickBackupFolder()
		wantPrefix(t, err, app.CodeInvalid, "folder")
	}
	_, err := d.svc.ImportBackup("merge", true)
	wantCode(t, err, app.CodeNotFound)
}

// No lock is held while the dialog is open, and a backup closed meanwhile
// takes no folder.
func TestBackupClosedWhileTheFolderDialogIsOpen(t *testing.T) {
	t.Parallel()
	d, p := unpackDevice(t, freshDir(t))
	d.unlock(withKey(t))
	p.answer(userFolder(t, nil), nil)
	p.during = func() {
		if err := d.svc.CloseBackup(); err != nil {
			t.Errorf("CloseBackup: %v", err)
		}
	}
	var err error
	within(t, waitFor, "PickBackupFolder", func() { _, err = d.svc.PickBackupFolder() })
	wantCode(t, err, app.CodeNotFound)
}

func TestPickedFolderIsForgotten(t *testing.T) {
	t.Parallel()
	data := withKey(t)
	for name, forget := range map[string]func(*device){
		"closed": func(d *device) {
			check(d.t, d.svc.CloseBackup())
			d.unlock(data)
		},
		"another file opened": func(d *device) { d.unlock(data) },
		"unlocked again":      func(d *device) { must(d.svc.UnlockBackup(passphrase))(d.t) },
		"imported": func(d *device) {
			must(d.svc.ImportBackup("merge", false))(d.t)
			d.unlock(data)
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, p := unpackDevice(t, freshDir(t))
			folder := userFolder(t, nil)
			d.unlock(data)
			d.choose(p, folder)
			forget(d)
			_, err := d.svc.ImportBackup("merge", true)
			wantCode(t, err, app.CodeNotFound)
			if got := files(t, folder); len(got) != 0 {
				t.Errorf("written: %v", got)
			}
		})
	}
}

func TestImportWithoutUnpacking(t *testing.T) {
	t.Parallel()
	d, p := unpackDevice(t, freshDir(t))
	folder := userFolder(t, nil)
	d.unlock(withKey(t))
	_, err := d.svc.ImportBackup("replace", true) // no folder chosen
	wantCode(t, err, app.CodeNotFound)
	if got := files(t, d.dir); len(got) != 0 {
		t.Errorf("written without a folder: %v", got)
	}
	d.choose(p, folder)
	// the chosen folder is not used unless asked for
	r := must(d.svc.ImportBackup("replace", false))(t)
	if r.KeysFolder != "" || len(files(t, folder)) != 0 {
		t.Errorf("result = %+v, folder %v", r, files(t, folder))
	}
	if d.keyOf(d.path("keys", "work")).Linked {
		t.Error("a stored key is listed as used in place")
	}

	// a backup with no keys needs no folder and leaves a chosen one alone
	d.unlock(sealed(t, plainPayload(t)))
	if r := must(d.svc.ImportBackup("merge", true))(t); r.KeysFolder != "" {
		t.Errorf("result = %+v", r)
	}
	d.unlock(sealed(t, plainPayload(t)))
	d.choose(p, folder)
	if r := must(d.svc.ImportBackup("merge", true))(t); r.KeysFolder != "" || len(files(t, folder)) != 0 {
		t.Errorf("result = %+v", r)
	}
}

func TestImportIntoFolder(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"merge", "replace"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			src := newOutsideSource(t)
			data := src.d.export(true)
			folder := userFolder(t, nil)
			d, p := unpackDevice(t, freshDir(t))
			d.unlock(data)
			d.choose(p, folder)
			r := must(d.svc.ImportBackup(mode, true))(t)
			if r.Keys != 4 || r.KeysFolder != folder || len(r.MissingKeys) != 0 {
				t.Errorf("result = %+v", r)
			}
			want := []string{"id_default", "id_linked", "id_linked.pub", "id_session", "work", "work.pub"}
			if got := files(t, folder); !slices.Equal(got, want) {
				t.Fatalf("folder = %v, want %v", got, want)
			}
			for _, name := range want {
				wantMode(t, filepath.Join(folder, name), 0o600)
			}
			wantMode(t, folder, 0o755)
			for file, private := range src.private {
				if string(read(t, filepath.Join(folder, file))) != private {
					t.Errorf("%s differs", file)
				}
			}
			wantNoFile(t, d.path("keys"))

			c := d.config()
			for id, file := range map[string]string{"top": "id_linked", "lab/s": "id_session", "lab/t": "work"} {
				if got := identityOf(c, id); got != filepath.Join(folder, file) {
					t.Errorf("%s uses %q, want %s of the folder", id, got, file)
				}
			}
			names := map[string]string{"work": "прод", "id_linked": "prod", "id_session": "id_session", "id_default": "mine"}
			for file, name := range names {
				k := d.keyOf(filepath.Join(folder, file))
				if k.Name != name || !k.Linked || k.Managed || k.Missing ||
					k.Default != (mode == "replace" && file == "id_default") {
					t.Errorf("key = %+v", k)
				}
			}
			book := map[string]bookEntry{}
			for _, e := range readBook(t, d.dir) {
				book[e.Path] = e
			}
			for file, name := range names {
				if name == file {
					name = "" // no name of its own at the source
				}
				path := filepath.Join(folder, file)
				if book[path] != (bookEntry{Path: path, Name: name, Linked: true}) {
					t.Errorf("keys.yaml entry = %+v", book[path])
				}
			}
			if len(book) != 4 {
				t.Errorf("keys.yaml = %+v", book)
			}
			settings := must(d.svc.Boot("en"))(t).Settings.Identities
			wantIDs := app.DefaultSettings("linux").Identities
			if mode == "replace" {
				wantIDs = []string{filepath.Join(folder, "id_default")}
			}
			if !slices.Equal(settings, wantIDs) {
				t.Errorf("identities = %v, want %v", settings, wantIDs)
			}
		})
	}
}

// A backup without names, as earlier versions write it, or one from another
// system: the unpacked keys are listed all the same.
func TestImportOldBackupIntoFolder(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "work", Private: privateKey(t)}}
	p.Sessions = sessionsWith("@keys/work", "@keys/absent")
	p.Settings["identities"] = []string{"@keys/work"}
	old := sealed(t, p)

	folder := userFolder(t, nil)
	d, picker := unpackDevice(t, freshDir(t))
	d.unlock(old)
	d.choose(picker, folder)
	r := must(d.svc.ImportBackup("replace", true))(t)
	if !slices.Equal(r.MissingKeys, []string{"absent"}) {
		t.Errorf("result = %+v", r)
	}
	path := filepath.Join(folder, "work")
	if k := d.keyOf(path); k.Name != "work" || !k.Linked || !k.Default {
		t.Errorf("key = %+v", k)
	}
	c := d.config()
	if identityOf(c, "s0") != path || identityOf(c, "s1") != d.path("keys", "absent") {
		t.Errorf("identities = %q, %q", identityOf(c, "s0"), identityOf(c, "s1"))
	}
	book := []bookEntry{{Path: path, Linked: true}}
	if got := readBook(t, d.dir); !slices.Equal(got, book) {
		t.Errorf("keys.yaml = %+v", got)
	}

	// once more: the same file is used again and listed once
	d.unlock(old)
	d.choose(picker, folder)
	if r := must(d.svc.ImportBackup("replace", true))(t); r.Keys != 0 {
		t.Errorf("result = %+v, want nothing written", r)
	}
	if got := readBook(t, d.dir); !slices.Equal(got, book) || !slices.Equal(files(t, folder), []string{"work"}) {
		t.Errorf("keys.yaml = %+v, folder %v", got, files(t, folder))
	}

	p.Platform = "windows"
	p.KeyBook = []payloadEntry{{Path: "@keys/work", Name: "prod"}, {Path: "/nowhere/theirs", Name: "theirs", Linked: true}}
	other := userFolder(t, nil)
	e, otherPicker := unpackDevice(t, freshDir(t))
	e.unlock(sealed(t, p))
	e.choose(otherPicker, other)
	must(e.svc.ImportBackup("merge", true))(t)
	if got := readBook(t, e.dir); !slices.Equal(got, []bookEntry{{Path: filepath.Join(other, "work"), Name: "prod", Linked: true}}) {
		t.Errorf("keys.yaml = %+v", got)
	}
}

func TestUnpackNeverOverwrites(t *testing.T) {
	t.Parallel()
	mine, same := privateKey(t), privateKey(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "target"), "a file elsewhere")
	folder := userFolder(t, map[string]string{
		"work": mine, "work.pub": "my public\n",
		"id.pub": "a public half alone\n",
		"spare":  strings.TrimRight(same, "\n"),
	})
	check(t, os.Symlink(filepath.Join(outside, "nothing"), filepath.Join(folder, "dangling")))
	check(t, os.Symlink(filepath.Join(outside, "target"), filepath.Join(folder, "live")))
	check(t, os.Mkdir(filepath.Join(folder, "dir"), 0o700))
	spare := fileState(t, filepath.Join(folder, "spare"))

	p := plainPayload(t)
	private := map[string]string{}
	var ids []string
	for _, name := range []string{"work", "id", "spare", "dangling", "live", "dir"} {
		private[name] = privateKey(t)
		if name == "spare" {
			private[name] = same
		}
		p.Keys = append(p.Keys, payloadKey{Name: name, Private: private[name], Public: "public of " + name + "\n"})
		ids = append(ids, "@keys/"+name)
	}
	p.Sessions = sessionsWith(ids...)
	p.Settings["identities"] = []string{"@keys/work"}
	p.KeyBook = []payloadEntry{{Path: "@keys/work", Name: "prod"}}

	d, picker := unpackDevice(t, freshDir(t))
	d.unlock(sealed(t, p))
	d.choose(picker, folder)
	if r := must(d.svc.ImportBackup("replace", true))(t); r.Keys != 5 {
		t.Errorf("result = %+v, want 5 written and one reused", r)
	}
	if string(read(t, filepath.Join(folder, "work"))) != mine ||
		string(read(t, filepath.Join(folder, "work.pub"))) != "my public\n" ||
		string(read(t, filepath.Join(folder, "id.pub"))) != "a public half alone\n" ||
		fileState(t, filepath.Join(folder, "spare")) != spare {
		t.Error("a file that was there was written")
	}
	wantNoFile(t, filepath.Join(folder, "id"))
	wantNoFile(t, filepath.Join(folder, "spare.pub"))
	wantNoFile(t, filepath.Join(outside, "nothing"))
	if string(read(t, filepath.Join(outside, "target"))) != "a file elsewhere" {
		t.Error("a link was followed for writing")
	}
	c := d.config()
	for i, final := range []string{"work_2", "id_2", "spare", "dangling_2", "live_2", "dir_2"} {
		path := filepath.Join(folder, final)
		name := strings.TrimSuffix(final, "_2")
		if string(read(t, path)) != strings.TrimRight(private[name], "\n") && string(read(t, path)) != private[name] {
			t.Errorf("%s is not the key %s of the file", final, name)
		}
		if got := identityOf(c, "s"+itoa(i)); got != path {
			t.Errorf("s%d uses %q, want %s", i, got, final)
		}
	}
	renamed := filepath.Join(folder, "work_2")
	if got := must(d.svc.Boot("en"))(t).Settings.Identities; !slices.Equal(got, []string{renamed}) {
		t.Errorf("identities = %v", got)
	}
	if k := d.keyOf(renamed); k.Name != "prod" || !k.Default {
		t.Errorf("key = %+v", k)
	}
}

// Names that the device has already stay as they are.
func TestImportIntoFolderKeepsNames(t *testing.T) {
	t.Parallel()
	private := privateKey(t)
	folder := userFolder(t, map[string]string{"work": private})
	listed := filepath.Join(folder, "work")
	d, picker := unpackDevice(t, dirWith(t, map[string]string{
		"keys/other": privateKey(t),
		"keys.yaml": bookYAML(t, bookEntry{Path: listed, Name: "mine", Linked: true},
			bookEntry{Path: "@keys/other", Name: "PROD"}),
	}))
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "work", Private: private}, {Name: "new", Private: privateKey(t)}}
	p.KeyBook = []payloadEntry{{Path: "@keys/work", Name: "theirs"}, {Path: "@keys/new", Name: "prod"}}
	d.unlock(sealed(t, p))
	d.choose(picker, folder)
	must(d.svc.ImportBackup("merge", true))(t)
	want := []bookEntry{{Path: listed, Name: "mine", Linked: true}, {Path: "@keys/other", Name: "PROD"},
		{Path: filepath.Join(folder, "new"), Linked: true}}
	if got := readBook(t, d.dir); !slices.Equal(got, want) {
		t.Errorf("keys.yaml = %+v, want %+v", got, want)
	}
}

func TestUnpackWithNoFreeName(t *testing.T) {
	t.Parallel()
	have := map[string]string{"id": "taken"}
	for i := 2; i <= 99; i++ {
		have["id_"+itoa(i)] = "taken"
	}
	folder := userFolder(t, have)
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "first", Private: privateKey(t)}, {Name: "id", Private: privateKey(t)}}
	d, picker := unpackDevice(t, freshDir(t))
	d.unlock(sealed(t, p))
	d.choose(picker, folder)
	_, err := d.svc.ImportBackup("replace", true)
	wantCode(t, err, app.CodeExists)
	if got := files(t, folder); len(got) != len(have) {
		t.Errorf("%d files, want %d", len(got), len(have))
	}
	if got := files(t, d.dir); len(got) != 0 {
		t.Errorf("written: %v", got)
	}
}

// A write that fails after the keys were written takes them away again, and
// the same choice can be tried once more.
func TestUnpackRollback(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Sessions = fileTree
	p.KnownHosts = hostLine(t, "new.example", edKey(t))
	p.Keys = []payloadKey{{Name: "work", Private: privateKey(t), Public: "p\n"}, {Name: "new", Private: privateKey(t)}}
	p.KeyBook = []payloadEntry{{Path: "@keys/work", Name: "prod"}}
	data := sealed(t, p)
	for name, have := range map[string]map[string]string{
		"with files": {"sessions.yaml": deviceTree, "known_hosts": hostLine(t, "a.example", edKey(t)),
			"keys.yaml": "keys:\n  - path: /nowhere/mine\n    name: mine\n    linked: true\n"},
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			folder := userFolder(t, map[string]string{"keep": "x", "work": "another file"})
			d, picker := unpackDevice(t, dirWith(t, have))
			// settings.yaml cannot be replaced
			write(t, d.path("settings.yaml", "block"), "")
			before, inFolder := snapshot(t, d.dir), snapshot(t, folder)
			d.unlock(data)
			d.choose(picker, folder)
			_, err := d.svc.ImportBackup("replace", true)
			wantCode(t, err, app.CodeIO)
			if after := snapshot(t, d.dir); !maps.Equal(before, after) {
				t.Errorf("files before %v, after %v", slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
			}
			if after := snapshot(t, folder); !maps.Equal(inFolder, after) {
				t.Errorf("folder = %v", slices.Sorted(maps.Keys(after)))
			}
			wantMode(t, folder, 0o755)

			check(t, os.RemoveAll(d.path("settings.yaml")))
			if r := must(d.svc.ImportBackup("replace", true))(t); r.KeysFolder != folder || r.Keys != 2 {
				t.Errorf("second try = %+v", r)
			}
		})
	}
}

func TestUnpackIntoAFolderThatCannotBeWritten(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	folder := userFolder(t, nil)
	d, picker := unpackDevice(t, freshDir(t))
	d.unlock(withKey(t))
	d.choose(picker, folder)
	check(t, os.Chmod(folder, 0o500))
	t.Cleanup(func() { os.Chmod(folder, 0o700) })
	_, err := d.svc.ImportBackup("merge", true)
	wantCode(t, err, app.CodeIO)
	wantMode(t, folder, 0o500)
	if got := files(t, d.dir); len(got) != 0 {
		t.Errorf("written: %v", got)
	}
}

func TestUnpackIntoAFolderThatIsGone(t *testing.T) {
	t.Parallel()
	folder := userFolder(t, nil)
	d, picker := unpackDevice(t, freshDir(t))
	d.unlock(withKey(t))
	d.choose(picker, folder)
	check(t, os.Remove(folder))
	if _, err := d.svc.ImportBackup("merge", true); err == nil {
		t.Error("an import into a folder that is gone succeeded")
	}
	wantNoFile(t, folder)
	if got := files(t, d.dir); len(got) != 0 {
		t.Errorf("written: %v", got)
	}
}

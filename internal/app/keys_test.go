package app_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/sshtest"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func privateKey(t *testing.T) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	check(t, err)
	block, err := ssh.MarshalPrivateKey(priv, "test")
	check(t, err)
	return string(pem.EncodeToMemory(block))
}

func names(keys []app.KeyInfo) []string {
	out := []string{}
	for _, k := range keys {
		out = append(out, k.Name)
	}
	return out
}

func TestGenerateKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if keys := must(f.svc.Keys())(t); keys == nil || len(keys) != 0 {
		t.Errorf("Keys without a store = %#v", keys)
	}
	k := must(f.svc.GenerateKey("work", ""))(t)
	if k.Name != "work" || k.Path != f.path("keys", "work") || k.Type != "ED25519" || !strings.HasPrefix(k.Fingerprint, "SHA256:") ||
		!strings.HasPrefix(k.PublicLine, "ssh-ed25519 ") || k.Encrypted || !k.Managed || k.Default {
		t.Errorf("key = %+v", k)
	}
	wantMode(t, f.path("keys"), 0o700)
	wantMode(t, f.path("keys", "work"), 0o600)
	wantMode(t, f.path("keys", "work.pub"), 0o644)

	enc := must(f.svc.GenerateKey("secret", "phrase-123"))(t)
	if !enc.Encrypted || enc.Fingerprint == "" {
		t.Errorf("encrypted key = %+v", enc)
	}
	auto := must(f.svc.GenerateKey("", ""))(t)
	if auto.Name != "id_ed25519" {
		t.Errorf("default name = %q", auto.Name)
	}
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"id_ed25519", "secret", "work"}) {
		t.Errorf("Keys = %v", got)
	}
	before := read(t, f.path("keys", "work"))
	_, err := f.svc.GenerateKey("work", "")
	wantCode(t, err, app.CodeExists)
	write(t, f.path("keys", "orphan.pub"), "x")
	_, err = f.svc.GenerateKey("orphan", "")
	wantCode(t, err, app.CodeExists)
	if string(read(t, f.path("keys", "work"))) != string(before) {
		t.Error("an existing key was overwritten")
	}
}

func TestKeyNames(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, name := range []string{"../x", "a/b", ".hidden", "-x", "x.pub", "a b", "ключ", strings.Repeat("a", 65)} {
		for _, err := range []error{second(f.svc.GenerateKey(name, "")), second(f.svc.ImportKey(name, privateKey(t)))} {
			if app.CodeOf(err) != app.CodeInvalid || !strings.Contains(err.Error(), "name") {
				t.Errorf("name %q: %v", name, err)
			}
		}
	}
	for _, name := range []string{"A_1.b-c", strings.Repeat("a", 64)} {
		must(f.svc.GenerateKey(name, ""))(t)
	}
	parent := filepath.Dir(f.dir)
	for _, p := range files(t, parent) {
		if !strings.HasPrefix(p, "data/keys/") {
			t.Errorf("a key name escaped the store: %s", p)
		}
	}
}

func TestImportKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	text := privateKey(t)
	k := must(f.svc.ImportKey("imp", strings.TrimRight(text, "\n")))(t)
	if k.Type != "ED25519" || !k.Managed || k.Encrypted {
		t.Errorf("key = %+v", k)
	}
	wantMode(t, f.path("keys", "imp"), 0o600)
	if got := string(read(t, f.path("keys", "imp"))); got != text {
		t.Errorf("stored text differs (a final newline is added): %q", got[len(got)-20:])
	}
	_, err := f.svc.ImportKey("imp", privateKey(t))
	wantCode(t, err, app.CodeExists)
	_, err = f.svc.ImportKey("junk", "not a key")
	wantCode(t, err, app.CodeInvalid)
	_, err = f.svc.ImportKey("big", text+strings.Repeat("\n", app.MaxKeyFile))
	wantCode(t, err, app.CodeInvalid)

	_, priv, err2 := ed25519.GenerateKey(rand.Reader)
	check(t, err2)
	block, err2 := ssh.MarshalPrivateKeyWithPassphrase(priv, "c", []byte("p"))
	check(t, err2)
	enc := must(f.svc.ImportKey("enc", string(pem.EncodeToMemory(block))))(t)
	if !enc.Encrypted {
		t.Errorf("encrypted import = %+v", enc)
	}
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"enc", "imp"}) {
		t.Errorf("Keys = %v", got)
	}
}

func TestKeysSkipsStrayFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	must(f.svc.GenerateKey("real", ""))(t)
	write(t, f.path("keys", "notes.txt"), "not a key")
	write(t, f.path("keys", ".dot"), privateKey(t))
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"real"}) {
		t.Errorf("Keys = %v", got)
	}
}

type picker struct {
	mu       sync.Mutex
	path     string
	err      error
	cleanups int
	// bare hands out no cleanup, as a desktop dialog does: the file is the
	// user's own and may be used where it lies.
	bare bool
}

func (p *picker) pick() (string, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bare {
		return p.path, nil, p.err
	}
	return p.path, func() { p.mu.Lock(); p.cleanups++; p.mu.Unlock() }, p.err
}

func (p *picker) choose(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.path, p.err = path, nil
}

func (p *picker) fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

func (p *picker) wantCleanups(t *testing.T, n int) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cleanups != n {
		t.Errorf("cleanup ran %d times, want %d", p.cleanups, n)
	}
}

// pickingFixture is a service with a scripted picker: bare is the desktop
// dialog, otherwise the picker hands out a temporary copy, as Android does.
func pickingFixture(t *testing.T, bare bool, mods ...func(*app.Options)) (*fixture, *picker) {
	t.Helper()
	p := &picker{bare: bare}
	return newFixture(t, append([]func(*app.Options){func(o *app.Options) { o.PickFile = p.pick }}, mods...)...), p
}

// keyFile writes a new private key outside the data directory.
func keyFile(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	write(t, path, privateKey(t))
	return path
}

func (f *fixture) pickKey(p *picker, path string) app.KeyPick {
	f.t.Helper()
	p.choose(path)
	return must(f.svc.PickKeyFile())(f.t)
}

// link adds the key file at path as one used where it lies.
func (f *fixture) link(p *picker, path, name string) app.KeyInfo {
	f.t.Helper()
	if got := f.pickKey(p, path); got.Existing != nil || !got.Choice {
		f.t.Fatalf("PickKeyFile(%s) = %+v", path, got)
	}
	return must(f.svc.AddKeyFile(name, false))(f.t)
}

func (f *fixture) keyOf(path string) app.KeyInfo {
	f.t.Helper()
	for _, k := range must(f.svc.Keys())(f.t) {
		if k.Path == path {
			return k
		}
	}
	f.t.Fatalf("%s is not listed", path)
	return app.KeyInfo{}
}

func wantNoFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("%s exists (%v)", path, err)
	}
}

// fileState is what must not change on a file of the user.
func fileState(t *testing.T, path string) string {
	t.Helper()
	st, err := os.Stat(path)
	check(t, err)
	return fmt.Sprintf("%v %v %q", st.Mode(), st.ModTime().UnixNano(), read(t, path))
}

func wantPrefix(t *testing.T, err error, code app.Code, field string) {
	t.Helper()
	wantCode(t, err, code)
	if want := "[" + string(code) + "] " + field + ": "; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error = %q, want it to start with %q", err, want)
	}
}

func TestPickKeyFileRefusals(t *testing.T) {
	t.Parallel()
	t.Run("no picker", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.PickKeyFile()
		wantCode(t, err, app.CodeUnsupported)
		_, err = f.svc.AddKeyFile("a", false)
		wantCode(t, err, app.CodeNotFound)
		check(t, f.svc.CancelKeyFile())
	})
	f, p := pickingFixture(t, false)
	if !must(f.svc.Boot("en"))(t).CanPickFile {
		t.Error("canPickFile = false")
	}
	src := t.TempDir()
	write(t, filepath.Join(src, "junk"), "nope")
	write(t, filepath.Join(src, "huge"), strings.Repeat("a", app.MaxKeyFile+1))
	write(t, filepath.Join(src, "dir", "x"), "x")

	_, err := f.svc.PickKeyFile() // no path
	wantCode(t, err, app.CodeCanceled)
	p.wantCleanups(t, 0)
	cleanups := 0
	for name, want := range map[string]app.Code{
		"junk": app.CodeInvalid, "huge": app.CodeInvalid, "missing": app.CodeIO, "dir": app.CodeIO,
	} {
		p.choose(filepath.Join(src, name))
		_, err := f.svc.PickKeyFile()
		if app.CodeOf(err) != want {
			t.Errorf("%s: %v, want %s", name, err, want)
		} else if want == app.CodeInvalid && !strings.HasPrefix(err.Error(), "[E_INVALID] file: ") {
			t.Errorf("%s: %v, want a message about the file", name, err)
		}
		cleanups++
		p.wantCleanups(t, cleanups)
	}
	p.choose("")
	p.fail(os.ErrPermission)
	_, err = f.svc.PickKeyFile()
	wantCode(t, err, app.CodeIO)
	p.wantCleanups(t, cleanups)

	// a new pick drops the waiting one, also when it fails
	f.pickKey(p, keyFile(t, "good"))
	p.wantCleanups(t, cleanups+1) // before PickKeyFile returns
	p.choose(filepath.Join(src, "junk"))
	_, err = f.svc.PickKeyFile()
	wantCode(t, err, app.CodeInvalid)
	_, err = f.svc.AddKeyFile("a", false)
	wantCode(t, err, app.CodeNotFound)
	if got := files(t, f.dir); len(got) != 0 {
		t.Errorf("picking wrote %v", got)
	}
}

// A choice between use in place and a copy exists only when the file is the
// user's own: not on Android, and not a temporary copy.
func TestPickKeyFileChoice(t *testing.T) {
	t.Parallel()
	path := keyFile(t, "id_lab")
	for name, c := range map[string]struct {
		bare     bool
		platform string
		choice   bool
	}{
		"desktop dialog": {true, "linux", true},
		"temporary file": {false, "linux", false},
		"android":        {true, "android", false},
	} {
		t.Run(name, func(t *testing.T) {
			f, p := pickingFixture(t, c.bare, func(o *app.Options) { o.Platform = c.platform })
			got := f.pickKey(p, path)
			if want := (app.KeyPick{File: "id_lab", Name: "id_lab", Choice: c.choice}); got != want {
				t.Errorf("PickKeyFile = %+v, want %+v", got, want)
			}
			// "in place" from the page is not trusted where there is no choice
			k := must(f.svc.AddKeyFile("prod", false))(t)
			if k.Linked != c.choice || k.Managed == c.choice {
				t.Errorf("added = %+v", k)
			}
		})
	}
}

func TestPickKeyFileSuggestion(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	long := strings.Repeat("k", 80)
	for _, c := range []struct{ file, name string }{
		{"my key (1).pem", "my key (1).pem"},
		{"a\tb", "a_b"},
		{"   ", "key"},
		{long, long[:64]},
	} {
		if got := f.pickKey(p, keyFile(t, c.file)); got.File != c.file || got.Name != c.name {
			t.Errorf("%q: PickKeyFile = %+v, want the name %q", c.file, got, c.name)
		}
	}
	must(f.svc.GenerateKey("id_rsa", ""))(t)
	if got := f.pickKey(p, keyFile(t, "ID_RSA")); got.Name != "ID_RSA 2" {
		t.Errorf("a taken name: %q", got.Name)
	}
	must(f.svc.GenerateKey("other", ""))(t)
	must(f.svc.RenameKey(f.path("keys", "other"), "id_rsa 2"))(t)
	if got := f.pickKey(p, keyFile(t, "id_rsa")); got.Name != "id_rsa 3" {
		t.Errorf("two taken names: %q", got.Name)
	}
	f.link(p, keyFile(t, long), long[:64])
	if got := f.pickKey(p, keyFile(t, long)); got.Name != long[:62]+" 2" {
		t.Errorf("a taken long name is cut to fit: %q", got.Name)
	}
}

func TestAddKeyFileInPlace(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	path := keyFile(t, "id_prod")
	check(t, os.Chmod(path, 0o644)) // used as it is
	before := fileState(t, path)

	// the picker's spelling is cleaned
	got := f.pickKey(p, filepath.Dir(path)+"/./id_prod")
	if got.File != "id_prod" || got.Name != "id_prod" || !got.Choice || got.Existing != nil {
		t.Fatalf("PickKeyFile = %+v", got)
	}
	k := must(f.svc.AddKeyFile("  прод ", false))(t)
	if k.Name != "прод" || k.Path != path || k.Type != "ED25519" || !strings.HasPrefix(k.Fingerprint, "SHA256:") ||
		!strings.HasPrefix(k.PublicLine, "ssh-ed25519 ") || k.Encrypted || k.Managed || k.Default || !k.Linked || k.Missing {
		t.Errorf("key = %+v", k)
	}
	wantNoFile(t, f.path("keys"))
	if got := files(t, f.dir); !slices.Equal(got, []string{"keys.yaml"}) {
		t.Errorf("data directory = %v", got)
	}
	wantMode(t, f.path("keys.yaml"), 0o600)
	if after := fileState(t, path); after != before {
		t.Errorf("the user's file changed: %s", after)
	}
	_, err := f.svc.AddKeyFile("again", false) // consumed
	wantCode(t, err, app.CodeNotFound)

	again := newFixtureIn(t, f.dir)
	if got := must(again.svc.Keys())(t); len(got) != 1 || got[0] != k {
		t.Errorf("after a restart: %+v", got)
	}
}

func TestAddKeyFileSymlinkKeepsTheChosenPath(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	target := keyFile(t, "real")
	chosen := filepath.Join(t.TempDir(), "chosen")
	check(t, os.Symlink(target, chosen))
	if k := f.link(p, chosen, "s"); k.Path != chosen {
		t.Errorf("path = %q, want %q", k.Path, chosen)
	}
}

func TestAddKeyFileAsCopy(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	path := keyFile(t, "my key")
	text := string(read(t, path))
	before := fileState(t, path)
	f.pickKey(p, path)
	k := must(f.svc.AddKeyFile("прод", true))(t)
	if k.Name != "прод" || k.Path != f.path("keys", "my_key") || !k.Managed || k.Linked || k.Missing {
		t.Errorf("key = %+v", k)
	}
	wantMode(t, f.path("keys", "my_key"), 0o600)
	if string(read(t, k.Path)) != text || fileState(t, path) != before {
		t.Error("the copy differs or the original changed")
	}
	// other content under the same file name, and the label stays with its key
	f.pickKey(p, keyFile(t, "my key"))
	second := must(f.svc.AddKeyFile("stage", true))(t)
	if second.Path != f.path("keys", "my_key_2") || second.Name != "stage" {
		t.Errorf("second = %+v", second)
	}
	check(t, os.Remove(path))
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"прод", "stage"}) {
		t.Errorf("Keys = %v", got)
	}
	// bytes that the store has already are that key, with its old name
	write(t, path, strings.TrimRight(text, "\n"))
	if got := f.pickKey(p, path); got.Existing != nil || !got.Choice {
		t.Fatalf("PickKeyFile = %+v", got)
	}
	same := must(f.svc.AddKeyFile("other name", true))(t)
	if same.Path != k.Path || same.Name != "прод" {
		t.Errorf("the same bytes again = %+v", same)
	}
	if got := files(t, f.path("keys")); !slices.Equal(got, []string{"my_key", "my_key_2"}) {
		t.Errorf("store = %v", got)
	}
	_, err := f.svc.AddKeyFile("x", true)
	wantCode(t, err, app.CodeNotFound)
}

// Android removes its temporary file before the name is typed.
func TestAddKeyFileAfterTheTemporaryFileIsGone(t *testing.T) {
	t.Parallel()
	path := keyFile(t, "cache_key")
	text := string(read(t, path))
	f := newFixture(t, func(o *app.Options) {
		o.Platform = "android"
		o.PickFile = func() (string, func(), error) { return path, func() { os.Remove(path) }, nil }
	})
	must(f.svc.PickKeyFile())(t)
	wantNoFile(t, path)
	k := must(f.svc.AddKeyFile("phone", false))(t)
	if !k.Managed || k.Name != "phone" || string(read(t, k.Path)) != text {
		t.Errorf("key = %+v", k)
	}
}

func TestAddKeyFileWaitingPick(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	must(f.svc.GenerateKey("work", ""))(t)

	for _, intoStore := range []bool{false, true} {
		f.pickKey(p, keyFile(t, "dropped"))
		check(t, f.svc.CancelKeyFile())
		check(t, f.svc.CancelKeyFile())
		_, err := f.svc.AddKeyFile("a", intoStore)
		wantCode(t, err, app.CodeNotFound)
	}
	wantNoFile(t, f.path("keys.yaml"))

	// a refused name leaves the pick waiting
	f.pickKey(p, keyFile(t, "first"))
	_, err := f.svc.AddKeyFile(" ", false)
	wantPrefix(t, err, app.CodeInvalid, "name")
	_, err = f.svc.AddKeyFile("WORK", false) // the shown name of another key
	wantCode(t, err, app.CodeExists)
	_, err = f.svc.AddKeyFile("Work", true)
	wantCode(t, err, app.CodeExists)
	wantNoFile(t, f.path("keys.yaml"))
	if got := files(t, f.path("keys")); !slices.Equal(got, []string{"work", "work.pub"}) {
		t.Errorf("store = %v", got)
	}
	if k := must(f.svc.AddKeyFile("free", false))(t); k.Name != "free" {
		t.Errorf("key = %+v", k)
	}

	// the newest pick is the one that waits
	older, newer := keyFile(t, "older"), keyFile(t, "newer")
	f.pickKey(p, older)
	f.pickKey(p, newer)
	if k := must(f.svc.AddKeyFile("n", false))(t); k.Path != newer {
		t.Errorf("added %s, want %s", k.Path, newer)
	}

	f.pickKey(p, keyFile(t, "late"))
	check(t, f.svc.ServiceShutdown())
	_, err = f.svc.AddKeyFile("late", false)
	wantCode(t, err, app.CodeNotFound)
}

// Used in place, the file is read again when it is added.
func TestAddKeyFileThatChangedSinceThePick(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	path := keyFile(t, "id")
	text := string(read(t, path))
	f.pickKey(p, path)
	check(t, os.Remove(path))
	_, err := f.svc.AddKeyFile("a", false)
	wantCode(t, err, app.CodeIO)
	write(t, path, "no key any more")
	_, err = f.svc.AddKeyFile("a", false)
	wantPrefix(t, err, app.CodeInvalid, "file")
	wantNoFile(t, f.path("keys.yaml"))
	write(t, path, text)
	must(f.svc.AddKeyFile("a", false))(t)
}

// The same file, by whatever path, is not listed twice.
func TestPickKeyFileThatIsListed(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	stored := must(f.svc.GenerateKey("work", ""))(t)
	path := keyFile(t, "id")
	linked := f.link(p, path, "prod")
	dir := t.TempDir()
	check(t, os.Symlink(path, filepath.Join(dir, "sym")))
	check(t, os.Link(path, filepath.Join(filepath.Dir(path), "hard")))
	check(t, os.Symlink(stored.Path, filepath.Join(dir, "to-store")))

	for chosen, want := range map[string]app.KeyInfo{
		path:                      linked,
		filepath.Join(dir, "sym"): linked,
		filepath.Join(filepath.Dir(path), "hard"): linked,
		stored.Path:                    stored,
		filepath.Join(dir, "to-store"): stored,
	} {
		f.pickKey(p, keyFile(t, "waiting"))
		got := f.pickKey(p, chosen)
		if got.Existing == nil || *got.Existing != want || got.File != "" || got.Name != "" {
			t.Errorf("%s: PickKeyFile = %+v %+v", chosen, got, got.Existing)
		}
		_, err := f.svc.AddKeyFile("a", false)
		wantCode(t, err, app.CodeNotFound)
	}
	if got := names(must(f.svc.Keys())(t)); !slices.Equal(got, []string{"work", "prod"}) {
		t.Errorf("Keys = %v", got)
	}
}

// Where only a copy is possible, the same bytes are the stored key.
func TestPickKeyFileBytesAlreadyStored(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, false)
	path := keyFile(t, "id_lab")
	f.pickKey(p, path)
	k := must(f.svc.AddKeyFile("prod", false))(t)
	write(t, filepath.Join(filepath.Dir(path), "again"), strings.TrimRight(string(read(t, path)), "\n"))
	got := f.pickKey(p, filepath.Join(filepath.Dir(path), "again"))
	if got.Existing == nil || *got.Existing != k {
		t.Errorf("PickKeyFile = %+v %+v", got, got.Existing)
	}
	p.wantCleanups(t, 2)
	_, err := f.svc.AddKeyFile("a", false)
	wantCode(t, err, app.CodeNotFound)
}

// A file that the identities name is only listed; adding it makes it a key of
// the list, which keeps its default mark.
func TestAddKeyFileThatIsAnIdentity(t *testing.T) {
	t.Parallel()
	path := keyFile(t, "id_identity")
	p := &picker{bare: true}
	f := newFixtureIn(t, dirWith(t, map[string]string{"settings.yaml": "identities: [\"" + path + "\"]\n"}),
		func(o *app.Options) { o.PickFile = p.pick })
	k := f.link(p, path, "mine")
	if !k.Linked || !k.Default || k.Name != "mine" {
		t.Errorf("key = %+v", k)
	}
	if got := must(f.svc.Keys())(t); len(got) != 1 || got[0] != k {
		t.Errorf("Keys = %+v", got)
	}
}

func TestLinkedKeyDefaultAndDelete(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	path := keyFile(t, "id")
	write(t, path+".pub", "kept")
	check(t, os.Chmod(path, 0o640))
	before := fileState(t, path)
	k := f.link(p, path, "prod")

	keys := must(f.svc.SetKeyDefault(k.Path, true))(t)
	if len(keys) != 1 || !keys[0].Default {
		t.Fatalf("Keys = %+v", keys)
	}
	if got := must(f.svc.Boot("en"))(t).Settings.Identities; !slices.Contains(got, path) {
		t.Errorf("identities = %v", got)
	}
	if keys := must(f.svc.SetKeyDefault(k.Path, false))(t); keys[0].Default {
		t.Errorf("Keys = %+v", keys)
	}
	must(f.svc.SetKeyDefault(k.Path, true))(t)

	if left := must(f.svc.DeleteKey(path))(t); len(left) != 0 {
		t.Errorf("after delete: %+v", left)
	}
	if got := must(f.svc.Boot("en"))(t).Settings.Identities; slices.Contains(got, path) {
		t.Errorf("the default mark survived: %v", got)
	}
	if after := fileState(t, path); after != before {
		t.Errorf("the user's file changed: %s", after)
	}
	if string(read(t, path+".pub")) != "kept" {
		t.Error("the public file changed")
	}
	if strings.Contains(string(read(t, f.path("keys.yaml"))), path) {
		t.Error("the entry stayed")
	}
	_, err := f.svc.DeleteKey(path)
	wantCode(t, err, app.CodeNotFound)
}

// A file that went away stays listed, marked, and can be taken off the list.
func TestMissingKeyFile(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(*testing.T, string){
		"removed":   func(t *testing.T, path string) {},
		"junk":      func(t *testing.T, path string) { write(t, path, "junk") },
		"too large": func(t *testing.T, path string) { write(t, path, strings.Repeat("a", app.MaxKeyFile+1)) },
		"directory": func(t *testing.T, path string) { check(t, os.Mkdir(path, 0o700)) },
	} {
		t.Run(name, func(t *testing.T) {
			f, p := pickingFixture(t, true)
			path := keyFile(t, "id")
			f.link(p, path, "prod")
			id := f.add("a", newServer(t, nil))
			check(t, os.Remove(path))
			damage(t, path)

			k := f.keyOf(path)
			if !k.Missing || !k.Linked || k.Managed || k.Name != "prod" || k.Type != "" || k.Fingerprint != "" || k.PublicLine != "" {
				t.Errorf("key = %+v", k)
			}
			_, err := f.svc.InstallKey(1, path)
			wantCode(t, err, app.CodeIO)
			if tr := must(f.svc.UseKey(id, path))(t); tr.Root.Sessions[0].Defaults.Identity != path {
				t.Errorf("identity = %+v", tr.Root.Sessions[0].Defaults)
			}
			if left := must(f.svc.DeleteKey(path))(t); len(left) != 0 {
				t.Errorf("after delete: %+v", left)
			}
		})
	}
}

// encryptedPEM is a legacy "EC PRIVATE KEY" block with a passphrase: its public
// half is in no part of the file.
func encryptedPEM(t *testing.T) (private, public string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	check(t, err)
	der, err := x509.MarshalECPrivateKey(key)
	check(t, err)
	block, err := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", der, []byte("phrase"), x509.PEMCipherAES256)
	check(t, err)
	pub, err := ssh.NewPublicKey(&key.PublicKey)
	check(t, err)
	return string(pem.EncodeToMemory(block)), string(ssh.MarshalAuthorizedKey(pub))
}

// Such a key can log in only with "<file>.pub", which a copy would not have.
func TestEncryptedKeyWithoutPublicHalf(t *testing.T) {
	t.Parallel()
	private, public := encryptedPEM(t)
	dir := t.TempDir()
	alone, paired := filepath.Join(dir, "alone"), filepath.Join(dir, "paired")
	write(t, alone, private)
	write(t, paired, private)
	write(t, paired+".pub", public)

	for name, bare := range map[string]bool{"desktop": true, "copy only": false} {
		t.Run(name, func(t *testing.T) {
			f, p := pickingFixture(t, bare)
			p.choose(alone)
			_, err := f.svc.PickKeyFile()
			wantPrefix(t, err, app.CodeInvalid, "file")
			p.choose(paired)
			got, err := f.svc.PickKeyFile()
			if !bare {
				wantPrefix(t, err, app.CodeInvalid, "file")
				return
			}
			check(t, err)
			if got.Choice {
				t.Errorf("PickKeyFile = %+v: a copy would be of no use", got)
			}
			k := must(f.svc.AddKeyFile("old", true))(t)
			if !k.Linked || !k.Encrypted || k.Type != "ECDSA" || k.Path != paired {
				t.Errorf("key = %+v", k)
			}
			wantNoFile(t, f.path("keys"))
		})
	}
}

// A key used where it lies logs in.
func TestLoginWithALinkedKey(t *testing.T) {
	t.Parallel()
	f, p := pickingFixture(t, true)
	k := f.link(p, keyFile(t, "id"), "prod")
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.PublicLine))
	check(t, err)
	srv := sshtest.Start(t, &sshtest.Server{AuthorizedKeys: []ssh.PublicKey{pub}})
	id := f.add("a", srv)
	must(f.svc.UseKey(id, k.Path))(t)
	info := f.connect(id)
	res := f.attach(info.ID, 0)
	f.drive(info.ID, res.Att, "connected", func(app.Prompt) string { return "yes" })
	if got := srv.LoginList(); len(got) != 1 || got[0] != "demo/publickey" {
		t.Errorf("logins = %v", got)
	}
}

func TestDefaultKeysAndDelete(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	write(t, outside, privateKey(t))
	write(t, dir+"/settings.yaml", "identities: [\""+outside+"\", \""+outside+".missing\"]\n")
	f := newFixtureIn(t, dir)

	a := must(f.svc.GenerateKey("a", ""))(t)
	keys := must(f.svc.Keys())(t)
	if len(keys) != 2 || keys[1].Path != outside || keys[1].Managed || !keys[1].Default {
		t.Fatalf("Keys = %+v", keys)
	}
	keys = must(f.svc.SetKeyDefault(a.Path, true))(t)
	if !keys[0].Default {
		t.Errorf("a is not default: %+v", keys[0])
	}
	b := must(f.svc.Boot("en"))(t)
	if !slices.Equal(b.Settings.Identities, []string{outside, outside + ".missing", a.Path}) {
		t.Errorf("identities = %v", b.Settings.Identities)
	}
	wantMode(t, f.path("settings.yaml"), 0o600)
	_, err := f.svc.SetKeyDefault(outside, false) // only named by the identities
	wantCode(t, err, app.CodeNotFound)
	_, err = f.svc.SetKeyDefault("/etc/passwd", true)
	wantCode(t, err, app.CodeNotFound)

	// identity-only, the app's own files, and a bare store name are no keys to delete
	for _, path := range []string{outside, "a", "../x", "/etc/passwd", f.path("settings.yaml"), a.Path + ".pub"} {
		_, err = f.svc.DeleteKey(path)
		wantCode(t, err, app.CodeNotFound)
	}
	for _, path := range []string{outside, a.Path, a.Path + ".pub", f.path("settings.yaml")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("a refused delete removed %s", path)
		}
	}

	left := must(f.svc.DeleteKey(a.Path))(t)
	if len(left) != 1 || left[0].Path != outside {
		t.Errorf("after delete: %+v", left)
	}
	if got := files(t, f.path("keys")); len(got) != 0 {
		t.Errorf("files left: %v", got)
	}
	if slices.Contains(must(f.svc.Boot("en"))(t).Settings.Identities, a.Path) {
		t.Error("the default mark survived the delete")
	}
	_, err = f.svc.DeleteKey(a.Path)
	wantCode(t, err, app.CodeNotFound)
}

func TestDefaultKeyLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := app.DefaultSettings("linux")
	s.Identities = strings.Split(strings.Repeat("k,", 31)+"k", ",")
	must(f.svc.SaveSettings(s, "en"))(t)
	k := must(f.svc.GenerateKey("a", ""))(t)
	_, err := f.svc.SetKeyDefault(k.Path, true)
	wantCode(t, err, app.CodeInvalid)
}

// installShell answers the core's install command like a server would.
func installShell(got chan<- string) sshtest.ShellFunc {
	var mu sync.Mutex
	have := map[string]bool{}
	return func(ch ssh.Channel, pty sshtest.Pty, command string, resize <-chan sshtest.Pty) uint32 {
		if !strings.HasPrefix(command, "sh -c '") {
			return sshtest.EchoShell(ch, pty, command, resize)
		}
		line, _ := io.ReadAll(ch)
		mu.Lock()
		defer mu.Unlock()
		if have[string(line)] {
			io.WriteString(ch, "EXISTS\n")
		} else {
			have[string(line)] = true
			io.WriteString(ch, "ADDED\n")
		}
		got <- string(line)
		return 0
	}
}

func TestInstallKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	got := make(chan string, 4)
	info, _ := f.open(f.add("a", newServer(t, installShell(got))))
	k := must(f.svc.GenerateKey("work", ""))(t)
	_, err := f.svc.InstallKey(info.ID, "/etc/passwd")
	wantCode(t, err, app.CodeNotFound)
	_, err = f.svc.InstallKey(info.ID, f.path("keys", "work.pub"))
	wantCode(t, err, app.CodeNotFound)

	r := must(f.svc.InstallKey(info.ID, k.Path))(t)
	if !r.Added || r.Key.Path != k.Path {
		t.Errorf("first install = %+v", r)
	}
	if line := <-got; strings.TrimSpace(line) != k.PublicLine {
		t.Errorf("server received %q", line)
	}
	if r := must(f.svc.InstallKey(info.ID, k.Path))(t); r.Added {
		t.Error("second install reports added")
	}
	must(f.svc.Disconnect(info.ID))(t)
	_, err = f.svc.InstallKey(info.ID, k.Path)
	wantCode(t, err, app.CodeNotConnected)
}

func TestInstallKeyBadAnswerIsIO(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	info, _ := f.open(f.add("a", newServer(t, func(ch ssh.Channel, pty sshtest.Pty, cmd string, r <-chan sshtest.Pty) uint32 {
		if cmd == "" {
			return sshtest.EchoShell(ch, pty, cmd, r)
		}
		io.ReadAll(ch)
		return 1
	})))
	k := must(f.svc.GenerateKey("work", ""))(t)
	_, err := f.svc.InstallKey(info.ID, k.Path)
	wantCode(t, err, app.CodeIO)
}

func TestLoginWithAnEncryptedKeyFromTheStore(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	const phrase = "open-sesame-987"
	k := must(f.svc.GenerateKey("enc", phrase))(t)
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.PublicLine))
	check(t, err)
	srv := sshtest.Start(t, &sshtest.Server{AuthorizedKeys: []ssh.PublicKey{pub}})
	id := f.add("a", srv)

	_, err = f.svc.UseKey("nope", k.Path)
	wantCode(t, err, app.CodeNotFound)
	_, err = f.svc.UseKey(id, "/etc/passwd")
	wantCode(t, err, app.CodeNotFound)
	tr := must(f.svc.UseKey(id, k.Path))(t)
	if got := tr.Root.Sessions[0].Defaults.Identity; got != k.Path {
		t.Errorf("identity = %q", got)
	}

	info := f.connect(id)
	res := f.attach(info.ID, 0)
	_, prompts := f.drive(info.ID, res.Att, "connected", func(p app.Prompt) string {
		if p.Kind == "hostkey" {
			return "yes"
		}
		return phrase
	})
	if len(prompts) != 2 || prompts[1].Kind != "secret" || !strings.Contains(prompts[1].Text, "assphrase") {
		t.Errorf("prompts = %+v", prompts)
	}
	if got := srv.LoginList(); len(got) != 1 || got[0] != "demo/publickey" {
		t.Errorf("logins = %v", got)
	}
}

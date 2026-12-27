package app_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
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
}

func (p *picker) pick() (string, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.path, func() { p.mu.Lock(); p.cleanups++; p.mu.Unlock() }, p.err
}

func TestImportKeyFile(t *testing.T) {
	t.Parallel()
	t.Run("no picker", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.ImportKeyFile()
		wantCode(t, err, app.CodeUnsupported)
	})
	p := &picker{}
	f := newFixture(t, func(o *app.Options) { o.PickFile = p.pick })
	if !must(f.svc.Boot("en"))(t).CanPickFile {
		t.Error("canPickFile = false")
	}
	src := t.TempDir()
	pickFile := func(name, content string) {
		path := filepath.Join(src, name)
		write(t, path, content)
		p.mu.Lock()
		p.path, p.err = path, nil
		p.mu.Unlock()
	}
	wantCleanups := func(n int) {
		t.Helper()
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.cleanups != n {
			t.Errorf("cleanup ran %d times, want %d", p.cleanups, n)
		}
	}

	first := privateKey(t)
	pickFile(".my key (1).pub", first)
	if k := must(f.svc.ImportKeyFile())(t); k.Name != "_my_key__1_" {
		t.Errorf("sanitized name = %q", k.Name)
	}
	wantCleanups(1)
	// the same bytes again, also without the final newline and under another
	// file name, are the stored key
	for _, again := range [][2]string{{".my key (1).pub", first}, {"other", strings.TrimRight(first, "\n")}} {
		pickFile(again[0], again[1])
		if k := must(f.svc.ImportKeyFile())(t); k.Name != "_my_key__1_" || k.Path != f.path("keys", "_my_key__1_") {
			t.Errorf("the same key again = %+v", k)
		}
	}
	if got := files(t, f.path("keys")); !slices.Equal(got, []string{"_my_key__1_"}) {
		t.Errorf("store = %v", got)
	}
	pickFile(".my key (1).pub", privateKey(t)) // other content, same name
	if k := must(f.svc.ImportKeyFile())(t); k.Name != "_my_key__1__2" {
		t.Errorf("second name = %q", k.Name)
	}
	pickFile("-"+strings.Repeat("k", 80), privateKey(t))
	if k := must(f.svc.ImportKeyFile())(t); k.Name != "_"+strings.Repeat("k", 63) {
		t.Errorf("long name = %q", k.Name)
	}
	wantCleanups(5)
	pickFile("junk", "nope")
	_, err := f.svc.ImportKeyFile()
	wantCode(t, err, app.CodeInvalid)
	wantCleanups(6)
	pickFile("huge", strings.Repeat("a", app.MaxKeyFile+1))
	_, err = f.svc.ImportKeyFile()
	wantCode(t, err, app.CodeInvalid)
	wantCleanups(7)
	p.mu.Lock()
	p.path = filepath.Join(src, "missing")
	p.mu.Unlock()
	_, err = f.svc.ImportKeyFile()
	wantCode(t, err, app.CodeIO)
	wantCleanups(8)

	p.mu.Lock()
	p.path = ""
	p.mu.Unlock()
	_, err = f.svc.ImportKeyFile()
	wantCode(t, err, app.CodeCanceled)
	p.mu.Lock()
	p.err = os.ErrPermission
	p.mu.Unlock()
	_, err = f.svc.ImportKeyFile()
	wantCode(t, err, app.CodeIO)
	wantCleanups(8)

	nilCleanup := newFixture(t, func(o *app.Options) {
		o.PickFile = func() (string, func(), error) { return filepath.Join(src, "huge"), nil, nil }
	})
	_, err = nilCleanup.svc.ImportKeyFile()
	wantCode(t, err, app.CodeInvalid)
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
	_, err := f.svc.SetKeyDefault(outside, false) // not managed
	wantCode(t, err, app.CodeNotFound)
	_, err = f.svc.SetKeyDefault("/etc/passwd", true)
	wantCode(t, err, app.CodeNotFound)

	left := must(f.svc.DeleteKey("a"))(t)
	if len(left) != 1 || left[0].Path != outside {
		t.Errorf("after delete: %+v", left)
	}
	if got := files(t, f.path("keys")); len(got) != 0 {
		t.Errorf("files left: %v", got)
	}
	if slices.Contains(must(f.svc.Boot("en"))(t).Settings.Identities, a.Path) {
		t.Error("the default mark survived the delete")
	}
	_, err = f.svc.DeleteKey("a")
	wantCode(t, err, app.CodeNotFound)
	for _, name := range []string{"../settings.yaml", ".."} {
		_, err = f.svc.DeleteKey(name)
		if c := app.CodeOf(err); c != app.CodeInvalid && c != app.CodeNotFound {
			t.Errorf("DeleteKey(%q) = %v", name, err)
		}
	}
	if _, err := os.Stat(f.path("settings.yaml")); err != nil {
		t.Error("settings.yaml is gone")
	}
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

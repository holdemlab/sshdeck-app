package app_test

// Backup export and import. The key derivation is cheap (Options.KDF), except
// in the one test of the shipped parameters.

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/config"
	"github.com/holdemlab/sshdeck-core/sshtest"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

const (
	passphrase = "correct horse battery"
	headerLen  = 59
)

func cheapKDF(o *app.Options) { o.KDF = app.KDFParams{Time: 1, MemoryKiB: 64, Threads: 1} }

// device is a service with a recording save dialog and a scripted picker.
type device struct {
	*fixture
	p     *picker
	name  string
	saved []byte
}

func newDevice(t *testing.T, dir string, mods ...func(*app.Options)) *device {
	t.Helper()
	d := &device{p: &picker{}}
	all := append([]func(*app.Options){cheapKDF, func(o *app.Options) {
		o.PickFile = d.p.pick
		o.SaveFile = func(name string, data []byte) (bool, error) {
			d.name, d.saved = name, slices.Clone(data)
			return true, nil
		}
	}}, mods...)
	d.fixture = newFixtureIn(t, dir, all...)
	return d
}

func freshDir(t *testing.T) string { return filepath.Join(t.TempDir(), "data") }

// dirWith is a data directory with these files.
func dirWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := freshDir(t)
	check(t, os.MkdirAll(dir, 0o700))
	for name, text := range files {
		write(t, filepath.Join(dir, name), text)
	}
	return dir
}

func (d *device) export(keys bool) []byte {
	d.t.Helper()
	res := must(d.svc.ExportBackup(passphrase, keys))(d.t)
	if !res.Saved || res.Name != d.name {
		d.t.Fatalf("ExportBackup = %+v, saved as %q", res, d.name)
	}
	return d.saved
}

// pickBytes makes the picker hand out a file with these bytes.
func (d *device) pickBytes(data []byte) {
	d.t.Helper()
	path := filepath.Join(d.t.TempDir(), "picked.sshdeck")
	check(d.t, os.WriteFile(path, data, 0o600))
	d.p.mu.Lock()
	defer d.p.mu.Unlock()
	d.p.path, d.p.err = path, nil
}

func (d *device) open(data []byte) error {
	d.t.Helper()
	d.pickBytes(data)
	_, err := d.svc.OpenBackup()
	return err
}

func (d *device) unlock(data []byte) app.BackupPreview {
	d.t.Helper()
	check(d.t, d.open(data))
	return must(d.svc.UnlockBackup(passphrase))(d.t)
}

func (d *device) restore(data []byte, mode string) app.ImportResult {
	d.t.Helper()
	d.unlock(data)
	return must(d.svc.ImportBackup(mode, false))(d.t)
}

// snapshot is every file of the data directory with its bytes.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range files(t, dir) {
		out[name] = string(read(t, filepath.Join(dir, name)))
	}
	return out
}

// seal builds a backup file independently, from the documented format.
func seal(t *testing.T, pass string, plain []byte) []byte {
	t.Helper()
	h := make([]byte, headerLen)
	copy(h, "SSHDKBAK")
	h[8], h[9], h[18] = 1, 1, 1
	binary.BigEndian.PutUint32(h[10:], 1)
	binary.BigEndian.PutUint32(h[14:], 64)
	_, err := rand.Read(h[19:])
	check(t, err)
	aead, err := chacha20poly1305.NewX(argon2.IDKey([]byte(pass), h[19:35], 1, 64, 1, 32))
	check(t, err)
	return aead.Seal(slices.Clone(h), h[35:], plain, h)
}

type payload struct {
	Format     int            `json:"format"`
	App        string         `json:"app"`
	Created    string         `json:"created"`
	Platform   string         `json:"platform"`
	Settings   map[string]any `json:"settings"`
	Sessions   string         `json:"sessions"`
	KnownHosts string         `json:"knownHosts"`
	Keys       []payloadKey   `json:"keys"`
	KeyBook    []payloadEntry `json:"keyBook,omitempty"` // absent in backups of v0.4.0
}

type payloadEntry struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Linked bool   `json:"linked"`
}

type payloadKey struct {
	Name    string `json:"name"`
	Private string `json:"private"`
	Public  string `json:"public"`
}

// unseal reads a backup file independently of the service.
func unseal(t *testing.T, data []byte) payload {
	t.Helper()
	if len(data) < headerLen+16 || string(data[:8]) != "SSHDKBAK" || data[8] != 1 || data[9] != 1 {
		t.Fatalf("not a version 1 backup header: % x", data[:min(len(data), 19)])
	}
	key := argon2.IDKey([]byte(passphrase), data[19:35], binary.BigEndian.Uint32(data[10:]),
		binary.BigEndian.Uint32(data[14:]), data[18], 32)
	aead, err := chacha20poly1305.NewX(key)
	check(t, err)
	plain, err := aead.Open(nil, data[35:59], data[59:], data[:59])
	check(t, err)
	var p payload
	check(t, json.Unmarshal(plain, &p))
	return p
}

// plainPayload is a valid payload for tests that change one thing.
func plainPayload(t *testing.T) payload {
	t.Helper()
	var settings map[string]any
	raw, err := json.Marshal(app.DefaultSettings("linux"))
	check(t, err)
	check(t, json.Unmarshal(raw, &settings))
	return payload{Format: 1, App: app.Version, Created: "2026-01-02T03:04:05Z", Platform: "linux", Settings: settings,
		Sessions: "sessions:\n  - name: imported\n    host: imported.example\n", Keys: []payloadKey{}}
}

func sealed(t *testing.T, p payload) []byte {
	t.Helper()
	raw, err := json.Marshal(p)
	check(t, err)
	return seal(t, passphrase, raw)
}

func hostLine(t *testing.T, host string, pub any) string {
	t.Helper()
	k, err := ssh.NewPublicKey(pub)
	check(t, err)
	return host + " " + string(ssh.MarshalAuthorizedKey(k))
}

func edKey(t *testing.T) ed25519.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	check(t, err)
	return pub
}

// --- round trip --------------------------------------------------------------

func TestBackupRoundTrip(t *testing.T) {
	t.Parallel()
	src := newDevice(t, freshDir(t))
	k := must(src.svc.GenerateKey("work", ""))(t)
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.PublicLine))
	check(t, err)
	srv := sshtest.Start(t, &sshtest.Server{AuthorizedKeys: []ssh.PublicKey{pub}})

	outside := filepath.Join(t.TempDir(), "outside_key")
	external := privateKey(t)
	write(t, outside, external)
	settings := app.DefaultSettings("linux")
	settings.Theme, settings.FontSize, settings.Identities = "latte", 20, []string{}
	must(src.svc.SaveSettings(settings, "en"))(t)
	src.add("a", srv, func(e *app.SessionEdit) { e.Folder, e.Identity = "lab", k.Path })
	must(src.svc.SaveSession(app.SessionEdit{Folder: "lab", Name: "ext", Host: "ext.hidden.example", Identity: outside}))(t)
	// accept the host key, so that the backup carries it
	info := src.connect("lab/a")
	res := src.attach(info.ID, 0)
	src.drive(info.ID, res.Att, "connected", stdAnswer)
	check(t, src.svc.CloseSession(info.ID))

	before := snapshot(t, src.dir)
	out := must(src.svc.ExportBackup(passphrase, true))(t)
	if !out.Saved || out.Fetch != "" || out.Keys != 2 || out.ExternalKeys != 0 || out.Name != src.name ||
		!regexp.MustCompile(`^sshdeck-backup-\d{8}-\d{6}\.sshdeck$`).MatchString(out.Name) {
		t.Errorf("ExportBackup = %+v", out)
	}
	data := src.saved
	if !maps.Equal(before, snapshot(t, src.dir)) {
		t.Error("an export changed the data directory")
	}
	noSecretOnDisk(t, src.dir, passphrase)
	for _, secret := range []string{passphrase, "BEGIN OPENSSH PRIVATE KEY", "ext.hidden.example", "127.0.0.1"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("the backup file holds %q in clear", secret)
		}
	}
	if got := [2]uint32{binary.BigEndian.Uint32(data[10:]), binary.BigEndian.Uint32(data[14:])}; got != [2]uint32{1, 64} || data[18] != 1 {
		t.Errorf("header parameters %v %d, want Options.KDF", got, data[18])
	}
	inside := unseal(t, data)
	if inside.Format != 1 || inside.App != app.Version || inside.Platform != "linux" || len(inside.Keys) != 2 ||
		inside.Keys[0].Name != "work" || inside.Keys[0].Private != string(read(t, k.Path)) || inside.Keys[0].Public == "" ||
		inside.Keys[1] != (payloadKey{Name: "outside_key", Private: external}) {
		t.Errorf("payload = %+v", inside)
	}
	if _, err := time.Parse(time.RFC3339, inside.Created); err != nil || !strings.HasSuffix(inside.Created, "Z") {
		t.Errorf("created = %q", inside.Created)
	}
	if !strings.Contains(inside.Sessions, "@keys/work") || strings.Contains(inside.Sessions, src.dir) {
		t.Errorf("stored keys must be written as @keys/<name>:\n%s", inside.Sessions)
	}
	// the key file outside the app travels too, under a name of the store
	if !strings.Contains(inside.Sessions, "@keys/outside_key") || strings.Contains(inside.Sessions, outside) {
		t.Errorf("the outside key must be written as @keys/<name>:\n%s", inside.Sessions)
	}

	dst := newDevice(t, freshDir(t))
	dst.pickBytes(data)
	file := must(dst.svc.OpenBackup())(t)
	if file.Size != len(data) {
		t.Errorf("OpenBackup = %+v", file)
	}
	p := must(dst.svc.UnlockBackup(passphrase))(t)
	if p.Platform != "linux" || p.App != app.Version || p.Created != inside.Created || p.Folders != 1 || p.Sessions != 2 ||
		p.KnownHosts != 1 || !slices.Equal(p.Keys, []string{"work", "outside_key"}) || len(p.MissingKeys) != 0 || p.ExternalKeys != 0 {
		t.Errorf("preview = %+v", p)
	}
	if got := files(t, dst.dir); len(got) != 0 {
		t.Errorf("unlocking wrote %v", got)
	}
	r := must(dst.svc.ImportBackup("merge", false))(t)
	if r.Sessions != 2 || r.Renamed != 0 || r.KnownHosts != 1 || r.HostConflicts != 0 || r.Keys != 2 || len(r.MissingKeys) != 0 || r.KeysFolder != "" {
		t.Errorf("ImportBackup = %+v", r)
	}
	_, err = dst.svc.ImportBackup("merge", false)
	wantCode(t, err, app.CodeNotFound) // the pending backup is dropped
	_, err = dst.svc.UnlockBackup(passphrase)
	wantCode(t, err, app.CodeNotFound)

	moved := dst.path("keys", "work")
	if got, ok := dst.config().Find("lab/a"); !ok || got.Identity != moved {
		t.Errorf("identity = %+v, want %s", got, moved)
	}
	if string(read(t, moved)) != string(read(t, k.Path)) || string(read(t, moved+".pub")) != string(read(t, k.Path+".pub")) {
		t.Error("the key files differ")
	}
	wantMode(t, moved, 0o600)
	if got, ok := dst.config().Find("lab/ext"); !ok || got.Identity != dst.path("keys", "outside_key") ||
		string(read(t, got.Identity)) != external {
		t.Errorf("the outside key = %+v", got)
	}
	noSecretOnDisk(t, dst.dir, passphrase)

	// no question at all: the host is known and the stored key is used
	info = dst.connect("lab/a")
	res = dst.attach(info.ID, 0)
	dst.drive(info.ID, res.Att, "connected", nil)
	if got := srv.LoginList(); len(got) != 2 || got[1] != "demo/publickey" {
		t.Errorf("logins = %v", got)
	}
}

// Not cheap: the parameters a shipped build writes.
func TestBackupDefaultKDF(t *testing.T) {
	t.Parallel()
	d := newDevice(t, freshDir(t), func(o *app.Options) { o.KDF = app.KDFParams{} })
	data := d.export(false)
	if binary.BigEndian.Uint32(data[10:]) != 3 || binary.BigEndian.Uint32(data[14:]) != 65536 || data[18] != 4 {
		t.Errorf("header = % x", data[:19])
	}
	other := d.export(false)
	if string(data[19:59]) == string(other[19:59]) {
		t.Error("salt and nonce are not random")
	}
}

func TestBackupWithoutKeys(t *testing.T) {
	t.Parallel()
	src := newDevice(t, freshDir(t))
	k := must(src.svc.GenerateKey("work", ""))(t)
	settings := app.DefaultSettings("linux")
	settings.Identities = []string{k.Path}
	must(src.svc.SaveSettings(settings, "en"))(t)
	must(src.svc.SaveSession(app.SessionEdit{Name: "a", Host: "h", Identity: k.Path}))(t)
	res := must(src.svc.ExportBackup(passphrase, false))(t)
	inside := unseal(t, src.saved)
	raw, err := json.Marshal(inside)
	check(t, err)
	if res.Keys != 0 || inside.Keys == nil || len(inside.Keys) != 0 || strings.Contains(string(raw), "PRIVATE KEY") ||
		strings.Contains(string(raw), src.dir) || !strings.Contains(inside.Sessions, "@keys/work") {
		t.Errorf("result %+v payload %s", res, raw)
	}

	dst := newDevice(t, freshDir(t))
	if p := dst.unlock(src.saved); len(p.Keys) != 0 || !slices.Equal(p.MissingKeys, []string{"work"}) {
		t.Errorf("preview = %+v", p)
	}
	r := must(dst.svc.ImportBackup("replace", false))(t)
	if r.Keys != 0 || !slices.Equal(r.MissingKeys, []string{"work"}) {
		t.Errorf("result = %+v", r)
	}
	want := dst.path("keys", "work")
	if got, _ := dst.config().Find("a"); got.Identity != want {
		t.Errorf("identity = %q, want %q", got.Identity, want)
	}
	if got := must(dst.svc.Boot("en"))(t).Settings.Identities; !slices.Equal(got, []string{want}) {
		t.Errorf("settings identities = %v", got)
	}
	if _, err := os.Stat(want); !os.IsNotExist(err) {
		t.Errorf("a key appeared: %v", err)
	}
}

// --- refusals ----------------------------------------------------------------

func TestExportRefusals(t *testing.T) {
	t.Parallel()
	d := newDevice(t, freshDir(t))
	for _, short := range []string{"", "elevenchars", "одинадцять!"} { // 11 characters, more bytes
		_, err := d.svc.ExportBackup(short, false)
		wantCode(t, err, app.CodeInvalid)
		if !strings.Contains(err.Error(), "passphrase") {
			t.Errorf("error = %v", err)
		}
	}
	if d.saved != nil {
		t.Error("a refused export was offered for saving")
	}
	must(d.svc.ExportBackup("дванадцять!!", false))(t) // 12 characters

	none := newFixture(t, cheapKDF)
	_, err := none.svc.ExportBackup(passphrase, false)
	wantCode(t, err, app.CodeUnsupported)
	for name, c := range map[string]struct {
		err  error
		code app.Code
	}{"canceled": {nil, app.CodeCanceled}, "failed": {errors.New("disk full"), app.CodeIO}} {
		f := newFixture(t, cheapKDF, func(o *app.Options) {
			o.SaveFile = func(string, []byte) (bool, error) { return false, c.err }
		})
		_, err := f.svc.ExportBackup(passphrase, false)
		if app.CodeOf(err) != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}

	broken := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": "folders: [\n"}))
	_, err = broken.svc.ExportBackup(passphrase, false)
	wantCode(t, err, app.CodeConfig)
}

// Without a save dialog the file is offered for one fetch.
func TestExportThroughOffer(t *testing.T) {
	t.Parallel()
	var offered []byte
	f := newFixture(t, cheapKDF, func(o *app.Options) {
		o.Offer = func(_ string, data []byte) string { offered = slices.Clone(data); return "/backup/abc" }
	})
	res := must(f.svc.ExportBackup(passphrase, false))(t)
	if res.Saved || res.Fetch != "/backup/abc" || !strings.HasPrefix(string(offered), "SSHDKBAK") {
		t.Errorf("result = %+v, offered %d bytes", res, len(offered))
	}
}

func TestOpenBackupPicker(t *testing.T) {
	t.Parallel()
	_, err := newFixture(t).svc.OpenBackup()
	wantCode(t, err, app.CodeUnsupported)

	d := newDevice(t, freshDir(t))
	_, err = d.svc.OpenBackup() // nothing chosen
	wantCode(t, err, app.CodeCanceled)
	d.p.path = filepath.Join(t.TempDir(), "missing")
	_, err = d.svc.OpenBackup()
	wantCode(t, err, app.CodeIO)
	d.p.err = os.ErrPermission
	_, err = d.svc.OpenBackup()
	wantCode(t, err, app.CodeIO)

	data := sealed(t, plainPayload(t))
	cleanups := d.p.cleanups
	check(t, d.open(data))
	if d.p.cleanups != cleanups+1 {
		t.Error("the picked file's cleanup did not run")
	}
}

func TestBackupHeader(t *testing.T) {
	t.Parallel()
	good := sealed(t, plainPayload(t))
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": "sessions:\n  - name: here\n    host: h\n"}))
	before := snapshot(t, d.dir)

	set := func(at int, b ...byte) []byte {
		out := slices.Clone(good)
		copy(out[at:], b)
		return out
	}
	u32 := func(at int, v uint32) []byte { return set(at, binary.BigEndian.AppendUint32(nil, v)...) }
	sized := func(n int) []byte { return append(slices.Clone(good), make([]byte, n-len(good))...) }
	threads := func(n byte, memory uint32) []byte {
		out := u32(14, memory)
		out[18] = n
		return out
	}
	for name, data := range map[string][]byte{
		"empty": {}, "74 bytes": good[:74], "magic": set(0, 'X'), "version 2": set(8, 2), "kdf 2": set(9, 2),
		"time 0": u32(10, 0), "time 11": u32(10, 11), "threads 0": set(18, 0), "threads 17": threads(17, 1024),
		"memory too large": u32(14, 262145), "memory below 8*threads": threads(4, 31), "too big": sized(app.MaxBackupFile + 1),
	} {
		t.Run(name, func(t *testing.T) {
			wantCode(t, d.open(data), app.CodeBackup)
			_, err := d.svc.UnlockBackup(passphrase)
			wantCode(t, err, app.CodeNotFound)
		})
	}
	// a hostile memory size is refused before any key is derived
	d.pickBytes(u32(14, 0xFFFFFFFF))
	within(t, time.Second, "OpenBackup", func() {
		if _, err := d.svc.OpenBackup(); app.CodeOf(err) != app.CodeBackup {
			t.Errorf("memory 0xFFFFFFFF: %v", err)
		}
	})
	for name, data := range map[string][]byte{ // the limits themselves are accepted
		"75 bytes": good[:75], "time 10": u32(10, 10), "threads 16": threads(16, 128), "memory 262144": u32(14, 262144),
		"largest file": sized(app.MaxBackupFile),
	} {
		if err := d.open(data); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !maps.Equal(before, snapshot(t, d.dir)) {
		t.Error("the data directory changed")
	}
}

func TestDamagedBackupAndWrongPassphrase(t *testing.T) {
	t.Parallel()
	good := sealed(t, plainPayload(t))
	d := newDevice(t, freshDir(t))
	for name, at := range map[string]int{"salt": 20, "nonce": 40, "ciphertext": headerLen, "tag": len(good) - 1} {
		damaged := slices.Clone(good)
		damaged[at] ^= 1
		check(t, d.open(damaged))
		if _, err := d.svc.UnlockBackup(passphrase); app.CodeOf(err) != app.CodePassphrase {
			t.Errorf("%s: %v, want E_PASSPHRASE", name, err)
		}
		_, err := d.svc.ImportBackup("merge", false)
		wantCode(t, err, app.CodeNotFound)
	}
	check(t, d.open(good))
	_, err := d.svc.UnlockBackup("not the passphrase")
	wantCode(t, err, app.CodePassphrase)
	if strings.Contains(err.Error(), "not the passphrase") {
		t.Error("the error repeats the passphrase")
	}
	if got := files(t, d.dir); len(got) != 0 {
		t.Errorf("failures wrote %v", got)
	}
	must(d.svc.UnlockBackup(passphrase))(t) // the file stays for another try
}

func TestInvalidBackupContent(t *testing.T) {
	t.Parallel()
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": "sessions:\n  - name: here\n    host: h\n"}))
	before := snapshot(t, d.dir)
	key := privateKey(t)
	mod := func(f func(*payload)) []byte {
		p := plainPayload(t)
		f(&p)
		return sealed(t, p)
	}
	for name, data := range map[string][]byte{
		"not JSON":               seal(t, passphrase, []byte("{nope")),
		"format 2":               mod(func(p *payload) { p.Format = 2 }),
		"tree does not load":     mod(func(p *payload) { p.Sessions = "sessions: [\n" }),
		"tree does not validate": mod(func(p *payload) { p.Sessions = "sessions:\n  - name: nohost\n" }),
		"invalid settings":       mod(func(p *payload) { p.Settings["theme"] = "plaid" }),
		"bad colour of a custom scheme": mod(func(p *payload) {
			s := termScheme("user-1")
			s.Colors["background"] = "red;} body{display:none"
			p.Settings["customSchemes"] = []app.TermScheme{s}
		}),
		"bad colour of a custom theme": mod(func(p *payload) {
			th := appTheme("user-1")
			th.Tokens["accent"] = "url(x)"
			p.Settings["customThemes"] = []app.AppTheme{th}
		}),
		"a custom scheme that is not there": mod(func(p *payload) { p.Settings["terminalScheme"] = "user-1" }),
		"key name ../x":                     mod(func(p *payload) { p.Keys = []payloadKey{{Name: "../x", Private: key}} }),
		"key name a/b":                      mod(func(p *payload) { p.Keys = []payloadKey{{Name: "a/b", Private: key}} }),
		"not a key":                         mod(func(p *payload) { p.Keys = []payloadKey{{Name: "k", Private: "nope"}} }),
		"key too large": mod(func(p *payload) {
			p.Keys = []payloadKey{{Name: "k", Private: key + strings.Repeat("\n", app.MaxKeyFile)}}
		}),
		"@keys/ in a session": mod(func(p *payload) {
			p.Sessions = "sessions:\n  - name: a\n    host: h\n    identity: \"@keys/../x\"\n"
		}),
		"@keys/ in the settings": mod(func(p *payload) { p.Settings["identities"] = []string{"@keys/../x"} }),
	} {
		t.Run(name, func(t *testing.T) {
			check(t, d.open(data))
			_, err := d.svc.UnlockBackup(passphrase)
			wantCode(t, err, app.CodeBackup)
			_, err = d.svc.ImportBackup("replace", false)
			wantCode(t, err, app.CodeNotFound)
		})
	}
	if !maps.Equal(before, snapshot(t, d.dir)) {
		t.Error("the data directory changed")
	}
	if got := files(t, filepath.Dir(d.dir)); len(got) != 1 {
		t.Errorf("written outside the data directory: %v", got)
	}
}

func TestPendingBackup(t *testing.T) {
	t.Parallel()
	d := newDevice(t, freshDir(t))
	data := sealed(t, plainPayload(t))
	check(t, d.svc.CloseBackup())
	_, err := d.svc.UnlockBackup(passphrase)
	wantCode(t, err, app.CodeNotFound)
	_, err = d.svc.ImportBackup("merge", false)
	wantCode(t, err, app.CodeNotFound)

	check(t, d.open(data))
	_, err = d.svc.ImportBackup("merge", false) // not unlocked
	wantCode(t, err, app.CodeNotFound)
	must(d.svc.UnlockBackup(passphrase))(t)
	_, err = d.svc.ImportBackup("overwrite", false)
	wantCode(t, err, app.CodeInvalid)
	check(t, d.svc.CloseBackup())
	_, err = d.svc.ImportBackup("merge", false)
	wantCode(t, err, app.CodeNotFound)
	_, err = d.svc.UnlockBackup(passphrase)
	wantCode(t, err, app.CodeNotFound)

	d.unlock(data)
	check(t, d.svc.ServiceShutdown())
	_, err = d.svc.ImportBackup("merge", false)
	wantCode(t, err, app.CodeNotFound)
}

// --- merge and replace -------------------------------------------------------

const deviceTree = `user: devroot
folders:
  - name: lab
    user: olduser
    color: red
    sessions:
      - name: same
        host: same.example
      - name: diff
        host: old.example
`

const fileTree = `user: fileroot
folders:
  - name: lab
    user: fileuser
    color: blue
    sessions:
      - name: same
        host: same.example
      - name: diff
        host: new.example
      - name: jumper
        host: j.example
        jump: lab/diff
  - name: extra
    color: green
    sessions:
      - name: more
        host: m.example
`

// outline is the whole tree, one line per folder and session with what it sets
// itself.
func outline(c *config.Config) []string {
	line := func(id, host string, d config.Defaults) string {
		return strings.TrimSpace(fmt.Sprintf("%s %s user=%s port=%d jump=%s key=%s color=%s",
			id, host, d.User, d.Port, d.Jump, d.Identity, d.Color))
	}
	out := []string{line("/", "", c.Defaults)}
	var walk func(prefix string, folders []*config.Folder, sessions []*config.Session)
	walk = func(prefix string, folders []*config.Folder, sessions []*config.Session) {
		for _, s := range sessions {
			out = append(out, line(prefix+s.Name, s.Host, s.Defaults))
		}
		for _, f := range folders {
			out = append(out, line(prefix+f.Name+"/", "", f.Defaults))
			walk(prefix+f.Name+"/", f.Folders, f.Sessions)
		}
	}
	walk("", c.Folders, c.Sessions)
	slices.Sort(out)
	return out
}

// jumperFirst is fileTree with "jumper" listed before the session it goes
// through.
func jumperFirst(t *testing.T) string {
	t.Helper()
	const jumper = "      - name: jumper\n        host: j.example\n        jump: lab/diff\n"
	const same = "      - name: same\n"
	if !strings.Contains(fileTree, jumper) {
		t.Fatal("fileTree changed")
	}
	return strings.Replace(strings.Replace(fileTree, jumper, "", 1), same, jumper+same, 1)
}

// merged is deviceTree after fileTree was merged in: a file session keeps the
// login it had in the file.
var merged = []string{
	"/  user=devroot port=0 jump= key= color=",
	"extra/  user= port=0 jump= key= color=green",
	"extra/more m.example user=fileroot port=0 jump= key= color=",
	"lab/  user=olduser port=0 jump= key= color=red",
	"lab/diff old.example user= port=0 jump= key= color=",
	"lab/diff-2 new.example user=fileuser port=0 jump= key= color=",
	"lab/jumper j.example user=fileuser port=0 jump=lab/diff-2 key= color=",
	"lab/same same.example user= port=0 jump= key= color=",
	"lab/same-2 same.example user=fileuser port=0 jump= key= color=",
}

func TestImportMerge(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Sessions = fileTree
	p.Settings["theme"] = "latte"
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": deviceTree}))
	r := d.restore(sealed(t, p), "merge")
	if r.Sessions != 4 || r.Renamed != 2 || len(r.JumpFromDevice) != 0 {
		t.Errorf("result = %+v, want 4 added, 2 renamed", r)
	}
	if got := outline(d.config()); !slices.Equal(got, merged) {
		t.Errorf("tree:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(merged, "\n"))
	}
	if got := must(d.svc.Boot("en"))(t).Settings; got.Theme != "auto" {
		t.Errorf("merge changed the settings: %+v", got)
	}

	broken := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": "folders: [\n"}))
	broken.unlock(sealed(t, p))
	_, err := broken.svc.ImportBackup("merge", false)
	wantCode(t, err, app.CodeConfig)
}

// again imports data once more: nothing is added and no byte changes.
func (d *device) again(data []byte) {
	d.t.Helper()
	before := snapshot(d.t, d.dir)
	if r := d.restore(data, "merge"); r.Sessions != 0 || r.Renamed != 0 {
		d.t.Errorf("the second import = %+v, want nothing added", r)
	}
	if !maps.Equal(before, snapshot(d.t, d.dir)) {
		d.t.Errorf("the second import changed the data directory:\n%s", strings.Join(outline(d.config()), "\n"))
	}
}

func TestImportMergeTwice(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Sessions = fileTree
	ordered := sealed(t, p)
	p.Sessions = jumperFirst(t)
	reordered := sealed(t, p)
	for name, data := range map[string][]byte{"file order": ordered, "jumper first": reordered} {
		t.Run(name, func(t *testing.T) {
			d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": deviceTree}))
			if r := d.restore(data, "merge"); r.Sessions != 4 || r.Renamed != 2 {
				t.Errorf("first import = %+v", r)
			}
			if got := outline(d.config()); !slices.Equal(got, merged) {
				t.Errorf("tree:\n%s", strings.Join(got, "\n"))
			}
			d.again(data)
			d.again(ordered)
			d.again(reordered)
		})
	}

	// a numbered name that the file already uses
	p.Sessions = `sessions:
  - name: web
    host: new.example
  - name: web-2
    host: two.example
  - name: via
    host: v.example
    jump: web
`
	data := sealed(t, p)
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": "sessions:\n  - name: web\n    host: old.example\n"}))
	if r := d.restore(data, "merge"); r.Sessions != 3 || r.Renamed != 1 {
		t.Errorf("first import = %+v", r)
	}
	c := d.config()
	for id, want := range map[string][2]string{"web": {"old.example", ""}, "web-2": {"two.example", ""},
		"web-3": {"new.example", ""}, "via": {"v.example", "web-3"}} {
		if s, ok := c.Find(id); !ok || s.Host != want[0] || s.Jump != want[1] {
			t.Errorf("%s = %+v, want host %s jump %q", id, s, want[0], want[1])
		}
	}
	d.again(data)
}

func TestImportMergeIntoEmptyDevice(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Sessions = "user: deploy\nport: 2222\nsessions:\n  - name: a\n    host: a.example\n"
	data := sealed(t, p)
	d := newDevice(t, freshDir(t))
	if r := d.restore(data, "merge"); r.Sessions != 1 || r.Renamed != 0 {
		t.Errorf("result = %+v", r)
	}
	c := d.config()
	if c.User != "deploy" || c.Port != 2222 {
		t.Errorf("top level = %+v", c.Defaults)
	}
	if own := c.Session(nil, "a"); own == nil || own.User != "" || own.Port != 0 {
		t.Errorf("a = %+v; it inherits the top level", own)
	}
	if got, _ := c.Find("a"); got.User != "deploy" || got.Port != 2222 {
		t.Errorf("a resolves to %+v", got.Defaults)
	}
	d.again(data)
}

func TestImportMergeKeepsLogin(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "work", Private: privateKey(t)}}
	p.Sessions = `user: deploy
identity: "@keys/work"
sessions:
  - name: a
    host: a.example
  - name: b
    host: b.example
    user: own
    port: 2222
`
	d := newDevice(t, dirWith(t, map[string]string{
		"sessions.yaml": "user: devroot\nport: 2200\nsessions:\n  - name: mine\n    host: m.example\n",
	}))
	r := d.restore(sealed(t, p), "merge")
	if r.Sessions != 2 || len(r.JumpFromDevice) != 0 {
		t.Errorf("result = %+v", r)
	}
	c := d.config()
	if c.Defaults != (config.Defaults{User: "devroot", Port: 2200}) {
		t.Errorf("top level = %+v", c.Defaults)
	}
	key := d.path("keys", "work")
	for name, want := range map[string]config.Defaults{
		"mine": {},
		"a":    {User: "deploy", Port: 22, Identity: key},
		"b":    {User: "own", Port: 2222, Identity: key},
	} {
		if s := c.Session(nil, name); s == nil || s.Defaults != want {
			t.Errorf("%s = %+v, want %+v", name, s, want)
		}
	}
}

// A session without a jump host cannot say "none": it takes this device's, and
// the result names it.
func TestImportMergeJumpFromDevice(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Sessions = `folders:
  - name: lab
    sessions:
      - name: direct
        host: d.example
  - name: dmz
    jump: hop
    sessions:
      - name: via
        host: v.example
sessions:
  - name: hop
    host: hop.example
`
	d := newDevice(t, dirWith(t, map[string]string{"sessions.yaml": `folders:
  - name: lab
    jump: gate
    sessions:
      - name: x
        host: x.example
  - name: dmz
    jump: gate
    sessions:
      - name: y
        host: y.example
sessions:
  - name: gate
    host: gate.example
`}))
	r := d.restore(sealed(t, p), "merge")
	if r.Sessions != 3 || !slices.Equal(r.JumpFromDevice, []string{"lab/direct"}) {
		t.Errorf("result = %+v", r)
	}
	c := d.config()
	lab, dmz := c.FolderAt([]string{"lab"}), c.FolderAt([]string{"dmz"})
	if s := c.Session([]string{"lab"}, "direct"); s == nil || s.Jump != "" || lab.Jump != "gate" {
		t.Errorf("direct = %+v", s)
	}
	if s := c.Session([]string{"dmz"}, "via"); s == nil || s.Jump != "hop" || dmz.Jump != "gate" {
		t.Errorf("via = %+v", s)
	}
}

func TestImportMergeJumpCycle(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Sessions = "sessions:\n  - name: a\n    host: new-a\n    jump: b\n  - name: b\n    host: new-b\n    jump: a\n"
	data := sealed(t, p)
	d := newDevice(t, dirWith(t, map[string]string{
		"sessions.yaml": "sessions:\n  - name: a\n    host: old-a\n  - name: b\n    host: old-b\n",
	}))
	merge := func() (r app.ImportResult, err error) {
		d.unlock(data)
		within(t, 10*time.Second, "a merge of a jump cycle", func() { r, err = d.svc.ImportBackup("merge", false) })
		return r, err
	}
	r := must(merge())(t)
	if r.Sessions != 2 || r.Renamed != 2 {
		t.Errorf("result = %+v", r)
	}
	c := d.config()
	for id, jump := range map[string]string{"a-2": "b-2", "b-2": "a-2", "a": "", "b": ""} {
		if s, ok := c.Find(id); !ok || s.Jump != jump {
			t.Errorf("%s = %+v, want jump %q", id, s, jump)
		}
	}
	must(merge())(t) // how many copies is not specified; it must return
}

func TestImportReplace(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Sessions = fileTree
	p.Settings["theme"], p.Settings["fontSize"] = "latte", 20
	p.Settings["identities"] = []string{"~/.ssh/from_file"}
	d := newDevice(t, dirWith(t, map[string]string{
		"sessions.yaml": "sessions:\n  - name: gone\n    host: gone.example\n",
		"known_hosts":   hostLine(t, "kept.example", edKey(t)),
	}))
	k := must(d.svc.GenerateKey("mine", ""))(t)
	hosts := string(read(t, d.path("known_hosts")))
	r := d.restore(sealed(t, p), "replace")
	if r.Sessions != 4 || r.Renamed != 0 {
		t.Errorf("result = %+v", r)
	}
	if raw, err := json.Marshal(r); err != nil || !strings.Contains(string(raw), `"jumpFromDevice":[]`) {
		t.Errorf("JSON = %s %v", raw, err)
	}
	c := d.config()
	if _, ok := c.Find("gone"); ok || c.User != "fileroot" || c.FolderAt([]string{"lab"}).Color != "blue" {
		t.Errorf("the tree is not the file's: %+v", c)
	}
	s := must(d.svc.Boot("en"))(t).Settings
	if s.Theme != "latte" || s.FontSize != 20 || !slices.Equal(s.Identities, []string{"~/.ssh/from_file"}) {
		t.Errorf("settings = %+v", s)
	}
	if string(read(t, d.path("known_hosts"))) != hosts {
		t.Error("known hosts of the device changed")
	}
	if _, err := os.Stat(k.Path); err != nil {
		t.Errorf("a key of the device is gone: %v", err)
	}
}

func TestImportFromAnotherPlatform(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Platform = "android"
	p.Settings["useAgent"] = false
	p.Settings["identities"] = []string{"~/.ssh/from_phone", "@keys/work"}
	p.Settings["fontFamily"] = "Hack"
	d := newDevice(t, freshDir(t))
	d.restore(sealed(t, p), "replace")
	s := must(d.svc.Boot("en"))(t).Settings
	if !s.UseAgent || !slices.Equal(s.Identities, []string{d.path("keys", "work")}) {
		t.Errorf("settings = %+v; external identities are dropped, useAgent is this platform's", s)
	}
	if s.FontFamily != "Hack" {
		t.Errorf("fontFamily = %q, want the value of the file", s.FontFamily)
	}
}

func TestImportForgetsPasswords(t *testing.T) {
	t.Parallel()
	d := newDevice(t, freshDir(t))
	id := d.add("a", newServer(t, nil))
	d.login(id)
	if d.login(id) {
		t.Fatal("the password was not remembered")
	}
	p := plainPayload(t)
	p.Sessions = string(read(t, d.path("sessions.yaml")))
	p.Settings["rememberPasswords"] = false
	d.restore(sealed(t, p), "replace")
	must(d.svc.SaveSettings(app.DefaultSettings("linux"), "en"))(t)
	if !d.login(id) {
		t.Error("a password remembered before the import is still used")
	}
}

func TestImportKeysNeverOverwrite(t *testing.T) {
	t.Parallel()
	mine, theirs := privateKey(t), privateKey(t)
	p := plainPayload(t)
	p.Keys = []payloadKey{{Name: "work", Private: theirs, Public: "their public\n"}}
	p.Sessions = "sessions:\n  - name: a\n    host: h\n    identity: \"@keys/work\"\n"

	d := newDevice(t, dirWith(t, map[string]string{"keys/work": mine, "keys/work.pub": "my public\n"}))
	if r := d.restore(sealed(t, p), "merge"); r.Keys != 1 || len(r.MissingKeys) != 0 {
		t.Errorf("result = %+v", r)
	}
	if string(read(t, d.path("keys", "work"))) != mine || string(read(t, d.path("keys", "work.pub"))) != "my public\n" {
		t.Error("an existing key file was written")
	}
	if string(read(t, d.path("keys", "work_2"))) != theirs || string(read(t, d.path("keys", "work_2.pub"))) != "their public\n" {
		t.Error("the file's key is not stored as work_2")
	}
	wantMode(t, d.path("keys", "work_2"), 0o600)
	if got, _ := d.config().Find("a"); got.Identity != d.path("keys", "work_2") {
		t.Errorf("identity = %q, want the new name", got.Identity)
	}

	same := newDevice(t, dirWith(t, map[string]string{"keys/work": theirs}))
	if r := same.restore(sealed(t, p), "merge"); r.Keys != 0 {
		t.Errorf("result = %+v, want no key written", r)
	}
	if _, err := os.Stat(same.path("keys", "work_2")); !os.IsNotExist(err) {
		t.Error("an identical key was stored twice")
	}
}

func TestImportKnownHosts(t *testing.T) {
	t.Parallel()
	a, b, other := edKey(t), edKey(t), edKey(t)
	rsaKey := hostLine(t, "b.example", mustRSAPublic(t))
	here := "# mine\n" + hostLine(t, "a.example", a) + hostLine(t, "b.example", b)
	p := plainPayload(t)
	p.KnownHosts = "# theirs\n" + hostLine(t, "a.example", a) + hostLine(t, "b.example", other) +
		hostLine(t, "new.example", other) + rsaKey +
		"@cert-authority " + hostLine(t, "*.example", other) + "@revoked " + hostLine(t, "c.example", other)
	d := newDevice(t, dirWith(t, map[string]string{"known_hosts": here}))
	r := d.restore(sealed(t, p), "replace")
	if r.KnownHosts != 2 || r.HostConflicts != 1 {
		t.Errorf("result = %+v, want 2 added and 1 conflict", r)
	}
	got := string(read(t, d.path("known_hosts")))
	if !strings.HasPrefix(got, here) || !strings.Contains(got, hostLine(t, "new.example", other)) || !strings.Contains(got, rsaKey) {
		t.Errorf("known_hosts:\n%s", got)
	}
	for _, bad := range []string{"@cert-authority", "@revoked", "# theirs"} {
		if strings.Contains(got, bad) {
			t.Errorf("imported %q", bad)
		}
	}
	if n := strings.Count(got, "b.example ssh-ed25519"); n != 1 {
		t.Errorf("%d ed25519 lines for b.example", n)
	}
}

func mustRSAPublic(t *testing.T) *rsa.PublicKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	check(t, err)
	return &k.PublicKey
}

// A write that fails leaves the earlier state.
func TestImportRollback(t *testing.T) {
	t.Parallel()
	p := plainPayload(t)
	p.Sessions = fileTree
	p.KnownHosts = hostLine(t, "new.example", edKey(t))
	p.Keys = []payloadKey{{Name: "imported", Private: privateKey(t), Public: "p\n"}}
	p.KeyBook = []payloadEntry{{Path: "@keys/imported", Name: "prod"}, {Path: "/nowhere/linked", Name: "stage", Linked: true}}
	for name, have := range map[string]map[string]string{
		"with files": {"sessions.yaml": deviceTree, "known_hosts": hostLine(t, "a.example", edKey(t)), "keys/mine": privateKey(t),
			"keys.yaml": "keys:\n  - path: '@keys/mine'\n    name: mine-label\n"},
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDevice(t, dirWith(t, have))
			// settings.yaml cannot be replaced
			write(t, d.path("settings.yaml", "block"), "")
			before := snapshot(t, d.dir)
			d.unlock(sealed(t, p))
			_, err := d.svc.ImportBackup("replace", false)
			wantCode(t, err, app.CodeIO)
			if after := snapshot(t, d.dir); !maps.Equal(before, after) {
				t.Errorf("files before %v, after %v", slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
			}
		})
	}
}

// --- terminal font -----------------------------------------------------------

func TestBackupCarriesTheFont(t *testing.T) {
	t.Parallel()
	src := newDevice(t, freshDir(t))
	s := app.DefaultSettings("linux")
	s.FontFamily = "JetBrainsMono Nerd Font"
	must(src.svc.SaveSettings(s, "en"))(t)
	data := src.export(false)
	if got := unseal(t, data).Settings["fontFamily"]; got != s.FontFamily {
		t.Errorf("payload fontFamily = %v", got)
	}
	d := newDevice(t, freshDir(t))
	d.restore(data, "replace")
	if got := must(d.svc.Boot("en"))(t).Settings.FontFamily; got != s.FontFamily {
		t.Errorf("imported fontFamily = %q", got)
	}

	// a file of an earlier version has no font: the default one is imported
	old := plainPayload(t)
	delete(old.Settings, "fontFamily")
	d.restore(sealed(t, old), "replace")
	if got := must(d.svc.Boot("en"))(t).Settings.FontFamily; got != "" {
		t.Errorf("after an old backup fontFamily = %q", got)
	}
}

// A font name from a file is checked like any other setting. A backup with
// other invalid settings is E_BACKUP; E_INVALID passes too.
func TestBackupWithAnInvalidFont(t *testing.T) {
	t.Parallel()
	d := newDevice(t, freshDir(t))
	before := snapshot(t, d.dir)
	for _, name := range []string{strings.Repeat("a", 65), " Hack", `a"b`, "a;b", "a,b", `a\b`, "a\nb", "x} body{display:none"} {
		p := plainPayload(t)
		p.Settings["fontFamily"] = name
		check(t, d.open(sealed(t, p)))
		_, err := d.svc.UnlockBackup(passphrase)
		if code := app.CodeOf(err); code != app.CodeBackup && code != app.CodeInvalid {
			t.Errorf("%q: UnlockBackup = %v, want the file refused", name, err)
		}
		if _, err := d.svc.ImportBackup("replace", false); err == nil {
			t.Errorf("%q: the file was imported", name)
		}
		check(t, d.svc.CloseBackup())
	}
	if !maps.Equal(before, snapshot(t, d.dir)) {
		t.Error("the data directory changed")
	}
}

func TestBackupCarriesTheLooks(t *testing.T) {
	t.Parallel()
	src := newDevice(t, freshDir(t))
	want := ownLooks()
	want.Identities = []string{}
	must(src.svc.SaveSettings(want, "en"))(t)
	d := newDevice(t, freshDir(t))
	d.restore(src.export(false), "replace")
	if got := must(d.svc.Boot("en"))(t).Settings; !reflect.DeepEqual(got, want) {
		t.Errorf("imported = %+v", got)
	}

	// a file of an earlier version has none of it: the scheme follows its theme
	old := plainPayload(t)
	for _, key := range []string{"terminalScheme", "recentSchemes", "customThemes", "customSchemes"} {
		delete(old.Settings, key)
	}
	old.Settings["theme"] = "mocha"
	d.restore(sealed(t, old), "replace")
	got := must(d.svc.Boot("en"))(t).Settings
	if got.TerminalScheme != "sshdeck-mocha" || got.RecentSchemes == nil || len(got.RecentSchemes) != 0 ||
		got.CustomThemes == nil || len(got.CustomThemes) != 0 || got.CustomSchemes == nil || len(got.CustomSchemes) != 0 {
		t.Errorf("after an old backup: %+v", got)
	}
}

// --- golden ------------------------------------------------------------------

const goldenBackup = "testdata/backup_v1.sshdeck"

// NEEDS-BASELINE: the file is written once by the implementation
//
//	BACKUP_GOLDEN_WRITE=1 go test -run TestBackupGoldenV1 ./internal/app/
//
// and then pinned: later versions must keep reading it.
func TestBackupGoldenV1(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat(goldenBackup); os.IsNotExist(err) && os.Getenv("BACKUP_GOLDEN_WRITE") == "1" {
		writeGolden(t)
	}
	data, err := os.ReadFile(goldenBackup)
	if err != nil {
		t.Fatalf("NEEDS-BASELINE: %v; see the comment on this test", err)
	}
	d := newDevice(t, freshDir(t))
	got := d.unlock(data)
	if _, err := time.Parse(time.RFC3339, got.Created); err != nil {
		t.Errorf("created = %q", got.Created)
	}
	if got.Platform != "linux" || got.App != "0.1.0" || got.Folders != 2 || got.Sessions != 3 || got.KnownHosts != 1 ||
		!slices.Equal(got.Keys, []string{"golden"}) || len(got.MissingKeys) != 0 || got.ExternalKeys != 1 {
		t.Errorf("preview = %+v", got)
	}
	must(d.svc.ImportBackup("replace", false))(t)
	if s, ok := d.config().Find("lab/web"); !ok || s.Host != "web.golden.example" || s.Identity != d.path("keys", "golden") {
		t.Errorf("lab/web = %+v", s)
	}
	if got := must(d.svc.Boot("en"))(t).Settings; got.Theme != "latte" || got.FontSize != 18 || got.FontFamily != "" || got.TerminalScheme != "sshdeck-latte" {
		t.Errorf("settings = %+v", got)
	}
	if got := names(must(d.svc.Keys())(t)); !slices.Equal(got, []string{"golden"}) {
		t.Errorf("Keys = %v", got)
	}
}

func writeGolden(t *testing.T) {
	t.Helper()
	d := newDevice(t, dirWith(t, map[string]string{"known_hosts": hostLine(t, "web.golden.example", edKey(t))}))
	k := must(d.svc.GenerateKey("golden", ""))(t)
	s := app.DefaultSettings("linux")
	s.Theme, s.FontSize, s.Identities = "latte", 18, []string{}
	must(d.svc.SaveSettings(s, "en"))(t)
	for _, e := range []app.SessionEdit{
		{Folder: "lab", Name: "web", Host: "web.golden.example", Identity: k.Path},
		{Folder: "lab/db", Name: "db", Host: "db.golden.example", Identity: "/nonexistent/id_golden"},
		{Name: "top", Host: "top.golden.example"},
	} {
		must(d.svc.SaveSession(e))(t)
	}
	data := d.export(true)
	check(t, os.MkdirAll("testdata", 0o755))
	check(t, os.WriteFile(goldenBackup, data, 0o644))
}

// A key file that appeared after its name was picked is not written over.
func TestCreateFileNeverOverwrites(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "key")
	check(t, app.CreateFile(path, []byte("first")))
	wantMode(t, path, 0o600)
	if err := app.CreateFile(path, []byte("second")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("on an existing file: %v, want fs.ErrExist", err)
	}
	if got := string(read(t, path)); got != "first" {
		t.Errorf("the file holds %q", got)
	}
}

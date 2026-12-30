package app

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/config"
	"github.com/holdemlab/sshdeck-core/session"
	"github.com/holdemlab/sshdeck-core/sshclient"
)

// KeyInfo is a private key the app can use. The private half never leaves Go.
type KeyInfo struct {
	Name        string `json:"name"` // the given name, else the file name
	Path        string `json:"path"`
	Type        string `json:"type"`        // "ED25519", "RSA", …; "" when the public half is unknown
	Fingerprint string `json:"fingerprint"` // "SHA256:…" or ""
	PublicLine  string `json:"publicLine"`  // authorized_keys line or ""
	Encrypted   bool   `json:"encrypted"`
	Managed     bool   `json:"managed"` // lives in Dir/keys
	Default     bool   `json:"default"` // its path is in Settings.Identities
	Linked      bool   `json:"linked"`  // a file used where it lies, listed by keys.yaml
	Missing     bool   `json:"missing"` // linked, and no private key can be read there now
}

// KeyPick is what PickKeyFile found.
type KeyPick struct {
	File     string   `json:"file"`     // base name of the picked file; "" with Existing
	Name     string   `json:"name"`     // suggested name; "" with Existing
	Choice   bool     `json:"choice"`   // in place and copy are both possible: AddKeyFile honours intoStore
	Existing *KeyInfo `json:"existing"` // the listed key that is this file; then nothing waits
}

// pickedKey is the key file that waits for its name.
type pickedKey struct {
	path             string
	data             []byte
	canLink, canCopy bool
}

// InstallResult is the result of InstallKey.
type InstallResult struct {
	Added bool    `json:"added"`
	Key   KeyInfo `json:"key"`
}

const maxKeyName = 64

var keyName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)

func checkKeyName(name string) error {
	if !keyName.MatchString(name) || strings.HasSuffix(name, ".pub") {
		return invalidField("name", "use up to %d letters, digits, dots, dashes or underscores, not ending in .pub", maxKeyName)
	}
	return nil
}

// readLimited reads at most MaxKeyFile+1 bytes of a regular file.
func readLimited(path string) ([]byte, error) {
	// Stat first: opening a FIFO would block.
	if st, err := os.Stat(path); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, MaxKeyFile+1))
}

// parseKey reports whether data is a private key and whether it needs a
// passphrase.
func parseKey(data []byte) (encrypted bool, err error) {
	_, err = ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		return true, nil
	}
	return false, err
}

var keyTypes = map[string]string{
	ssh.KeyAlgoED25519: "ED25519", ssh.KeyAlgoRSA: "RSA",
	ssh.KeyAlgoECDSA256: "ECDSA", ssh.KeyAlgoECDSA384: "ECDSA", ssh.KeyAlgoECDSA521: "ECDSA",
}

// keyInfo describes the key file at path; ok is false when it is no key.
func keyInfo(path string) (k KeyInfo, ok bool) {
	data, err := readLimited(path)
	if err != nil || len(data) > MaxKeyFile {
		return KeyInfo{}, false
	}
	encrypted, err := parseKey(data)
	if err != nil {
		return KeyInfo{}, false
	}
	k = KeyInfo{Name: filepath.Base(path), Path: path, Encrypted: encrypted}
	if pk, err := sshclient.ReadPublicKey(path); err == nil {
		t := pk.Key.Type()
		if short := keyTypes[t]; short != "" {
			t = short
		}
		k.Type, k.Fingerprint, k.PublicLine = t, ssh.FingerprintSHA256(pk.Key), pk.Line
	}
	return k, true
}

// keys lists the store, the files used where they lie and then the other
// identities outside the store.
func (s *Service) keys() ([]KeyInfo, error) {
	identities := s.currentSettings().Identities
	for i := range identities {
		identities[i] = filepath.Clean(config.ExpandHome(identities[i]))
	}
	book := s.keyBook()
	out := []KeyInfo{}
	seen := map[string]bool{}
	add := func(k KeyInfo) {
		k.Name = labelOf(book, s.portable(k.Path), k.Name)
		seen[k.Path] = true
		out = append(out, k)
	}
	entries, err := os.ReadDir(s.keysDir()) // sorted by name
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, wrap(CodeIO, err)
	}
	for _, e := range entries {
		if e.IsDir() || checkKeyName(e.Name()) != nil {
			continue
		}
		if k, ok := keyInfo(filepath.Join(s.keysDir(), e.Name())); ok {
			k.Managed, k.Default = true, slices.Contains(identities, k.Path)
			add(k)
		}
	}
	for _, e := range book {
		if !e.Linked || seen[e.Path] {
			continue
		}
		k, ok := keyInfo(e.Path)
		if !ok {
			k = KeyInfo{Name: filepath.Base(e.Path), Path: e.Path, Missing: true}
		}
		k.Linked, k.Default = true, slices.Contains(identities, e.Path)
		add(k)
	}
	for _, path := range identities {
		if seen[path] || filepath.Dir(path) == s.keysDir() {
			continue
		}
		// Outside the store a key counts when its public half can be read.
		pk, err := sshclient.ReadPublicKey(path)
		if err != nil {
			continue
		}
		k, ok := keyInfo(path)
		if !ok {
			k = KeyInfo{Name: filepath.Base(path), Path: path, Fingerprint: ssh.FingerprintSHA256(pk.Key), PublicLine: pk.Line}
		}
		k.Default = true
		add(k)
	}
	return out, nil
}

// Keys lists the keys the app can use.
func (s *Service) Keys() ([]KeyInfo, error) { return s.keys() }

// keyAt returns the listed key with exactly this path: the page cannot name
// any other file.
func (s *Service) keyAt(path string) (KeyInfo, error) {
	list, err := s.keys()
	if err != nil {
		return KeyInfo{}, err
	}
	if i := slices.IndexFunc(list, func(k KeyInfo) bool { return k.Path == path }); i >= 0 {
		return list[i], nil
	}
	return KeyInfo{}, errf(CodeNotFound, "no such key")
}

// shownBy reports whether a key of the list other than the one at except is
// shown under name, ignoring case.
func shownBy(list []KeyInfo, name, except string) bool {
	return slices.ContainsFunc(list, func(k KeyInfo) bool { return k.Path != except && strings.EqualFold(k.Name, name) })
}

// checkNameFree refuses a name that a listed key is shown under.
func (s *Service) checkNameFree(name, except string) error {
	list, err := s.keys()
	if err != nil {
		return err
	}
	if shownBy(list, name, except) {
		return errKeyExists(name)
	}
	return nil
}

// taken reports whether the store has name or name.pub.
func (s *Service) taken(name string) bool { return takenIn(s.keysDir(), name) }

// takenIn reports whether dir has name or name.pub, a broken link included.
func takenIn(dir, name string) bool {
	path := filepath.Join(dir, name)
	for _, p := range []string{path, path + ".pub"} {
		if _, err := os.Lstat(p); err == nil {
			return true
		}
	}
	return false
}

func (s *Service) makeKeysDir() error {
	if err := os.MkdirAll(s.keysDir(), 0o700); err != nil {
		return wrap(CodeIO, err)
	}
	return nil
}

func errKeyExists(name string) error { return errf(CodeExists, "a key %q already exists", name) }

// added describes the key just written to the store.
func (s *Service) added(name string) (KeyInfo, error) {
	return s.keyAt(filepath.Join(s.keysDir(), name))
}

// GenerateKey creates an ed25519 key pair in the store.
func (s *Service) GenerateKey(name, passphrase string) (KeyInfo, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	given := name != ""
	if !given {
		name = filepath.Base(sshclient.NewKeyPathIn(s.keysDir()))
	}
	if err := checkKeyName(name); err != nil {
		return KeyInfo{}, err
	}
	if s.taken(name) {
		return KeyInfo{}, errKeyExists(name)
	}
	if given {
		if err := s.checkNameFree(name, ""); err != nil {
			return KeyInfo{}, err
		}
	}
	if err := s.newKeyFile(name); err != nil {
		return KeyInfo{}, err
	}
	if _, err := sshclient.GenerateKey(filepath.Join(s.keysDir(), name), passphrase); err != nil {
		return KeyInfo{}, wrap(CodeIO, err)
	}
	return s.added(name)
}

// ImportKey stores a pasted private key.
func (s *Service) ImportKey(name, text string) (KeyInfo, error) {
	if err := checkKeyName(name); err != nil {
		return KeyInfo{}, err
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if err := s.checkNameFree(name, ""); err != nil {
		return KeyInfo{}, err
	}
	if err := s.importKey(name, []byte(text)); err != nil {
		return KeyInfo{}, err
	}
	return s.added(name)
}

// newKeyFile makes the store ready for a new file: a name left behind by an
// earlier key of that file name does not go to it.
func (s *Service) newKeyFile(name string) error {
	if err := s.forgetKey(filepath.Join(s.keysDir(), name)); err != nil {
		return err
	}
	return s.makeKeysDir()
}

// importKey checks and writes a key. s.keyMu is held.
func (s *Service) importKey(name string, data []byte) error {
	if len(data) > MaxKeyFile {
		return invalidField("text", "larger than %d bytes", MaxKeyFile)
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(slices.Clip(data), '\n')
	}
	if _, err := parseKey(data); err != nil {
		return invalidField("text", "not a private key: %v", err)
	}
	if s.taken(name) {
		return errKeyExists(name)
	}
	if err := s.newKeyFile(name); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(s.keysDir(), name), data, 0o600); err != nil {
		return wrap(CodeIO, err)
	}
	return nil
}

var keyNameBad = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// fileKeyName makes a valid key name of a picked file's name.
func fileKeyName(file string) string {
	name := keyNameBad.ReplaceAllString(file, "_")
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "-") {
		name = "_" + name[1:]
	}
	name = name[:min(len(name), maxKeyName)]
	for strings.HasSuffix(name, ".pub") {
		name = strings.TrimSuffix(name, ".pub")
	}
	if name == "" {
		name = "key"
	}
	return name
}

// suffixed is the i-th name to try for base: base, base_2, base_3, …
func suffixed(base string, i int) string {
	if i < 2 {
		return base
	}
	suffix := "_" + strconv.Itoa(i)
	return base[:min(len(base), maxKeyName-len(suffix))] + suffix
}

// storedCopy is the key of the store that has exactly these bytes, after the
// trailing-newline rule of importKey. s.keyMu is held.
func (s *Service) storedCopy(data []byte) (name string, ok bool) {
	entries, err := os.ReadDir(s.keysDir())
	if err != nil || len(data) == 0 || len(data) > MaxKeyFile {
		return "", false
	}
	if data[len(data)-1] != '\n' {
		data = append(slices.Clip(data), '\n')
	}
	for _, e := range entries {
		if e.IsDir() || checkKeyName(e.Name()) != nil {
			continue
		}
		have, err := readLimited(filepath.Join(s.keysDir(), e.Name()))
		if err == nil && bytes.Equal(have, data) {
			if _, err := parseKey(have); err == nil {
				return e.Name(), true
			}
		}
	}
	return "", false
}

// needsPublicFile reports an encrypted key that does not carry its public half:
// it can log in only with "<file>.pub" beside it.
func needsPublicFile(data []byte) bool {
	_, err := ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	return errors.As(err, &missing) && missing.PublicKey == nil
}

// readKeyFile reads a file the user chose and checks that it is a private key.
func readKeyFile(path string) ([]byte, error) {
	data, err := readLimited(path)
	if err != nil {
		return nil, wrap(CodeIO, err)
	}
	if len(data) > MaxKeyFile {
		return nil, invalidField("file", "larger than %d bytes", MaxKeyFile)
	}
	if _, err := parseKey(data); err != nil {
		return nil, invalidField("file", "not a private key: %v", err)
	}
	return data, nil
}

// suggestKeyName makes a shown name of a file name that no other key has.
func suggestKeyName(list []KeyInfo, file, path string) string {
	cut := func(name string, n int) string {
		r := []rune(name)
		return strings.TrimSpace(string(r[:min(len(r), n)]))
	}
	base := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '_'
	}, file))
	if base = cut(base, maxKeyLabel); base == "" {
		base = "key"
	}
	name := base
	for i := 2; i <= 99 && shownBy(list, name, path); i++ {
		suffix := " " + strconv.Itoa(i)
		name = cut(base, maxKeyLabel-len(suffix)) + suffix
	}
	if shownBy(list, name, path) {
		return base
	}
	return name
}

// PickKeyFile asks for a key file and holds it until AddKeyFile, so that the
// page never names a path and never sees the key.
func (s *Service) PickKeyFile() (KeyPick, error) {
	if s.opts.PickFile == nil {
		return KeyPick{}, errf(CodeUnsupported, "no file picker")
	}
	s.CancelKeyFile()
	path, cleanup, err := s.opts.PickFile() // no lock: the dialog may stay open for long
	if path != "" && cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return KeyPick{}, wrap(CodeIO, err)
	}
	if path == "" {
		return KeyPick{}, errf(CodeCanceled, "no file chosen")
	}
	if path, err = filepath.Abs(path); err != nil {
		return KeyPick{}, wrap(CodeIO, err)
	}
	data, err := readKeyFile(path)
	if err != nil {
		return KeyPick{}, err
	}
	noHalf := needsPublicFile(data)
	p := &pickedKey{path: path, data: data, canCopy: !noHalf}
	// A temporary copy, and a file of Android, cannot be used where it lies.
	if s.platform != "android" && cleanup == nil {
		_, err := sshclient.ReadPublicKey(path)
		p.canLink = !noHalf || err == nil
	}
	if !p.canLink && !p.canCopy {
		return KeyPick{}, invalidField("file", "an encrypted key in the old format needs its .pub file beside it")
	}

	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	list, err := s.keys()
	if err != nil {
		return KeyPick{}, err
	}
	file, err := os.Stat(path)
	if err != nil {
		return KeyPick{}, wrap(CodeIO, err)
	}
	for _, k := range list {
		if other, err := os.Stat(k.Path); (k.Managed || k.Linked) && err == nil && os.SameFile(file, other) {
			return KeyPick{Existing: &k}, nil
		}
	}
	if !p.canLink {
		if name, ok := s.storedCopy(data); ok {
			k, err := s.added(name)
			if err != nil {
				return KeyPick{}, err
			}
			return KeyPick{Existing: &k}, nil
		}
	}
	name := labelOf(s.keyBook(), s.portable(path), "")
	if name == "" {
		name = suggestKeyName(list, filepath.Base(path), path)
	}
	s.picked = p
	return KeyPick{File: filepath.Base(path), Name: name, Choice: p.canLink && p.canCopy}, nil
}

// AddKeyFile adds the picked file under name: copied into the store, or used
// where it lies. Without a choice intoStore is ignored.
func (s *Service) AddKeyFile(name string, intoStore bool) (KeyInfo, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	p := s.picked
	if p == nil {
		return KeyInfo{}, errf(CodeNotFound, "no key file is waiting")
	}
	name, err := checkKeyLabel(name)
	if err != nil {
		return KeyInfo{}, err
	}
	add := s.linkKey
	if p.canCopy && (intoStore || !p.canLink) {
		add = s.copyKey
	}
	k, err := add(p, name)
	if err != nil {
		return KeyInfo{}, err // the file still waits
	}
	s.dropPicked()
	return k, nil
}

// linkKey lists the picked file where it lies. s.keyMu is held.
func (s *Service) linkKey(p *pickedKey, name string) (KeyInfo, error) {
	if err := s.checkNameFree(name, p.path); err != nil {
		return KeyInfo{}, err
	}
	if _, err := readKeyFile(p.path); err != nil {
		return KeyInfo{}, err
	}
	book, err := s.wholeKeyBook()
	if err != nil {
		return KeyInfo{}, err
	}
	if book, err = nameEntry(book, p.path, name, true); err != nil {
		return KeyInfo{}, err
	}
	if err := s.storeKeyBook(book); err != nil {
		return KeyInfo{}, err
	}
	return s.keyAt(p.path)
}

// copyKey stores the picked key. A key the store has already stays as it is.
// s.keyMu is held.
func (s *Service) copyKey(p *pickedKey, name string) (KeyInfo, error) {
	if file, ok := s.storedCopy(p.data); ok {
		return s.added(file)
	}
	if err := s.checkNameFree(name, ""); err != nil {
		return KeyInfo{}, err
	}
	base := fileKeyName(filepath.Base(p.path))
	file := base
	for i := 2; i <= 99 && s.taken(file); i++ {
		file = suffixed(base, i)
	}
	// Room for the name is checked before the key is written.
	book, err := s.wholeKeyBook()
	if err != nil {
		return KeyInfo{}, err
	}
	if _, err := nameEntry(book, keyRef+file, name, false); err != nil {
		return KeyInfo{}, err
	}
	if err := s.importKey(file, p.data); err != nil {
		return KeyInfo{}, err
	}
	// Writing the key may have removed an old entry of its file name.
	book, err = nameEntry(s.keyBook(), keyRef+file, name, false)
	if err == nil {
		err = s.storeKeyBook(book)
	}
	if err != nil {
		os.Remove(filepath.Join(s.keysDir(), file))
		return KeyInfo{}, err
	}
	return s.added(file)
}

// dropPicked forgets the waiting key file. s.keyMu is held.
func (s *Service) dropPicked() {
	if s.picked != nil {
		clear(s.picked.data)
		s.picked = nil
	}
}

// CancelKeyFile forgets the picked key file.
func (s *Service) CancelKeyFile() error {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	s.dropPicked()
	return nil
}

// RenameKey gives a listed key a name. No file is renamed.
func (s *Service) RenameKey(path, name string) ([]KeyInfo, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	book, err := s.wholeKeyBook()
	if err != nil {
		return nil, err
	}
	k, err := s.keyAt(path)
	if err != nil {
		return nil, err
	}
	if name, err = checkKeyLabel(name); err != nil {
		return nil, err
	}
	if err := s.checkNameFree(name, k.Path); err != nil {
		return nil, err
	}
	if book, err = nameEntry(book, s.portable(k.Path), name, false); err != nil {
		return nil, err
	}
	if err := s.storeKeyBook(book); err != nil {
		return nil, err
	}
	return s.keys()
}

// DeleteKey removes a key of the store with its files, or takes a file used
// where it lies off the list; such a file is not touched.
func (s *Service) DeleteKey(path string) ([]KeyInfo, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if _, err := s.wholeKeyBook(); err != nil {
		return nil, err
	}
	k, err := s.keyAt(path)
	if err != nil {
		return nil, err
	}
	switch {
	case k.Managed:
		if err := os.Remove(k.Path); err != nil {
			return nil, wrap(CodeIO, err)
		}
		if err := os.Remove(k.Path + ".pub"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, wrap(CodeIO, err)
		}
	case !k.Linked:
		return nil, errf(CodeNotFound, "not a key of the app")
	}
	if err := s.markDefault(k.Path, false); err != nil {
		return nil, err
	}
	if err := s.forgetKey(k.Path); err != nil {
		return nil, err
	}
	return s.keys()
}

// markDefault adds path to, or removes it from, the identities.
func (s *Service) markDefault(path string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.settings
	same := func(id string) bool { return filepath.Clean(config.ExpandHome(id)) == path }
	switch has := slices.ContainsFunc(v.Identities, same); {
	case has == on:
		return nil
	case on:
		if len(v.Identities) >= maxIdentities {
			return invalidField("identities", "at most %d entries", maxIdentities)
		}
		v.Identities = append(slices.Clone(v.Identities), path)
	default:
		v.Identities = slices.DeleteFunc(slices.Clone(v.Identities), same)
	}
	return s.storeSettings(v)
}

// SetKeyDefault offers (or stops offering) a key of the app to every server.
func (s *Service) SetKeyDefault(path string, on bool) ([]KeyInfo, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	k, err := s.keyAt(path)
	if err != nil {
		return nil, err
	}
	if !k.Managed && !k.Linked {
		return nil, errf(CodeNotFound, "not a key of the app")
	}
	if err := s.markDefault(k.Path, on); err != nil {
		return nil, err
	}
	return s.keys()
}

// InstallKey adds a key to authorized_keys of a connected session's server.
func (s *Service) InstallKey(id uint64, keyPath string) (InstallResult, error) {
	k, err := s.keyAt(keyPath)
	if err != nil {
		return InstallResult{}, err
	}
	if k.Missing {
		return InstallResult{}, errf(CodeIO, "the key file cannot be read")
	}
	pk, err := sshclient.ReadPublicKey(k.Path)
	if err != nil {
		return InstallResult{}, wrap(CodeIO, err)
	}
	added, err := s.mgr.InstallKey(session.ID(id), pk)
	if err != nil {
		return InstallResult{}, coreError(err, CodeIO)
	}
	return InstallResult{Added: added, Key: k}, nil
}

// UseKey makes a key the session's own identity.
func (s *Service) UseKey(configID, keyPath string) (Tree, error) {
	k, err := s.keyAt(keyPath)
	if err != nil {
		return Tree{}, err
	}
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	cfg, err := s.loadTree()
	if err != nil {
		return Tree{}, err
	}
	parts := config.SplitPath(configID)
	var entry *config.Session
	if len(parts) > 0 {
		entry = cfg.Session(parts[:len(parts)-1], parts[len(parts)-1])
	}
	if entry == nil {
		return Tree{}, errf(CodeNotFound, "no session %q", configID)
	}
	entry.Identity = k.Path
	return s.save(cfg)
}

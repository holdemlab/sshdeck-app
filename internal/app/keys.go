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

	"golang.org/x/crypto/ssh"

	"github.com/holdemlab/sshdeck-core/config"
	"github.com/holdemlab/sshdeck-core/session"
	"github.com/holdemlab/sshdeck-core/sshclient"
)

// KeyInfo is a private key the app can use. The private half never leaves Go.
type KeyInfo struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Type        string `json:"type"`        // "ED25519", "RSA", …; "" when the public half is unknown
	Fingerprint string `json:"fingerprint"` // "SHA256:…" or ""
	PublicLine  string `json:"publicLine"`  // authorized_keys line or ""
	Encrypted   bool   `json:"encrypted"`
	Managed     bool   `json:"managed"` // lives in Dir/keys
	Default     bool   `json:"default"` // its path is in Settings.Identities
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

// keys lists the store and then the identities outside it.
func (s *Service) keys() ([]KeyInfo, error) {
	identities := s.currentSettings().Identities
	for i := range identities {
		identities[i] = filepath.Clean(config.ExpandHome(identities[i]))
	}
	out := []KeyInfo{}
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
			out = append(out, k)
		}
	}
	seen := map[string]bool{}
	for _, path := range identities {
		if seen[path] || filepath.Dir(path) == s.keysDir() {
			continue
		}
		seen[path] = true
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
		out = append(out, k)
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
	for _, k := range list {
		if k.Path == path {
			return k, nil
		}
	}
	return KeyInfo{}, errf(CodeNotFound, "no such key")
}

// taken reports whether the store has name or name.pub.
func (s *Service) taken(name string) bool {
	path := filepath.Join(s.keysDir(), name)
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
	if name == "" {
		name = filepath.Base(sshclient.NewKeyPathIn(s.keysDir()))
	}
	if err := checkKeyName(name); err != nil {
		return KeyInfo{}, err
	}
	if s.taken(name) {
		return KeyInfo{}, errKeyExists(name)
	}
	if err := s.makeKeysDir(); err != nil {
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
	return s.importKey(name, []byte(text))
}

// importKey checks and writes a key. s.keyMu is held.
func (s *Service) importKey(name string, data []byte) (KeyInfo, error) {
	if len(data) > MaxKeyFile {
		return KeyInfo{}, invalidField("text", "larger than %d bytes", MaxKeyFile)
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(slices.Clip(data), '\n')
	}
	if _, err := parseKey(data); err != nil {
		return KeyInfo{}, invalidField("text", "not a private key: %v", err)
	}
	if s.taken(name) {
		return KeyInfo{}, errKeyExists(name)
	}
	if err := s.makeKeysDir(); err != nil {
		return KeyInfo{}, err
	}
	if err := writeFile(filepath.Join(s.keysDir(), name), data, 0o600); err != nil {
		return KeyInfo{}, wrap(CodeIO, err)
	}
	return s.added(name)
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

// ImportKeyFile stores a key chosen with the system file picker, so that its
// text never crosses to the page.
func (s *Service) ImportKeyFile() (KeyInfo, error) {
	if s.opts.PickFile == nil {
		return KeyInfo{}, errf(CodeUnsupported, "no file picker")
	}
	path, cleanup, err := s.opts.PickFile()
	if path != "" && cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return KeyInfo{}, wrap(CodeIO, err)
	}
	if path == "" {
		return KeyInfo{}, errf(CodeCanceled, "no file chosen")
	}
	data, err := readLimited(path)
	if err != nil {
		return KeyInfo{}, wrap(CodeIO, err)
	}

	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if name, ok := s.storedCopy(data); ok {
		return s.added(name)
	}
	base := fileKeyName(filepath.Base(path))
	name := base
	for i := 2; i <= 99 && s.taken(name); i++ {
		name = suffixed(base, i)
	}
	return s.importKey(name, data)
}

// DeleteKey removes a key of the store and its default mark.
func (s *Service) DeleteKey(name string) ([]KeyInfo, error) {
	if err := checkKeyName(name); err != nil {
		return nil, err
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	path := filepath.Join(s.keysDir(), name)
	if err := os.Remove(path); errors.Is(err, fs.ErrNotExist) {
		return nil, errf(CodeNotFound, "no key %q", name)
	} else if err != nil {
		return nil, wrap(CodeIO, err)
	}
	if err := os.Remove(path + ".pub"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, wrap(CodeIO, err)
	}
	if err := s.markDefault(path, false); err != nil {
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

// SetKeyDefault offers (or stops offering) a key of the store to every server.
func (s *Service) SetKeyDefault(path string, on bool) ([]KeyInfo, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	k, err := s.keyAt(path)
	if err != nil {
		return nil, err
	}
	if !k.Managed {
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

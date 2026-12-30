package app

// Export and import of the encrypted backup. The file is a fixed header,
// authenticated as additional data, and one XChaCha20-Poly1305 ciphertext of a
// JSON payload; the key is derived from the passphrase with Argon2id.

import (
	"bytes"
	"cmp"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"github.com/holdemlab/sshdeck-core/config"
)

const (
	MaxBackupFile = 8 << 20
	MinBackupPass = 12 // characters
)

const (
	backupMagic   = "SSHDKBAK"
	backupVersion = 1
	backupArgon2  = 1
	backupFormat  = 1
	saltEnd       = 35 // magic, version, kdf, time, memory, threads, 16 bytes of salt
	headerSize    = saltEnd + chacha20poly1305.NonceSizeX
	maxKDFTime    = 10
	maxKDFThreads = 16
	maxKDFMemory  = 262144 // KiB
	keyRef        = "@keys/"
)

// KDFParams are the Argon2id parameters of a written backup.
type KDFParams struct {
	Time, MemoryKiB uint32
	Threads         uint8
}

var defaultKDF = KDFParams{Time: 3, MemoryKiB: 65536, Threads: 4}

// ExportResult says where the backup went.
type ExportResult struct {
	Name         string `json:"name"`
	Saved        bool   `json:"saved"`
	Fetch        string `json:"fetch"`        // "" or the path the platform fetches once
	Keys         int    `json:"keys"`         // private keys inside
	ExternalKeys int    `json:"externalKeys"` // key files outside the app that are not inside
}

// BackupFile is the picked, still encrypted file.
type BackupFile struct {
	Name string `json:"name"`
	Size int    `json:"size"`
}

// BackupPreview is what an unlocked backup holds.
type BackupPreview struct {
	Created      string   `json:"created"`
	Platform     string   `json:"platform"`
	App          string   `json:"app"`
	Folders      int      `json:"folders"`
	Sessions     int      `json:"sessions"`
	KnownHosts   int      `json:"knownHosts"`
	Keys         []string `json:"keys"`        // names of private keys in the file
	MissingKeys  []string `json:"missingKeys"` // stored keys referred to, not in the file and not on this device
	ExternalKeys int      `json:"externalKeys"`
}

// ImportResult is what ImportBackup did.
type ImportResult struct {
	Sessions      int      `json:"sessions"`      // written (replace) or added (merge)
	Renamed       int      `json:"renamed"`       // sessions added under another name
	KnownHosts    int      `json:"knownHosts"`    // lines added
	HostConflicts int      `json:"hostConflicts"` // hosts skipped: another key is trusted here
	Keys          int      `json:"keys"`          // key files written
	MissingKeys   []string `json:"missingKeys"`
	// added sessions that had no jump host and take one set on this device
	JumpFromDevice []string `json:"jumpFromDevice"`
	KeysFolder     string   `json:"keysFolder"` // "" or the folder the keys were unpacked into
}

// BackupFolder is the folder chosen to unpack the keys of a backup into.
type BackupFolder struct {
	Path string `json:"path"`
}

type backupKey struct {
	Name    string `json:"name"`
	Private string `json:"private"`
	Public  string `json:"public"`
}

type backupPayload struct {
	Format     int             `json:"format"`
	App        string          `json:"app"`
	Created    string          `json:"created"`
	Platform   string          `json:"platform"`
	Settings   json.RawMessage `json:"settings"`
	Sessions   string          `json:"sessions"`
	KnownHosts string          `json:"knownHosts"`
	Keys       []backupKey     `json:"keys"`
	KeyBook    []keyEntry      `json:"keyBook"` // keys.yaml; absent in older files
}

// unlocked is a decrypted and checked backup, waiting to be applied.
type unlocked struct {
	payload  backupPayload
	settings Settings
	tree     *config.Config
}

// --- the file ----------------------------------------------------------------

func backupCipher(passphrase string, header []byte, p KDFParams) (cipher.AEAD, error) {
	key := argon2.IDKey([]byte(passphrase), header[19:saltEnd], p.Time, p.MemoryKiB, p.Threads, chacha20poly1305.KeySize)
	defer clear(key)
	return chacha20poly1305.NewX(key)
}

func sealBackup(passphrase string, p KDFParams, plain []byte) ([]byte, error) {
	header := make([]byte, headerSize)
	copy(header, backupMagic)
	header[8], header[9], header[18] = backupVersion, backupArgon2, p.Threads
	binary.BigEndian.PutUint32(header[10:], p.Time)
	binary.BigEndian.PutUint32(header[14:], p.MemoryKiB)
	rand.Read(header[19:]) // salt and nonce; never fails
	aead, err := backupCipher(passphrase, header, p)
	if err != nil {
		return nil, err
	}
	return aead.Seal(slices.Clone(header), header[saltEnd:], plain, header), nil
}

// checkHeader refuses a file before any key is derived from its parameters.
func checkHeader(data []byte) (KDFParams, error) {
	var p KDFParams
	switch {
	case len(data) > MaxBackupFile:
		return p, errf(CodeBackup, "the file is too large for a backup")
	case len(data) < headerSize+chacha20poly1305.Overhead || string(data[:8]) != backupMagic:
		return p, errf(CodeBackup, "not a backup file")
	case data[8] != backupVersion || data[9] != backupArgon2:
		return p, errf(CodeBackup, "this backup version is not supported")
	}
	p = KDFParams{Time: binary.BigEndian.Uint32(data[10:]), MemoryKiB: binary.BigEndian.Uint32(data[14:]), Threads: data[18]}
	if p.Time < 1 || p.Time > maxKDFTime || p.Threads < 1 || p.Threads > maxKDFThreads ||
		p.MemoryKiB < 8*uint32(p.Threads) || p.MemoryKiB > maxKDFMemory {
		return p, errf(CodeBackup, "the backup header is invalid")
	}
	return p, nil
}

// --- the tree ----------------------------------------------------------------

// eachDefaults calls fn for the root, every folder and every session.
func eachDefaults(c *config.Config, fn func(*config.Defaults)) {
	fn(&c.Defaults)
	for _, s := range c.Sessions {
		fn(&s.Defaults)
	}
	var walk func([]*config.Folder)
	walk = func(folders []*config.Folder) {
		for _, f := range folders {
			fn(&f.Defaults)
			for _, s := range f.Sessions {
				fn(&s.Defaults)
			}
			walk(f.Folders)
		}
	}
	walk(c.Folders)
}

// eachSession calls fn for every session with the path of its folder.
func eachSession(c *config.Config, fn func(path []string, s *config.Session)) {
	var walk func([]string, []*config.Folder, []*config.Session)
	walk = func(path []string, folders []*config.Folder, sessions []*config.Session) {
		for _, s := range sessions {
			fn(path, s)
		}
		for _, f := range folders {
			walk(append(slices.Clip(path), f.Name), f.Folders, f.Sessions)
		}
	}
	walk(nil, c.Folders, c.Sessions)
}

func countFolders(folders []*config.Folder) int {
	n := len(folders)
	for _, f := range folders {
		n += countFolders(f.Folders)
	}
	return n
}

func countSessions(c *config.Config) (n int) {
	eachSession(c, func([]string, *config.Session) { n++ })
	return n
}

// encodeTree is sessions.yaml as config.Save writes it.
func encodeTree(c *config.Config) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeTree(text []byte) (*config.Config, error) {
	var c config.Config
	if err := yaml.Unmarshal(text, &c); err != nil {
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// sameSession compares two sessions, their identities as key names them.
func sameSession(a, b *config.Session, key func(string) string) bool {
	x, y := *a, *b
	x.Forwards, y.Forwards = nil, nil
	x.Identity, y.Identity = key(x.Identity), key(y.Identity)
	return reflect.DeepEqual(x, y) && slices.Equal(a.Forwards, b.Forwards)
}

func joinID(path []string, name string) string {
	return strings.Join(append(slices.Clip(path), name), "/")
}

// inherit is child with its unset login values taken from parent.
func inherit(parent, child config.Defaults) config.Defaults {
	child.User = cmp.Or(child.User, parent.User)
	child.Port = cmp.Or(child.Port, parent.Port)
	child.Jump = cmp.Or(child.Jump, parent.Jump)
	child.Identity = cmp.Or(child.Identity, parent.Identity)
	return child
}

// carryLogin writes into the sessions of src the login values they inherit in
// src and would not inherit at the same place in dst. It returns the sessions
// that will take a jump host of dst though they had none: the tree cannot say
// "no jump host".
func carryLogin(dst, src *config.Config, key func(string) string) (fromDevice map[*config.Session]bool) {
	fromDevice = map[*config.Session]bool{}
	var walk func(want, here config.Defaults, have, from []*config.Folder, sessions []*config.Session)
	walk = func(want, here config.Defaults, have, from []*config.Folder, sessions []*config.Session) {
		for _, s := range sessions {
			w := inherit(want, s.Defaults)
			if s.User == "" && w.User != here.User {
				s.User = w.User
			}
			if port := cmp.Or(w.Port, 22); s.Port == 0 && port != cmp.Or(here.Port, 22) {
				s.Port = port
			}
			if s.Jump == "" && w.Jump != here.Jump {
				s.Jump = w.Jump
			}
			if s.Identity == "" && key(w.Identity) != key(here.Identity) {
				s.Identity = w.Identity
			}
			if w.Jump == "" && here.Jump != "" {
				fromDevice[s] = true
			}
		}
		for _, f := range from {
			// A folder missing in dst is created with the settings of src.
			to := f
			if i := slices.IndexFunc(have, func(o *config.Folder) bool { return o.Name == f.Name }); i >= 0 {
				to = have[i]
			}
			// Below a new folder, to is f itself: its subfolders match themselves.
			walk(inherit(want, f.Defaults), inherit(here, to.Defaults), to.Folders, f.Folders, f.Sessions)
		}
	}
	walk(src.Defaults, dst.Defaults, dst.Folders, src.Folders, src.Sessions)
	return fromDevice
}

// rewriteJumps sets every jump from its original text, replacing the sessions
// that are known under another name. A jump that needs none stays as written.
func rewriteJumps(original map[*config.Defaults]string, moved map[string]string) {
	for d, jump := range original {
		hops := strings.Split(jump, ",")
		changed := false
		for i, hop := range hops {
			hops[i] = strings.TrimSpace(hop)
			if to, ok := moved[hops[i]]; ok {
				hops[i], changed = to, true
			}
		}
		d.Jump = jump
		if changed {
			d.Jump = strings.Join(hops, ", ")
		}
	}
}

type fileSession struct {
	path []string
	s    *config.Session
	name string // the name it gets or already has in dst
	new  bool   // added under a numbered name
	have bool   // present in dst
}

// presentName is the name of the session of dst that is f: the same name, or a
// numbered one that src does not use itself, with everything else equal.
func presentName(dst, src *config.Config, f *fileSession, key func(string) string) (string, bool) {
	list := dst.Sessions
	if len(f.path) > 0 {
		folder := dst.FolderAt(f.path)
		if folder == nil {
			return "", false
		}
		list = folder.Sessions
	}
	best, lowest := "", 0
	for _, o := range list {
		number, numbered := 0, false
		if rest, ok := strings.CutPrefix(o.Name, f.s.Name+"-"); ok {
			if n, err := strconv.Atoi(rest); err == nil && n >= 2 && strconv.Itoa(n) == rest {
				number, numbered = n, src.Session(f.path, o.Name) == nil
			}
		}
		if o.Name != f.s.Name && !numbered {
			continue
		}
		as := *f.s
		as.Name = o.Name
		if sameSession(o, &as, key) && (best == "" || number < lowest) {
			best, lowest = o.Name, number
		}
	}
	return best, best != ""
}

// mergeTree adds what src has and dst lacks. No session or folder of dst
// changes; the top level takes login values only while dst has no session. key
// says which identities are the same one.
func mergeTree(dst, src *config.Config, key func(string) string) (added, renamed int, jumpFromDevice []string) {
	if countSessions(dst) == 0 {
		dst.Defaults = inherit(src.Defaults, dst.Defaults)
	}
	fromDevice := carryLogin(dst, src, key)

	original := map[*config.Defaults]string{}
	eachDefaults(src, func(d *config.Defaults) { original[d] = d.Jump })
	var sessions []*fileSession
	eachSession(src, func(path []string, s *config.Session) {
		sessions = append(sessions, &fileSession{path: path, s: s, name: s.Name})
	})

	taken := map[string]bool{} // ids given to renamed sessions
	freeName := func(path []string, base string) string {
		for i := 2; ; i++ {
			name := base + "-" + strconv.Itoa(i)
			if dst.Session(path, name) == nil && src.Session(path, name) == nil && !taken[joinID(path, name)] {
				return name
			}
		}
	}
	rewrite := func() {
		moved := map[string]string{}
		for _, f := range sessions {
			if f.name != f.s.Name {
				moved[joinID(f.path, f.s.Name)] = joinID(f.path, f.name)
			}
		}
		rewriteJumps(original, moved)
	}
	// Whether a session is present depends on where its jump hosts ended up,
	// so match and rewrite until nothing changes. A new name is given only
	// after a round without a new match. The rounds are bounded: jumps in a
	// circle may never settle.
	for round := 0; ; round++ {
		rewrite()

		settling := false
		for _, f := range sessions {
			if f.new {
				continue
			}
			name, have := presentName(dst, src, f, key)
			if !have {
				name = f.s.Name
			}
			settling = settling || name != f.name || have != f.have
			f.name, f.have = name, have
		}
		if settling && round <= len(sessions) {
			continue
		}
		collided := false
		for _, f := range sessions {
			if !f.new && !f.have && dst.Session(f.path, f.s.Name) != nil {
				f.name, f.new, collided = freeName(f.path, f.s.Name), true, true
				taken[joinID(f.path, f.name)] = true
			}
		}
		if !collided && (!settling || round > len(sessions)) {
			break
		}
	}
	rewrite() // the rounds may have run out right after a change

	present := map[*config.Session]*fileSession{}
	for _, f := range sessions {
		present[f.s] = f
	}
	var add func(path []string, folders *[]*config.Folder, list *[]*config.Session, fromF []*config.Folder, fromS []*config.Session)
	add = func(path []string, folders *[]*config.Folder, list *[]*config.Session, fromF []*config.Folder, fromS []*config.Session) {
		for _, s := range fromS {
			f := present[s]
			if f.have {
				continue
			}
			s.Name = f.name
			*list = append(*list, s)
			added++
			if f.new {
				renamed++
			}
			if fromDevice[s] {
				jumpFromDevice = append(jumpFromDevice, joinID(path, s.Name))
			}
		}
		for _, f := range fromF {
			i := slices.IndexFunc(*folders, func(o *config.Folder) bool { return o.Name == f.Name })
			if i < 0 {
				*folders = append(*folders, &config.Folder{Name: f.Name, Defaults: f.Defaults})
				i = len(*folders) - 1
			}
			to := (*folders)[i]
			add(append(slices.Clip(path), f.Name), &to.Folders, &to.Sessions, f.Folders, f.Sessions)
		}
	}
	add(nil, &dst.Folders, &dst.Sessions, src.Folders, src.Sessions)
	return added, renamed, jumpFromDevice
}

// --- stored keys -------------------------------------------------------------

// storedKey returns the name of the key of the store that identity points to.
func (s *Service) storedKey(identity string) (string, bool) {
	path := filepath.Clean(config.ExpandHome(identity))
	name := filepath.Base(path)
	if identity == "" || filepath.Dir(path) != s.keysDir() || checkKeyName(name) != nil {
		return "", false
	}
	return name, true
}

func (s *Service) portable(identity string) string {
	if name, ok := s.storedKey(identity); ok {
		return keyRef + name
	}
	return identity
}

// externalKeys counts the distinct key files outside the app that the tree, the
// settings and the list of files used in place name. A built-in default path
// counts only when the file is there: nobody chose it.
func (s *Service) externalKeys(tree *config.Config, identities []string, book []keyEntry) int {
	seen := map[string]bool{}
	add := func(id string) {
		if _, stored := s.storedKey(id); !stored && id != "" && !strings.HasPrefix(id, keyRef) {
			seen[filepath.Clean(config.ExpandHome(id))] = true
		}
	}
	eachDefaults(tree, func(d *config.Defaults) { add(d.Identity) })
	for _, e := range book {
		if e.Linked {
			add(e.Path)
		}
	}
	defaults := DefaultSettings(s.platform).Identities
	for _, id := range identities {
		if slices.Contains(defaults, id) {
			if _, err := os.Stat(config.ExpandHome(id)); err != nil {
				continue
			}
		}
		add(id)
	}
	return len(seen)
}

// keyRefs lists the stored keys the identities refer to, sorted.
func keyRefs(tree *config.Config, identities []string) []string {
	var names []string
	add := func(id string) {
		if name, ok := strings.CutPrefix(id, keyRef); ok {
			names = append(names, name)
		}
	}
	if tree != nil {
		eachDefaults(tree, func(d *config.Defaults) { add(d.Identity) })
	}
	for _, id := range identities {
		add(id)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (s *Service) hasKey(name string) bool {
	_, err := os.Stat(filepath.Join(s.keysDir(), name))
	return err == nil
}

// storeKeys reads every key of the store. s.keyMu is held.
func (s *Service) storeKeys() ([]backupKey, error) {
	out := []backupKey{}
	entries, err := os.ReadDir(s.keysDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, wrap(CodeIO, err)
	}
	for _, e := range entries {
		if e.IsDir() || checkKeyName(e.Name()) != nil {
			continue
		}
		path := filepath.Join(s.keysDir(), e.Name())
		data, err := readLimited(path)
		if err != nil {
			return nil, wrap(CodeIO, err)
		}
		if _, err := parseKey(data); err != nil || len(data) > MaxKeyFile {
			continue // not a key: the app does not list it either
		}
		pub, err := readLimited(path + ".pub")
		if errors.Is(err, fs.ErrNotExist) {
			pub = nil
		} else if err != nil {
			return nil, wrap(CodeIO, err)
		}
		if len(pub) > MaxKeyFile {
			pub = nil
		}
		out = append(out, backupKey{Name: e.Name(), Private: string(data), Public: string(pub)})
	}
	return out, nil
}

// --- key files outside the app -----------------------------------------------

// readOutsideKey reads a private key file of the user's and its public half.
func readOutsideKey(path string) (k backupKey, ok bool) {
	data, err := readLimited(path)
	if err != nil || len(data) > MaxKeyFile {
		return k, false
	}
	if _, err := parseKey(data); err != nil {
		return k, false
	}
	pub, err := readLimited(path + ".pub")
	if err != nil || len(pub) > MaxKeyFile {
		pub = nil
	}
	return backupKey{Private: string(data), Public: string(pub)}, true
}

// namedIdentities lists what names a key file here: the files used where they
// lie, then the sessions and folders, then the settings.
func namedIdentities(tree *config.Config, identities []string, book []keyEntry) (ids []string) {
	for _, e := range book {
		if e.Linked {
			ids = append(ids, e.Path)
		}
	}
	eachDefaults(tree, func(d *config.Defaults) { ids = append(ids, d.Identity) })
	return append(ids, identities...)
}

// outsideKeys reads the key files outside the app that the list of keys, the
// tree and the settings name, and gives each a name that is free in the store.
// refs maps the path of a file that was read to the reference that stands for
// it. s.keyMu is held.
func (s *Service) outsideKeys(tree *config.Config, identities []string, book []keyEntry) (keys []backupKey, refs map[string]string) {
	refs = map[string]string{}
	used := takenNames(s.keysDir())
	for _, id := range namedIdentities(tree, identities, book) {
		path := filepath.Clean(config.ExpandHome(id))
		if _, stored := s.storedKey(path); stored || refs[path] != "" || strings.HasPrefix(id, keyRef) || !filepath.IsAbs(path) {
			continue
		}
		k, ok := readOutsideKey(path)
		if !ok {
			continue
		}
		base := fileKeyName(filepath.Base(path))
		for i := 1; i <= 99; i++ {
			name := suffixed(base, i)
			if checkKeyName(name) == nil && !used[strings.ToLower(name)] && !s.taken(name) {
				k.Name, used[strings.ToLower(name)], refs[path] = name, true, keyRef+name
				keys = append(keys, k)
				break
			}
		}
	}
	return keys, refs
}

// --- keys this device has ----------------------------------------------------

// knownKey is a key file of this device with the bytes of a key of a backup.
type knownKey struct {
	ref  string // for sessions and settings, as this device writes it
	path string // for keys.yaml
}

// deviceKeys are the private key files this device knows: those of the store,
// the files used where they lie and those sessions and settings name.
type deviceKeys struct {
	private map[string]string // path → private key, without trailing newlines
	first   map[string]string // private key → the first path with it
	written map[string]string // path → the first way it is written here
}

// identity is the same for two identities that are one key: the same text, the
// same file, or known files with the same private key.
func (d deviceKeys) identity(id string) string {
	if id == "" {
		return ""
	}
	path := filepath.Clean(config.ExpandHome(id))
	if private, ok := d.private[path]; ok {
		return "\x00" + private // no path starts so
	}
	return path
}

// deviceKeys reads them; what cannot be read is not known. s.keyMu, s.treeMu
// and s.mu are held.
func (s *Service) deviceKeys() deviceKeys {
	d := deviceKeys{private: map[string]string{}, first: map[string]string{}, written: map[string]string{}}
	tree, err := s.loadTree()
	if err != nil {
		tree = &config.Config{} // "replace" overwrites a broken one; "merge" reports it
	}
	for _, id := range namedIdentities(tree, s.settings.Identities, nil) {
		if path := filepath.Clean(config.ExpandHome(id)); d.written[path] == "" {
			d.written[path] = id
		}
	}
	var paths []string
	entries, _ := os.ReadDir(s.keysDir()) // a store that cannot be listed has no known key
	for _, e := range entries {
		if checkKeyName(e.Name()) == nil {
			paths = append(paths, filepath.Join(s.keysDir(), e.Name()))
		}
	}
	for _, id := range namedIdentities(tree, s.settings.Identities, s.keyBook()) {
		if path := filepath.Clean(config.ExpandHome(id)); filepath.IsAbs(path) {
			paths = append(paths, path)
		}
	}
	for _, path := range paths {
		if k, ok := readOutsideKey(path); ok {
			private := strings.TrimRight(k.Private, "\n")
			d.private[path] = private
			d.first[private] = cmp.Or(d.first[private], path)
		}
	}
	return d
}

// knownKeys finds, by the name in the backup, the keys that need not be written
// into the store because this device has a file with their bytes.
func (s *Service) knownKeys(keys []backupKey, d deviceKeys) map[string]knownKey {
	known := map[string]knownKey{}
	for _, k := range keys {
		private := strings.TrimRight(k.Private, "\n")
		// A store key of the same name goes before another with the same bytes.
		path := filepath.Join(s.keysDir(), k.Name)
		if d.private[path] != private {
			path = d.first[private]
		}
		if path != "" {
			known[k.Name] = knownKey{ref: cmp.Or(d.written[path], path), path: s.portable(path)}
		}
	}
	return known
}

// --- export ------------------------------------------------------------------

// snapshotBackup is the plaintext of a backup, read in one piece.
func (s *Service) snapshotBackup(includeKeys bool) (p backupPayload, external int, err error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	tree, err := s.loadTree()
	if err != nil {
		return p, 0, err
	}
	settings := s.currentSettings()
	eachDefaults(tree, func(d *config.Defaults) { d.Identity = s.portable(d.Identity) })
	for i, id := range settings.Identities {
		settings.Identities[i] = s.portable(id)
	}
	book, err := s.wholeKeyBook()
	if err != nil {
		return p, 0, err
	}
	keys := []backupKey{}
	if includeKeys {
		if keys, err = s.storeKeys(); err != nil {
			return p, 0, err
		}
		outside, refs := s.outsideKeys(tree, settings.Identities, book)
		keys = append(keys, outside...)
		portable := func(id string) string {
			return cmp.Or(refs[filepath.Clean(config.ExpandHome(id))], id)
		}
		eachDefaults(tree, func(d *config.Defaults) { d.Identity = portable(d.Identity) })
		for i, id := range settings.Identities {
			settings.Identities[i] = portable(id)
		}
		for i := range book {
			book[i].Path = portable(book[i].Path)
		}
	}
	external = s.externalKeys(tree, settings.Identities, book) // what is in the file is "@keys/" by now
	sessions, err := encodeTree(tree)
	if err != nil {
		return p, 0, wrap(CodeInternal, err)
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return p, 0, wrap(CodeInternal, err)
	}
	hosts, err := s.readKnownHosts()
	if err != nil {
		return p, 0, err
	}
	return backupPayload{
		Format: backupFormat, App: Version, Created: time.Now().UTC().Format(time.RFC3339), Platform: s.platform,
		Settings: raw, Sessions: string(sessions), KnownHosts: string(hosts), Keys: keys, KeyBook: book,
	}, external, nil
}

// ExportBackup writes the settings, the session tree, the known hosts and,
// when asked, the private keys of the store and the key files outside the app
// that are in use into one encrypted file.
func (s *Service) ExportBackup(passphrase string, includeKeys bool) (ExportResult, error) {
	if utf8.RuneCountInString(passphrase) < MinBackupPass {
		return ExportResult{}, invalidField("passphrase", "at least %d characters", MinBackupPass)
	}
	if s.opts.SaveFile == nil && s.opts.Offer == nil {
		return ExportResult{}, errf(CodeUnsupported, "a file cannot be saved here")
	}
	payload, external, err := s.snapshotBackup(includeKeys)
	if err != nil {
		return ExportResult{}, err
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return ExportResult{}, wrap(CodeInternal, err)
	}
	defer clear(plain)
	params := s.opts.KDF
	if params == (KDFParams{}) {
		params = defaultKDF
	}
	data, err := sealBackup(passphrase, params, plain)
	if err != nil {
		return ExportResult{}, wrap(CodeInternal, err)
	}
	if len(data) > MaxBackupFile {
		return ExportResult{}, errf(CodeInvalid, "the backup would be larger than %d bytes", MaxBackupFile)
	}
	res := ExportResult{
		Name: "sshdeck-backup-" + time.Now().Format("20060102-150405") + ".sshdeck",
		Keys: len(payload.Keys), ExternalKeys: external,
	}
	// No lock is held here: a save dialog may stay open for long.
	if s.opts.SaveFile == nil {
		res.Fetch = s.opts.Offer(res.Name, data)
		return res, nil
	}
	saved, err := s.opts.SaveFile(res.Name, data)
	if err != nil {
		return ExportResult{}, wrap(CodeIO, err)
	}
	if !saved {
		return ExportResult{}, errf(CodeCanceled, "not saved")
	}
	res.Saved = true
	return res, nil
}

// --- import ------------------------------------------------------------------

// setPending replaces the backup that waits for its passphrase or mode.
func (s *Service) setPending(data []byte) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	s.pending, s.opened, s.folder = data, nil, ""
}

// CloseBackup forgets the picked backup and what was decrypted from it.
func (s *Service) CloseBackup() error {
	s.setPending(nil)
	return nil
}

// OpenBackup asks for a backup file and keeps it, still encrypted.
func (s *Service) OpenBackup() (BackupFile, error) {
	if s.opts.PickFile == nil {
		return BackupFile{}, errf(CodeUnsupported, "no file picker")
	}
	s.setPending(nil)
	path, cleanup, err := s.opts.PickFile()
	if path != "" && cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return BackupFile{}, wrap(CodeIO, err)
	}
	if path == "" {
		return BackupFile{}, errf(CodeCanceled, "no file chosen")
	}
	data, err := readBackup(path)
	if err != nil {
		return BackupFile{}, wrap(CodeIO, err)
	}
	if _, err := checkHeader(data); err != nil {
		return BackupFile{}, err
	}
	s.setPending(data)
	return BackupFile{Name: filepath.Base(path), Size: len(data)}, nil
}

// readBackup reads at most MaxBackupFile+1 bytes of a regular file.
func readBackup(path string) ([]byte, error) {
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
	return io.ReadAll(io.LimitReader(f, MaxBackupFile+1))
}

// parseBackup checks a decrypted payload completely.
func (s *Service) parseBackup(plain []byte) (*unlocked, error) {
	bad := func(format string, a ...any) error { return errf(CodeBackup, "invalid backup: "+format, a...) }
	u := &unlocked{settings: DefaultSettings(s.platform)}
	if err := json.Unmarshal(plain, &u.payload); err != nil {
		return nil, bad("%v", err)
	}
	if u.payload.Format != backupFormat {
		return nil, bad("format %d is not supported", u.payload.Format)
	}
	u.settings.Hotkeys = nil       // the file's own, not merged into the defaults
	u.settings.TerminalScheme = "" // likewise: an older file has none
	if err := json.Unmarshal(u.payload.Settings, &u.settings); err != nil {
		return nil, bad("settings: %v", err)
	}
	u.settings.Hotkeys, _ = readHotkeys(u.settings.Hotkeys)
	if u.settings.TerminalScheme == "" {
		u.settings.TerminalScheme = legacyScheme(u.settings.Theme)
	}
	var err error
	if u.settings, err = u.settings.validated(); err != nil {
		return nil, bad("settings: %v", err)
	}
	if u.tree, err = decodeTree([]byte(u.payload.Sessions)); err != nil {
		return nil, bad("sessions: %v", err)
	}
	for _, name := range keyRefs(u.tree, u.settings.Identities) {
		if checkKeyName(name) != nil {
			return nil, bad("a reference to a key with an invalid name")
		}
	}
	seen := map[string]bool{}
	for _, k := range u.payload.Keys {
		switch {
		case checkKeyName(k.Name) != nil || seen[k.Name]:
			return nil, bad("invalid or repeated key name %q", k.Name)
		case len(k.Private) > MaxKeyFile || len(k.Public) > MaxKeyFile:
			return nil, bad("the key %q is too large", k.Name)
		}
		if _, err := parseKey([]byte(k.Private)); err != nil {
			return nil, bad("%q is not a private key", k.Name)
		}
		seen[k.Name] = true
	}
	if len(u.payload.KeyBook) > MaxKeyEntries {
		return nil, bad("more than %d key names", MaxKeyEntries)
	}
	paths := map[string]bool{}
	for i := range u.payload.KeyBook {
		e := &u.payload.KeyBook[i]
		name, store := strings.CutPrefix(e.Path, keyRef)
		if e.Path == "" || paths[e.Path] || (store && checkKeyName(name) != nil) {
			return nil, bad("invalid or repeated key path")
		}
		paths[e.Path] = true
		if e.Name != "" {
			if e.Name, err = checkKeyLabel(e.Name); err != nil {
				return nil, bad("an invalid key name")
			}
		}
	}
	return u, nil
}

func hasEntry(keys []backupKey, name string) bool {
	return slices.ContainsFunc(keys, func(k backupKey) bool { return k.Name == name })
}

// UnlockBackup decrypts the picked file and reports what is in it. Nothing is
// written.
func (s *Service) UnlockBackup(passphrase string) (BackupPreview, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	s.opened, s.folder = nil, ""
	if s.pending == nil {
		return BackupPreview{}, errf(CodeNotFound, "no backup file is open")
	}
	params, err := checkHeader(s.pending)
	if err != nil {
		return BackupPreview{}, err
	}
	aead, err := backupCipher(passphrase, s.pending[:headerSize], params)
	if err != nil {
		return BackupPreview{}, wrap(CodeInternal, err)
	}
	plain, err := aead.Open(nil, s.pending[saltEnd:headerSize], s.pending[headerSize:], s.pending[:headerSize])
	if err != nil {
		return BackupPreview{}, errf(CodePassphrase, "wrong passphrase, or the file is damaged")
	}
	defer clear(plain)
	u, err := s.parseBackup(plain)
	if err != nil {
		return BackupPreview{}, err
	}
	s.opened = u

	p := BackupPreview{
		Created: u.payload.Created, Platform: u.payload.Platform, App: u.payload.App,
		Folders: countFolders(u.tree.Folders), Sessions: countSessions(u.tree),
		KnownHosts: len(hostList([]byte(u.payload.KnownHosts))),
		Keys:       []string{}, MissingKeys: []string{},
		ExternalKeys: s.externalKeys(u.tree, u.settings.Identities, u.payload.KeyBook),
	}
	shown := func(name string) string { return labelOf(u.payload.KeyBook, keyRef+name, name) }
	for _, k := range u.payload.Keys {
		p.Keys = append(p.Keys, shown(k.Name))
	}
	for _, name := range keyRefs(u.tree, u.settings.Identities) {
		if !hasEntry(u.payload.Keys, name) && !s.hasKey(name) {
			p.MissingKeys = append(p.MissingKeys, shown(name))
		}
	}
	return p, nil
}

// takenNames are the key names dir uses, in lower case: Windows and macOS do
// not tell "ID" from "id".
func takenNames(dir string) map[string]bool {
	entries, _ := os.ReadDir(dir) // what cannot be listed is still checked by name
	names := map[string]bool{}
	for _, e := range entries {
		names[strings.TrimSuffix(strings.ToLower(e.Name()), ".pub")] = true
	}
	return names
}

// sshReads are the files OpenSSH reads by itself from ~/.ssh.
var sshReads = []string{"config", "authorized_keys", "authorized_keys2", "known_hosts", "known_hosts2", "environment", "rc"}

// readBySSH reports whether a file of this name could be one of sshReads.
// Windows drops trailing dots.
func readBySSH(name string) bool {
	return slices.ContainsFunc(sshReads, func(n string) bool { return strings.EqualFold(n, strings.TrimRight(name, ".")) })
}

// pemKey is the first PEM block of data, the one that is the key, encoded anew:
// no text around it and only the headers of an encrypted key. "" if there is
// none such.
func pemKey(data []byte) string {
	block, _ := pem.Decode(data)
	if block == nil || !slices.Contains(pemTypes, block.Type) {
		return ""
	}
	headers := map[string]string{}
	if v, ok := block.Headers["Proc-Type"]; ok {
		if v != "4,ENCRYPTED" || !dekInfo.MatchString(block.Headers["DEK-Info"]) {
			return ""
		}
		headers["Proc-Type"], headers["DEK-Info"] = v, block.Headers["DEK-Info"]
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: block.Type, Headers: headers, Bytes: block.Bytes}))
}

var (
	pemTypes = []string{"OPENSSH PRIVATE KEY", "PRIVATE KEY", "RSA PRIVATE KEY", "EC PRIVATE KEY", "DSA PRIVATE KEY"}
	dekInfo  = regexp.MustCompile(`^[A-Za-z0-9-]+,[0-9A-Fa-f]+$`)
)

// publicLine is line written anew if it is one authorized_keys line without
// options, else "".
func publicLine(line string) string {
	line = strings.TrimRight(line, "\r\n")
	if strings.ContainsAny(line, "\r\n") {
		return ""
	}
	key, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) > 0 || !utf8.ValidString(comment) ||
		strings.ContainsFunc(comment, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return ""
	}
	out := strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(key)), "\n")
	if comment != "" {
		out += " " + comment
	}
	return out + "\n"
}

// unpackable are the keys as they may be written into a folder of the user's,
// where other programs read files: the author of a backup chooses no text there.
func unpackable(keys []backupKey) ([]backupKey, error) {
	out := make([]backupKey, len(keys))
	for i, k := range keys {
		private := pemKey([]byte(k.Private))
		if private == "" {
			return nil, errf(CodeBackup, "invalid backup: %q is not a private key that can be unpacked", k.Name)
		}
		out[i] = backupKey{Name: k.Name, Private: private, Public: publicLine(k.Public)}
	}
	return out, nil
}

// planKeys decides where in dir each key of the backup goes: a free name, or
// the name that already holds the same bytes. In a folder the user picked, the
// keys are unpackable ones, compared as such, and no name is one ssh reads.
// s.keyMu is held.
func planKeys(dir string, keys []backupKey, picked bool) (names map[string]string, write []backupKey, err error) {
	names = map[string]string{}
	used := takenNames(dir)
	reserved := map[string]bool{}
	same := func(have []byte, private string) bool {
		if picked {
			return pemKey(have) == private
		}
		return strings.TrimRight(string(have), "\n") == strings.TrimRight(private, "\n")
	}
next:
	for _, k := range keys {
		for i := 1; i <= 99; i++ {
			name := suffixed(k.Name, i)
			lower := strings.ToLower(name)
			if reserved[lower] || checkKeyName(name) != nil || picked && readBySSH(name) {
				continue
			}
			if !takenIn(dir, name) {
				if used[lower] {
					continue // taken under another case
				}
				names[k.Name], reserved[lower] = name, true
				write = append(write, backupKey{Name: name, Private: k.Private, Public: k.Public})
				continue next
			}
			have, err := readLimited(filepath.Join(dir, name))
			if err == nil && same(have, k.Private) {
				names[k.Name], reserved[lower] = name, true
				continue next
			}
		}
		return nil, nil, errKeyExists(k.Name)
	}
	return names, write, nil
}

// mergeKnownHosts appends the host lines of add that have does not know. A
// host that is trusted here with another key of the same type is left alone.
func mergeKnownHosts(have, add []byte) (out []byte, added, conflicts int) {
	keys, types := map[KnownHost]bool{}, map[[2]string]bool{}
	learn := func(h KnownHost) { keys[h], types[[2]string{h.Host, h.Type}] = true, true }
	for _, h := range hostList(have) {
		learn(h)
	}
	out = slices.Clone(have)
	for _, line := range strings.Split(string(add), "\n") {
		h, ok := parseKnownHost(line)
		switch {
		case !ok || keys[h]:
		case types[[2]string{h.Host, h.Type}]:
			conflicts++
		default:
			if len(out) > 0 && out[len(out)-1] != '\n' {
				out = append(out, '\n')
			}
			out = append(append(out, strings.TrimSpace(line)...), '\n')
			added++
			learn(h)
		}
	}
	return out, added, conflicts
}

// networkPath reports a path such as \\server\share: reading it would make the
// device contact whoever a backup names.
func networkPath(path string) bool {
	return len(path) > 1 && strings.ContainsRune(`/\`, rune(path[0])) && strings.ContainsRune(`/\`, rune(path[1]))
}

// mergeKeyBook adds the key names and the files used in place of the backup to
// those of this device, which win. names and written come from planKeys for
// folder, "" being the store, and known are the keys that need no writing. The
// keys unpacked into a folder are listed as used where they lie. s.keyMu is
// held.
func (s *Service) mergeKeyBook(p backupPayload, folder string, names map[string]string, written []backupKey,
	known map[string]knownKey) (book []keyEntry, changed bool, err error) {
	local, err := s.wholeKeyBook()
	if err != nil {
		return nil, false, err
	}
	// A name left behind here does not go to a key that this import creates.
	book = slices.DeleteFunc(slices.Clone(local), func(e keyEntry) bool {
		file, ok := strings.CutPrefix(e.Path, keyRef)
		return ok && folder == "" && hasEntry(written, file)
	})
	for _, e := range p.KeyBook {
		if file, ok := strings.CutPrefix(e.Path, keyRef); ok {
			final, inFile := names[file]
			have, isKnown := known[file]
			switch {
			case isKnown:
				e.Path = have.path
				e.Linked = e.Linked && !strings.HasPrefix(have.path, keyRef)
			case inFile && folder != "":
				e.Path, e.Linked = filepath.Join(folder, final), true
			case inFile:
				e.Path, e.Linked = keyRef+final, false
			case s.hasKey(file):
				e.Linked = false
			default:
				continue
			}
		} else if p.Platform != s.platform || networkPath(e.Path) || !filepath.IsAbs(e.Path) ||
			filepath.Clean(e.Path) != e.Path {
			continue
		}
		if entryAt(book, e.Path) >= 0 {
			continue
		}
		if hasLabel(book, e.Name) {
			e.Name = ""
		}
		if (e.Linked || e.Name != "") && len(book) < MaxKeyEntries {
			book = append(book, e)
		}
	}
	if folder != "" {
		for _, k := range p.Keys {
			path := filepath.Join(folder, names[k.Name])
			if entryAt(book, path) < 0 && len(book) < MaxKeyEntries {
				book = append(book, keyEntry{Path: path, Linked: true})
			}
		}
	}
	return book, !slices.Equal(local, book), nil
}

// change is one file of an import with what it held before.
type change struct {
	path      string
	data, old []byte
	existed   bool
}

func prepare(path string, data []byte) (change, error) {
	old, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return change{path: path, data: data}, nil
	}
	if err != nil {
		return change{}, wrap(CodeIO, err)
	}
	return change{path: path, data: data, old: old, existed: true}, nil
}

func (c change) undo() error {
	if !c.existed {
		return os.Remove(c.path)
	}
	return writeFile(c.path, c.old, 0o600)
}

// createFile writes a new file and never touches an existing one.
func createFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// PickBackupFolder asks for the folder to unpack the keys of the unlocked
// backup into and keeps it: the page never names it.
func (s *Service) PickBackupFolder() (BackupFolder, error) {
	if s.opts.PickFolder == nil {
		return BackupFolder{}, errf(CodeUnsupported, "no folder picker")
	}
	s.backupMu.Lock()
	opened := s.opened
	s.backupMu.Unlock()
	if opened == nil {
		return BackupFolder{}, errf(CodeNotFound, "no unlocked backup")
	}
	path, err := s.opts.PickFolder() // no lock: the dialog may stay open for long

	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	switch {
	case s.opened != opened:
		return BackupFolder{}, errf(CodeNotFound, "no unlocked backup")
	case err != nil:
		return BackupFolder{}, wrap(CodeIO, err)
	case path == "":
		return BackupFolder{}, errf(CodeCanceled, "no folder chosen")
	case !filepath.IsAbs(path):
		return BackupFolder{}, invalidField("folder", "not an absolute path")
	}
	path = filepath.Clean(path)
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return BackupFolder{}, invalidField("folder", "not an existing folder")
	}
	if within(path, s.dir) {
		return BackupFolder{}, invalidField("folder", "inside the app's own folder")
	}
	s.folder = path
	return BackupFolder{Path: path}, nil
}

// within reports whether path is dir or lies below it, whatever links lead
// there.
func within(path, dir string) bool {
	own, err := os.Stat(dir)
	if err != nil {
		return false
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	for {
		if st, err := os.Stat(path); err == nil && os.SameFile(st, own) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// ImportBackup applies the unlocked backup: "merge" adds to what is here,
// "replace" takes the settings and the session tree of the file. Known hosts
// and keys are only ever added: to the store, or with intoFolder to the folder
// of PickBackupFolder. A failed write leaves the earlier state.
func (s *Service) ImportBackup(mode string, intoFolder bool) (ImportResult, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if s.opened == nil {
		return ImportResult{}, errf(CodeNotFound, "no unlocked backup")
	}
	if mode != "merge" && mode != "replace" {
		return ImportResult{}, invalidField("mode", "use merge or replace")
	}
	folder := ""
	if intoFolder && len(s.opened.payload.Keys) > 0 {
		if folder = s.folder; folder == "" {
			return ImportResult{}, errf(CodeNotFound, "no folder is chosen")
		}
	}
	// The content is parsed again, so that a failed attempt can be repeated.
	u := *s.opened
	tree, err := decodeTree([]byte(u.payload.Sessions))
	if err != nil {
		return ImportResult{}, wrap(CodeInternal, err)
	}
	res, err := s.apply(mode, folder, u.payload, u.settings, tree)
	if err != nil {
		return ImportResult{}, err
	}
	s.pending, s.opened, s.folder = nil, nil, ""
	return res, nil
}

// apply prepares every file and then writes them. The keys go into folder, ""
// being the store.
func (s *Service) apply(mode, folder string, p backupPayload, settings Settings, tree *config.Config) (res ImportResult, err error) {
	replace := mode == "replace"
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	target := cmp.Or(folder, s.keysDir())
	device := s.deviceKeys()
	// A picked folder gets every key: the user asked for the files to be there.
	var known map[string]knownKey
	keys := p.Keys
	if folder == "" {
		known = s.knownKeys(keys, device)
		keys = slices.DeleteFunc(slices.Clone(keys), func(k backupKey) bool { _, ok := known[k.Name]; return ok })
	} else if keys, err = unpackable(keys); err != nil {
		return res, err
	}
	names, newKeys, err := planKeys(target, keys, folder != "")
	if err != nil {
		return res, err
	}
	res.Keys, res.MissingKeys, res.JumpFromDevice = len(newKeys), []string{}, []string{}
	res.KeysFolder = folder

	var refs []string
	if replace {
		refs = keyRefs(tree, settings.Identities)
	} else {
		refs = keyRefs(tree, nil)
	}
	for _, name := range refs {
		_, written := names[name]
		if _, ok := known[name]; !ok && !written && !s.hasKey(name) {
			res.MissingKeys = append(res.MissingKeys, labelOf(p.KeyBook, keyRef+name, name))
		}
	}
	local := func(id string) string {
		name, ok := strings.CutPrefix(id, keyRef)
		if !ok {
			return id
		}
		if have, ok := known[name]; ok {
			return have.ref
		}
		if final, ok := names[name]; ok {
			return filepath.Join(target, final)
		}
		return filepath.Join(s.keysDir(), name)
	}
	eachDefaults(tree, func(d *config.Defaults) { d.Identity = local(d.Identity) })

	var changes []change
	add := func(path string, data []byte) error {
		c, err := prepare(path, data)
		if err == nil {
			changes = append(changes, c)
		}
		return err
	}

	book, changed, err := s.mergeKeyBook(p, folder, names, newKeys, known)
	if err != nil {
		return res, err
	}
	if changed {
		data, err := encodeKeyBook(book)
		if err != nil {
			return res, err
		}
		if err := add(s.keyBookPath(), data); err != nil {
			return res, err
		}
	}

	have, err := s.readKnownHosts()
	if err != nil {
		return res, err
	}
	hosts, added, conflicts := mergeKnownHosts(have, []byte(p.KnownHosts))
	res.KnownHosts, res.HostConflicts = added, conflicts
	if added > 0 {
		if err := add(s.knownHostsPath(), hosts); err != nil {
			return res, err
		}
	}

	result, write := tree, true
	if replace {
		res.Sessions = countSessions(tree)
	} else {
		if result, err = s.loadTree(); err != nil {
			return res, err
		}
		before, top := countFolders(result.Folders), result.Defaults
		var jumps []string
		res.Sessions, res.Renamed, jumps = mergeTree(result, tree, device.identity)
		res.JumpFromDevice = append(res.JumpFromDevice, jumps...)
		// A tree nothing changed in keeps its bytes.
		write = res.Sessions > 0 || countFolders(result.Folders) != before || result.Defaults != top
	}
	if write {
		if err := result.Validate(); err != nil {
			return res, wrap(CodeInvalid, err)
		}
		text, err := encodeTree(result)
		if err != nil {
			return res, wrap(CodeInternal, err)
		}
		if err := add(s.sessionsPath(), text); err != nil {
			return res, err
		}
	}

	var next Settings
	if replace {
		next = settings
		foreign := p.Platform != s.platform
		identities := []string{}
		for _, id := range next.Identities {
			// Paths of another platform's files mean nothing here.
			if !foreign || strings.HasPrefix(id, keyRef) {
				identities = append(identities, local(id))
			}
		}
		next.Identities = identities
		if foreign {
			next.UseAgent = DefaultSettings(s.platform).UseAgent
		}
	}

	var created []string
	done := 0
	defer func() {
		if err == nil {
			return
		}
		for _, c := range slices.Backward(changes[:done]) {
			if e := c.undo(); e != nil {
				err = errf(CodeIO, "%v; restoring %s also failed: %v", err, filepath.Base(c.path), e)
			}
		}
		for _, path := range created {
			os.Remove(path)
		}
	}()
	// A chosen folder is never created: it is there, or writing into it fails.
	if folder == "" && len(newKeys) > 0 {
		if err := s.makeKeysDir(); err != nil {
			return res, err
		}
	}
	for _, k := range newKeys {
		path := filepath.Join(target, k.Name)
		if err := createFile(path, []byte(k.Private)); err != nil {
			return res, wrap(CodeIO, err)
		}
		created = append(created, path)
		if k.Public != "" {
			if err := createFile(path+".pub", []byte(k.Public)); err != nil {
				return res, wrap(CodeIO, err)
			}
			created = append(created, path+".pub")
		}
	}
	for _, c := range changes {
		if err := writeFile(c.path, c.data, 0o600); err != nil {
			return res, wrap(CodeIO, err)
		}
		done++
	}
	if replace {
		if err := s.storeSettings(next); err != nil {
			return res, err
		}
		if !next.RememberPasswords {
			s.secrets.Clear()
		}
	}
	return res, nil
}

package app

// keys.yaml holds the names given to keys and the list of key files used where
// they lie. It is read on every use; all writers hold keyMu.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// MaxKeyEntries is the most entries keys.yaml and a backup may hold.
const MaxKeyEntries = 256

const maxKeyLabel = 64 // characters of a shown name

// keyEntry is one line of keys.yaml.
type keyEntry struct {
	Path   string `yaml:"path" json:"path"` // "@keys/<file>" for a key of the store
	Name   string `yaml:"name,omitempty" json:"name"`
	Linked bool   `yaml:"linked,omitempty" json:"linked"` // a file used where it lies
}

type keyBookFile struct {
	Keys []keyEntry `yaml:"keys"`
}

var errKeyBookDamaged = errors.New("damaged entries were dropped")

// checkKeyLabel returns the trimmed name. Only printable characters pass, so
// that nothing in a name can disguise it.
func checkKeyLabel(name string) (string, error) {
	label := strings.TrimSpace(name)
	if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > maxKeyLabel ||
		strings.ContainsFunc(label, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", invalidField("name", "use 1 to %d printable characters", maxKeyLabel)
	}
	return label, nil
}

// loadKeyBook reads keys.yaml. A damaged entry costs only itself: the entries
// are what survived, the error names the problem.
func loadKeyBook(path string) ([]keyEntry, error) {
	out := []keyEntry{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var file keyBookFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return out, err
	}
	var damaged error
	seen := map[string]bool{}
	for _, e := range file.Keys {
		if file, store := strings.CutPrefix(e.Path, keyRef); store {
			if checkKeyName(file) != nil || e.Linked {
				damaged = errKeyBookDamaged
				continue
			}
		} else if !filepath.IsAbs(e.Path) || filepath.Clean(e.Path) != e.Path {
			damaged = errKeyBookDamaged
			continue
		}
		if e.Name != "" {
			label, err := checkKeyLabel(e.Name)
			if err != nil || label != e.Name {
				damaged = errKeyBookDamaged
			}
			e.Name = label
		}
		if seen[e.Path] || (!e.Linked && e.Name == "") || len(out) == MaxKeyEntries {
			damaged = errKeyBookDamaged
			continue
		}
		seen[e.Path] = true
		out = append(out, e)
	}
	return out, damaged
}

// wholeKeyBook is keyBook for a caller that writes keys.yaml or needs all of it:
// a file that is there but cannot be read would lose what it holds.
func (s *Service) wholeKeyBook() ([]keyEntry, error) {
	entries, err := loadKeyBook(s.keyBookPath())
	var unread *fs.PathError
	if errors.As(err, &unread) {
		return nil, wrap(CodeIO, err)
	}
	return entries, nil
}

// keyBook is what keys.yaml holds; a problem with it was reported at the start.
func (s *Service) keyBook() []keyEntry {
	entries, _ := loadKeyBook(s.keyBookPath())
	return entries
}

func encodeKeyBook(entries []keyEntry) ([]byte, error) {
	data, err := yaml.Marshal(keyBookFile{entries})
	if err != nil {
		return nil, wrap(CodeInternal, err)
	}
	return data, nil
}

// storeKeyBook replaces keys.yaml. s.keyMu is held.
func (s *Service) storeKeyBook(entries []keyEntry) error {
	data, err := encodeKeyBook(entries)
	if err != nil {
		return err
	}
	if err := writeFile(s.keyBookPath(), data, 0o600); err != nil {
		return wrap(CodeIO, err)
	}
	return nil
}

func entryAt(entries []keyEntry, path string) int {
	return slices.IndexFunc(entries, func(e keyEntry) bool { return e.Path == path })
}

// hasLabel reports whether an entry has the name, ignoring case.
func hasLabel(entries []keyEntry, name string) bool {
	return slices.ContainsFunc(entries, func(e keyEntry) bool { return e.Name != "" && strings.EqualFold(e.Name, name) })
}

// labelOf is the name stored for path, else fallback.
func labelOf(entries []keyEntry, path, fallback string) string {
	if i := entryAt(entries, path); i >= 0 && entries[i].Name != "" {
		return entries[i].Name
	}
	return fallback
}

// nameEntry sets the name of the entry for path, adding one if there is none.
func nameEntry(entries []keyEntry, path, name string, linked bool) ([]keyEntry, error) {
	i := entryAt(entries, path)
	if i < 0 {
		if len(entries) >= MaxKeyEntries {
			return nil, invalidField("keys", "at most %d named keys", MaxKeyEntries)
		}
		i, entries = len(entries), append(entries, keyEntry{Path: path})
	}
	entries[i].Name = name
	entries[i].Linked = entries[i].Linked || linked
	return entries, nil
}

// forgetKey removes the entries of a key, writing only when there is one. A
// listed file inside the store has its path written out. s.keyMu is held.
func (s *Service) forgetKey(path string) error {
	entries, err := s.wholeKeyBook()
	if err != nil {
		return err
	}
	n, stored := len(entries), s.portable(path)
	entries = slices.DeleteFunc(entries, func(e keyEntry) bool { return e.Path == path || e.Path == stored })
	if len(entries) == n {
		return nil
	}
	return s.storeKeyBook(entries)
}

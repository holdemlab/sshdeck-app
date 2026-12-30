package app

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"unicode/utf8"
)

// MaxSchemeFile is the largest colour file that is taken, in bytes.
const MaxSchemeFile = MaxKeyFile

// SchemeFile is a picked colour file, still unparsed.
type SchemeFile struct {
	Name string `json:"name"` // base name
	Text string `json:"text"`
}

// SavedFile says where a file of the page went.
type SavedFile struct {
	Name  string `json:"name"`
	Saved bool   `json:"saved"`
	Fetch string `json:"fetch"` // "" or the path the platform fetches once
}

var unsafeInFileName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// ImportSchemeFile reads a colour file chosen with the system file picker. The
// page parses it; nothing is stored.
func (s *Service) ImportSchemeFile() (SchemeFile, error) {
	var none SchemeFile
	if s.opts.PickFile == nil {
		return none, errf(CodeUnsupported, "no file picker")
	}
	path, cleanup, err := s.opts.PickFile()
	if path != "" && cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return none, wrap(CodeIO, err)
	}
	if path == "" {
		return none, errf(CodeCanceled, "no file chosen")
	}
	data, err := readLimited(path) // one byte more than MaxKeyFile at most
	if err != nil {
		return none, wrap(CodeIO, err)
	}
	if len(data) > MaxSchemeFile || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return none, invalidField("file", "a text file of at most %d bytes", MaxSchemeFile)
	}
	return SchemeFile{Name: filepath.Base(path), Text: string(data)}, nil
}

// ExportScheme saves a scheme as a kitty .conf file. The bytes are made here,
// from a scheme that is valid as a custom one; its id does not matter.
func (s *Service) ExportScheme(v TermScheme) (SavedFile, error) {
	var none SavedFile
	v.ID = "user-1"
	colors, err := validScheme(v, map[string]bool{})
	if err != nil {
		return none, invalidField("scheme", "a scheme needs a name, dark or light and %d colours #rrggbb", len(schemeKeys))
	}
	if s.opts.SaveFile == nil && s.opts.Offer == nil {
		return none, errf(CodeUnsupported, "a file cannot be saved here")
	}
	data := fmt.Appendf(nil, "## name: %s\n\n", v.Name)
	for _, key := range schemeKeys {
		data = fmt.Appendf(data, "%s %s\n", key, colors[key])
	}
	res := SavedFile{Name: unsafeInFileName.ReplaceAllString(v.Name, "_") + ".conf"}
	if s.opts.SaveFile == nil {
		res.Fetch = s.opts.Offer(res.Name, data)
		return res, nil
	}
	saved, err := s.opts.SaveFile(res.Name, data)
	if err != nil {
		return none, wrap(CodeIO, err)
	}
	if !saved {
		return none, errf(CodeCanceled, "not saved")
	}
	res.Saved = true
	return res, nil
}

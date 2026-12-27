package app

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/holdemlab/sshdeck-core/config"
	"github.com/holdemlab/sshdeck-core/tunnel"
)

// Defaults are the inheritable settings of an entry, as written on it.
type Defaults struct {
	User     string `json:"user"`
	Port     int    `json:"port"`
	Jump     string `json:"jump"`
	Identity string `json:"identity"`
	Color    string `json:"color"`
}

// SessionNode is a session of the tree.
type SessionNode struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Path      []string `json:"path"`
	Host      string   `json:"host"`
	Defaults  Defaults `json:"defaults"`
	Command   string   `json:"command"`
	Forwards  []string `json:"forwards"`
	Note      string   `json:"note"`
	Target    string   `json:"target"` // resolved "user@host:port"
	Color     string   `json:"color"`  // resolved
	JumpUsers int      `json:"jumpUsers"`
}

// FolderNode is a folder of the tree; the root has no name.
type FolderNode struct {
	Name      string        `json:"name"`
	Path      []string      `json:"path"`
	Defaults  Defaults      `json:"defaults"`
	Color     string        `json:"color"`
	Collapsed bool          `json:"collapsed"`
	JumpUsers int           `json:"jumpUsers"`
	Folders   []FolderNode  `json:"folders"`
	Sessions  []SessionNode `json:"sessions"`
}

// Tree is sessions.yaml as the page shows it.
type Tree struct {
	Root  FolderNode `json:"root"`
	Error string     `json:"error"` // sessions.yaml could not be loaded; Root is then empty
}

// SessionEdit creates (OldID "") or changes a session.
type SessionEdit struct {
	OldID    string   `json:"oldId"`
	Folder   string   `json:"folder"` // "" is the top level; missing folders are created
	Name     string   `json:"name"`
	Host     string   `json:"host"`
	User     string   `json:"user"`
	Port     int      `json:"port"` // 0 inherits
	Jump     string   `json:"jump"`
	Identity string   `json:"identity"`
	Color    string   `json:"color"`
	Command  string   `json:"command"`
	Forwards []string `json:"forwards"`
	Note     string   `json:"note"`
}

// FolderEdit creates (OldPath "") or changes a folder. Its user, port, jump
// host and key are not edited here and stay as they are.
type FolderEdit struct {
	OldPath string `json:"oldPath"`
	Name    string `json:"name"` // path from the top level, "/"-separated
	Color   string `json:"color"`
}

func toDefaults(d config.Defaults) Defaults {
	return Defaults{User: d.User, Port: d.Port, Jump: d.Jump, Identity: d.Identity, Color: d.Color}
}

// markName is the colour to draw: "none" only stops inheritance.
func markName(color string) string {
	if color == "none" {
		return ""
	}
	return color
}

func emptyRoot() FolderNode {
	return FolderNode{Path: []string{}, Folders: []FolderNode{}, Sessions: []SessionNode{}}
}

func folderNode(cfg *config.Config, collapsed []string, name string, path []string, own config.Defaults,
	folders []*config.Folder, sessions []*config.Session) FolderNode {
	id := strings.Join(path, "/")
	n := FolderNode{
		Name: name, Path: append([]string{}, path...), Defaults: toDefaults(own),
		Color:   markName(cfg.FolderDefaults(path).Color),
		Folders: []FolderNode{}, Sessions: []SessionNode{},
	}
	if len(path) > 0 {
		n.Collapsed = slices.Contains(collapsed, id)
		n.JumpUsers = cfg.JumpUsers(id, true)
	}
	for _, f := range folders {
		n.Folders = append(n.Folders, folderNode(cfg, collapsed, f.Name, append(n.Path[:len(n.Path):len(n.Path)], f.Name),
			f.Defaults, f.Folders, f.Sessions))
	}
	for _, s := range sessions {
		r, err := cfg.Resolve(path, s)
		if err != nil {
			continue // the path was walked from this very tree
		}
		target := r.Host
		if r.User != "" {
			target = r.User + "@" + target
		}
		if r.Port != 0 && r.Port != 22 {
			target += ":" + strconv.Itoa(r.Port)
		}
		n.Sessions = append(n.Sessions, SessionNode{
			ID: r.ID(), Name: s.Name, Path: append([]string{}, path...), Host: s.Host,
			Defaults: toDefaults(s.Defaults), Command: s.Command,
			Forwards: append([]string{}, s.Forwards...), Note: s.Note,
			Target: target, Color: markName(r.Color), JumpUsers: cfg.JumpUsers(r.ID(), false),
		})
	}
	return n
}

// convert turns a loaded config into the page's tree.
func (s *Service) convert(cfg *config.Config) Tree {
	// A broken state file only loses which folders were folded.
	st, _ := config.LoadState(s.statePath())
	return Tree{Root: folderNode(cfg, st.Collapsed, "", []string{}, cfg.Defaults, cfg.Folders, cfg.Sessions)}
}

// loadTree reads sessions.yaml.
func (s *Service) loadTree() (*config.Config, error) {
	cfg, err := config.Load(s.sessionsPath())
	if err != nil {
		return nil, wrap(CodeConfig, err)
	}
	return cfg, nil
}

// Tree returns the session tree; a load failure is reported inside it.
func (s *Service) Tree() (Tree, error) {
	cfg, err := config.Load(s.sessionsPath())
	if err != nil {
		return Tree{Root: emptyRoot(), Error: err.Error()}, nil
	}
	return s.convert(cfg), nil
}

// save validates and writes the tree. s.treeMu is held.
func (s *Service) save(cfg *config.Config) (Tree, error) {
	if err := cfg.Validate(); err != nil {
		return Tree{}, wrap(CodeInvalid, err)
	}
	if err := config.Save(s.sessionsPath(), cfg); err != nil {
		return Tree{}, wrap(CodeIO, err)
	}
	return s.convert(cfg), nil
}

// entry checks the fields sessions and folders share.
func entryName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalidField("name", "is required")
	}
	if strings.Contains(name, "/") {
		return "", invalidField("name", "must not contain /")
	}
	return name, nil
}

func checkPort(port int) error {
	if port < 0 || port > 65535 {
		return invalidField("port", "must be between 0 and 65535")
	}
	return nil
}

func checkColor(color string) (string, error) {
	c, ok := config.NormalizeColor(color)
	if !ok {
		return "", invalidField("color", "not a colour: %q", color)
	}
	return c, nil
}

// SaveSession creates, edits or moves a session.
func (s *Service) SaveSession(e SessionEdit) (Tree, error) {
	name, err := entryName(e.Name)
	if err != nil {
		return Tree{}, err
	}
	host := strings.TrimSpace(e.Host)
	if host == "" {
		return Tree{}, invalidField("host", "is required")
	}
	if err := checkPort(e.Port); err != nil {
		return Tree{}, err
	}
	color, err := checkColor(e.Color)
	if err != nil {
		return Tree{}, err
	}
	var forwards []string
	for _, f := range e.Forwards {
		if f = strings.TrimSpace(f); f == "" {
			continue
		}
		if _, err := tunnel.Parse(f); err != nil {
			return Tree{}, invalidField("forwards", "%q: %v", f, err)
		}
		forwards = append(forwards, f)
	}

	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	cfg, err := s.loadTree()
	if err != nil {
		return Tree{}, err
	}
	newPath := config.SplitPath(e.Folder)
	newID := strings.Join(append(slices.Clone(newPath), name), "/")

	var old *config.Session
	var oldPath []string
	var oldID string
	if e.OldID != "" {
		parts := config.SplitPath(e.OldID)
		if len(parts) > 0 {
			oldPath = parts[:len(parts)-1]
			old = cfg.Session(oldPath, parts[len(parts)-1])
			oldID = strings.Join(parts, "/")
		}
		if old == nil {
			return Tree{}, errf(CodeNotFound, "no session %q", e.OldID)
		}
	}
	if other := cfg.Session(newPath, name); other != nil && other != old {
		return Tree{}, errf(CodeExists, "a session %q already exists there", name)
	}

	entry := &config.Session{
		Name: name, Host: host,
		Defaults: config.Defaults{
			User: strings.TrimSpace(e.User), Port: e.Port, Jump: strings.TrimSpace(e.Jump),
			Identity: strings.TrimSpace(e.Identity), Color: color,
		},
		Command: strings.TrimSpace(e.Command), Forwards: forwards, Note: e.Note,
	}
	replace := ""
	if old != nil {
		entry.Fill = old.Fill
		if slices.Equal(oldPath, newPath) {
			replace = old.Name
		} else if err := cfg.Delete(oldPath, old.Name); err != nil {
			return Tree{}, wrap(CodeInternal, err)
		}
	}
	if err := cfg.Put(newPath, replace, entry); err != nil {
		return Tree{}, wrap(CodeInvalid, err)
	}
	if old != nil && oldID != newID {
		cfg.RenameRefs(oldID, newID, false)
	}
	tree, err := s.save(cfg)
	if err != nil {
		return Tree{}, err
	}
	if old != nil && oldID != newID {
		s.renamed(oldID, newID, false)
	}
	return tree, nil
}

// DeleteSession removes a session from the tree. Running ones go on.
func (s *Service) DeleteSession(id string) (Tree, error) {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	cfg, err := s.loadTree()
	if err != nil {
		return Tree{}, err
	}
	parts := config.SplitPath(id)
	if len(parts) == 0 || cfg.Session(parts[:len(parts)-1], parts[len(parts)-1]) == nil {
		return Tree{}, errf(CodeNotFound, "no session %q", id)
	}
	if err := cfg.Delete(parts[:len(parts)-1], parts[len(parts)-1]); err != nil {
		return Tree{}, wrap(CodeInternal, err)
	}
	return s.save(cfg)
}

// SaveFolder creates, edits or moves a folder.
func (s *Service) SaveFolder(e FolderEdit) (Tree, error) {
	newPath := config.SplitPath(e.Name)
	if len(newPath) == 0 {
		return Tree{}, invalidField("name", "is required")
	}
	color, err := checkColor(e.Color)
	if err != nil {
		return Tree{}, err
	}

	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	cfg, err := s.loadTree()
	if err != nil {
		return Tree{}, err
	}
	newID := strings.Join(newPath, "/")
	if e.OldPath == "" {
		if cfg.FolderAt(newPath) != nil {
			return Tree{}, errf(CodeExists, "the folder %q already exists", newID)
		}
		if err := cfg.AddFolder(newPath, config.Defaults{Color: color}); err != nil {
			return Tree{}, wrap(CodeInvalid, err)
		}
		return s.save(cfg)
	}
	oldPath := config.SplitPath(e.OldPath)
	folder := cfg.FolderAt(oldPath)
	if folder == nil {
		return Tree{}, errf(CodeNotFound, "no folder %q", e.OldPath)
	}
	oldID := strings.Join(oldPath, "/")
	if oldID != newID && cfg.FolderAt(newPath) != nil {
		return Tree{}, errf(CodeExists, "the folder %q already exists", newID)
	}
	d := folder.Defaults
	d.Color = color
	if err := cfg.UpdateFolder(oldPath, newPath, d); err != nil {
		return Tree{}, wrap(CodeInvalid, err)
	}
	tree, err := s.save(cfg)
	if err != nil {
		return Tree{}, err
	}
	if oldID != newID {
		s.renamed(oldID, newID, true)
	}
	return tree, nil
}

// DeleteFolder removes a folder with everything inside.
func (s *Service) DeleteFolder(path string) (Tree, error) {
	parts := config.SplitPath(path)
	if len(parts) == 0 {
		return Tree{}, invalidField("path", "is required")
	}
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	cfg, err := s.loadTree()
	if err != nil {
		return Tree{}, err
	}
	if cfg.FolderAt(parts) == nil {
		return Tree{}, errf(CodeNotFound, "no folder %q", path)
	}
	if err := cfg.DeleteFolder(parts); err != nil {
		return Tree{}, wrap(CodeInternal, err)
	}
	return s.save(cfg)
}

// SetCollapsed remembers whether a folder is folded.
func (s *Service) SetCollapsed(path string, collapsed bool) error {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	st, _ := config.LoadState(s.statePath()) // a broken state file is replaced
	st.Collapsed = slices.DeleteFunc(st.Collapsed, func(p string) bool { return p == path })
	if collapsed {
		st.Collapsed = append(st.Collapsed, path)
	}
	if err := config.SaveState(s.statePath(), st); err != nil {
		return wrap(CodeIO, err)
	}
	return nil
}

func isEmpty(cfg *config.Config) bool { return len(cfg.Folders) == 0 && len(cfg.Sessions) == 0 }

// importOffer is the path ImportSessions would read with a useful result.
func (s *Service) importOffer() string {
	if s.platform != "linux" || s.opts.ImportPath == "" {
		return ""
	}
	if own, err := s.loadTree(); err != nil || !isEmpty(own) {
		return ""
	}
	if src, err := config.Load(s.opts.ImportPath); err != nil || isEmpty(src) {
		return ""
	}
	return s.opts.ImportPath
}

// ImportSessions copies sshdeck's session tree into the app's empty one. The
// source is only read.
func (s *Service) ImportSessions() (Tree, error) {
	if s.platform != "linux" || s.opts.ImportPath == "" {
		return Tree{}, errf(CodeUnsupported, "import is not available here")
	}
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	own, err := s.loadTree()
	if err != nil {
		return Tree{}, err
	}
	if !isEmpty(own) {
		return Tree{}, errf(CodeExists, "the session tree is not empty")
	}
	// config.Load takes a missing file for an empty tree.
	if _, err := os.Stat(s.opts.ImportPath); errors.Is(err, fs.ErrNotExist) {
		return Tree{}, wrap(CodeConfig, err)
	}
	src, err := config.Load(s.opts.ImportPath)
	if err != nil {
		return Tree{}, wrap(CodeConfig, err)
	}
	return s.save(src)
}

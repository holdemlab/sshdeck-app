package app

import (
	"context"
	"os/exec"
	"path"
	"strings"

	"github.com/holdemlab/sshdeck-core/config"
	"github.com/holdemlab/sshdeck-core/session"
	"github.com/holdemlab/sshdeck-core/tunnel"
)

// Prompt is a question of a connecting session.
type Prompt struct {
	ID   uint64 `json:"id"`
	Text string `json:"text"`
	Echo bool   `json:"echo"`
	Kind string `json:"kind"` // "hostkey" | "secret" | "text"
}

// SessionInfo is a snapshot of a session. Field order is the JSON order.
type SessionInfo struct {
	ID       uint64  `json:"id"`
	Kind     string  `json:"kind"`     // "shell" | "tunnel" | "local"
	Name     string  `json:"name"`     // the session's own name; "local" for a local shell
	ConfigID string  `json:"configId"` // tree id it was opened from; "" for local
	State    string  `json:"state"`    // "connecting" | "connected" | "closed"
	Reason   string  `json:"reason"`
	Route    string  `json:"route"`
	Cols     int     `json:"cols"`
	Rows     int     `json:"rows"`
	Offset   uint64  `json:"offset"`
	ConnFrom uint64  `json:"connFrom"` // offset at which the newest connection attempt begins
	Att      uint64  `json:"att"`      // current attachment number; 0 when detached
	Color    string  `json:"color"`    // colour of the tree entry at open time
	Prompt   *Prompt `json:"prompt"`   // null when none
	Parent   uint64  `json:"parent"`   // of an editor: its session; 0 otherwise
}

// meta is what the app knows about a session beyond the core. Guarded by
// Service.sessMu.
type meta struct {
	configID string
	name     string
	color    string
	att      *attachment        // nil while detached
	connFrom uint64             // output offset at the last Reconnect
	cleared  uint64             // output below this is not replayed
	find     context.CancelFunc // ends the running file search; nil without one
	parent   session.ID         // of an editor: the session it was opened from
}

func (m *meta) retire() {
	if m.att != nil {
		m.att.retire()
		m.att = nil
	}
}

func (m *meta) info(i session.Info) SessionInfo {
	var att uint64
	if m.att != nil {
		att = m.att.n
	}
	kind := "shell"
	switch i.Kind {
	case session.KindTunnelOnly:
		kind = "tunnel"
	case session.KindLocal:
		kind = "local"
	case session.KindCommand:
		kind = "editor"
	}
	out := SessionInfo{
		ID: uint64(i.ID), Kind: kind, Name: m.name, ConfigID: m.configID,
		State: i.State.String(), Reason: i.Reason, Route: i.Route, Cols: i.Cols, Rows: i.Rows,
		Offset: i.Offset, ConnFrom: m.connFrom, Att: att, Color: m.color,
		Parent: uint64(i.Parent),
	}
	if i.Prompt != nil {
		out.Prompt = toPrompt(*i.Prompt)
	}
	return out
}

func toPrompt(p session.Prompt) *Prompt {
	kind := "text"
	switch {
	case p.Echo && strings.Contains(p.Text, "SHA256:"):
		kind = "hostkey"
	case !p.Echo:
		kind = "secret"
	}
	return &Prompt{ID: p.ID, Text: p.Text, Echo: p.Echo, Kind: kind}
}

// stateInfo builds the SessionInfo of a state event of attachment att.
func (s *Service) stateInfo(id session.ID, i session.Info, att uint64) (SessionInfo, bool) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	m := s.meta[id]
	if m == nil {
		return SessionInfo{}, false
	}
	out := m.info(i)
	out.Att = att
	return out, true
}

func errNoSession() error { return coreError(session.ErrNotFound, CodeNotFound) }

// info is the current snapshot of one session.
func (s *Service) info(id session.ID) (SessionInfo, error) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	m := s.meta[id]
	if m == nil {
		return SessionInfo{}, errNoSession()
	}
	i, err := s.mgr.Info(id)
	if err != nil {
		return SessionInfo{}, coreError(err, CodeInternal)
	}
	return m.info(i), nil
}

// publicForwards describes the specs that would listen beyond this computer.
func publicForwards(specs []string) []string {
	var out []string
	for _, text := range specs {
		if sp, err := tunnel.Parse(text); err == nil && isPublic(sp) {
			out = append(out, sp.Describe())
		}
	}
	return out
}

// spec builds the core's Spec of a tree entry.
func (s *Service) spec(cfg *config.Config, target config.Resolved, tunnelOnly bool) (session.Spec, error) {
	spec, err := session.NewSpec(cfg, target, s.coreSettings(), tunnelOnly)
	if err != nil {
		return session.Spec{}, wrap(CodeInvalid, err)
	}
	return spec, nil
}

// register opens spec and records what the app knows about it.
func (s *Service) register(spec session.Spec, m *meta) (SessionInfo, error) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	id, err := s.mgr.Open(spec, nil)
	if err != nil {
		return SessionInfo{}, coreError(err, CodeInternal)
	}
	s.meta[id] = m
	i, err := s.mgr.Info(id)
	if err != nil {
		return SessionInfo{}, coreError(err, CodeInternal)
	}
	return m.info(i), nil
}

// Connect opens a session of the tree. The page attaches next.
func (s *Service) Connect(configID string, tunnelOnly, allowPublic bool) (SessionInfo, error) {
	cfg, err := s.loadTree()
	if err != nil {
		return SessionInfo{}, err
	}
	target, ok := cfg.Find(configID)
	if !ok {
		return SessionInfo{}, errf(CodeNotFound, "no session %q", configID)
	}
	spec, err := s.spec(cfg, target, tunnelOnly)
	if err != nil {
		return SessionInfo{}, err
	}
	if public := publicForwards(spec.Forwards); len(public) > 0 && !allowPublic {
		return SessionInfo{}, errf(CodeConfirmPublic, "%s", strings.Join(public, ", "))
	}
	return s.register(spec, &meta{configID: target.ID(), name: target.Name, color: markName(target.Color)})
}

// OpenLocal opens a shell on this computer.
func (s *Service) OpenLocal() (SessionInfo, error) {
	spec := session.Spec{Kind: session.KindLocal, Name: "local", Settings: s.coreSettings()}
	if shell := s.currentSettings().Shell; shell != "auto" {
		// No silent fallback: a shell that is not installed is said so.
		if _, err := exec.LookPath(shell); err != nil {
			return SessionInfo{}, errf(CodeNotFound, "the shell %q is not installed", shell)
		}
		spec.Command = shell
	}
	return s.register(spec, &meta{name: "local"})
}

// Sessions lists the sessions in ascending id order.
func (s *Service) Sessions() ([]SessionInfo, error) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	out := []SessionInfo{}
	for _, i := range s.mgr.List() {
		if m := s.meta[i.ID]; m != nil {
			out = append(out, m.info(i))
		}
	}
	return out, nil
}

// Write sends input to the shell.
func (s *Service) Write(id uint64, data string) error {
	if len(data) > MaxWrite {
		return errf(CodeInvalid, "data: more than %d bytes", MaxWrite)
	}
	return coreError(s.mgr.Write(session.ID(id), []byte(data)), CodeIO)
}

// Resize changes the terminal size.
func (s *Service) Resize(id uint64, cols, rows int) error {
	return coreError(s.mgr.Resize(session.ID(id), cols, rows), CodeInternal)
}

// Answer answers the pending prompt.
func (s *Service) Answer(id, prompt uint64, text string) error {
	return coreError(s.mgr.Answer(session.ID(id), prompt, text), CodeInternal)
}

// CancelPrompt ends the connection attempt that asked.
func (s *Service) CancelPrompt(id, prompt uint64) error {
	return coreError(s.mgr.CancelPrompt(session.ID(id), prompt), CodeInternal)
}

// Reconnect connects a closed session again, following its tree entry if that
// still exists.
func (s *Service) Reconnect(id uint64) (SessionInfo, error) {
	current, err := s.info(session.ID(id))
	if err != nil {
		return SessionInfo{}, err
	}
	var update *session.Spec
	var color string
	if current.ConfigID != "" {
		cfg, err := s.loadTree()
		if err != nil {
			return SessionInfo{}, err
		}
		if target, ok := cfg.Find(current.ConfigID); ok {
			spec, err := s.spec(cfg, target, current.Kind == "tunnel")
			if err != nil {
				return SessionInfo{}, err
			}
			update, color = &spec, markName(target.Color)
		}
	}
	if err := s.reconnect(session.ID(id), update, color, current.ConfigID); err != nil {
		return SessionInfo{}, err
	}
	return s.info(session.ID(id))
}

// reconnect records what is new with the connection under the lock that state
// events take, so that none of the new attempt shows the old values.
func (s *Service) reconnect(id session.ID, update *session.Spec, color, configID string) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	// A closed session takes no more output, so this is where the next starts.
	before, err := s.mgr.Info(id)
	if err != nil {
		return coreError(err, CodeInternal)
	}
	if err := s.mgr.Reconnect(id, update); err != nil {
		return coreError(err, CodeInternal)
	}
	if m := s.meta[id]; m != nil {
		m.connFrom = before.Offset
		if update != nil {
			m.color, m.name = color, path.Base(configID)
		}
	}
	return nil
}

// ClearOutput forgets the output of a session below offset for pages that
// attach later. It never moves back and never beyond the output produced.
func (s *Service) ClearOutput(id, offset uint64) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	m := s.meta[session.ID(id)]
	if m == nil {
		return errNoSession()
	}
	i, err := s.mgr.Info(session.ID(id))
	if err != nil {
		return coreError(err, CodeInternal)
	}
	m.cleared = max(m.cleared, min(offset, i.Offset))
	return nil
}

// Disconnect ends the connection; the session stays listed and attached.
func (s *Service) Disconnect(id uint64) (SessionInfo, error) {
	_ = s.CancelFindFiles(id) // ended by the user, not lost
	s.closeEditors(session.ID(id))
	if err := s.mgr.Close(session.ID(id)); err != nil {
		return SessionInfo{}, coreError(err, CodeInternal)
	}
	return s.info(session.ID(id))
}

// CloseSession disconnects and forgets a session.
func (s *Service) CloseSession(id uint64) error {
	s.sessMu.Lock()
	m := s.meta[session.ID(id)]
	if m != nil {
		m.stopFind()
		m.retire()
		delete(s.meta, session.ID(id))
	}
	s.sessMu.Unlock()
	if m == nil {
		return errNoSession()
	}
	s.closeEditors(session.ID(id))
	return coreError(s.mgr.Remove(session.ID(id)), CodeInternal)
}

// renamed rewrites the tree ids of running sessions after a session (folder
// false) or a folder was renamed or moved.
func (s *Service) renamed(oldID, newID string, folder bool) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	for _, m := range s.meta {
		switch {
		case !folder && m.configID == oldID:
			m.configID, m.name = newID, path.Base(newID)
		case folder && strings.HasPrefix(m.configID, oldID+"/"):
			m.configID = newID + strings.TrimPrefix(m.configID, oldID)
		}
	}
}

package app

import (
	"net"

	"github.com/holdemlab/sshdeck-core/session"
	"github.com/holdemlab/sshdeck-core/tunnel"
)

// ForwardInfo is a snapshot of one tunnel.
type ForwardInfo struct {
	Spec     string `json:"spec"` // the key for toggle and remove
	Describe string `json:"describe"`
	Kind     string `json:"kind"` // "L" | "R" | "D"
	Wanted   bool   `json:"wanted"`
	State    string `json:"state"` // "off" | "listening" | "failed"
	Error    string `json:"error"`
	Addr     string `json:"addr"`
	Active   int64  `json:"active"`
	Total    int64  `json:"total"`
	Bytes    int64  `json:"bytes"`
	Public   bool   `json:"public"`
}

// isPublic reports whether sp listens on this computer for others too. A
// remote forward listens on the server.
func isPublic(sp tunnel.Spec) bool {
	if sp.Kind == tunnel.Remote || sp.BindHost == "localhost" {
		return false
	}
	ip := net.ParseIP(sp.BindHost)
	return ip == nil || !ip.IsLoopback()
}

// Forwards lists the tunnels of a session in creation order.
func (s *Service) Forwards(id uint64) ([]ForwardInfo, error) {
	list, err := s.mgr.Forwards(session.ID(id))
	if err != nil {
		return nil, coreError(err, CodeInternal)
	}
	out := []ForwardInfo{}
	for _, f := range list {
		info := ForwardInfo{
			Spec: f.Spec.String(), Describe: f.Spec.Describe(), Kind: string(rune(f.Spec.Kind)),
			Wanted: f.Wanted, State: "off", Addr: f.Stats.Addr,
			Active: f.Stats.Active, Total: f.Stats.Total, Bytes: f.Stats.Bytes, Public: isPublic(f.Spec),
		}
		switch f.Stats.State {
		case tunnel.Listening:
			info.State = "listening"
		case tunnel.Failed:
			info.State = "failed"
		}
		if f.Stats.Err != nil {
			info.Error = f.Stats.Err.Error()
		}
		out = append(out, info)
	}
	return out, nil
}

// changed turns the result of a tunnel change into the bound result: a tunnel
// that only failed to start is listed as failed, not an error of the call.
func (s *Service) changed(id uint64, err error) ([]ForwardInfo, error) {
	if err != nil {
		mapped := coreError(err, CodeIO)
		if CodeOf(mapped) != CodeIO {
			return nil, mapped
		}
	}
	return s.Forwards(id)
}

// AddForward adds a tunnel in ssh notation and starts it if connected.
func (s *Service) AddForward(id uint64, spec string, allowPublic bool) ([]ForwardInfo, error) {
	if _, err := s.mgr.Forwards(session.ID(id)); err != nil {
		return nil, coreError(err, CodeInternal)
	}
	sp, err := tunnel.Parse(spec)
	if err != nil {
		return nil, invalidField("spec", "%v", err)
	}
	if isPublic(sp) && !allowPublic {
		return nil, errf(CodeConfirmPublic, "%s", sp.Describe())
	}
	_, err = s.mgr.AddForward(session.ID(id), spec)
	return s.changed(id, err)
}

// ToggleForward switches a listening tunnel off, any other on.
func (s *Service) ToggleForward(id uint64, spec string) ([]ForwardInfo, error) {
	return s.onForward(id, spec, s.mgr.ToggleForward)
}

// RemoveForward stops and drops a tunnel.
func (s *Service) RemoveForward(id uint64, spec string) ([]ForwardInfo, error) {
	return s.onForward(id, spec, s.mgr.RemoveForward)
}

func (s *Service) onForward(id uint64, spec string, change func(session.ID, tunnel.Spec) error) ([]ForwardInfo, error) {
	if _, err := s.mgr.Forwards(session.ID(id)); err != nil {
		return nil, coreError(err, CodeInternal)
	}
	sp, err := tunnel.Parse(spec)
	if err != nil {
		return nil, invalidField("spec", "%v", err)
	}
	return s.changed(id, change(session.ID(id), sp))
}

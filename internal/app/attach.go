package app

import (
	"encoding/base64"
	"sync"

	"github.com/holdemlab/sshdeck-core/session"
)

// AttachResult is the result of Attach.
type AttachResult struct {
	Att  uint64      `json:"att"`
	Info SessionInfo `json:"info"`
}

// SessionEvent is the payload of the one event the page listens to.
type SessionEvent struct {
	ID         uint64       `json:"id"`
	Att        uint64       `json:"att"`
	Kind       string       `json:"kind"`                 // "state" | "output" | "info" | "prompt" | "forward"
	Offset     uint64       `json:"offset"`               // output: offset of the first byte; otherwise 0
	Info       *SessionInfo `json:"info,omitempty"`       // state
	ReplayFrom *uint64      `json:"replayFrom,omitempty"` // only on the first state event of an attachment
	Data       string       `json:"data,omitempty"`       // output: standard base64
	Text       string       `json:"text,omitempty"`       // info, forward
	Prompt     *Prompt      `json:"prompt,omitempty"`     // prompt
	Spec       string       `json:"spec,omitempty"`       // forward
	Failed     bool         `json:"failed,omitempty"`     // forward
}

// attachment is one observer of a session, with its flow control: it stops
// emitting output once HighWater bytes are not acknowledged by the page.
type attachment struct {
	s    *Service
	id   session.ID
	n    uint64
	have uint64
	// cleared is where the replay may begin at the earliest
	cleared uint64

	mu      sync.Mutex
	cond    *sync.Cond // on mu: an acknowledgement or retirement
	retired bool
	started bool // the first state event was seen
	from    uint64
	sent    uint64 // end of the last emitted output
	acked   uint64
}

func (s *Service) newAttachment(id session.ID, n, have uint64) *attachment {
	a := &attachment{s: s, id: id, n: n, have: have}
	a.cond = sync.NewCond(&a.mu)
	return a
}

// retire silences the attachment and releases a waiting observer.
func (a *attachment) retire() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.retired = true
	a.cond.Broadcast()
}

func (a *attachment) ack(offset uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if offset > a.acked {
		a.acked = min(offset, a.sent)
		a.cond.Broadcast()
	}
}

// Event implements session.Observer. The core calls it sequentially.
func (a *attachment) Event(e session.Event) {
	ev := SessionEvent{ID: uint64(a.id), Att: a.n}
	a.mu.Lock()
	if a.retired {
		a.mu.Unlock()
		return
	}
	switch e.Kind {
	case session.EventState:
		ev.Kind = "state"
		if !a.started {
			end := e.Info.Offset
			oldest := max(end-min(end, ReplayBytes), a.cleared)
			a.from = oldest
			if a.have >= oldest && a.have <= end {
				a.from = a.have
			}
			a.started, a.sent, a.acked = true, a.from, a.from
			from := a.from
			ev.ReplayFrom = &from
		}
	case session.EventOutput:
		data, offset := e.Data, e.Offset
		if offset < a.from {
			skip := a.from - offset
			if skip >= uint64(len(data)) {
				a.mu.Unlock()
				return
			}
			data, offset = data[skip:], a.from
		}
		for a.sent-a.acked >= HighWater && !a.retired {
			a.cond.Wait()
		}
		if a.retired {
			a.mu.Unlock()
			return
		}
		a.sent = offset + uint64(len(data))
		ev.Kind, ev.Offset, ev.Data = "output", offset, base64.StdEncoding.EncodeToString(data)
	case session.EventInfo:
		ev.Kind, ev.Text = "info", e.Text
	case session.EventPrompt:
		ev.Kind, ev.Prompt = "prompt", toPrompt(e.Prompt)
	case session.EventForward:
		ev.Kind, ev.Spec, ev.Text, ev.Failed = "forward", e.Spec.String(), e.Text, e.Failed
	default:
		a.mu.Unlock()
		return
	}
	a.mu.Unlock() // never held while emitting: retiring must not wait for the page

	if ev.Kind == "state" {
		info, ok := a.s.stateInfo(a.id, e.Info, a.n)
		if !ok {
			return
		}
		ev.Info = &info
	}
	a.s.opts.Emit(EventName, ev)
}

// Attach directs the session's events to the page under a new attachment
// number. have is the offset of the first output byte the page lacks.
func (s *Service) Attach(id, have uint64) (AttachResult, error) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	m := s.meta[session.ID(id)]
	if m == nil {
		return AttachResult{}, errNoSession()
	}
	m.retire()
	s.lastAtt++
	m.att = s.newAttachment(session.ID(id), s.lastAtt, have)
	m.att.cleared = m.cleared
	if err := s.mgr.Attach(session.ID(id), m.att); err != nil {
		return AttachResult{}, coreError(err, CodeInternal)
	}
	info, err := s.mgr.Info(session.ID(id))
	if err != nil {
		return AttachResult{}, coreError(err, CodeInternal)
	}
	return AttachResult{Att: s.lastAtt, Info: m.info(info)}, nil
}

// Detach stops the events of a session; it goes on and keeps its output.
func (s *Service) Detach(id uint64) error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	m := s.meta[session.ID(id)]
	if m == nil {
		return errNoSession()
	}
	m.retire()
	return coreError(s.mgr.Detach(session.ID(id)), CodeInternal)
}

// DetachAll detaches every session.
func (s *Service) DetachAll() error {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	for id, m := range s.meta {
		m.retire()
		_ = s.mgr.Detach(id) // fails only for a session being removed
	}
	return nil
}

// Ack tells that the page has rendered the output up to offset. Stale and
// unknown values are ignored.
func (s *Service) Ack(id, att, offset uint64) error {
	s.sessMu.Lock()
	var a *attachment
	if m := s.meta[session.ID(id)]; m != nil && m.att != nil && m.att.n == att {
		a = m.att
	}
	s.sessMu.Unlock()
	if a != nil {
		a.ack(offset)
	}
	return nil
}

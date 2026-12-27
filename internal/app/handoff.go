package app

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HandoffTTL is how long an offered file can be fetched.
const HandoffTTL = 10 * time.Minute

const handoffPrefix = "/backup/"

// Handoff hands one file (the encrypted backup) to the platform code, which
// fetches it once by an unguessable path.
type Handoff struct {
	mu      sync.Mutex
	path    string // "" when nothing is offered
	data    []byte
	expires time.Time
}

// NewHandoff returns an empty Handoff.
func NewHandoff() *Handoff { return &Handoff{} }

// Offer keeps data, replacing an earlier file, and returns its path.
func (h *Handoff) Offer(_ string, data []byte) (path string) {
	var token [16]byte
	rand.Read(token[:]) // never fails
	h.mu.Lock()
	defer h.mu.Unlock()
	h.path, h.data, h.expires = handoffPrefix+hex.EncodeToString(token[:]), data, time.Now().Add(HandoffTTL)
	return h.path
}

// take returns the offered bytes once.
func (h *Handoff) take(path string) ([]byte, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.path == "" || path != h.path {
		return nil, false
	}
	data, ok := h.data, time.Now().Before(h.expires)
	h.path, h.data = "", nil
	return data, ok
}

// Handler serves the offered file and passes every other path to next.
func (h *Handoff) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, handoffPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet {
			if data, ok := h.take(r.URL.Path); ok {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				w.Header().Set("Cache-Control", "no-store")
				w.Write(data)
				return
			}
		}
		http.NotFound(w, r)
	})
}

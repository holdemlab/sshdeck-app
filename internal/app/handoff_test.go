package app_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/holdemlab/sshdeck-app/internal/app"
)

func TestHandoff(t *testing.T) {
	t.Parallel()
	h := app.NewHandoff()
	handler := h.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "next")
	}))
	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code, w.Body.String()
	}

	path := h.Offer("a.sshdeck", []byte("cipher\x00text"))
	if !regexp.MustCompile(`^/backup/[0-9a-f]{32}$`).MatchString(path) {
		t.Fatalf("path = %q", path)
	}
	for _, other := range []string{"/", "/index.html", "/assets/app.js"} {
		if code, body := get(other); code != 200 || body != "next" {
			t.Errorf("%s = %d %q, want the next handler", other, code, body)
		}
	}
	if code, _ := get("/backup/" + strings.Repeat("0", 32)); code != 404 {
		t.Errorf("another token = %d", code)
	}
	if code, body := get(path); code != 200 || body != "cipher\x00text" {
		t.Errorf("first GET = %d %q", code, body)
	}
	if code, body := get(path); code != 404 || strings.Contains(body, "cipher") {
		t.Errorf("second GET = %d %q", code, body)
	}

	old := h.Offer("b", []byte("old"))
	fresh := h.Offer("c", []byte("new"))
	if old == fresh || old == path {
		t.Errorf("tokens repeat: %s %s %s", path, old, fresh)
	}
	if code, _ := get(old); code != 404 {
		t.Errorf("a replaced path = %d", code)
	}
	if code, body := get(fresh); code != 200 || body != "new" {
		t.Errorf("the new path = %d %q", code, body)
	}
	if app.HandoffTTL != 10*time.Minute {
		t.Errorf("HandoffTTL = %v", app.HandoffTTL)
	}
}

// Inside the bubble the clock is fake: the sleeps take no time.
func TestHandoffExpiry(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := app.NewHandoff()
		handler := h.Handler(http.NotFoundHandler())
		get := func(path string) int {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			return w.Code
		}
		path := h.Offer("a", []byte("x"))
		time.Sleep(app.HandoffTTL - time.Nanosecond)
		if code := get(path); code != 200 {
			t.Errorf("just before the end of the TTL = %d", code)
		}
		path = h.Offer("a", []byte("x"))
		time.Sleep(app.HandoffTTL)
		for range 2 {
			if code := get(path); code != 404 {
				t.Errorf("after the TTL = %d", code)
			}
		}
	})
}

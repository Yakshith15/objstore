package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yakshith15/objstore/internal/store"
)

func newServer(t *testing.T) http.Handler {
	t.Helper()
	s, err := store.Open(t.TempDir(), "node-1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	mux := http.NewServeMux()
	mux.Handle("/o/{bucket}/{key...}", New(s))
	return mux
}

func TestUpload(t *testing.T) {
	srv := newServer(t)
	for _, path := range []string{"/o/photos/cat.jpg", "/o/photos/2026/trip/cat.jpg"} {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "PUT", path, strings.NewReader("meow")))
		if w.Code != http.StatusCreated {
			t.Errorf("%s: got status %d, want 201", path, w.Code)
		}
		want := fmt.Sprintf(`"%x"`, sha256.Sum256([]byte("meow")))
		if got := w.Header().Get("ETag"); got != want {
			t.Errorf("%s: got ETag %s, want %s", path, got, want)
		}
	}
}

func TestUploadErrors(t *testing.T) {
	srv := newServer(t)
	broken := io.MultiReader(strings.NewReader("half"), brokenReader{})
	tests := []struct {
		name, method, path string
		body               io.Reader
		want               int
	}{
		{"no key", "PUT", "/o/photos/", strings.NewReader("meow"), http.StatusBadRequest},
		{"unknown method", "PATCH", "/o/photos/cat.jpg", nil, http.StatusMethodNotAllowed},
		{"upload cut off", "PUT", "/o/photos/cat.jpg", broken, http.StatusInternalServerError},
	}
	for _, tt := range tests {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), tt.method, tt.path, tt.body))
		if w.Code != tt.want {
			t.Errorf("%s: got status %d, want %d", tt.name, w.Code, tt.want)
		}
		if strings.Contains(w.Body.String(), "secret detail") {
			t.Errorf("%s: internal error was shown to the client", tt.name)
		}
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("secret detail") }

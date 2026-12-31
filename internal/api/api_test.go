package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yakshith15/objstore/internal/store"
)

func newServer(t *testing.T) http.Handler {
	t.Helper()
	return newServerIn(t, t.TempDir())
}

const testToken = "test-token"

func newServerIn(t *testing.T, dir string) http.Handler {
	t.Helper()
	s, err := store.Open(dir, "node-1", 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return withToken(New(s).Handler(testToken))
}

// withToken adds the right token to every request, so tests needn't repeat it.
func withToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+testToken)
		next.ServeHTTP(w, r)
	})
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

// send makes one request. Headers are given as name, value pairs.
func send(srv http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, r)
	return w
}

func TestDownload(t *testing.T) {
	srv := newServer(t)
	send(srv, "PUT", "/o/test/hello.txt", "old")
	etag := send(srv, "PUT", "/o/test/hello.txt", "hello objstore", "Content-Type", "text/plain").Header().Get("ETag")

	tests := []struct {
		name, method string
		headers      []string
		status       int
		body         string
	}{
		{"whole file, newest version", "GET", nil, 200, "hello objstore"},
		{"details only", "HEAD", nil, 200, ""},
		{"a slice", "GET", []string{"Range", "bytes=6-8"}, 206, "obj"},
		{"client already has it", "GET", []string{"If-None-Match", etag}, 304, ""},
	}
	for _, tt := range tests {
		w := send(srv, tt.method, "/o/test/hello.txt", "", tt.headers...)
		if w.Code != tt.status || w.Body.String() != tt.body {
			t.Errorf("%s: got %d %q, want %d %q", tt.name, w.Code, w.Body, tt.status, tt.body)
		}
		if got := w.Header().Get("ETag"); got != etag {
			t.Errorf("%s: got ETag %s, want %s", tt.name, got, etag)
		}
		if got := w.Header().Get("Content-Type"); tt.status != 304 && got != "text/plain" {
			t.Errorf("%s: got Content-Type %q, want text/plain", tt.name, got)
		}
	}
	if got := send(srv, "HEAD", "/o/test/hello.txt", "").Header().Get("Content-Length"); got != "14" {
		t.Errorf("HEAD: got Content-Length %q, want 14", got)
	}
}

func TestDownloadErrors(t *testing.T) {
	dir := t.TempDir()
	srv := newServerIn(t, dir)
	if w := send(srv, "GET", "/o/test/nope.txt", ""); w.Code != http.StatusNotFound {
		t.Errorf("missing object: got status %d, want 404", w.Code)
	}

	// The row exists but its blob is gone. That is our fault, so it must not be a 404.
	send(srv, "PUT", "/o/test/hello.txt", "hello")
	blobs, err := filepath.Glob(filepath.Join(dir, "blobs", "*", "*"))
	if err != nil || len(blobs) != 1 {
		t.Fatalf("got blobs %v, error %v", blobs, err)
	}
	if err := os.Remove(blobs[0]); err != nil {
		t.Fatal(err)
	}
	if w := send(srv, "GET", "/o/test/hello.txt", ""); w.Code != http.StatusInternalServerError {
		t.Errorf("missing blob: got status %d, want 500", w.Code)
	}
}

func TestDelete(t *testing.T) {
	srv := newServer(t)
	send(srv, "PUT", "/o/test/hello.txt", "hello")
	send(srv, "PUT", "/o/test/other.txt", "hello") // shares the same blob

	for _, attempt := range []string{"first delete", "repeated delete"} {
		if w := send(srv, "DELETE", "/o/test/hello.txt", ""); w.Code != http.StatusNoContent {
			t.Errorf("%s: got status %d, want 204", attempt, w.Code)
		}
	}
	if w := send(srv, "GET", "/o/test/hello.txt", ""); w.Code != http.StatusNotFound {
		t.Errorf("after delete: got status %d, want 404", w.Code)
	}
	if w := send(srv, "GET", "/o/test/other.txt", ""); w.Body.String() != "hello" {
		t.Errorf("other object is damaged: got %d %q", w.Code, w.Body)
	}

	send(srv, "PUT", "/o/test/hello.txt", "back again")
	if w := send(srv, "GET", "/o/test/hello.txt", ""); w.Body.String() != "back again" {
		t.Errorf("after uploading again: got %d %q", w.Code, w.Body)
	}
}

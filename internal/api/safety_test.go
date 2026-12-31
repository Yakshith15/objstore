package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yakshith15/objstore/internal/store"
)

func TestTokenIsRequired(t *testing.T) {
	s, err := store.Open(t.TempDir(), "node-1", 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	srv := New(s).Handler("secret")

	for _, header := range []string{"", "secret", "Bearer", "Bearer ", "Bearer wrong", "Bearer secret2", "Basic secret"} {
		for _, req := range [][2]string{{"PUT", "/o/b/k"}, {"GET", "/o/b/k"}, {"DELETE", "/o/b/k"}, {"GET", "/o/b"}} {
			if w := send(srv, req[0], req[1], "x", "Authorization", header); w.Code != http.StatusUnauthorized {
				t.Errorf("%s %s with %q: got status %d, want 401", req[0], req[1], header, w.Code)
			}
		}
	}
	if w := send(srv, "PUT", "/o/b/k", "x", "Authorization", "Bearer secret"); w.Code != http.StatusCreated {
		t.Errorf("right token: got status %d, want 201", w.Code)
	}
}

func TestListPages(t *testing.T) {
	s, err := store.Open(t.TempDir(), "node-1", 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a := New(s)
	a.pageSize = 2
	srv := withToken(a.Handler(testToken))
	for _, key := range []string{"trip/1", "trip/2", "trip/3", "trip/4", "other"} {
		send(srv, "PUT", "/o/photos/"+key, "x")
	}

	var got []string
	after, pages := "", 0
	for {
		w := send(srv, "GET", "/o/photos?prefix=trip/&after="+after, "")
		var reply listReply
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatalf("status %d, body %q: %v", w.Code, w.Body, err)
		}
		pages++
		for _, o := range reply.Objects {
			got = append(got, o.Key)
		}
		if after = reply.NextAfter; after == "" || pages > 5 {
			break
		}
	}
	if strings.Join(got, " ") != "trip/1 trip/2 trip/3 trip/4" || pages != 2 {
		t.Errorf("got %v in %d pages, want 4 objects in 2 pages", got, pages)
	}
	if w := send(srv, "GET", "/o/empty", ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"objects":[]}` {
		t.Errorf("empty bucket: got %d %q", w.Code, w.Body)
	}
}

func TestFullStorage(t *testing.T) {
	s, err := store.Open(t.TempDir(), "node-1", 1) // the empty database is already bigger
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	srv := withToken(New(s).Handler(testToken))
	if w := send(srv, "PUT", "/o/b/k", "hello"); w.Code != http.StatusInsufficientStorage {
		t.Errorf("got status %d, want 507", w.Code)
	}
}

func TestDamagedBlobIsNeverServedAsComplete(t *testing.T) {
	body := strings.Repeat("0123456789", 20_000)
	for name, damage := range map[string]func([]byte) []byte{
		"one byte changed": func(b []byte) []byte { b[5] ^= 1; return b },
		"cut short":        func(b []byte) []byte { return b[:len(b)-1] },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			srv := httptest.NewServer(newServerIn(t, dir)) // a real connection, so it can be cut
			defer srv.Close()
			req, _ := http.NewRequest("PUT", srv.URL+"/o/b/k", strings.NewReader(body))
			if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 201 {
				t.Fatalf("upload: %v %v", res, err)
			}
			blobs, _ := filepath.Glob(filepath.Join(dir, "blobs", "*", "*"))
			good, err := os.ReadFile(blobs[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(blobs[0], damage(good), 0o600); err != nil {
				t.Fatal(err)
			}

			res, err := http.Get(srv.URL + "/o/b/k")
			if err != nil {
				return // the connection was cut before the reply started
			}
			defer res.Body.Close()
			if _, err := io.ReadAll(res.Body); err == nil && res.StatusCode == 200 {
				t.Error("a damaged file was served as a complete download")
			}
		})
	}
}

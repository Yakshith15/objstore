// Package api answers web requests using the store.
package api

import (
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/Yakshith15/objstore/internal/meta"
	"github.com/Yakshith15/objstore/internal/store"
)

type API struct {
	store    *store.Store
	pageSize int // most objects in one list reply
}

func New(s *store.Store) *API {
	return &API{store: s, pageSize: 1000}
}

// Handler returns all object endpoints, protected by token.
func (a *API) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /o/{bucket}", a.handleList)
	mux.Handle("/o/{bucket}/{key...}", a)
	return requireToken(token, mux)
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")
	if bucket == "" || key == "" {
		http.Error(w, "missing bucket or key", http.StatusBadRequest)
		return
	}
	// Names appear in JSON lists, which can only hold valid text.
	if !utf8.ValidString(bucket) || !utf8.ValidString(key) {
		http.Error(w, "bucket and key must be valid UTF-8", http.StatusBadRequest)
		return
	}
	fileType := r.Header.Get("Content-Type")
	if fileType == "" {
		fileType = "application/octet-stream"
	}
	switch r.Method {
	case http.MethodPut:
		a.handlePut(w, r, bucket, key, fileType)
	case http.MethodGet, http.MethodHead:
		a.handleGet(w, r, bucket, key)
	case http.MethodDelete:
		a.handleDelete(w, r, bucket, key)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handlePut(w http.ResponseWriter, r *http.Request, bucket, key, fileType string) {
	// If the client says how big the upload is, refuse it before it is sent.
	if !a.store.HasRoom(r.ContentLength) {
		http.Error(w, "storage is full", http.StatusInsufficientStorage)
		return
	}
	obj, err := a.store.Put(r.Context(), bucket, key, fileType, r.Body)
	if errors.Is(err, store.ErrFull) {
		http.Error(w, "storage is full", http.StatusInsufficientStorage)
		return
	}
	if err != nil {
		slog.Error("upload failed", "bucket", bucket, "key", key, "error", err)
		http.Error(w, "failed to store object", http.StatusInternalServerError)
		return
	}
	w.Header().Set("ETag", `"`+hex.EncodeToString(obj.Hash[:])+`"`)
	w.WriteHeader(http.StatusCreated)
}

func (a *API) handleGet(w http.ResponseWriter, r *http.Request, bucket, key string) {
	// step 1: call a.store.Get
	obj, file, err := a.store.Get(r.Context(), bucket, key)
	// step 2: if the error is meta.ErrNotFound, reply 404
	// step 3: if it's any other error, log it and reply 500
	if err != nil {
		if errors.Is(err, meta.ErrNotFound) {
			http.Error(w, "object not found", http.StatusNotFound)
			return
		} else {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			slog.Error("failed to get object", "bucket", bucket, "key", key, "error", err)
			return
		}
	}
	// step 4: use defer to close the file
	defer file.Close()
	// step 5: set the Content-Type and ETag headers
	w.Header().Set("ETag", `"`+hex.EncodeToString(obj.Hash[:])+`"`)
	w.Header().Set("Content-Type", obj.ContentType)
	// step 6: send the file with http.ServeContent
	http.ServeContent(w, r, key, obj.CreatedAt, file)
	// step 7: if the bytes turned out to be damaged, cut the connection, so the client
	// sees a failed download
	if file.Corrupt() {
		slog.Error("blob is corrupt", "bucket", bucket, "key", key, "hash", hex.EncodeToString(obj.Hash[:]))
		panic(http.ErrAbortHandler) // Go's way to drop a connection; the server keeps running
	}
}

func (a *API) handleDelete(w http.ResponseWriter, r *http.Request, bucket, key string) {
	if err := a.store.Delete(r.Context(), bucket, key); err != nil {
		slog.Error("delete failed", "bucket", bucket, "key", key, "error", err)
		http.Error(w, "failed to delete object", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Package api answers web requests using the store.
package api

import (
	"encoding/hex"
	"log/slog"
	"net/http"

	"github.com/Yakshith15/objstore/internal/store"
)

type API struct {
	store *store.Store
}

func New(s *store.Store) *API {
	return &API{store: s}
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")
	if bucket == "" || key == "" {
		http.Error(w, "missing bucket or key", http.StatusBadRequest)
		return
	}
	fileType := r.Header.Get("Content-Type")
	if fileType == "" {
		fileType = "application/octet-stream"
	}
	switch r.Method {
	case http.MethodPut:
		a.handlePut(w, r, bucket, key, fileType)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handlePut(w http.ResponseWriter, r *http.Request, bucket, key, fileType string) {
	obj, err := a.store.Put(r.Context(), bucket, key, fileType, r.Body)
	if err != nil {
		slog.Error("upload failed", "bucket", bucket, "key", key, "error", err)
		http.Error(w, "failed to store object", http.StatusInternalServerError)
		return
	}
	w.Header().Set("ETag", `"`+hex.EncodeToString(obj.Hash[:])+`"`)
	w.WriteHeader(http.StatusCreated)
}

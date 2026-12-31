// Package api answers web requests using the store.
package api

import (
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Yakshith15/objstore/internal/meta"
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
	case http.MethodGet, http.MethodHead:
		a.handleGet(w, r, bucket, key)
	case http.MethodDelete:
		a.handleDelete(w, r, bucket, key)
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
}

func (a *API) handleDelete(w http.ResponseWriter, r *http.Request, bucket, key string) {
	if err := a.store.Delete(r.Context(), bucket, key); err != nil {
		slog.Error("delete failed", "bucket", bucket, "key", key, "error", err)
		http.Error(w, "failed to delete object", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

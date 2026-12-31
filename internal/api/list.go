package api

import (
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

type listReply struct {
	Objects []listItem `json:"objects"`
	// NextAfter is set when there are more objects. Pass it as ?after= to get the
	// next page.
	NextAfter string `json:"next_after,omitempty"`
}

type listItem struct {
	Key         string    `json:"key"`
	Size        int64     `json:"size"`
	ContentType string    `json:"content_type"`
	SHA256      string    `json:"sha256"`
	CreatedAt   time.Time `json:"created_at"`
}

// handleList answers GET /o/{bucket}?prefix=&after=
func (a *API) handleList(w http.ResponseWriter, r *http.Request) {
	bucket, query := r.PathValue("bucket"), r.URL.Query()

	// Ask for one more than a page, to learn whether another page follows.
	objects, err := a.store.List(r.Context(), bucket, query.Get("prefix"), query.Get("after"), a.pageSize+1)
	if err != nil {
		slog.Error("list failed", "bucket", bucket, "error", err)
		http.Error(w, "failed to list objects", http.StatusInternalServerError)
		return
	}
	reply := listReply{Objects: []listItem{}}
	if len(objects) > a.pageSize {
		objects = objects[:a.pageSize]
		reply.NextAfter = objects[len(objects)-1].Key
	}
	for _, o := range objects {
		reply.Objects = append(reply.Objects, listItem{
			Key:         o.Key,
			Size:        o.Size,
			ContentType: o.ContentType,
			SHA256:      hex.EncodeToString(o.Hash[:]),
			CreatedAt:   o.CreatedAt.UTC(),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(reply)
}

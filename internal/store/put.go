package store

import (
	"context"
	"errors"
	"io"

	"github.com/Yakshith15/objstore/internal/meta"
)

var errNotImplemented = errors.New("not implemented yet")

// staged is an upload whose bytes are safely in a temp file but not yet visible.
type staged struct {
	path string   // the temp file
	hash [32]byte // SHA-256 of the bytes
	size int64
}

// writeTemp copies body into a new file in s.tmpDir() and flushes it to disk
// (steps 1 and 2 of the write path in docs/design.md).
//
//   - Work out the hash and size while copying. Never hold the whole body in
//     memory: it may be 5 GB.
//   - Flush the file only after the last byte is written.
//   - Always close the file.
//   - If anything fails, remove the temp file and return the error.
//
// Useful: s.disk.CreateTemp, crypto/sha256, io.Copy, io.MultiWriter.
func (s *Store) writeTemp(body io.Reader) (staged, error) {
	return staged{}, errNotImplemented
}

// publish moves a staged upload to its final blob name and makes that name survive
// power loss (steps 3 and 4).
//
//   - Always rename, even if the blob already exists: the bytes are the same, and it
//     repairs a blob that has gone bad.
//   - Think about which folder has to be flushed: the one the file left, or the one
//     it arrived in?
//
// Useful: s.blobPath, s.disk.Rename, s.disk.SyncDir, filepath.Dir.
func (s *Store) publish(up staged) error {
	return errNotImplemented
}

// Put stores body as the newest version of bucket/key. When it returns without an
// error, the object is safely on this node's disk (steps 1 to 5).
//
//   - Order: writeTemp, publish, then s.index.Add. The row must come last.
//   - Hold s.gcLock.RLock from before publish until after s.index.Add, but not
//     during writeTemp: a slow upload must not block garbage collection.
//   - If publish fails, remove the temp file.
//   - If s.index.Add fails, leave the blob alone. Can you see why deleting it could
//     lose somebody else's data?
func (s *Store) Put(ctx context.Context, bucket, key, contentType string, body io.Reader) (meta.Object, error) {
	return meta.Object{}, errNotImplemented
}

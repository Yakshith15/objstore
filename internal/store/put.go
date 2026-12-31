package store

import (
	"context"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"

	"github.com/Yakshith15/objstore/internal/meta"
)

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
func (s *Store) writeTemp(body io.Reader) (staged, error) {
	// step 1: create a file in tmp/ with CreateTemp
	f, err := s.disk.CreateTemp(s.tmpDir())
	if err != nil {
		return staged{}, err
	}

	// step 2: copy the body into the file and the hash at the same time, and stop if
	// it would go over the storage cap
	hash := sha256.New()
	capped := &cappedWriter{w: f, usage: &s.usage, extra: s.dbSize()}
	size, err := io.Copy(io.MultiWriter(capped, hash), body)

	// step 3: flush the file's bytes to disk with f.Sync, if the copy worked
	if err == nil {
		err = f.Sync()
	}

	// step 4: close the file, even after a failure, and keep the first error
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}

	// if any step failed: remove the file, return the error
	if err != nil {
		s.disk.Remove(f.Name())
		s.usage.release(capped.reserved)
		return staged{}, err
	}

	// step 5: build staged (path, hash, size) and return it
	return staged{path: f.Name(), hash: [32]byte(hash.Sum(nil)), size: size}, nil
}

// publish moves a staged upload to its final blob name and makes that name survive
// power loss (steps 3 and 4).
//
//   - Always rename, even if the blob already exists: the bytes are the same, and it
//     repairs a blob that has gone bad.
//   - Flush the folder the file arrived in, because that is where the new name is.
func (s *Store) publish(up staged) error {
	// step 1: find the final path with s.blobPath(up.hash)
	path := s.blobPath(up.hash)

	// step 2: rename the temp file to it with s.disk.Rename; if that fails, return the error
	if err := s.replace(up.path, path); err != nil {
		return err
	}

	// step 3: sync the folder it arrived in with s.disk.SyncDir, and return its error if it fails
	return s.disk.SyncDir(filepath.Dir(path))
}

// replace renames a temp file to path. If a blob was already there, its space is no
// longer used.
func (s *Store) replace(tmp, path string) error {
	// One at a time, so two uploads of the same bytes don't both think they are first.
	s.renameLock.Lock()
	defer s.renameLock.Unlock()
	old, statErr := os.Stat(path)
	if err := s.disk.Rename(tmp, path); err != nil {
		return err
	}
	if statErr == nil {
		s.usage.release(old.Size())
	}
	return nil
}

// Put stores body as the newest version of bucket/key. When it returns without an
// error, the object is safely on this node's disk (steps 1 to 5).
//
//   - Order: writeTemp, publish, then s.index.Add. The row must come last.
//   - Hold s.gcLock.RLock from before publish until after s.index.Add, but not
//     during writeTemp: a slow upload must not block garbage collection.
//   - If publish fails, remove the temp file.
//   - If s.index.Add fails, leave the blob alone: another object may share it. If
//     none does, garbage collection removes it later.
func (s *Store) Put(ctx context.Context, bucket, key, contentType string, body io.Reader) (meta.Object, error) {
	// step 1: call writeTemp; if it fails, return the error
	up, err := s.writeTemp(body)
	if err != nil {
		return meta.Object{}, err
	}

	// step 2: take the shared lock, and use defer to release it when we're done
	s.gcLock.RLock()
	defer s.gcLock.RUnlock()

	// step 3: call publish; if it fails, remove the temp file and return the error
	if err := s.publish(up); err != nil {
		if s.disk.Remove(up.path) == nil { // it is already gone if only the sync failed
			s.usage.release(up.size)
		}
		return meta.Object{}, err
	}

	// step 4: build the Object and save the row with s.index.Add
	return s.index.Add(ctx, meta.Object{
		Bucket:      bucket,
		Key:         key,
		Hash:        up.hash,
		Size:        up.size,
		ContentType: contentType,
	})
}

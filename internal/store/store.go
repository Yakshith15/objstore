// Package store keeps object bytes in blob files and ties them to their rows in
// the database.
package store

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/Yakshith15/objstore/internal/meta"
)

// index is the part of the database the write path needs.
type index interface {
	Add(ctx context.Context, o meta.Object) (meta.Object, error)
}

type Store struct {
	dir   string
	disk  disk
	index index
	db    *meta.DB

	usage usage // how much space is used, and the cap

	// gcLock keeps garbage collection away from half-finished uploads (design D6).
	// Uploads take the shared side (RLock), garbage collection the exclusive side
	// (Lock).
	gcLock sync.RWMutex

	renameLock sync.Mutex // see replace
}

// Open prepares the data folder and opens the database in it. Only one process may
// use a data folder at a time. maxBytes caps the space everything in it may use.
func Open(dir, node string, maxBytes int64) (*Store, error) {
	s := &Store{dir: dir, disk: osDisk{}}

	folders := []string{s.tmpDir()}
	for i := range 256 {
		folders = append(folders, filepath.Join(dir, "blobs", fmt.Sprintf("%02x", i)))
	}
	for _, f := range folders {
		if err := os.MkdirAll(f, 0o755); err != nil {
			return nil, fmt.Errorf("prepare data folder: %w", err)
		}
	}
	for _, f := range []string{filepath.Join(dir, "blobs"), dir, filepath.Dir(filepath.Clean(dir))} {
		if err := s.disk.SyncDir(f); err != nil {
			return nil, fmt.Errorf("prepare data folder: %w", err)
		}
	}

	// Anything left in tmp/ is from an upload that never finished.
	leftovers, err := os.ReadDir(s.tmpDir())
	if err != nil {
		return nil, fmt.Errorf("clean temp files: %w", err)
	}
	for _, f := range leftovers {
		if err := s.disk.Remove(filepath.Join(s.tmpDir(), f.Name())); err != nil {
			return nil, fmt.Errorf("clean temp files: %w", err)
		}
	}

	used, err := folderSize(filepath.Join(dir, "blobs"))
	if err != nil {
		return nil, fmt.Errorf("measure blobs: %w", err)
	}
	s.usage.used, s.usage.max = used, maxBytes

	db, err := meta.Open(filepath.Join(dir, "meta.db"), node)
	if err != nil {
		return nil, err
	}
	s.db, s.index = db, db
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// List returns live objects in key order. See meta.DB.List.
func (s *Store) List(ctx context.Context, bucket, prefix, after string, limit int) ([]meta.Object, error) {
	return s.db.List(ctx, bucket, prefix, after, limit)
}

func (s *Store) tmpDir() string { return filepath.Join(s.dir, "tmp") }

// blobPath returns where the blob with this hash lives: blobs/ab/ab12...
func (s *Store) blobPath(hash [32]byte) string {
	name := hex.EncodeToString(hash[:])
	return filepath.Join(s.dir, "blobs", name[:2], name)
}

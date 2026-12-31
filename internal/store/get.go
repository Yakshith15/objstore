package store

import (
	"context"
	"os"

	"github.com/Yakshith15/objstore/internal/meta"
)

// Get returns the newest version of an object and its open blob file. The caller
// must close the file.
func (s *Store) Get(ctx context.Context, bucket, key string) (meta.Object, *os.File, error) {
	// step 1: find the newest row with s.db.Current; if it fails, return the error
	row, err := s.db.Current(ctx, bucket, key)
	if err != nil {
		return meta.Object{}, nil, err
	}
	// step 2: open the blob with os.Open(s.blobPath(o.Hash)); if it fails, return the error
	file, err := os.Open(s.blobPath(row.Hash))
	if err != nil {
		return meta.Object{}, nil, err
	}
	// step 3: return the object and the open file
	return row, file, nil
}

package store

import (
	"context"
	"fmt"
	"os"

	"github.com/Yakshith15/objstore/internal/meta"
)

// Get returns the newest version of an object and its open blob. The caller must
// close the blob.
func (s *Store) Get(ctx context.Context, bucket, key string) (meta.Object, *Blob, error) {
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

	// step 3: a blob of the wrong size is damaged, and we can tell before sending anything
	info, err := file.Stat()
	if err == nil && info.Size() != row.Size {
		err = fmt.Errorf("%w: it has %d bytes instead of %d", ErrCorrupt, info.Size(), row.Size)
	}
	if err != nil {
		file.Close()
		return meta.Object{}, nil, err
	}

	// step 4: return the object and the open blob, which checks its hash while being read
	return row, newBlob(file, row.Hash, row.Size), nil
}

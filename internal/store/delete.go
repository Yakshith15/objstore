package store

import (
	"context"
	"errors"

	"github.com/Yakshith15/objstore/internal/meta"
)

// Delete marks an object as deleted by adding a tombstone row. Its old versions and
// blobs are kept. Deleting something that doesn't exist is not an error, so a client
// can safely retry.
func (s *Store) Delete(ctx context.Context, bucket, key string) error {
	// step 1: look for the object with s.db.Current
	_, err := s.db.Current(ctx, bucket, key)

	// step 2: if the error is meta.ErrNotFound, there is nothing to delete, so return nil
	if errors.Is(err, meta.ErrNotFound) {
		return nil
	}

	// step 3: if it's any other error, return it
	if err != nil {
		return err
	}

	// step 4: add a row with Deleted set to true, using s.index.Add, and return its error
	_, err = s.index.Add(ctx, meta.Object{Bucket: bucket, Key: key, Deleted: true})
	return err
}

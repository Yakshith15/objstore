package meta

import (
	"context"
	"fmt"
	"time"
)

// List returns up to limit live objects of a bucket, in key order. Only keys that
// start with prefix and come after the key `after` are included.
func (db *DB) List(ctx context.Context, bucket, prefix, after string, limit int) ([]Object, error) {
	// Everything starting with "cat" lies between "cat" and "cau", so SQLite can jump
	// straight to that part of the table.
	end := prefixEnd(prefix)

	// NOT EXISTS keeps a row only if no higher version of the same key exists. If that
	// newest row is a tombstone, deleted = 0 drops it, so the object isn't listed.
	rows, err := db.sql.QueryContext(ctx, `
		SELECT key, v_time, v_counter, v_node, blob_hash, size, content_type, created_at
		FROM versions AS v
		WHERE bucket = ? AND key > ? AND key >= ? AND (? = '' OR key < ?)
		  AND deleted = 0
		  AND NOT EXISTS (
		      SELECT 1 FROM versions AS newer
		      WHERE newer.bucket = v.bucket AND newer.key = v.key
		        AND (newer.v_time, newer.v_counter, newer.v_node) > (v.v_time, v.v_counter, v.v_node))
		ORDER BY key
		LIMIT ?`, bucket, after, prefix, end, end, limit)
	if err != nil {
		return nil, fmt.Errorf("list objects: %w", err)
	}
	defer rows.Close()

	var out []Object
	for rows.Next() {
		o := Object{Bucket: bucket}
		var hash []byte
		var created int64
		err := rows.Scan(&o.Key, &o.Version.Time, &o.Version.Counter, &o.Version.Node,
			&hash, &o.Size, &o.ContentType, &created)
		if err != nil {
			return nil, fmt.Errorf("list objects: %w", err)
		}
		copy(o.Hash[:], hash)
		o.CreatedAt = time.UnixMilli(created)
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list objects: %w", err)
	}
	return out, nil
}

// prefixEnd returns the first string after all strings that start with prefix, or ""
// if there is no such limit.
func prefixEnd(prefix string) string {
	b := []byte(prefix)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < 0xff {
			b[i]++
			return string(b[:i+1])
		}
	}
	return ""
}

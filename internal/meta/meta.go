// Package meta stores what we know about each object in SQLite. The bytes
// themselves live in blob files, which package store looks after.
package meta

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

// ErrNotFound means the object doesn't exist or has been deleted.
var ErrNotFound = errors.New("object not found")

// Object is one version of an object.
type Object struct {
	Bucket      string
	Key         string
	Version     Version
	Deleted     bool     // true for a tombstone, which has no blob
	Hash        [32]byte // SHA-256 of the bytes, and the blob's name
	Size        int64
	ContentType string
	CreatedAt   time.Time
}

type DB struct {
	sql   *sql.DB
	clock Clock
}

// Open opens the database file, creating it if needed.
func Open(path, node string) (*DB, error) {
	// In a file: URL, a relative path's first folder would be read as a host name.
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	pragmas := url.Values{"_pragma": {
		"busy_timeout(5000)",
		"journal_mode(WAL)",
		"synchronous(FULL)", // a commit is on disk before it returns
		"fullfsync(1)",      // macOS only: plain fsync there may stop at the drive's cache
	}}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: pragmas.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// SQLite allows one writer at a time. One connection makes callers queue here
	// instead of failing with "database is locked".
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create tables: %w", err)
	}
	now := func() int64 { return time.Now().UnixMilli() }
	return &DB{sql: db, clock: hybridClock{node: node, now: now}}, nil
}

func (db *DB) Close() error { return db.sql.Close() }

// Add saves o as the newest version of its key. It fills in Version and CreatedAt
// and returns the result. The row is on disk when Add returns without an error.
func (db *DB) Add(ctx context.Context, o Object) (Object, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return Object{}, fmt.Errorf("add version: %w", err)
	}
	defer tx.Rollback() // does nothing after a successful Commit

	var last Version
	err = tx.QueryRowContext(ctx, `SELECT v_time, v_counter, v_node FROM clock WHERE id = 1`).
		Scan(&last.Time, &last.Counter, &last.Node)
	if err != nil {
		return Object{}, fmt.Errorf("read clock: %w", err)
	}
	o.Version = db.clock.Next(last)
	o.CreatedAt = time.UnixMilli(time.Now().UnixMilli())

	var hash []byte // NULL for a tombstone
	if !o.Deleted {
		hash = o.Hash[:]
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO versions (bucket, key, v_time, v_counter, v_node,
		                      deleted, blob_hash, size, content_type, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.Bucket, o.Key, o.Version.Time, o.Version.Counter, o.Version.Node,
		o.Deleted, hash, o.Size, o.ContentType, o.CreatedAt.UnixMilli())
	if err != nil {
		return Object{}, fmt.Errorf("insert version: %w", err)
	}
	_, err = tx.ExecContext(ctx, `UPDATE clock SET v_time = ?, v_counter = ?, v_node = ? WHERE id = 1`,
		o.Version.Time, o.Version.Counter, o.Version.Node)
	if err != nil {
		return Object{}, fmt.Errorf("update clock: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Object{}, fmt.Errorf("commit version: %w", err)
	}
	return o, nil
}

// Current returns the newest version of an object, or ErrNotFound if there is none
// or the newest one is a tombstone.
func (db *DB) Current(ctx context.Context, bucket, key string) (Object, error) {
	versions, err := db.query(ctx, bucket, key, 1)
	if err != nil {
		return Object{}, err
	}
	if len(versions) == 0 || versions[0].Deleted {
		return Object{}, ErrNotFound
	}
	return versions[0], nil
}

// Versions returns every kept version of an object, newest first, tombstones
// included.
func (db *DB) Versions(ctx context.Context, bucket, key string) ([]Object, error) {
	return db.query(ctx, bucket, key, -1) // -1 means no limit
}

func (db *DB) query(ctx context.Context, bucket, key string, limit int) ([]Object, error) {
	rows, err := db.sql.QueryContext(ctx, `
		SELECT v_time, v_counter, v_node, deleted, blob_hash, size, content_type, created_at
		FROM versions
		WHERE bucket = ? AND key = ?
		ORDER BY v_time DESC, v_counter DESC, v_node DESC
		LIMIT ?`, bucket, key, limit)
	if err != nil {
		return nil, fmt.Errorf("read versions: %w", err)
	}
	defer rows.Close()

	var out []Object
	for rows.Next() {
		o := Object{Bucket: bucket, Key: key}
		var hash []byte
		var created int64
		err := rows.Scan(&o.Version.Time, &o.Version.Counter, &o.Version.Node,
			&o.Deleted, &hash, &o.Size, &o.ContentType, &created)
		if err != nil {
			return nil, fmt.Errorf("read versions: %w", err)
		}
		copy(o.Hash[:], hash)
		o.CreatedAt = time.UnixMilli(created)
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read versions: %w", err)
	}
	return out, nil
}

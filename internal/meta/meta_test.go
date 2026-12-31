package meta

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func open(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(path, "node-1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func add(t *testing.T, db *DB, o Object) Object {
	t.Helper()
	got, err := db.Add(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestNewestVersionWins(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "meta.db"))
	add(t, db, Object{Bucket: "photos", Key: "cat.jpg", Hash: [32]byte{1}, Size: 10})
	want := add(t, db, Object{Bucket: "photos", Key: "cat.jpg", Hash: [32]byte{2}, Size: 20, ContentType: "image/jpeg"})

	got, err := db.Current(context.Background(), "photos", "cat.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestDeleteHidesObjectAndRestoreBringsItBack(t *testing.T) {
	ctx := context.Background()
	db := open(t, filepath.Join(t.TempDir(), "meta.db"))
	photo := Object{Bucket: "photos", Key: "cat.jpg", Hash: [32]byte{1}, Size: 10}

	add(t, db, photo)
	add(t, db, Object{Bucket: "photos", Key: "cat.jpg", Deleted: true})
	if _, err := db.Current(ctx, "photos", "cat.jpg"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: got error %v, want ErrNotFound", err)
	}

	add(t, db, photo) // restoring adds a row that points to the old blob
	got, err := db.Current(ctx, "photos", "cat.jpg")
	if err != nil || got.Hash != photo.Hash {
		t.Fatalf("after restore: got %+v, %v", got, err)
	}
	if all, _ := db.Versions(ctx, "photos", "cat.jpg"); len(all) != 3 {
		t.Errorf("got %d versions, want 3", len(all))
	}
}

func TestMissingObject(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "meta.db"))
	if _, err := db.Current(context.Background(), "photos", "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got error %v, want ErrNotFound", err)
	}
}

func TestVersionsKeepRisingAfterReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "with space?#%.db") // the path must survive URL encoding
	db := open(t, path)
	first := add(t, db, Object{Bucket: "b", Key: "k", Hash: [32]byte{1}})
	db.Close()

	db = open(t, path)
	second := add(t, db, Object{Bucket: "b", Key: "k", Hash: [32]byte{2}})
	if second.Version.Counter <= first.Version.Counter {
		t.Errorf("version did not rise: %+v then %+v", first.Version, second.Version)
	}
}

func TestDurabilitySettings(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "meta.db"))
	var journal string
	var sync int
	if err := db.sql.QueryRow(`PRAGMA journal_mode`).Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if err := db.sql.QueryRow(`PRAGMA synchronous`).Scan(&sync); err != nil {
		t.Fatal(err)
	}
	if journal != "wal" || sync != 2 { // 2 is FULL
		t.Errorf("journal_mode=%s synchronous=%d, want wal and 2", journal, sync)
	}
}

func TestOpenWithRelativePath(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("data", 0o755); err != nil {
		t.Fatal(err)
	}
	open(t, filepath.Join("data", "meta.db"))
	if _, err := os.Stat(filepath.Join("data", "meta.db")); err != nil {
		t.Error(err)
	}
}

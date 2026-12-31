package store

import (
	"context"
	"errors"
	"testing"
)

func TestDeleteAddsOneTombstoneAndKeepsOldVersion(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	mustPut(t, s, "cat.txt", "meow")
	for range 2 { // the second delete must not add another row
		if err := s.Delete(ctx, "photos", "cat.txt"); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.db.Versions(ctx, "photos", "cat.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || !all[0].Deleted || all[1].Deleted {
		t.Errorf("want a tombstone on top of the old version, got %+v", all)
	}
	checkBlob(t, s, "meow")
}

func TestDeleteMissingObjectAddsNothing(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if err := s.Delete(ctx, "photos", "nope.txt"); err != nil {
		t.Errorf("got error %v, want none", err)
	}
	if all, _ := s.db.Versions(ctx, "photos", "nope.txt"); len(all) != 0 {
		t.Errorf("got %d rows, want 0", len(all))
	}
}

func TestDeleteReportsDatabaseFailure(t *testing.T) {
	s, _ := newStore(t)
	mustPut(t, s, "cat.txt", "meow")
	s.index = &spyIndex{index: s.index, err: errBoom}
	if err := s.Delete(context.Background(), "photos", "cat.txt"); !errors.Is(err, errBoom) {
		t.Errorf("got error %v, want the database error", err)
	}
}

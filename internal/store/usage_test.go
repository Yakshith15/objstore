package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

// checkUsage compares the running count with what is really on disk.
func checkUsage(t *testing.T, s *Store) {
	t.Helper()
	blobs, err := folderSize(s.dir + "/blobs")
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := folderSize(s.tmpDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.usage.used != blobs+tmp {
		t.Errorf("counted %d bytes used, but the disk has %d", s.usage.used, blobs+tmp)
	}
}

func TestCapRefusesUploadAndKeepsExisting(t *testing.T) {
	s, _ := newStore(t)
	mustPut(t, s, "cat.txt", "meow")
	s.usage.max = s.usage.used + s.dbSize() + 50_000 // room for 50 kB more

	_, err := s.Put(context.Background(), "photos", "big.txt", "", strings.NewReader(strings.Repeat("x", 200_000)))
	if !errors.Is(err, ErrFull) {
		t.Fatalf("got error %v, want ErrFull", err)
	}
	checkNoObject(t, s, "big.txt")
	checkNoTempFiles(t, s)
	checkBlob(t, s, "meow")
	checkUsage(t, s)
	if s.HasRoom(200_000) || !s.HasRoom(10_000) {
		t.Error("HasRoom gave the wrong answer")
	}
	mustPut(t, s, "small.txt", "still fits")
}

func TestUsageStaysCorrect(t *testing.T) {
	s, d := newStore(t)
	mustPut(t, s, "a.txt", "meow")
	mustPut(t, s, "b.txt", "meow") // same bytes: stored once, counted once
	mustPut(t, s, "a.txt", "a different body")
	checkUsage(t, s)

	for _, step := range []string{"write", "sync", "rename", "syncdir 40"} { // 40 is the folder of "meow"
		d.fail = step
		if _, err := s.Put(context.Background(), "photos", "c.txt", "", strings.NewReader("meow")); !errors.Is(err, errBoom) {
			t.Fatalf("%s: got error %v", step, err)
		}
		checkUsage(t, s)
	}
	d.fail = ""

	s.disk = osDisk{} // the spy isn't safe to share
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := s.Put(context.Background(), "photos", "same.txt", "", strings.NewReader("the same bytes")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	checkUsage(t, s)
}

func TestUsageIsMeasuredAtStart(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, "node-1", 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	mustPut(t, s, "cat.txt", "meow")
	s.Close()
	if s, err = Open(dir, "node-1", 1<<30); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.usage.used != 4 {
		t.Errorf("counted %d bytes, want 4", s.usage.used)
	}
	if _, err := os.Stat(dir + "/meta.db"); err != nil || s.dbSize() == 0 {
		t.Error("the database isn't counted")
	}
}

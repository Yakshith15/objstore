package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Yakshith15/objstore/internal/meta"
)

// Run one group at a time while you work:
//
//	go test ./internal/store -run TestWriteTemp
//	go test ./internal/store -run TestPublish
//	go test ./internal/store -run TestPut

var errBoom = errors.New("boom")

// spyDisk does real file operations, writes down their order, and can make one fail.
type spyDisk struct {
	osDisk
	events []string
	fail   string // the event that should fail, for example "rename"
	before func(event string)
}

func (d *spyDisk) step(event string) error {
	if d.before != nil {
		d.before(event)
	}
	d.events = append(d.events, event)
	if d.fail == event {
		return errBoom
	}
	return nil
}

func (d *spyDisk) CreateTemp(dir string) (tempFile, error) {
	if err := d.step("create"); err != nil {
		return nil, err
	}
	f, err := d.osDisk.CreateTemp(dir)
	return &spyFile{tempFile: f, disk: d}, err
}

func (d *spyDisk) Rename(from, to string) error {
	if err := d.step("rename"); err != nil {
		return err
	}
	return d.osDisk.Rename(from, to)
}

func (d *spyDisk) SyncDir(dir string) error {
	if err := d.step("syncdir " + filepath.Base(dir)); err != nil {
		return err
	}
	return d.osDisk.SyncDir(dir)
}

type spyFile struct {
	tempFile
	disk *spyDisk
}

func (f *spyFile) Write(p []byte) (int, error) {
	if err := f.disk.step("write"); err != nil {
		return 0, err
	}
	return f.tempFile.Write(p)
}

func (f *spyFile) Sync() error {
	if err := f.disk.step("sync"); err != nil {
		return err
	}
	return f.tempFile.Sync()
}

func (f *spyFile) Close() error {
	err := f.tempFile.Close() // really close it, even when pretending to fail
	if stepErr := f.disk.step("close"); stepErr != nil {
		return stepErr
	}
	return err
}

// spyIndex runs a check just before the row is saved, and can fail instead of saving.
type spyIndex struct {
	index
	before func()
	err    error
}

func (i *spyIndex) Add(ctx context.Context, o meta.Object) (meta.Object, error) {
	if i.before != nil {
		i.before()
	}
	if i.err != nil {
		return meta.Object{}, i.err
	}
	return i.index.Add(ctx, o)
}

func newStore(t *testing.T) (*Store, *spyDisk) {
	t.Helper()
	s, err := Open(t.TempDir(), "node-1", 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	d := &spyDisk{}
	s.disk = d
	return s, d
}

func mustPut(t *testing.T, s *Store, key, body string) meta.Object {
	t.Helper()
	o, err := s.Put(context.Background(), "photos", key, "text/plain", strings.NewReader(body))
	if err != nil {
		t.Fatalf("Put(%s): %v", key, err)
	}
	return o
}

// checkBlob checks that the blob for body exists and holds exactly those bytes.
func checkBlob(t *testing.T, s *Store, body string) {
	t.Helper()
	got, err := os.ReadFile(s.blobPath(sha256.Sum256([]byte(body))))
	if err != nil {
		t.Errorf("blob is missing: %v", err)
	} else if string(got) != body {
		t.Errorf("blob holds %d wrong bytes, want %d", len(got), len(body))
	}
}

func checkNoTempFiles(t *testing.T, s *Store) {
	t.Helper()
	files, err := os.ReadDir(s.tmpDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("%d temp files left behind", len(files))
	}
}

func checkNoObject(t *testing.T, s *Store, key string) {
	t.Helper()
	if o, err := s.db.Current(context.Background(), "photos", key); !errors.Is(err, meta.ErrNotFound) {
		t.Errorf("object is visible: %+v, error %v", o, err)
	}
}

// cutOff is a client that disconnects after sending a few bytes.
func cutOff() io.Reader {
	return io.MultiReader(strings.NewReader("half a pho"), readerFunc(func([]byte) (int, error) {
		return 0, io.ErrUnexpectedEOF
	}))
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// --- writeTemp ---

func TestWriteTempSavesBytesHashAndSize(t *testing.T) {
	s, _ := newStore(t)
	for _, body := range []string{"", "meow", strings.Repeat("cat", 100_000)} {
		up, err := s.writeTemp(strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if up.hash != sha256.Sum256([]byte(body)) {
			t.Errorf("%d bytes: wrong hash", len(body))
		}
		if up.size != int64(len(body)) {
			t.Errorf("got size %d, want %d", up.size, len(body))
		}
		if filepath.Dir(up.path) != s.tmpDir() {
			t.Errorf("temp file is at %q, want it in %q", up.path, s.tmpDir())
		}
		if got, err := os.ReadFile(up.path); err != nil || string(got) != body {
			t.Errorf("temp file holds %d bytes (error %v), want %d", len(got), err, len(body))
		}
	}
}

func TestWriteTempFlushesAfterLastByte(t *testing.T) {
	s, d := newStore(t)
	if _, err := s.writeTemp(strings.NewReader("meow")); err != nil {
		t.Fatal(err)
	}
	want := []string{"create", "write", "sync", "close"}
	if got := slices.Compact(slices.Clone(d.events)); !slices.Equal(got, want) {
		t.Errorf("got steps %v, want %v", got, want)
	}
}

func TestWriteTempStreams(t *testing.T) {
	s, _ := newStore(t)
	const size, maxRead = 32 << 20, 1 << 20
	sent, biggest := 0, 0
	body := readerFunc(func(p []byte) (int, error) {
		biggest = max(biggest, len(p))
		if sent == size {
			return 0, io.EOF
		}
		n := min(len(p), size-sent)
		clear(p[:n])
		sent += n
		return n, nil
	})
	up, err := s.writeTemp(body)
	if err != nil {
		t.Fatal(err)
	}
	if up.size != size {
		t.Errorf("got size %d, want %d", up.size, size)
	}
	if biggest > maxRead {
		t.Errorf("asked for %d bytes at once; read in small pieces instead", biggest)
	}
}

func TestWriteTempCleansUpAfterFailure(t *testing.T) {
	t.Run("client disconnects", func(t *testing.T) {
		s, d := newStore(t)
		if _, err := s.writeTemp(cutOff()); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("got error %v, want the read error", err)
		}
		if !slices.Contains(d.events, "close") {
			t.Error("temp file was never closed")
		}
		checkNoTempFiles(t, s)
	})
	for _, step := range []string{"create", "write", "sync", "close"} {
		t.Run(step+" fails", func(t *testing.T) {
			s, d := newStore(t)
			d.fail = step
			if _, err := s.writeTemp(strings.NewReader("meow")); !errors.Is(err, errBoom) {
				t.Errorf("got error %v, want the %s error", err, step)
			}
			if step != "create" && !slices.Contains(d.events, "close") {
				t.Error("temp file was never closed")
			}
			checkNoTempFiles(t, s)
		})
	}
}

// --- publish ---

// stage makes a staged upload without using writeTemp.
func stage(t *testing.T, s *Store, body string) staged {
	t.Helper()
	path := filepath.Join(s.tmpDir(), "upload-test")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return staged{path: path, hash: sha256.Sum256([]byte(body)), size: int64(len(body))}
}

func TestPublishRenamesThenFlushesFolder(t *testing.T) {
	s, d := newStore(t)
	up := stage(t, s, "meow")
	if err := s.publish(up); err != nil {
		t.Fatal(err)
	}
	checkBlob(t, s, "meow")
	checkNoTempFiles(t, s)
	want := []string{"rename", fmt.Sprintf("syncdir %02x", up.hash[0])}
	if !slices.Equal(d.events, want) {
		t.Errorf("got steps %v, want %v", d.events, want)
	}
}

func TestPublishRepairsBadBlob(t *testing.T) {
	s, _ := newStore(t)
	up := stage(t, s, "meow")
	if err := os.WriteFile(s.blobPath(up.hash), []byte("rotten"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.publish(up); err != nil {
		t.Fatal(err)
	}
	checkBlob(t, s, "meow")
}

func TestPublishReportsFailure(t *testing.T) {
	s, d := newStore(t)
	up := stage(t, s, "meow")
	for _, step := range []string{"rename", fmt.Sprintf("syncdir %02x", up.hash[0])} {
		d.fail = step
		if err := s.publish(up); !errors.Is(err, errBoom) {
			t.Errorf("%s fails: got error %v, want it reported", step, err)
		}
	}
}

// --- Put ---

func TestPutSavesObject(t *testing.T) {
	s, _ := newStore(t)
	for _, body := range []string{"meow", ""} {
		o := mustPut(t, s, "cat.txt", body)
		got, err := s.db.Current(context.Background(), "photos", "cat.txt")
		if err != nil {
			t.Fatal(err)
		}
		if got != o {
			t.Errorf("Put returned %+v but the database has %+v", o, got)
		}
		if got.Hash != sha256.Sum256([]byte(body)) || got.Size != int64(len(body)) || got.ContentType != "text/plain" {
			t.Errorf("wrong details saved: %+v", got)
		}
		checkBlob(t, s, body)
		checkNoTempFiles(t, s)
	}
}

func TestPutKeepsOldVersion(t *testing.T) {
	s, _ := newStore(t)
	mustPut(t, s, "cat.txt", "old")
	mustPut(t, s, "cat.txt", "new")
	all, err := s.db.Versions(context.Background(), "photos", "cat.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Hash != sha256.Sum256([]byte("new")) {
		t.Errorf("want 2 versions with the new one first, got %+v", all)
	}
	checkBlob(t, s, "old")
	checkBlob(t, s, "new")
}

func TestPutStoresSameBytesOnce(t *testing.T) {
	s, _ := newStore(t)
	mustPut(t, s, "a.txt", "meow")
	mustPut(t, s, "b.txt", "meow")
	blobs, err := filepath.Glob(filepath.Join(s.dir, "blobs", "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(blobs) != 1 {
		t.Errorf("got %d blobs, want 1", len(blobs))
	}
}

func TestPutSavesRowLast(t *testing.T) {
	s, d := newStore(t)
	called := false
	s.index = &spyIndex{index: s.index, before: func() {
		called = true
		if n := len(d.events); n == 0 || !strings.HasPrefix(d.events[n-1], "syncdir") {
			t.Errorf("row saved before the blob was safely in place; steps so far: %v", d.events)
		}
	}}
	mustPut(t, s, "cat.txt", "meow")
	if !called {
		t.Error("Put must save the row through s.index.Add")
	}
}

func TestPutHoldsLockOnlyWhilePublishing(t *testing.T) {
	s, d := newStore(t)
	locked := func() bool {
		if s.gcLock.TryLock() {
			s.gcLock.Unlock()
			return false
		}
		return true
	}
	d.before = func(event string) {
		publishing := event == "rename" || strings.HasPrefix(event, "syncdir")
		if locked() != publishing {
			t.Errorf("at %q: lock held is %v, want %v", event, !publishing, publishing)
		}
	}
	s.index = &spyIndex{index: s.index, before: func() {
		if !locked() {
			t.Error("lock must still be held while the row is saved")
		}
		if !s.gcLock.TryRLock() {
			t.Error("use RLock, not Lock, so uploads don't block each other")
		} else {
			s.gcLock.RUnlock()
		}
	}}
	mustPut(t, s, "cat.txt", "meow")
	if locked() {
		t.Error("lock was not released")
	}

	// It must be released after a failure too, or garbage collection stops forever.
	d.before = nil
	d.fail = "rename"
	if _, err := s.Put(context.Background(), "photos", "dog.txt", "", strings.NewReader("woof")); !errors.Is(err, errBoom) {
		t.Errorf("got error %v, want the rename error", err)
	}
	if locked() {
		t.Error("lock was not released after a failure")
	}
}

func TestPutFailureLeavesNothingVisible(t *testing.T) {
	t.Run("client disconnects", func(t *testing.T) {
		s, _ := newStore(t)
		if _, err := s.Put(context.Background(), "photos", "cat.txt", "", cutOff()); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("got error %v, want the read error", err)
		}
		checkNoObject(t, s, "cat.txt")
		checkNoTempFiles(t, s)
	})
	for _, step := range []string{"create", "write", "sync", "rename", fmt.Sprintf("syncdir %02x", sha256.Sum256([]byte("meow"))[0])} {
		t.Run(step+" fails", func(t *testing.T) {
			s, d := newStore(t)
			d.fail = step
			if _, err := s.Put(context.Background(), "photos", "cat.txt", "", strings.NewReader("meow")); !errors.Is(err, errBoom) {
				t.Errorf("got error %v, want the %s error", err, step)
			}
			checkNoObject(t, s, "cat.txt")
			checkNoTempFiles(t, s)
		})
	}
}

func TestPutFailedRowKeepsSharedBlob(t *testing.T) {
	s, _ := newStore(t)
	mustPut(t, s, "a.txt", "meow")
	s.index = &spyIndex{index: s.index, err: errBoom}
	if _, err := s.Put(context.Background(), "photos", "b.txt", "", strings.NewReader("meow")); !errors.Is(err, errBoom) {
		t.Errorf("got error %v, want the database error", err)
	}
	checkBlob(t, s, "meow") // a.txt still needs it
	checkNoObject(t, s, "b.txt")
}

func TestPutConcurrentUploadsToOneKey(t *testing.T) {
	s, _ := newStore(t)
	s.disk = osDisk{} // the spy isn't safe to share
	const uploads = 20
	var wg sync.WaitGroup
	for i := range uploads {
		wg.Go(func() {
			body := bytes.Repeat([]byte{byte(i)}, 100_000)
			if _, err := s.Put(context.Background(), "photos", "cat.txt", "", bytes.NewReader(body)); err != nil {
				t.Errorf("upload %d: %v", i, err)
			}
		})
	}
	wg.Wait()

	all, err := s.db.Versions(context.Background(), "photos", "cat.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != uploads {
		t.Errorf("got %d versions, want %d", len(all), uploads)
	}
	for _, o := range all {
		got, err := os.ReadFile(s.blobPath(o.Hash))
		if err != nil || sha256.Sum256(got) != o.Hash {
			t.Errorf("version %d: blob is missing or damaged (error %v)", o.Version.Counter, err)
		}
	}
	checkNoTempFiles(t, s)
}

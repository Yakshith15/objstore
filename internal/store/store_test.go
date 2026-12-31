package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenRemovesLeftoverTempFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, "node-1", 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := os.WriteFile(filepath.Join(dir, "tmp", "upload-123"), []byte("half a pho"), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir, "node-1", 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if left, _ := os.ReadDir(s.tmpDir()); len(left) != 0 {
		t.Errorf("tmp/ still has %d files", len(left))
	}
}

func TestBlobPath(t *testing.T) {
	s := &Store{dir: "data"}
	got := s.blobPath([32]byte{0xab, 0x12})
	want := filepath.Join("data", "blobs", "ab", "ab12000000000000000000000000000000000000000000000000000000000000")
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

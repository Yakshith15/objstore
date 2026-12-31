package store

import (
	"crypto/sha256"
	"errors"
	"hash"
	"io"
	"os"
	"sync/atomic"
)

// ErrCorrupt means a blob's bytes no longer match its hash.
var ErrCorrupt = errors.New("blob is corrupt")

// Blob is an open blob file. When it is read from the first byte to the last, it
// checks the bytes against the blob's hash. If they don't match, it returns
// ErrCorrupt instead of the last piece, so nobody receives a complete but damaged
// file. Reading only a part can't be checked.
type Blob struct {
	file    *os.File
	want    [32]byte
	size    int64
	pos     int64
	hash    hash.Hash // nil when reading didn't start at the first byte
	corrupt atomic.Bool
}

func newBlob(f *os.File, want [32]byte, size int64) *Blob {
	return &Blob{file: f, want: want, size: size, hash: sha256.New()}
}

func (b *Blob) Read(p []byte) (int, error) {
	n, err := b.file.Read(p)
	b.pos += int64(n)
	if b.hash != nil && n > 0 {
		b.hash.Write(p[:n])
		if b.pos >= b.size && [32]byte(b.hash.Sum(nil)) != b.want {
			b.corrupt.Store(true)
			return 0, ErrCorrupt
		}
	}
	return n, err
}

func (b *Blob) Seek(offset int64, whence int) (int64, error) {
	pos, err := b.file.Seek(offset, whence)
	if err != nil {
		return pos, err
	}
	b.pos, b.hash = pos, nil
	if pos == 0 {
		b.hash = sha256.New()
	}
	return pos, nil
}

func (b *Blob) Close() error { return b.file.Close() }

// Corrupt reports whether reading found damaged bytes.
func (b *Blob) Corrupt() bool { return b.corrupt.Load() }

var _ io.ReadSeekCloser = (*Blob)(nil)

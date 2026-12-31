package store

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// ErrFull means an upload would take the data folder over its storage cap.
var ErrFull = errors.New("storage is full")

// usage counts the bytes in blob and temp files, so that a cap can be enforced
// without measuring the whole folder for every upload.
type usage struct {
	mu   sync.Mutex
	used int64
	max  int64
}

// reserve claims n bytes before they are written. extra is space used by files that
// aren't counted here, such as the database.
func (u *usage) reserve(n, extra int64) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.used+extra+n > u.max {
		return ErrFull
	}
	u.used += n
	return nil
}

func (u *usage) release(n int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.used -= n
}

// cappedWriter reserves space for each piece before writing it.
type cappedWriter struct {
	w        io.Writer
	usage    *usage
	extra    int64
	reserved int64
}

func (c *cappedWriter) Write(p []byte) (int, error) {
	if err := c.usage.reserve(int64(len(p)), c.extra); err != nil {
		return 0, err
	}
	c.reserved += int64(len(p))
	return c.w.Write(p)
}

// HasRoom reports whether n more bytes fit under the cap right now. It lets a large
// upload be refused before it is sent.
func (s *Store) HasRoom(n int64) bool {
	s.usage.mu.Lock()
	defer s.usage.mu.Unlock()
	return s.usage.used+s.dbSize()+max(n, 0) <= s.usage.max
}

// dbSize returns the size of the database, including its working files.
func (s *Store) dbSize() int64 {
	var total int64
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info, err := os.Stat(filepath.Join(s.dir, "meta.db"+suffix)); err == nil {
			total += info.Size()
		}
	}
	return total
}

func folderSize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}

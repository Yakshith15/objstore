package store

import (
	"errors"
	"io"
	"os"
)

// disk is the handful of file operations the write path needs. Going through an
// interface lets tests check their order and make any of them fail.
type disk interface {
	// CreateTemp creates a new, uniquely named file in dir.
	CreateTemp(dir string) (tempFile, error)
	// Rename moves a file in one step, replacing newPath if it exists.
	Rename(oldPath, newPath string) error
	// SyncDir flushes a folder, so that names added to it survive power loss.
	SyncDir(dir string) error
	Remove(path string) error
}

type tempFile interface {
	io.Writer
	Sync() error // flushes the file's bytes to disk
	Close() error
	Name() string // full path
}

type osDisk struct{}

func (osDisk) CreateTemp(dir string) (tempFile, error) { return os.CreateTemp(dir, "upload-*") }
func (osDisk) Rename(oldPath, newPath string) error    { return os.Rename(oldPath, newPath) }
func (osDisk) Remove(path string) error                { return os.Remove(path) }

func (osDisk) SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// Package faultfs simulates power loss for an append-only file, so tests can
// catch a missing fsync.
//
// Why not just kill -9 the process? After kill -9 the operating system still
// holds the written bytes in its page cache and writes them to disk later, so
// a write that was never fsynced survives anyway. A real power cut loses those
// bytes. File keeps track of which bytes were fsynced, and Crash throws away
// the rest, like a power cut would.
package faultfs

import (
	"fmt"
	"os"
	"sync"
)

// File wraps a real file opened for appending. It satisfies wal.File.
type File struct {
	mu      sync.Mutex
	f       *os.File
	path    string
	written int64 // file size including unsynced bytes
	synced  int64 // file size as of the last successful Sync
}

// Open opens path for appending, creating it if needed.
func Open(path string) (*File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &File{f: f, path: path, written: info.Size(), synced: info.Size()}, nil
}

func (f *File) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.f.Write(p)
	f.written += int64(n)
	return n, err
}

func (f *File) Sync() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.f.Sync(); err != nil {
		return err
	}
	f.synced = f.written
	return nil
}

func (f *File) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.f.Close()
}

// Crash simulates a power cut: it closes the file and cuts it back to what was
// last fsynced. keep unsynced bytes are left in place to imitate a write that
// was half done when the power went; pass 0 to drop all unsynced bytes.
// The File must not be used afterwards.
func (f *File) Crash(keep int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.f.Close() // may already be closed; the error does not matter here

	size := f.synced + min(keep, f.written-f.synced)
	if err := os.Truncate(f.path, size); err != nil {
		return fmt.Errorf("faultfs: crash truncate: %w", err)
	}
	return nil
}

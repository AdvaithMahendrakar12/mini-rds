// Package wal is the write-ahead log: an append-only file holding every write.
//
// The rule that makes it durable: Append returns only after the record has
// been fsynced. Callers acknowledge a write only after Append returns nil.
package wal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// File is what the log needs from the file it appends to. *os.File satisfies
// it; tests pass a fault-injecting file instead (see internal/faultfs).
type File interface {
	Write(p []byte) (int, error)
	Sync() error
	Close() error
}

// Options configures Open. The zero value uses real files.
type Options struct {
	// OpenFile opens the log for appending, creating it if needed.
	OpenFile func(path string) (File, error)
}

// Log is an open write-ahead log. It is safe for concurrent use.
type Log struct {
	mu   sync.Mutex
	file File
	err  error // set after a failed write or sync; the log is then unusable
}

// Open replays the log at path, calling apply for each record in order, then
// opens it for appending. A half-written record at the end (from a crash during
// an append) is cut off. Damage anywhere else returns an error wrapping
// ErrCorrupt.
func Open(path string, opts Options, apply func(Record) error) (*Log, error) {
	data, err := os.ReadFile(path)
	created := errors.Is(err, fs.ErrNotExist)
	if err != nil && !created {
		return nil, fmt.Errorf("wal: read %s: %w", path, err)
	}

	good, err := replay(data, apply)
	if err != nil {
		return nil, err
	}
	if good < int64(len(data)) {
		if err := truncate(path, good); err != nil {
			return nil, err
		}
	}

	open := opts.OpenFile
	if open == nil {
		open = openFile
	}
	f, err := open(path)
	if err != nil {
		return nil, fmt.Errorf("wal: open %s: %w", path, err)
	}
	if created {
		// A new file's name lives in its directory. Without syncing the
		// directory, a power cut can lose the whole file.
		if err := syncDir(filepath.Dir(path)); err != nil {
			f.Close()
			return nil, err
		}
	}
	return &Log{file: f}, nil
}

// Append writes r and fsyncs it. When it returns nil, r survives a power cut.
func (l *Log) Append(r Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.err != nil {
		return l.err
	}
	if _, err := l.file.Write(encode(r)); err != nil {
		l.err = fmt.Errorf("wal: write: %w", err)
		return l.err
	}
	// After a failed fsync the kernel may have dropped the dirty pages, so
	// retrying can "succeed" without the data on disk (PostgreSQL learned this
	// in 2018). The only safe move is to stop accepting writes.
	if err := l.file.Sync(); err != nil {
		l.err = fmt.Errorf("wal: sync: %w", err)
		return l.err
	}
	return nil
}

// Close closes the log file.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.file.Close()
}

// replay walks the records in data, calling apply for each valid one. It
// returns how many bytes are valid. A bad record at the tail ends the walk
// without error; a bad record followed by more data is corruption.
func replay(data []byte, apply func(Record) error) (int64, error) {
	off := 0
	for off < len(data) {
		rest := data[off:]
		if len(rest) < headerSize {
			return int64(off), nil // torn header: the crash hit mid-append
		}
		n := binary.LittleEndian.Uint32(rest[0:4])
		sum := binary.LittleEndian.Uint32(rest[4:8])
		recLen := headerSize + int64(n)

		bad := n < minPayload || n > maxPayload || recLen > int64(len(rest)) ||
			crc32.Checksum(rest[headerSize:recLen], crcTable) != sum
		if bad {
			if isTornTail(rest, recLen) {
				return int64(off), nil
			}
			return 0, fmt.Errorf("%w: bad record at offset %d", ErrCorrupt, off)
		}

		r, err := decode(rest[headerSize:recLen])
		if err != nil {
			// The CRC matched, so this is not a torn write.
			return 0, fmt.Errorf("%w: offset %d: %v", ErrCorrupt, off, err)
		}
		if err := apply(r); err != nil {
			return 0, fmt.Errorf("wal: apply record at offset %d: %w", off, err)
		}
		off += int(recLen)
	}
	return int64(off), nil
}

// isTornTail reports whether a bad record could be the result of a crash
// during the last append: it reaches the end of the file, or everything from
// it onward is zero bytes (some file systems zero-fill after a power cut).
//
// Known limit: a corrupted length field that points past the end of the file
// looks the same as a torn write, so later records would be cut off.
func isTornTail(rest []byte, recLen int64) bool {
	if recLen >= int64(len(rest)) {
		return true
	}
	for _, b := range rest {
		if b != 0 {
			return false
		}
	}
	return true
}

func openFile(path string) (File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
}

// truncate cuts the file at path to size and makes the cut durable.
func truncate(path string, size int64) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("wal: open for truncate: %w", err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		return fmt.Errorf("wal: truncate to %d: %w", size, err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("wal: sync after truncate: %w", err)
	}
	return nil
}

// syncDir fsyncs a directory so a newly created file's name is durable.
// Windows cannot open a directory this way, so it is skipped there; crash
// tests that matter run on Linux.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("wal: open dir: %w", err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("wal: sync dir: %w", err)
	}
	return nil
}

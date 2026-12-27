// Package store holds the key-value state. The map is only a fast in-memory
// copy; the write-ahead log is the source of truth, and Open rebuilds the map
// from it on every start.
package store

import (
	"fmt"
	"sync"

	"github.com/AdvaithMahendrakar12/mini-rds/internal/wal"
)

// Store is a durable key-value store. It is safe for concurrent use.
type Store struct {
	mu   sync.RWMutex // many readers at once, or one writer alone
	data map[string]string
	log  *wal.Log
}

// Open loads the log at walPath into memory and returns a ready store.
func Open(walPath string, opts wal.Options) (*Store, error) {
	s := &Store{data: make(map[string]string)}
	log, err := wal.Open(walPath, opts, s.apply)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	s.log = log
	return s, nil
}

// Get returns the value for key and whether it exists.
func (s *Store) Get(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	return v, ok
}

// Put sets key to value. When it returns nil, the write is durable.
func (s *Store) Put(key, value string) error {
	return s.write(wal.Record{Op: wal.OpPut, Key: key, Value: value})
}

// Delete removes key. Deleting a missing key is not an error.
func (s *Store) Delete(key string) error {
	return s.write(wal.Record{Op: wal.OpDelete, Key: key})
}

// Close closes the log.
func (s *Store) Close() error {
	return s.log.Close()
}

// write logs r first and only then changes the map. If the log append fails,
// the map is untouched, so readers never see a write that is not durable.
//
// The lock is held across the fsync, so writes go one at a time. Simple and
// correct; batching many writes into one fsync (group commit) comes later.
func (s *Store) write(r wal.Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.log.Append(r); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return s.apply(r)
}

// apply changes the map. The caller must hold the write lock, or be replaying
// the log before the store is shared.
func (s *Store) apply(r wal.Record) error {
	switch r.Op {
	case wal.OpPut:
		s.data[r.Key] = r.Value
	case wal.OpDelete:
		delete(s.data, r.Key)
	default:
		return fmt.Errorf("unknown op %d", r.Op)
	}
	return nil
}

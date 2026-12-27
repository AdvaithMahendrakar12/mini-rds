package wal_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/AdvaithMahendrakar12/mini-rds/internal/faultfs"
	"github.com/AdvaithMahendrakar12/mini-rds/internal/wal"
)

// openCollect opens the log at path and returns it plus every replayed record.
func openCollect(t *testing.T, path string, opts wal.Options) (*wal.Log, []wal.Record) {
	t.Helper()
	var got []wal.Record
	l, err := wal.Open(path, opts, func(r wal.Record) error {
		got = append(got, r)
		return nil
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return l, got
}

func appendAll(t *testing.T, l *wal.Log, recs ...wal.Record) {
	t.Helper()
	for _, r := range recs {
		if err := l.Append(r); err != nil {
			t.Fatalf("Append(%v): %v", r, err)
		}
	}
}

var sample = []wal.Record{
	{Op: wal.OpPut, Key: "a", Value: "1"},
	{Op: wal.OpPut, Key: "b", Value: "2"},
	{Op: wal.OpDelete, Key: "a"},
}

func assertRecords(t *testing.T, got, want []wal.Record) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d records %v, want %d %v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("record %d: got %v, want %v", i, got[i], want[i])
		}
	}
}

func TestReplayAfterReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")

	l, got := openCollect(t, path, wal.Options{})
	assertRecords(t, got, nil)
	appendAll(t, l, sample...)
	l.Close()

	l, got = openCollect(t, path, wal.Options{})
	defer l.Close()
	assertRecords(t, got, sample)
}

// A crash halfway through an append leaves a partial record at the end.
// Recovery must drop it, keep everything before it, and keep working.
func TestTornTailIsTruncated(t *testing.T) {
	for name, tail := range map[string][]byte{
		"partial header": {0x10, 0x00},
		"partial record": {0x20, 0, 0, 0, 1, 2, 3, 4, 1, 'x'},
		"zero filled":    make([]byte, 64),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wal.log")
			l, _ := openCollect(t, path, wal.Options{})
			appendAll(t, l, sample...)
			l.Close()
			goodSize := fileSize(t, path)
			appendBytes(t, path, tail)

			l, got := openCollect(t, path, wal.Options{})
			assertRecords(t, got, sample)
			if size := fileSize(t, path); size != goodSize {
				t.Fatalf("file size after recovery = %d, want %d", size, goodSize)
			}

			// The log must still accept writes after the cut.
			extra := wal.Record{Op: wal.OpPut, Key: "c", Value: "3"}
			appendAll(t, l, extra)
			l.Close()
			l, got = openCollect(t, path, wal.Options{})
			defer l.Close()
			assertRecords(t, got, append(append([]wal.Record{}, sample...), extra))
		})
	}
}

// Damage in the middle, with good records after it, is not a crash artifact.
// Recovery must refuse to start rather than silently drop the later records.
func TestCorruptionInMiddleIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	l, _ := openCollect(t, path, wal.Options{})
	appendAll(t, l, sample...)
	l.Close()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[10] ^= 0xFF // flip a byte inside the first record's payload
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = wal.Open(path, wal.Options{}, func(wal.Record) error { return nil })
	if !errors.Is(err, wal.ErrCorrupt) {
		t.Fatalf("Open error = %v, want ErrCorrupt", err)
	}
}

// Simulated power loss: whatever Append acknowledged must survive, even when
// the crash leaves half of a later, unacknowledged write on disk.
func TestAcknowledgedWritesSurvivePowerLoss(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	var ff *faultfs.File
	opts := wal.Options{OpenFile: func(p string) (wal.File, error) {
		f, err := faultfs.Open(p)
		ff = f
		return f, err
	}}

	l, _ := openCollect(t, path, opts)
	appendAll(t, l, sample...)

	// Power dies: unsynced bytes are dropped, and 5 bytes of a write that was
	// in progress (never acknowledged) reached the disk.
	if err := ff.Crash(0); err != nil {
		t.Fatal(err)
	}
	appendBytes(t, path, []byte{0x30, 0, 0, 0, 9})

	l, got := openCollect(t, path, wal.Options{})
	defer l.Close()
	assertRecords(t, got, sample)
}

// Checks the fault layer itself: bytes written without a Sync must be gone
// after Crash. If this failed, the test above would prove nothing.
func TestCrashDropsUnsyncedBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	f, err := faultfs.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("synced"))
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("-lost"))
	if err := f.Crash(0); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "synced" {
		t.Fatalf("after crash file = %q, want %q", data, "synced")
	}
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func appendBytes(t *testing.T, path string, b []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
}

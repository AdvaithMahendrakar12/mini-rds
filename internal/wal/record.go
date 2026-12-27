package wal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
)

// Op says what a record does to the key-value state.
type Op byte

const (
	OpPut    Op = 1
	OpDelete Op = 2
)

// Record is one entry in the log.
type Record struct {
	Op    Op
	Key   string
	Value string // empty for OpDelete
}

// On-disk layout of one record (all integers little-endian):
//
//	header:  [4 bytes payload length][4 bytes CRC-32C of payload]
//	payload: [1 byte op][4 bytes key length][key][value]
//
// The CRC lets recovery tell a complete record from a half-written one.
const (
	headerSize = 8
	minPayload = 1 + 4    // op + key length, with empty key and value
	maxPayload = 16 << 20 // 16 MiB; anything bigger is treated as garbage
)

// ErrCorrupt means the log is damaged somewhere other than its tail.
// Recovery refuses to guess in that case; a human must look.
var ErrCorrupt = errors.New("wal: corrupt log")

var crcTable = crc32.MakeTable(crc32.Castagnoli)

// encode turns a record into the bytes we append to the file.
func encode(r Record) []byte {
	payloadLen := minPayload + len(r.Key) + len(r.Value)
	buf := make([]byte, headerSize+payloadLen)

	p := buf[headerSize:]
	p[0] = byte(r.Op)
	binary.LittleEndian.PutUint32(p[1:5], uint32(len(r.Key)))
	copy(p[5:], r.Key)
	copy(p[5+len(r.Key):], r.Value)

	binary.LittleEndian.PutUint32(buf[0:4], uint32(payloadLen))
	binary.LittleEndian.PutUint32(buf[4:8], crc32.Checksum(p, crcTable))
	return buf
}

// decode parses a payload whose CRC has already been checked.
func decode(p []byte) (Record, error) {
	if len(p) < minPayload {
		return Record{}, fmt.Errorf("payload too short: %d bytes", len(p))
	}
	op := Op(p[0])
	if op != OpPut && op != OpDelete {
		return Record{}, fmt.Errorf("unknown op %d", op)
	}
	keyLen := binary.LittleEndian.Uint32(p[1:5])
	if uint64(keyLen) > uint64(len(p)-minPayload) {
		return Record{}, fmt.Errorf("key length %d longer than payload", keyLen)
	}
	keyEnd := minPayload + int(keyLen)
	return Record{Op: op, Key: string(p[minPayload:keyEnd]), Value: string(p[keyEnd:])}, nil
}

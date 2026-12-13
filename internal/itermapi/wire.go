package itermapi

import (
	"encoding/binary"
	"fmt"
)

// Protobuf wire types used by iTerm2's api.proto. Groups (3, 4) are never
// used by iTerm2 and are rejected as malformed.
const (
	wireVarint  = 0
	wireFixed64 = 1
	wireBytes   = 2
	wireFixed32 = 5
)

// errMalformed reports bytes that are not valid protobuf. It wraps ErrRPC so
// callers classify a decode failure as an RPC failure.
var errMalformed = fmt.Errorf("%w: malformed protobuf", ErrRPC)

func appendTag(b []byte, num, wt uint64) []byte {
	return binary.AppendUvarint(b, num<<3|wt)
}

func appendVarintField(b []byte, num, v uint64) []byte {
	return binary.AppendUvarint(appendTag(b, num, wireVarint), v)
}

func appendBoolField(b []byte, num uint64, v bool) []byte {
	var u uint64
	if v {
		u = 1
	}
	return appendVarintField(b, num, u)
}

func appendBytesField(b []byte, num uint64, v []byte) []byte {
	b = binary.AppendUvarint(appendTag(b, num, wireBytes), uint64(len(v)))
	return append(b, v...)
}

func appendStringField(b []byte, num uint64, s string) []byte {
	return appendBytesField(b, num, []byte(s))
}

// field is one decoded protobuf field. varint holds the value for varint
// fields; bytes holds the payload for length-delimited fields.
type field struct {
	num    uint64
	wt     uint64
	varint uint64
	bytes  []byte
}

// parseFields walks b field by field, calling fn for each. Fixed-width
// fields are skipped (iTerm2 sends none we read); unknown field numbers are
// passed to fn, which ignores what it does not need.
func parseFields(b []byte, fn func(field) error) error {
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 {
			return errMalformed
		}
		b = b[n:]
		f := field{num: tag >> 3, wt: tag & 7}
		if f.num == 0 {
			return errMalformed
		}
		switch f.wt {
		case wireVarint:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return errMalformed
			}
			f.varint, b = v, b[n:]
		case wireBytes:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) { //nolint:gosec // G115: n <= len(b), so the difference is non-negative
				return errMalformed
			}
			end := n + int(l) //nolint:gosec // G115: l <= len(b)-n was checked above
			f.bytes, b = b[n:end], b[end:]
		case wireFixed32:
			if len(b) < 4 {
				return errMalformed
			}
			b = b[4:]
			continue
		case wireFixed64:
			if len(b) < 8 {
				return errMalformed
			}
			b = b[8:]
			continue
		default:
			return errMalformed
		}
		if err := fn(f); err != nil {
			return err
		}
	}
	return nil
}

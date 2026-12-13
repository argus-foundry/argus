package itermapi

import (
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestParseFields_Malformed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   []byte
	}{
		{"truncated tag", []byte{0x80}},
		{"varint overflow", []byte{0x08, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}},
		{"truncated varint value", []byte{0x08, 0x80}},
		{"field number zero", []byte{0x00, 0x01}},
		{"group wire type", []byte{0x0b}},
		{"truncated length", []byte{0x0a}},
		{"length past end", []byte{0x0a, 0x02, 0x01}},
		{"truncated fixed32", []byte{0x0d, 0x01, 0x02}},
		{"truncated fixed64", []byte{0x09, 0x01, 0x02, 0x03}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := parseFields(tc.in, func(field) error { return nil })
			testutil.ErrorIs(t, err, errMalformed)
		})
	}
}

func TestParseFields_CallbackErrorStops(t *testing.T) {
	t.Parallel()
	calls := 0
	err := parseFields([]byte{0x08, 0x01, 0x08, 0x02}, func(field) error {
		calls++
		return errMalformed
	})
	testutil.ErrorIs(t, err, errMalformed)
	testutil.Equal(t, calls, 1)
}

func TestParseFields_WrongWireTypeIgnored(t *testing.T) {
	t.Parallel()
	// id (field 1) sent length-delimited instead of varint: ignored, not misread.
	m, err := decodeServerMessage([]byte{0x0a, 0x01, 0x05})
	testutil.NoError(t, err)
	testutil.Equal(t, m.id, uint64(0))
}

func TestAppendFields_RoundTrip(t *testing.T) {
	t.Parallel()
	b := appendVarintField(nil, 1, 300)
	b = appendBoolField(b, 2, true)
	b = appendBoolField(b, 3, false)
	b = appendStringField(b, 4, "hi")
	var got []field
	testutil.NoError(t, parseFields(b, func(f field) error {
		got = append(got, f)
		return nil
	}))
	testutil.Equal(t, len(got), 4)
	testutil.Equal(t, got[0].varint, uint64(300))
	testutil.Equal(t, got[1].varint, uint64(1))
	testutil.Equal(t, got[2].varint, uint64(0))
	testutil.Equal(t, string(got[3].bytes), "hi")
}

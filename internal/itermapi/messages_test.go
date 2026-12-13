package itermapi

import (
	"encoding/hex"
	"errors"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

// Golden bytes in this file were produced by the real protobuf library
// (iTerm2's Python `iterm2` 2.19 package, api_pb2), e.g.
//
//	m = api_pb2.ClientOriginatedMessage(); m.id = 1
//	m.list_sessions_request.SetInParent(); m.SerializeToString().hex()
//
// so they pin the hand-written encoder to iTerm2's api.proto field numbers.

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	testutil.NoError(t, err)
	return b
}

func TestEncodeRequests_Golden(t *testing.T) {
	t.Parallel()
	const ticketURL = "http://127.0.0.1:7743/decide#ticket=abc"
	for _, tc := range []struct {
		name string
		got  func() ([]byte, error)
		want string
	}{
		{
			name: "list sessions",
			got:  func() ([]byte, error) { return encodeListSessions(1), nil },
			want: "0801d20600",
		},
		{
			name: "create tab with browser properties",
			got: func() ([]byte, error) {
				return encodeCreateTab(2, "w1", 3, map[string]any{
					"Initial URL":    ticketURL,
					"Custom Command": "Browser",
				})
			},
			want: "0802e2065d1202773118032a1b0a0e437573746f6d20436f6d6d616e6412092242726f77736572222a380a0b496e697469616c2055524c122922687474703a2f2f3132372e302e302e313a373734332f646563696465237469636b65743d61626322",
		},
		{
			name: "create tab at index zero keeps explicit tab index",
			got:  func() ([]byte, error) { return encodeCreateTab(7, "w1", 0, nil) },
			want: "0807e20606120277311800",
		},
		{
			name: "set variable",
			got:  func() ([]byte, error) { return encodeSetVariable(3, "S1", "user.argusBoard", "1"), nil },
			want: "08039a071c0a02533112160a0f757365722e6172677573426f6172641203223122",
		},
		{
			name: "get variable",
			got:  func() ([]byte, error) { return encodeGetVariable(4, "S1", "user.argusBoard"), nil },
			want: "08049a07150a0253311a0f757365722e6172677573426f617264",
		},
		{
			name: "close sessions forced",
			got:  func() ([]byte, error) { return encodeClose(5, true, []string{"S1", "S2"}), nil },
			want: "08059a080c12080a0253310a0253322001",
		},
		{
			name: "close sessions not forced",
			got:  func() ([]byte, error) { return encodeClose(8, false, []string{"S1"}), nil },
			want: "08089a080812040a0253312000",
		},
		{
			name: "activate session",
			got:  func() ([]byte, error) { return encodeActivate(6, "S1"), nil },
			want: "080692070a1a025331200128013001",
		},
		{
			name: "get profile property",
			got:  func() ([]byte, error) { return encodeGetProfileProperty(7, "S1", []string{"Custom Command"}), nil },
			want: "0807f206140a025331120e437573746f6d20436f6d6d616e64",
		},
		{
			name: "get profile property with two keys",
			got: func() ([]byte, error) {
				return encodeGetProfileProperty(7, "S1", []string{"Custom Command", "Name"}), nil
			},
			want: "0807f2061a0a025331120e437573746f6d20436f6d6d616e6412044e616d65",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.got()
			testutil.NoError(t, err)
			testutil.Equal(t, hex.EncodeToString(got), tc.want)
		})
	}
}

func TestEncodeCreateTab_Errors(t *testing.T) {
	t.Parallel()
	t.Run("negative tab index", func(t *testing.T) {
		_, err := encodeCreateTab(1, "w1", -1, nil)
		testutil.Error(t, err)
	})
	t.Run("unencodable property", func(t *testing.T) {
		_, err := encodeCreateTab(1, "w1", 0, map[string]any{"bad": make(chan int)})
		testutil.Error(t, err)
	})
	t.Run("json value does not escape html", func(t *testing.T) {
		b, err := encodeCreateTab(1, "w1", 0, map[string]any{"Initial URL": "http://h/?a=1&b=<2>"})
		testutil.NoError(t, err)
		testutil.Contains(t, string(b), `"http://h/?a=1&b=<2>"`)
	})
}

func TestDecodeServerMessage(t *testing.T) {
	t.Parallel()
	t.Run("top-level error", func(t *testing.T) {
		m, err := decodeServerMessage(mustHex(t, "08091204626f6f6d"))
		testutil.NoError(t, err)
		testutil.Equal(t, m.id, uint64(9))
		testutil.Equal(t, m.errText, "boom")
		testutil.Equal(t, m.kind, 0)
	})
	t.Run("response kind and body", func(t *testing.T) {
		m, err := decodeServerMessage(mustHex(t, "08069207020800"))
		testutil.NoError(t, err)
		testutil.Equal(t, m.id, uint64(6))
		testutil.Equal(t, m.kind, fieldActivate)
		testutil.Equal(t, hex.EncodeToString(m.body), "0800")
	})
	t.Run("unknown fields skipped", func(t *testing.T) {
		// id=3, unknown fixed32 field 7, unknown fixed64 field 8, unknown varint 9, then activate_response.
		m, err := decodeServerMessage(mustHex(t, "08033d0100000041010000000000000048019207020800"))
		testutil.NoError(t, err)
		testutil.Equal(t, m.id, uint64(3))
		testutil.Equal(t, m.kind, fieldActivate)
	})
	t.Run("malformed", func(t *testing.T) {
		_, err := decodeServerMessage([]byte{0x08})
		testutil.ErrorIs(t, err, errMalformed)
	})
}

func TestDecodeListSessions(t *testing.T) {
	t.Parallel()
	msg, err := decodeServerMessage(mustHex(t, "0801d206570a4b0a311201311a2c12160a140a014112040a0208011a0208502205617267757312121210080112050a030a014212050a030a01430a0c1201321a0712050a030a014412067074792d573120000a0812067074792d5732"))
	testutil.NoError(t, err)
	testutil.Equal(t, msg.kind, fieldListSessions)
	got, err := decodeListSessions(msg.body)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, got, []Window{
		{ID: "pty-W1", Tabs: []Tab{
			{ID: "1", SessionIDs: []string{"A", "B", "C"}},
			{ID: "2", SessionIDs: []string{"D"}},
		}},
		{ID: "pty-W2"},
	})

	t.Run("minimized sessions follow the split tree", func(t *testing.T) {
		// Tab{tab_id="1", root{links[{session{A}}]}, minimized_sessions[{M}]}
		tab := appendStringField(nil, 2, "1")
		link := appendBytesField(nil, 1, appendStringField(nil, 1, "A"))
		tab = appendBytesField(tab, 3, appendBytesField(nil, 2, link))
		tab = appendBytesField(tab, 6, appendStringField(nil, 1, "M"))
		win := appendBytesField(appendStringField(nil, 2, "w"), 1, tab)
		got, err := decodeListSessions(appendBytesField(nil, 1, win))
		testutil.NoError(t, err)
		testutil.DeepEqual(t, got, []Window{{ID: "w", Tabs: []Tab{{ID: "1", SessionIDs: []string{"A", "M"}}}}})
	})

	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"truncated window", []byte{0x0a, 0x05, 0x01}},
		{"bad tab", appendBytesField(nil, 1, []byte{0x0a, 0x09})},
		{"bad root", appendBytesField(nil, 1, appendBytesField(nil, 1, []byte{0x1a, 0x03, 0x12}))},
		{"bad link", appendBytesField(nil, 1, appendBytesField(nil, 1, appendBytesField(nil, 3, []byte{0x12, 0x02, 0x0a, 0x05})))},
		{"bad session", appendBytesField(nil, 1, appendBytesField(nil, 1, appendBytesField(nil, 3, appendBytesField(nil, 2, []byte{0x0a, 0x02, 0x0a, 0x05}))))},
		{"bad minimized", appendBytesField(nil, 1, appendBytesField(nil, 1, appendBytesField(nil, 6, []byte{0x0a, 0x05})))},
		{"bad nested node", appendBytesField(nil, 1, appendBytesField(nil, 1, appendBytesField(nil, 3, appendBytesField(nil, 2, []byte{0x12, 0x02, 0x12, 0x05}))))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeListSessions(tc.body)
			testutil.ErrorIs(t, err, errMalformed)
		})
	}
}

func TestDecodeResponses(t *testing.T) {
	t.Parallel()
	body := func(t *testing.T, h string) []byte {
		t.Helper()
		m, err := decodeServerMessage(mustHex(t, h))
		testutil.NoError(t, err)
		return m.body
	}

	t.Run("create tab ok", func(t *testing.T) {
		id, err := decodeCreateTab(body(t, "0802e2060d080012027731180522034e4557"))
		testutil.NoError(t, err)
		testutil.Equal(t, id, "NEW")
	})
	t.Run("create tab non-OK status", func(t *testing.T) {
		_, err := decodeCreateTab(body(t, "0802e206020801"))
		testutil.ErrorIs(t, err, ErrRPC)
		testutil.Contains(t, err.Error(), "INVALID_PROFILE_NAME")
	})
	t.Run("create tab missing session id", func(t *testing.T) {
		_, err := decodeCreateTab([]byte{0x08, 0x00})
		testutil.ErrorIs(t, err, ErrRPC)
	})
	t.Run("variable set ok", func(t *testing.T) {
		vals, err := decodeVariable(body(t, "08039a07020800"))
		testutil.NoError(t, err)
		testutil.Equal(t, len(vals), 0)
	})
	t.Run("variable get value", func(t *testing.T) {
		vals, err := decodeVariable(body(t, "08049a070708001203223122"))
		testutil.NoError(t, err)
		testutil.DeepEqual(t, vals, []string{`"1"`})
	})
	t.Run("variable get null", func(t *testing.T) {
		vals, err := decodeVariable(body(t, "08049a0708080012046e756c6c"))
		testutil.NoError(t, err)
		testutil.DeepEqual(t, vals, []string{"null"})
	})
	t.Run("variable non-OK status", func(t *testing.T) {
		_, err := decodeVariable(body(t, "08049a07020802"))
		testutil.ErrorIs(t, err, ErrRPC)
		testutil.Contains(t, err.Error(), "INVALID_NAME")
	})
	t.Run("close ok", func(t *testing.T) {
		testutil.NoError(t, decodeClose(body(t, "08059a080408000800")))
	})
	t.Run("close packed statuses ok", func(t *testing.T) {
		testutil.NoError(t, decodeClose([]byte{0x0a, 0x02, 0x00, 0x00}))
	})
	t.Run("close non-OK status", func(t *testing.T) {
		err := decodeClose(body(t, "08059a080408000801"))
		testutil.ErrorIs(t, err, ErrRPC)
		testutil.Contains(t, err.Error(), "NOT_FOUND")
	})
	t.Run("close packed non-OK status", func(t *testing.T) {
		err := decodeClose([]byte{0x0a, 0x02, 0x00, 0x02})
		testutil.Contains(t, err.Error(), "USER_DECLINED")
	})
	t.Run("close packed malformed", func(t *testing.T) {
		testutil.ErrorIs(t, decodeClose([]byte{0x0a, 0x01, 0x80}), errMalformed)
	})
	t.Run("activate ok", func(t *testing.T) {
		testutil.NoError(t, decodeActivate(body(t, "08069207020800")))
	})
	t.Run("activate non-OK status", func(t *testing.T) {
		err := decodeActivate(body(t, "08069207020801"))
		testutil.ErrorIs(t, err, ErrRPC)
		testutil.Contains(t, err.Error(), "BAD_IDENTIFIER")
	})
	t.Run("profile property ok", func(t *testing.T) {
		props, err := decodeGetProfileProperty(body(t, "0807f2061f08001a1b0a0e437573746f6d20436f6d6d616e6412092242726f7773657222"))
		testutil.NoError(t, err)
		testutil.DeepEqual(t, props, map[string]string{"Custom Command": `"Browser"`})
	})
	t.Run("profile property session not found", func(t *testing.T) {
		_, err := decodeGetProfileProperty(body(t, "0807f206020801"))
		testutil.ErrorIs(t, err, ErrRPC)
		testutil.Contains(t, err.Error(), "SESSION_NOT_FOUND")
	})
	t.Run("profile property malformed entry", func(t *testing.T) {
		_, err := decodeGetProfileProperty(appendBytesField([]byte{0x08, 0x00}, 3, []byte{0x0a, 0x05}))
		testutil.ErrorIs(t, err, errMalformed)
	})
	t.Run("profile property ignores non-message fields", func(t *testing.T) {
		prop := appendVarintField(appendStringField(appendStringField(nil, 1, "k"), 2, `"v"`), 9, 1)
		props, err := decodeGetProfileProperty(appendVarintField(appendBytesField([]byte{0x08, 0x00}, 3, prop), 7, 1))
		testutil.NoError(t, err)
		testutil.DeepEqual(t, props, map[string]string{"k": `"v"`})
	})
	t.Run("unknown status code is named by number", func(t *testing.T) {
		err := decodeActivate([]byte{0x08, 0x63})
		testutil.Contains(t, err.Error(), "99")
	})

	for _, tc := range []struct {
		name string
		fn   func([]byte) error
	}{
		{"create tab", func(b []byte) error { _, err := decodeCreateTab(b); return err }},
		{"variable", func(b []byte) error { _, err := decodeVariable(b); return err }},
		{"close", decodeClose},
		{"activate", decodeActivate},
		{"profile property", func(b []byte) error { _, err := decodeGetProfileProperty(b); return err }},
	} {
		t.Run(tc.name+" malformed", func(t *testing.T) {
			err := tc.fn([]byte{0x08})
			testutil.ErrorIs(t, err, errMalformed)
			testutil.True(t, errors.Is(err, ErrRPC))
		})
	}
}

func TestDecode_IgnoresNonMessageFields(t *testing.T) {
	t.Parallel()
	// Varint fields at every level of the list tree must be skipped, not misread.
	link := appendVarintField(appendBytesField(nil, 1, appendStringField(nil, 1, "A")), 9, 1)
	node := appendVarintField(appendBytesField(nil, 2, link), 1, 1)
	tab := appendVarintField(appendBytesField(appendStringField(nil, 2, "t"), 3, node), 9, 7)
	win := appendVarintField(appendBytesField(appendStringField(nil, 2, "w"), 1, tab), 4, 2)
	body := appendVarintField(appendBytesField(nil, 1, win), 2, 5)
	got, err := decodeListSessions(body)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, got, []Window{{ID: "w", Tabs: []Tab{{ID: "t", SessionIDs: []string{"A"}}}}})

	testutil.NoError(t, decodeClose(appendVarintField(appendVarintField(nil, 1, 0), 7, 3)))
}

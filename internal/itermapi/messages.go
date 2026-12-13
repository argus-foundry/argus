package itermapi

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// Field numbers of the request/response oneof in ClientOriginatedMessage and
// ServerOriginatedMessage, pinned from iTerm2's api.proto (the golden-byte
// tests check them against the real protobuf library).
const (
	fieldID           = 1
	fieldError        = 2 // ServerOriginatedMessage only
	fieldListSessions = 106
	fieldCreateTab    = 108
	// fieldGetProfileProperty is get_profile_property_request (client) and
	// get_profile_property_response (server).
	fieldGetProfileProperty = 110
	fieldActivate           = 114
	fieldVariable           = 115
	fieldClose              = 131
)

// Status enum names, per response type, for readable errors.
var (
	createTabStatus   = []string{"OK", "INVALID_PROFILE_NAME", "INVALID_WINDOW_ID", "INVALID_TAB_INDEX", "MISSING_SUBSTITUTION"}
	variableStatus    = []string{"OK", "SESSION_NOT_FOUND", "INVALID_NAME", "MISSING_SCOPE", "TAB_NOT_FOUND", "MULTI_GET_DISALLOWED", "WINDOW_NOT_FOUND"}
	closeStatus       = []string{"OK", "NOT_FOUND", "USER_DECLINED"}
	activateStatus    = []string{"OK", "BAD_IDENTIFIER", "INVALID_OPTION"}
	profilePropStatus = []string{"OK", "SESSION_NOT_FOUND", "REQUEST_MALFORMED", "ERROR"}
)

func clientMessage(id, kind uint64, body []byte) []byte {
	b := appendVarintField(nil, fieldID, id)
	return appendBytesField(b, kind, body)
}

func encodeListSessions(id uint64) []byte {
	return clientMessage(id, fieldListSessions, nil)
}

// encodeCreateTab builds a CreateTabRequest. Profile property values are
// JSON-encoded, keys sorted so the bytes are deterministic. tab_index is
// always sent (proto2 presence): an absent index means "append at the end",
// which is not the same as index 0.
func encodeCreateTab(id uint64, windowID string, tabIndex int, props map[string]any) ([]byte, error) {
	if tabIndex < 0 || int64(tabIndex) > int64(^uint32(0)) {
		return nil, fmt.Errorf("itermapi: create tab: tab index %d out of range", tabIndex)
	}
	body := appendStringField(nil, 2, windowID)
	body = appendVarintField(body, 3, uint64(tabIndex))
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		v, err := jsonValue(props[k])
		if err != nil {
			// The key is safe to name; the value may be a ticketed URL.
			return nil, fmt.Errorf("itermapi: create tab: encode property %q: %w", k, err)
		}
		prop := appendStringField(nil, 1, k)
		prop = appendStringField(prop, 2, v)
		body = appendBytesField(body, 5, prop)
	}
	return clientMessage(id, fieldCreateTab, body), nil
}

// jsonValue encodes v as JSON without HTML escaping, so a URL keeps its
// literal & < > (both forms are valid JSON; this matches Python's json.dumps).
func jsonValue(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))), nil
}

func encodeSetVariable(id uint64, sessionID, name, value string) []byte {
	v, _ := jsonValue(value) // a string always encodes
	set := appendStringField(nil, 1, name)
	set = appendStringField(set, 2, v)
	body := appendStringField(nil, 1, sessionID)
	body = appendBytesField(body, 2, set)
	return clientMessage(id, fieldVariable, body)
}

func encodeGetVariable(id uint64, sessionID, name string) []byte {
	body := appendStringField(nil, 1, sessionID)
	body = appendStringField(body, 3, name)
	return clientMessage(id, fieldVariable, body)
}

func encodeClose(id uint64, force bool, sessionIDs []string) []byte {
	var sessions []byte
	for _, s := range sessionIDs {
		sessions = appendStringField(sessions, 1, s)
	}
	body := appendBytesField(nil, 2, sessions)
	body = appendBoolField(body, 4, force)
	return clientMessage(id, fieldClose, body)
}

// encodeActivate selects the session, its tab, and orders its window front,
// matching the Python library's Session.async_activate.
func encodeActivate(id uint64, sessionID string) []byte {
	body := appendStringField(nil, 3, sessionID)
	body = appendBoolField(body, 4, true) // order_window_front
	body = appendBoolField(body, 5, true) // select_tab
	body = appendBoolField(body, 6, true) // select_session
	return clientMessage(id, fieldActivate, body)
}

// encodeGetProfileProperty builds a GetProfilePropertyRequest for the
// session's effective profile.
func encodeGetProfileProperty(id uint64, sessionID string, keys []string) []byte {
	body := appendStringField(nil, 1, sessionID)
	for _, k := range keys {
		body = appendStringField(body, 2, k)
	}
	return clientMessage(id, fieldGetProfileProperty, body)
}

// serverMessage is a decoded ServerOriginatedMessage envelope. kind is the
// field number of the response submessage (0 if none), body its bytes.
type serverMessage struct {
	id      uint64
	errText string
	kind    uint64
	body    []byte
}

func decodeServerMessage(b []byte) (serverMessage, error) {
	var m serverMessage
	err := parseFields(b, func(f field) error {
		switch {
		case f.num == fieldID && f.wt == wireVarint:
			m.id = f.varint
		case f.num == fieldError && f.wt == wireBytes:
			m.errText = string(f.bytes)
		case f.wt == wireBytes:
			m.kind, m.body = f.num, f.bytes
		}
		return nil
	})
	return m, err
}

func statusError(op string, code uint64, names []string) error {
	name := strconv.FormatUint(code, 10)
	if code < uint64(len(names)) {
		name = names[code] + " (" + name + ")"
	}
	return fmt.Errorf("%w: %s: status %s", ErrRPC, op, name)
}

// decodeListSessions flattens ListSessionsResponse into windows and tabs in
// iTerm2's order, with each tab's session IDs depth-first through its split
// tree, followed by any minimized sessions (hidden by a maximized pane).
func decodeListSessions(b []byte) ([]Window, error) {
	var windows []Window
	err := parseFields(b, func(f field) error {
		if f.num != 1 || f.wt != wireBytes {
			return nil
		}
		w, err := decodeWindow(f.bytes)
		if err != nil {
			return err
		}
		windows = append(windows, w)
		return nil
	})
	return windows, err
}

func decodeWindow(b []byte) (Window, error) {
	var w Window
	err := parseFields(b, func(f field) error {
		if f.wt != wireBytes {
			return nil
		}
		switch f.num {
		case 1:
			t, err := decodeTab(f.bytes)
			if err != nil {
				return err
			}
			w.Tabs = append(w.Tabs, t)
		case 2:
			w.ID = string(f.bytes)
		}
		return nil
	})
	return w, err
}

func decodeTab(b []byte) (Tab, error) {
	var t Tab
	var minimized []string
	err := parseFields(b, func(f field) error {
		if f.wt != wireBytes {
			return nil
		}
		switch f.num {
		case 2:
			t.ID = string(f.bytes)
		case 3:
			return decodeNode(f.bytes, &t.SessionIDs)
		case 6:
			id, err := decodeSessionSummary(f.bytes)
			if err != nil {
				return err
			}
			minimized = append(minimized, id)
		}
		return nil
	})
	t.SessionIDs = append(t.SessionIDs, minimized...)
	return t, err
}

// decodeNode walks a SplitTreeNode depth-first, appending session IDs.
func decodeNode(b []byte, out *[]string) error {
	return parseFields(b, func(f field) error {
		if f.num != 2 || f.wt != wireBytes {
			return nil
		}
		return parseFields(f.bytes, func(l field) error {
			if l.wt != wireBytes {
				return nil
			}
			switch l.num {
			case 1:
				id, err := decodeSessionSummary(l.bytes)
				if err != nil {
					return err
				}
				*out = append(*out, id)
			case 2:
				return decodeNode(l.bytes, out)
			}
			return nil
		})
	})
}

func decodeSessionSummary(b []byte) (string, error) {
	var id string
	err := parseFields(b, func(f field) error {
		if f.num == 1 && f.wt == wireBytes {
			id = string(f.bytes)
		}
		return nil
	})
	return id, err
}

// decodeStatusAnd reads status (field 1) plus any other fields via fn.
func decodeStatusAnd(b []byte, fn func(field)) (uint64, error) {
	var status uint64
	err := parseFields(b, func(f field) error {
		if f.num == 1 && f.wt == wireVarint {
			status = f.varint
			return nil
		}
		if fn != nil {
			fn(f)
		}
		return nil
	})
	return status, err
}

func decodeCreateTab(b []byte) (string, error) {
	var sessionID string
	status, err := decodeStatusAnd(b, func(f field) {
		if f.num == 4 && f.wt == wireBytes {
			sessionID = string(f.bytes)
		}
	})
	if err != nil {
		return "", err
	}
	if status != 0 {
		return "", statusError("create tab", status, createTabStatus)
	}
	if sessionID == "" {
		return "", fmt.Errorf("%w: create tab: response has no session id", ErrRPC)
	}
	return sessionID, nil
}

// decodeVariable returns the JSON-encoded values of a VariableResponse.
func decodeVariable(b []byte) ([]string, error) {
	var values []string
	status, err := decodeStatusAnd(b, func(f field) {
		if f.num == 2 && f.wt == wireBytes {
			values = append(values, string(f.bytes))
		}
	})
	if err != nil {
		return nil, err
	}
	if status != 0 {
		return nil, statusError("variable", status, variableStatus)
	}
	return values, nil
}

// decodeClose checks every per-session status, accepting both the unpacked
// (proto2 default) and packed encodings of the repeated enum.
func decodeClose(b []byte) error {
	var statuses []uint64
	err := parseFields(b, func(f field) error {
		if f.num != 1 {
			return nil
		}
		switch f.wt {
		case wireVarint:
			statuses = append(statuses, f.varint)
		case wireBytes:
			for p := f.bytes; len(p) > 0; {
				v, n := binary.Uvarint(p)
				if n <= 0 {
					return errMalformed
				}
				statuses, p = append(statuses, v), p[n:]
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, s := range statuses {
		if s != 0 {
			return statusError("close", s, closeStatus)
		}
	}
	return nil
}

func decodeActivate(b []byte) error {
	status, err := decodeStatusAnd(b, nil)
	if err != nil {
		return err
	}
	if status != 0 {
		return statusError("activate", status, activateStatus)
	}
	return nil
}

// decodeGetProfileProperty returns each ProfileProperty's raw JSON value
// keyed by property name.
func decodeGetProfileProperty(b []byte) (map[string]string, error) {
	props := map[string]string{}
	var propErr error
	status, err := decodeStatusAnd(b, func(f field) {
		if f.num != 3 || f.wt != wireBytes || propErr != nil {
			return
		}
		var key, value string
		propErr = parseFields(f.bytes, func(p field) error {
			if p.wt != wireBytes {
				return nil
			}
			switch p.num {
			case 1:
				key = string(p.bytes)
			case 2:
				value = string(p.bytes)
			}
			return nil
		})
		props[key] = value
	})
	if err == nil {
		err = propErr
	}
	if err != nil {
		return nil, err
	}
	if status != 0 {
		return nil, statusError("get profile property", status, profilePropStatus)
	}
	return props, nil
}

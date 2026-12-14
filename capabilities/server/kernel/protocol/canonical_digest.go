package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"platformserver/platform"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"
)

type canonBuffer struct {
	buf []byte
}

const canonPoolMaxCap = platform.AcceptedResultMaxBytes + 64<<10

var canonPool = sync.Pool{
	New: func() any {
		return &canonBuffer{buf: make([]byte, 0, 16384)}
	},
}

func AppendCanonicalJSON(dst, raw []byte) ([]byte, error) {
	base := len(dst)
	out, next, err := appendCanonicalValue(dst, raw, 0)
	if err != nil || next == 0 || skipWS(raw, next) != len(raw) {
		var normalized any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&normalized); err != nil {
			return dst[:base], err
		}
		canonical, err := json.Marshal(normalized)
		if err != nil {
			return dst[:base], err
		}
		return append(dst[:base], canonical...), nil
	}
	return out, nil
}

func CanonicalDigest(value any) (string, error) {
	switch rm := value.(type) {
	case json.RawMessage:
		if len(rm) > 0 {
			if digest, ok := canonicalDigestFast(rm); ok {
				return digest, nil
			}
		}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	if digest, ok := canonicalDigestFast(raw); ok {
		return digest, nil
	}
	return fallbackCanonicalDigest(raw)
}

func canonicalDigestFast(raw []byte) (string, bool) {
	cb := canonPool.Get().(*canonBuffer)
	dst := cb.buf[:0]
	if cap(dst) < len(raw) {
		dst = make([]byte, 0, len(raw)+256)
	}
	dst, next, err := appendCanonicalValue(dst, raw, 0)
	if err != nil || next == 0 || skipWS(raw, next) != len(raw) {
		if cap(dst) <= canonPoolMaxCap {
			cb.buf = dst[:0]
			canonPool.Put(cb)
		}
		return "", false
	}
	sum := sha256.Sum256(dst)
	if cap(dst) <= canonPoolMaxCap {
		cb.buf = dst[:0]
		canonPool.Put(cb)
	}
	return hex.EncodeToString(sum[:]), true
}

func fallbackCanonicalDigest(raw []byte) (string, error) {
	var normalized any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&normalized); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

type canonMember struct {
	key      string
	rawKey   []byte
	valStart int
	valEnd   int
	seq      int
}

func skipWS(raw []byte, pos int) int {
	for pos < len(raw) {
		c := raw[pos]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			break
		}
		pos++
	}
	return pos
}

func scanStringEnd(raw []byte, pos int) (end int, hasEscape bool, ok bool) {
	if pos >= len(raw) || raw[pos] != '"' {
		return 0, false, false
	}
	i := pos + 1
	for i < len(raw) {
		c := raw[i]
		if c == '"' {
			return i + 1, hasEscape, true
		}
		if c == '\\' {
			hasEscape = true
			i += 2
			continue
		}
		i++
	}
	return 0, false, false
}

func skipJSONValue(raw []byte, pos int) (int, bool) {
	pos = skipWS(raw, pos)
	if pos >= len(raw) {
		return 0, false
	}
	switch raw[pos] {
	case '"':
		end, _, ok := scanStringEnd(raw, pos)
		return end, ok
	case '{':
		pos = skipWS(raw, pos+1)
		if pos < len(raw) && raw[pos] == '}' {
			return pos + 1, true
		}
		for {
			kEnd, _, ok := scanStringEnd(raw, pos)
			if !ok {
				return 0, false
			}
			pos = skipWS(raw, kEnd)
			if pos >= len(raw) || raw[pos] != ':' {
				return 0, false
			}
			vEnd, ok := skipJSONValue(raw, pos+1)
			if !ok {
				return 0, false
			}
			pos = skipWS(raw, vEnd)
			if pos >= len(raw) {
				return 0, false
			}
			if raw[pos] == '}' {
				return pos + 1, true
			}
			if raw[pos] != ',' {
				return 0, false
			}
			pos = skipWS(raw, pos+1)
		}
	case '[':
		pos = skipWS(raw, pos+1)
		if pos < len(raw) && raw[pos] == ']' {
			return pos + 1, true
		}
		for {
			vEnd, ok := skipJSONValue(raw, pos)
			if !ok {
				return 0, false
			}
			pos = skipWS(raw, vEnd)
			if pos >= len(raw) {
				return 0, false
			}
			if raw[pos] == ']' {
				return pos + 1, true
			}
			if raw[pos] != ',' {
				return 0, false
			}
			pos = skipWS(raw, pos+1)
		}
	default:
		i := pos
		for i < len(raw) {
			c := raw[i]
			if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			i++
		}
		return i, i > pos
	}
}

func isCleanJSONStringBody(body []byte) bool {
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c < 0x20 || c == '<' || c == '>' || c == '&' {
			return false
		}
		if c >= 0x80 {
			return utf8.Valid(body) && !bytes.Contains(body, []byte{0xe2, 0x80, 0xa8}) && !bytes.Contains(body, []byte{0xe2, 0x80, 0xa9})
		}
	}
	return true
}

func normalizeStringToken(tok []byte, hasEscape bool) (unescaped string, canon []byte, err error) {
	body := tok[1 : len(tok)-1]
	if !hasEscape && isCleanJSONStringBody(body) {
		if len(body) == 0 {
			return "", tok, nil
		}
		return unsafe.String(unsafe.SliceData(body), len(body)), tok, nil
	}
	var s string
	if err := json.Unmarshal(tok, &s); err != nil {
		return "", nil, err
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return "", nil, err
	}
	return s, encoded, nil
}

func validJSONPrimitive(tok []byte) bool {
	if len(tok) == 0 {
		return false
	}
	switch string(tok) {
	case "true", "false", "null":
		return true
	}
	// Validate JSON number grammar (RFC 8259) so malformed literals fall back cleanly.
	i := 0
	if tok[i] == '-' {
		i++
		if i >= len(tok) {
			return false
		}
	}
	if tok[i] == '0' {
		i++
	} else if tok[i] >= '1' && tok[i] <= '9' {
		for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
			i++
		}
	} else {
		return false
	}
	if i < len(tok) && tok[i] == '.' {
		i++
		if i >= len(tok) || tok[i] < '0' || tok[i] > '9' {
			return false
		}
		for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
			i++
		}
	}
	if i < len(tok) && (tok[i] == 'e' || tok[i] == 'E') {
		i++
		if i < len(tok) && (tok[i] == '+' || tok[i] == '-') {
			i++
		}
		if i >= len(tok) || tok[i] < '0' || tok[i] > '9' {
			return false
		}
		for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
			i++
		}
	}
	return i == len(tok)
}

func appendCanonicalValue(dst, raw []byte, pos int) ([]byte, int, error) {
	pos = skipWS(raw, pos)
	if pos >= len(raw) {
		return dst, 0, fmt.Errorf("unexpected EOF")
	}
	switch raw[pos] {
	case '"':
		end, hasEsc, ok := scanStringEnd(raw, pos)
		if !ok {
			return dst, 0, fmt.Errorf("unterminated string")
		}
		_, canon, err := normalizeStringToken(raw[pos:end], hasEsc)
		if err != nil {
			return dst, 0, err
		}
		return append(dst, canon...), end, nil
	case '[':
		pos = skipWS(raw, pos+1)
		dst = append(dst, '[')
		if pos < len(raw) && raw[pos] == ']' {
			return append(dst, ']'), pos + 1, nil
		}
		first := true
		for {
			if !first {
				dst = append(dst, ',')
			}
			first = false
			var err error
			dst, pos, err = appendCanonicalValue(dst, raw, pos)
			if err != nil {
				return dst, 0, err
			}
			pos = skipWS(raw, pos)
			if pos >= len(raw) {
				return dst, 0, fmt.Errorf("unterminated array")
			}
			if raw[pos] == ']' {
				return append(dst, ']'), pos + 1, nil
			}
			if raw[pos] != ',' {
				return dst, 0, fmt.Errorf("expected comma in array")
			}
			pos = skipWS(raw, pos+1)
		}
	case '{':
		objRawStart := pos + 1
		pos = skipWS(raw, objRawStart)
		dst = append(dst, '{')
		if pos < len(raw) && raw[pos] == '}' {
			return append(dst, '}'), pos + 1, nil
		}
		objBodyDst := len(dst)
		first := true
		prevKey := ""
		for {
			kEnd, hasEsc, ok := scanStringEnd(raw, pos)
			if !ok {
				return dst, 0, fmt.Errorf("invalid object key")
			}
			key, canonKey, err := normalizeStringToken(raw[pos:kEnd], hasEsc)
			if err != nil {
				return dst, 0, err
			}
			if !first && key <= prevKey {
				return appendCanonicalUnsortedObject(dst[:objBodyDst], raw, skipWS(raw, objRawStart))
			}
			p := skipWS(raw, kEnd)
			if p >= len(raw) || raw[p] != ':' {
				return dst, 0, fmt.Errorf("expected colon")
			}
			if !first {
				dst = append(dst, ',')
			}
			first = false
			prevKey = key
			dst = append(dst, canonKey...)
			dst = append(dst, ':')
			dst, pos, err = appendCanonicalValue(dst, raw, p+1)
			if err != nil {
				return dst, 0, err
			}
			pos = skipWS(raw, pos)
			if pos >= len(raw) {
				return dst, 0, fmt.Errorf("unterminated object")
			}
			if raw[pos] == '}' {
				return append(dst, '}'), pos + 1, nil
			}
			if raw[pos] != ',' {
				return dst, 0, fmt.Errorf("expected comma in object")
			}
			pos = skipWS(raw, pos+1)
		}
	default:
		end, ok := skipJSONValue(raw, pos)
		if !ok || !validJSONPrimitive(raw[pos:end]) {
			return dst, 0, fmt.Errorf("invalid primitive")
		}
		return append(dst, raw[pos:end]...), end, nil
	}
}

func appendCanonicalUnsortedObject(dst, raw []byte, pos int) ([]byte, int, error) {
	var stackBuf [24]canonMember
	members := stackBuf[:0]
	seq := 0
	for {
		kEnd, hasEsc, ok := scanStringEnd(raw, pos)
		if !ok {
			return dst, 0, fmt.Errorf("invalid object key")
		}
		key, canonKey, err := normalizeStringToken(raw[pos:kEnd], hasEsc)
		if err != nil {
			return dst, 0, err
		}
		p := skipWS(raw, kEnd)
		if p >= len(raw) || raw[p] != ':' {
			return dst, 0, fmt.Errorf("expected colon")
		}
		vStart := skipWS(raw, p+1)
		vEnd, ok := skipJSONValue(raw, vStart)
		if !ok {
			return dst, 0, fmt.Errorf("invalid member value")
		}
		members = append(members, canonMember{key: key, rawKey: canonKey, valStart: vStart, valEnd: vEnd, seq: seq})
		seq++
		pos = skipWS(raw, vEnd)
		if pos >= len(raw) {
			return dst, 0, fmt.Errorf("unterminated object")
		}
		if raw[pos] == '}' {
			pos++
			break
		}
		if raw[pos] != ',' {
			return dst, 0, fmt.Errorf("expected comma in object")
		}
		pos = skipWS(raw, pos+1)
	}
	slices.SortFunc(members, func(a, b canonMember) int {
		if c := strings.Compare(a.key, b.key); c != 0 {
			return c
		}
		return a.seq - b.seq
	})
	first := true
	for i := range members {
		if i+1 < len(members) && members[i+1].key == members[i].key {
			continue
		}
		if !first {
			dst = append(dst, ',')
		}
		first = false
		dst = append(dst, members[i].rawKey...)
		dst = append(dst, ':')
		vSlice := raw[members[i].valStart:members[i].valEnd]
		var err error
		dst, _, err = appendCanonicalValue(dst, vSlice, 0)
		if err != nil {
			return dst, 0, err
		}
	}
	return append(dst, '}'), pos, nil
}

type AcceptedStateDeltaOwner interface {
	CurrentAcceptedStateDigest() (string, error)
	AcceptedStateChange(before string) (json.RawMessage, bool, error)
}

type StateProjectionValue struct {
	Owner string
	Key   string
	Image json.RawMessage
}

type StateProjectionOwner interface {
	StorageStateValues() ([]StateProjectionValue, error)
}

func StateProjectionDigest(raw json.RawMessage) (string, bool) {
	if !bytes.Contains(raw, []byte(`"projection"`)) {
		return "", false
	}
	var hdr struct {
		Projection int    `json:"projection"`
		Digest     string `json:"digest"`
	}
	if json.Unmarshal(raw, &hdr) != nil || hdr.Projection != 1 || hdr.Digest == "" {
		return "", false
	}
	return hdr.Digest, true
}

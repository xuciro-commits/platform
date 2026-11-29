package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"
)

type canonBuffer struct {
	buf []byte
}

var canonPool = sync.Pool{
	New: func() any {
		return &canonBuffer{buf: make([]byte, 0, 8192)}
	},
}

func CanonicalDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	cb := canonPool.Get().(*canonBuffer)
	dst := cb.buf[:0]
	if cap(dst) < len(raw) {
		dst = make([]byte, 0, len(raw)+256)
	}
	dst, next, err := appendCanonicalValue(dst, raw, 0)
	if err != nil || next == 0 {
		cb.buf = dst[:0]
		canonPool.Put(cb)
		return fallbackCanonicalDigest(raw)
	}
	sum := sha256.Sum256(dst)
	if cap(dst) <= 256<<10 {
		cb.buf = dst[:0]
		canonPool.Put(cb)
	}
	return hex.EncodeToString(sum[:]), nil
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
		pos = skipWS(raw, pos+1)
		dst = append(dst, '{')
		if pos < len(raw) && raw[pos] == '}' {
			return append(dst, '}'), pos + 1, nil
		}
		var stackBuf [24]canonMember
		members := stackBuf[:0]
		seq := 0
		sorted := true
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
			if len(members) > 0 && members[len(members)-1].key >= key {
				sorted = false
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
		if !sorted {
			slices.SortFunc(members, func(a, b canonMember) int {
				if c := strings.Compare(a.key, b.key); c != 0 {
					return c
				}
				return a.seq - b.seq
			})
		}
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
			var err error
			dst, _, err = appendCanonicalValue(dst, raw[members[i].valStart:members[i].valEnd], 0)
			if err != nil {
				return dst, 0, err
			}
		}
		return append(dst, '}'), pos, nil
	default:
		end, ok := skipJSONValue(raw, pos)
		if !ok {
			return dst, 0, fmt.Errorf("invalid primitive")
		}
		return append(dst, raw[pos:end]...), end, nil
	}
}

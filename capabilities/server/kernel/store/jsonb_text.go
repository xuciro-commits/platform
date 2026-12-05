package store

import (
	"bytes"
	"cmp"
	"encoding/json"
	"platformserver/platform"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"
)

type jsonbSpan struct {
	keyOff int
	keyLen int
	kStart int
	kEnd   int
	clean  bool
	vStart int
}

type jsonbArena struct {
	dst     []byte
	scratch []byte
	spans   []jsonbSpan
}

const jsonbPoolMaxCap = platform.AcceptedResultMaxBytes + 512<<10

var jsonbPool = sync.Pool{
	New: func() any {
		return &jsonbArena{
			dst:     make([]byte, 0, 16384),
			scratch: make([]byte, 0, 8192),
			spans:   make([]jsonbSpan, 0, 64),
		}
	},
}

// jsonbText is the text PostgreSQL returns for raw once stored as jsonb: keys ordered
// by length and then bytes with the last duplicate kept, ", " and ": " separators,
// strings re-escaped by escape_json, and numbers printed by numeric_out. It reports
// false for input it does not reproduce; the append that relies on it checks the
// stored text inside the same transaction.
func jsonbText(raw []byte) ([]byte, bool) {
	arena := jsonbPool.Get().(*jsonbArena)
	dst := arena.dst[:0]
	wantCap := len(raw) + len(raw)/8 + 64
	if cap(dst) < wantCap {
		dst = make([]byte, 0, wantCap)
	}
	arena.scratch = arena.scratch[:0]
	arena.spans = arena.spans[:0]
	dst, next, ok := appendJSONBValue(arena, dst, raw, 0)
	if !ok || skipJSONBWS(raw, next) != len(raw) {
		putJSONBArena(arena, dst)
		return nil, false
	}
	out := bytes.Clone(dst)
	putJSONBArena(arena, dst)
	return out, true
}

func putJSONBArena(arena *jsonbArena, dst []byte) {
	if cap(dst) <= jsonbPoolMaxCap {
		arena.dst = dst[:0]
	} else {
		arena.dst = nil
	}
	if cap(arena.scratch) > jsonbPoolMaxCap {
		arena.scratch = nil
	} else {
		arena.scratch = arena.scratch[:0]
	}
	if cap(arena.spans) > 8192 {
		arena.spans = nil
	} else {
		arena.spans = arena.spans[:0]
	}
	jsonbPool.Put(arena)
}

func skipJSONBWS(raw []byte, pos int) int {
	for pos < len(raw) {
		c := raw[pos]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			break
		}
		pos++
	}
	return pos
}

func scanJSONBString(raw []byte, pos int) (end int, cleanASCII bool, ok bool) {
	if pos >= len(raw) || raw[pos] != '"' {
		return 0, false, false
	}
	cleanASCII = true
	i := pos + 1
	for i < len(raw) {
		c := raw[i]
		if c == '"' {
			return i + 1, cleanASCII, true
		}
		if c < 0x20 {
			return 0, false, false
		}
		if c == '\\' {
			cleanASCII = false
			i += 2
			continue
		}
		if c >= 0x80 {
			cleanASCII = false
		}
		i++
	}
	return 0, false, false
}

func decodeJSONBString(tok []byte, cleanASCII bool) (string, bool) {
	if cleanASCII {
		body := tok[1 : len(tok)-1]
		if len(body) == 0 {
			return "", true
		}
		return unsafe.String(unsafe.SliceData(body), len(body)), true
	}
	var s string
	if err := json.Unmarshal(tok, &s); err != nil || !jsonbString(s) {
		return "", false
	}
	return s, true
}

func validJSONBNumber(tok []byte) bool {
	if len(tok) == 0 {
		return false
	}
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

func appendJSONBNumber(dst, tok []byte) ([]byte, bool) {
	if !validJSONBNumber(tok) {
		return dst, false
	}
	// Fast path for canonical unsigned integers (0 or [1-9][0-9]*).
	simple := tok[0] != '-'
	if simple {
		for i := 0; i < len(tok); i++ {
			if tok[i] < '0' || tok[i] > '9' {
				simple = false
				break
			}
		}
	}
	if simple {
		return append(dst, tok...), true
	}
	text, ok := numericText(unsafe.String(unsafe.SliceData(tok), len(tok)))
	if !ok {
		return dst, false
	}
	return append(dst, text...), true
}

func jsonbKeyLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

func appendJSONBValue(arena *jsonbArena, dst, raw []byte, pos int) ([]byte, int, bool) {
	pos = skipJSONBWS(raw, pos)
	if pos >= len(raw) {
		return dst, 0, false
	}
	switch raw[pos] {
	case '"':
		end, clean, ok := scanJSONBString(raw, pos)
		if !ok {
			return dst, 0, false
		}
		if clean {
			dst = append(dst, raw[pos:end]...)
			return dst, end, true
		}
		s, ok := decodeJSONBString(raw[pos:end], false)
		if !ok {
			return dst, 0, false
		}
		return appendEscapedJSONB(dst, s), end, true
	case '[':
		pos = skipJSONBWS(raw, pos+1)
		dst = append(dst, '[')
		if pos < len(raw) && raw[pos] == ']' {
			return append(dst, ']'), pos + 1, true
		}
		for i := 0; ; i++ {
			if i > 0 {
				dst = append(dst, ',', ' ')
			}
			var ok bool
			dst, pos, ok = appendJSONBValue(arena, dst, raw, pos)
			if !ok {
				return dst, 0, false
			}
			pos = skipJSONBWS(raw, pos)
			if pos >= len(raw) {
				return dst, 0, false
			}
			if raw[pos] == ']' {
				return append(dst, ']'), pos + 1, true
			}
			if raw[pos] != ',' {
				return dst, 0, false
			}
			pos = skipJSONBWS(raw, pos+1)
		}
	case '{':
		objStart := skipJSONBWS(raw, pos+1)
		dst = append(dst, '{')
		if objStart < len(raw) && raw[objStart] == '}' {
			return append(dst, '}'), objStart + 1, true
		}
		bodyDst := len(dst)
		cur := objStart
		first := true
		prevKey := ""
		for {
			kEnd, clean, ok := scanJSONBString(raw, cur)
			if !ok {
				return dst, 0, false
			}
			key, ok := decodeJSONBString(raw[cur:kEnd], clean)
			if !ok {
				return dst, 0, false
			}
			if !first && !jsonbKeyLess(prevKey, key) {
				return appendJSONBUnsortedObject(arena, dst[:bodyDst], raw, objStart)
			}
			p := skipJSONBWS(raw, kEnd)
			if p >= len(raw) || raw[p] != ':' {
				return dst, 0, false
			}
			if !first {
				dst = append(dst, ',', ' ')
			}
			first = false
			prevKey = key
			if clean {
				dst = append(dst, raw[cur:kEnd]...)
			} else {
				dst = appendEscapedJSONB(dst, key)
			}
			dst = append(dst, ':', ' ')
			dst, cur, ok = appendJSONBValue(arena, dst, raw, p+1)
			if !ok {
				return dst, 0, false
			}
			cur = skipJSONBWS(raw, cur)
			if cur >= len(raw) {
				return dst, 0, false
			}
			if raw[cur] == '}' {
				return append(dst, '}'), cur + 1, true
			}
			if raw[cur] != ',' {
				return dst, 0, false
			}
			cur = skipJSONBWS(raw, cur+1)
		}
	default:
		end := pos
		for end < len(raw) {
			c := raw[end]
			if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			end++
		}
		tok := raw[pos:end]
		switch string(tok) {
		case "true", "false", "null":
			return append(dst, tok...), end, true
		default:
			var ok bool
			dst, ok = appendJSONBNumber(dst, tok)
			return dst, end, ok
		}
	}
}

func skipJSONBValue(raw []byte, pos int) (int, bool) {
	pos = skipJSONBWS(raw, pos)
	if pos >= len(raw) {
		return 0, false
	}
	switch raw[pos] {
	case '"':
		end, _, ok := scanJSONBString(raw, pos)
		return end, ok
	case '{':
		pos = skipJSONBWS(raw, pos+1)
		if pos < len(raw) && raw[pos] == '}' {
			return pos + 1, true
		}
		for {
			kEnd, _, ok := scanJSONBString(raw, pos)
			if !ok {
				return 0, false
			}
			pos = skipJSONBWS(raw, kEnd)
			if pos >= len(raw) || raw[pos] != ':' {
				return 0, false
			}
			vEnd, ok := skipJSONBValue(raw, pos+1)
			if !ok {
				return 0, false
			}
			pos = skipJSONBWS(raw, vEnd)
			if pos >= len(raw) {
				return 0, false
			}
			if raw[pos] == '}' {
				return pos + 1, true
			}
			if raw[pos] != ',' {
				return 0, false
			}
			pos = skipJSONBWS(raw, pos+1)
		}
	case '[':
		pos = skipJSONBWS(raw, pos+1)
		if pos < len(raw) && raw[pos] == ']' {
			return pos + 1, true
		}
		for {
			vEnd, ok := skipJSONBValue(raw, pos)
			if !ok {
				return 0, false
			}
			pos = skipJSONBWS(raw, vEnd)
			if pos >= len(raw) {
				return 0, false
			}
			if raw[pos] == ']' {
				return pos + 1, true
			}
			if raw[pos] != ',' {
				return 0, false
			}
			pos = skipJSONBWS(raw, pos+1)
		}
	default:
		end := pos
		for end < len(raw) {
			c := raw[end]
			if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			end++
		}
		return end, end > pos
	}
}

func appendJSONBUnsortedObject(arena *jsonbArena, dst, raw []byte, pos int) ([]byte, int, bool) {
	scratchBase := len(arena.scratch)
	spansBase := len(arena.spans)
	defer func() {
		arena.scratch = arena.scratch[:scratchBase]
		arena.spans = arena.spans[:spansBase]
	}()
	for {
		kEnd, clean, ok := scanJSONBString(raw, pos)
		if !ok {
			return dst, 0, false
		}
		key, ok := decodeJSONBString(raw[pos:kEnd], clean)
		if !ok {
			return dst, 0, false
		}
		p := skipJSONBWS(raw, kEnd)
		if p >= len(raw) || raw[p] != ':' {
			return dst, 0, false
		}
		vStart := skipJSONBWS(raw, p+1)
		vEnd, ok := skipJSONBValue(raw, vStart)
		if !ok {
			return dst, 0, false
		}
		keyOff := len(arena.scratch)
		arena.scratch = append(arena.scratch, key...)
		keyLen := len(arena.scratch) - keyOff
		arena.spans = append(arena.spans, jsonbSpan{
			keyOff: keyOff, keyLen: keyLen,
			kStart: pos, kEnd: kEnd, clean: clean,
			vStart: vStart,
		})

		pos = skipJSONBWS(raw, vEnd)
		if pos >= len(raw) {
			return dst, 0, false
		}
		if raw[pos] == '}' {
			pos++
			break
		}
		if raw[pos] != ',' {
			return dst, 0, false
		}
		pos = skipJSONBWS(raw, pos+1)
	}
	spans := sliceCloneSpans(arena.spans[spansBase:])
	scratch := arena.scratch
	slices.SortStableFunc(spans, func(a, b jsonbSpan) int {
		if a.keyLen != b.keyLen {
			return cmp.Compare(a.keyLen, b.keyLen)
		}
		return bytes.Compare(scratch[a.keyOff:a.keyOff+a.keyLen], scratch[b.keyOff:b.keyOff+b.keyLen])
	})
	written := 0
	for i, s := range spans {
		// Validate superseded duplicate values too so invalid JSON never slips past.
		dup := i+1 < len(spans) && spans[i+1].keyLen == s.keyLen &&
			bytes.Equal(arena.scratch[spans[i+1].keyOff:spans[i+1].keyOff+spans[i+1].keyLen], arena.scratch[s.keyOff:s.keyOff+s.keyLen])
		if dup {
			var tmp [64]byte
			if _, _, ok := appendJSONBValue(arena, tmp[:0], raw, s.vStart); !ok {
				return dst, 0, false
			}
			continue
		}
		if written > 0 {
			dst = append(dst, ',', ' ')
		}
		if s.clean {
			dst = append(dst, raw[s.kStart:s.kEnd]...)
		} else {
			keyBytes := arena.scratch[s.keyOff : s.keyOff+s.keyLen]
			dst = appendEscapedJSONB(dst, unsafe.String(unsafe.SliceData(keyBytes), len(keyBytes)))
		}
		dst = append(dst, ':', ' ')
		var ok bool
		dst, _, ok = appendJSONBValue(arena, dst, raw, s.vStart)
		if !ok {
			return dst, 0, false
		}
		written++
	}
	return append(dst, '}'), pos, true
}

func sliceCloneSpans(s []jsonbSpan) []jsonbSpan {
	return slices.Clone(s)
}

func jsonbString(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && !strings.ContainsRune(s, utf8.RuneError)
}

func appendEscapedJSONB(out []byte, s string) []byte {
	const hex = "0123456789abcdef"
	out = append(out, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\b':
			out = append(out, '\\', 'b')
		case '\f':
			out = append(out, '\\', 'f')
		case '\n':
			out = append(out, '\\', 'n')
		case '\r':
			out = append(out, '\\', 'r')
		case '\t':
			out = append(out, '\\', 't')
		case '"':
			out = append(out, '\\', '"')
		case '\\':
			out = append(out, '\\', '\\')
		default:
			if c < 0x20 {
				out = append(out, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xf])
			} else {
				out = append(out, c)
			}
		}
	}
	return append(out, '"')
}

// numericText is numeric_out of numeric_in(s): plain digits with the input's scale and
// no exponent, and no sign on zero.
func numericText(s string) (string, bool) {
	negative := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	mantissa, exponent := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || e < -300 || e > 300 {
			return "", false
		}
		mantissa, exponent = s[:i], e
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := whole + fraction
	shift := exponent - len(fraction)
	var text string
	if shift >= 0 {
		text = strings.TrimLeft(digits+strings.Repeat("0", shift), "0")
		if text == "" {
			text = "0"
		}
	} else {
		scale := -shift
		if len(digits) <= scale {
			digits = strings.Repeat("0", scale-len(digits)+1) + digits
		}
		head := strings.TrimLeft(digits[:len(digits)-scale], "0")
		if head == "" {
			head = "0"
		}
		text = head + "." + digits[len(digits)-scale:]
	}
	if negative && strings.Trim(digits, "0") != "" {
		text = "-" + text
	}
	return text, true
}

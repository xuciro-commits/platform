package store

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// jsonbText is the text PostgreSQL returns for raw once stored as jsonb: keys ordered
// by length and then bytes with the last duplicate kept, ", " and ": " separators,
// strings re-escaped by escape_json, and numbers printed by numeric_out. It reports
// false for input it does not reproduce; the append that relies on it checks the
// stored text inside the same transaction.
func jsonbText(raw []byte) ([]byte, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	out.Grow(len(raw) + len(raw)/8)
	if !writeJSONB(&out, dec) {
		return nil, false
	}
	if _, err := dec.Token(); err == nil || dec.More() {
		return nil, false
	}
	return out.Bytes(), true
}

type jsonbMember struct {
	key   string
	value []byte
}

func writeJSONB(out *bytes.Buffer, dec *json.Decoder) bool {
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	switch v := tok.(type) {
	case json.Delim:
		switch v {
		case '{':
			var members []jsonbMember
			for dec.More() {
				keyTok, err := dec.Token()
				key, ok := keyTok.(string)
				if err != nil || !ok || !jsonbString(key) {
					return false
				}
				var value bytes.Buffer
				if !writeJSONB(&value, dec) {
					return false
				}
				members = append(members, jsonbMember{key, value.Bytes()})
			}
			if end, err := dec.Token(); err != nil || end != json.Delim('}') {
				return false
			}
			slices.SortStableFunc(members, func(a, b jsonbMember) int {
				return cmp.Or(cmp.Compare(len(a.key), len(b.key)), strings.Compare(a.key, b.key))
			})
			out.WriteByte('{')
			written := 0
			for i, m := range members {
				if i+1 < len(members) && members[i+1].key == m.key {
					continue
				}
				if written > 0 {
					out.WriteString(", ")
				}
				escapeJSONB(out, m.key)
				out.WriteString(": ")
				out.Write(m.value)
				written++
			}
			out.WriteByte('}')
		case '[':
			out.WriteByte('[')
			for i := 0; dec.More(); i++ {
				if i > 0 {
					out.WriteString(", ")
				}
				if !writeJSONB(out, dec) {
					return false
				}
			}
			if end, err := dec.Token(); err != nil || end != json.Delim(']') {
				return false
			}
			out.WriteByte(']')
		default:
			return false
		}
	case string:
		if !jsonbString(v) {
			return false
		}
		escapeJSONB(out, v)
	case json.Number:
		text, ok := numericText(string(v))
		if !ok {
			return false
		}
		out.WriteString(text)
	case bool:
		out.WriteString(strconv.FormatBool(v))
	case nil:
		out.WriteString("null")
	default:
		return false
	}
	return true
}

func jsonbString(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && !strings.ContainsRune(s, utf8.RuneError)
}

func escapeJSONB(out *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	out.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		default:
			if c < 0x20 {
				out.WriteString(`\u00`)
				out.WriteByte(hex[c>>4])
				out.WriteByte(hex[c&0xf])
			} else {
				out.WriteByte(c)
			}
		}
	}
	out.WriteByte('"')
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

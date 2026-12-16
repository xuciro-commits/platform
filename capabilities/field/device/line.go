package device

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

func Scan(r *bufio.Reader) (string, error) {
	line, err := r.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	id := strings.TrimSuffix(string(line[:len(line)-1]), "\r")
	if len(id) == 0 || len(id) > 256 || !utf8.ValidString(id) || strings.TrimSpace(id) != id || strings.IndexFunc(id, func(c rune) bool { return c < 32 || c == 127 }) >= 0 {
		return "", errors.New("invalid scan")
	}
	return id, nil
}

// Label encodes one Code 128 label. Rendering has no transport side effects.
func Label(id string) ([]byte, error) {
	if len(id) == 0 || len(id) > 26 {
		return nil, errors.New("invalid label length")
	}
	for _, c := range id {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return nil, errors.New("unsupported label character")
		}
	}
	return []byte("^XA^FO20,20^BY2^BCN,90,Y,N,N^FD" + id + "^FS^XZ\r\n"), nil
}

// ReadSICS issues SI. Dynamic readings must break any preceding stable segment.
func ReadSICS(w io.Writer, r *bufio.Reader, unit string) (int64, bool, error) {
	if n, err := io.WriteString(w, "SI\r\n"); err != nil {
		return 0, false, err
	} else if n != 4 {
		return 0, false, io.ErrShortWrite
	}
	line, err := r.ReadSlice('\n')
	if err != nil {
		return 0, false, err
	}
	var parts [4][]byte
	n := 0
	for part := range bytes.FieldsSeq(line) {
		if n == len(parts) {
			return 0, false, errors.New("extra SICS response field")
		}
		parts[n] = part
		n++
	}
	if n != 4 || string(parts[0]) != "S" || (string(parts[1]) != "S" && string(parts[1]) != "D") {
		return 0, false, errors.New("SICS measurement unavailable")
	}
	shift := 0
	from := string(parts[3])
	if from != unit {
		if from == "kg" && unit == "g" || from == "g" && unit == "mg" {
			shift = 3
		} else if from == "kg" && unit == "mg" {
			shift = 6
		} else {
			return 0, false, errors.New("SICS unit mismatch")
		}
	}
	whole, fraction, dot := strings.Cut(string(parts[2]), ".")
	digits := whole
	if len(digits) > 0 && (digits[0] == '-' || digits[0] == '+') {
		digits = digits[1:]
	}
	if digits == "" || dot && fraction == "" {
		return 0, false, errors.New("invalid SICS weight")
	}
	for _, s := range []string{digits, fraction} {
		for _, c := range s {
			if c < '0' || c > '9' {
				return 0, false, errors.New("invalid SICS decimal")
			}
		}
	}
	fraction = strings.TrimRight(fraction, "0")
	if len(fraction) > shift {
		return 0, false, errors.New("SICS reading below unit resolution")
	}
	value, err := strconv.ParseInt(whole+fraction+"000000"[:shift-len(fraction)], 10, 64)
	return value, string(parts[1]) == "S", err
}

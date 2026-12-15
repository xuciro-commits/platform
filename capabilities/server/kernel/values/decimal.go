package values

import (
	"bytes"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

const (
	MaxDecimalBytes   = 128
	MaxDecimalDigits  = 76
	MaxDecimalRatBits = 256
)

// Decimal is an immutable, deterministic exact base-10 number.
// Its zero value Decimal{} represents canonical 0 ("0").
type Decimal struct {
	raw string
}

func (d Decimal) IsZero() bool { return d.raw == "" }

func (d Decimal) String() string {
	if d.raw == "" {
		return "0"
	}
	return d.raw
}

func (d Decimal) Sign() int {
	if d.raw == "" {
		return 0
	}
	if d.raw[0] == '-' {
		return -1
	}
	return 1
}

func (d Decimal) Neg() Decimal {
	if d.raw == "" {
		return Decimal{}
	}
	if d.raw[0] == '-' {
		return Decimal{raw: d.raw[1:]}
	}
	return Decimal{raw: "-" + d.raw}
}

func (d Decimal) Abs() Decimal {
	if d.raw != "" && d.raw[0] == '-' {
		return Decimal{raw: d.raw[1:]}
	}
	return d
}

func (d Decimal) Rat() *big.Rat {
	if d.raw == "" {
		return new(big.Rat)
	}
	r, ok := new(big.Rat).SetString(d.raw)
	if !ok {
		return new(big.Rat)
	}
	return r
}

func DecimalFromInt64(n int64) Decimal {
	if n == 0 {
		return Decimal{}
	}
	return Decimal{raw: strconv.FormatInt(n, 10)}
}

// RatFromFloat64Decimal converts a finite float64 constraint bound (such as 0.1 or 0.3)
// via its shortest base-10 text representation so exact decimal comparisons are not
// skewed by IEEE-754 binary approximation (e.g. SetFloat64(0.1) > 1/10).
func RatFromFloat64Decimal(f float64) (*big.Rat, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, false
	}
	return new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64))
}

func DecimalFromRat(r *big.Rat) (Decimal, error) {
	if r == nil || r.Sign() == 0 {
		return Decimal{}, nil
	}
	if r.Num().BitLen() > MaxDecimalRatBits || r.Denom().BitLen() > MaxDecimalRatBits {
		return Decimal{}, fmt.Errorf("decimal exceeds %d-bit rational budget", MaxDecimalRatBits)
	}
	den := new(big.Int).Set(r.Denom())
	two, five, one := big.NewInt(2), big.NewInt(5), big.NewInt(1)
	a, b := 0, 0
	for new(big.Int).Mod(den, two).Sign() == 0 {
		den.Quo(den, two)
		a++
		if a > MaxDecimalDigits {
			break
		}
	}
	for a <= MaxDecimalDigits && new(big.Int).Mod(den, five).Sign() == 0 {
		den.Quo(den, five)
		b++
		if b > MaxDecimalDigits {
			break
		}
	}
	places := max(a, b)
	if places > MaxDecimalDigits {
		return Decimal{}, fmt.Errorf("decimal scale exceeds %d digits", MaxDecimalDigits)
	}
	if den.Cmp(one) != 0 {
		places = 18
	}
	return ParseDecimal(r.FloatString(places))
}

func ParseDecimal(text string) (Decimal, error) {
	s := strings.TrimSpace(text)
	if s == "" || len(s) > MaxDecimalBytes {
		return Decimal{}, fmt.Errorf("invalid bounded decimal")
	}
	i := 0
	neg := false
	if s[i] == '+' || s[i] == '-' {
		neg = s[i] == '-'
		i++
		if i >= len(s) {
			return Decimal{}, fmt.Errorf("invalid bounded decimal")
		}
	}
	intStart := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	intPart := s[intStart:i]
	fracPart := ""
	if i < len(s) && s[i] == '.' {
		i++
		fracStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		fracPart = s[fracStart:i]
	}
	if len(intPart) == 0 && len(fracPart) == 0 {
		return Decimal{}, fmt.Errorf("invalid bounded decimal")
	}
	exp := 0
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		expSign := 1
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			if s[i] == '-' {
				expSign = -1
			}
			i++
		}
		expStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == expStart || i-expStart > 4 {
			return Decimal{}, fmt.Errorf("decimal exponent exceeds budget")
		}
		parsedExp, err := strconv.Atoi(s[expStart:i])
		if err != nil {
			return Decimal{}, fmt.Errorf("invalid decimal exponent")
		}
		exp = expSign * parsedExp
	}
	if i != len(s) {
		return Decimal{}, fmt.Errorf("invalid bounded decimal")
	}

	digits := strings.TrimLeft(intPart+fracPart, "0")
	if digits == "" {
		return Decimal{}, nil
	}
	scale := len(fracPart) - exp
	for scale > 0 && len(digits) > 0 && digits[len(digits)-1] == '0' {
		digits = digits[:len(digits)-1]
		scale--
	}
	if scale < 0 {
		zeros := -scale
		if len(digits)+zeros > MaxDecimalDigits {
			return Decimal{}, fmt.Errorf("decimal exceeds %d digits", MaxDecimalDigits)
		}
		digits += strings.Repeat("0", zeros)
		scale = 0
	}
	if len(digits) > MaxDecimalDigits || scale > MaxDecimalDigits {
		return Decimal{}, fmt.Errorf("decimal exceeds %d digits", MaxDecimalDigits)
	}

	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	if scale == 0 {
		b.WriteString(digits)
	} else if scale < len(digits) {
		split := len(digits) - scale
		b.WriteString(digits[:split])
		b.WriteByte('.')
		b.WriteString(digits[split:])
	} else {
		b.WriteString("0.")
		b.WriteString(strings.Repeat("0", scale-len(digits)))
		b.WriteString(digits)
	}
	canonical := b.String()
	if len(canonical) > MaxDecimalBytes {
		return Decimal{}, fmt.Errorf("decimal exceeds %d bytes", MaxDecimalBytes)
	}
	r, ok := new(big.Rat).SetString(canonical)
	if !ok || r.Num().BitLen() > MaxDecimalRatBits || r.Denom().BitLen() > MaxDecimalRatBits {
		return Decimal{}, fmt.Errorf("decimal exceeds %d-bit rational budget", MaxDecimalRatBits)
	}
	return Decimal{raw: canonical}, nil
}

func MustParseDecimal(text string) Decimal {
	d, err := ParseDecimal(text)
	if err != nil {
		panic(err)
	}
	return d
}

// Cmp returns -1 if d < other, 0 if d == other, +1 if d > other with zero allocations.
func (d Decimal) Cmp(other Decimal) int {
	if d.raw == other.raw {
		return 0
	}
	sa, sb := d.Sign(), other.Sign()
	if sa != sb {
		if sa < sb {
			return -1
		}
		return 1
	}
	if sa == 0 {
		return 0
	}
	a, b := d.raw, other.raw
	if sa < 0 {
		a, b = a[1:], b[1:]
	}
	c := cmpPositiveCanonicalDecimal(a, b)
	if sa < 0 {
		return -c
	}
	return c
}

func cmpPositiveCanonicalDecimal(a, b string) int {
	aw, af, _ := strings.Cut(a, ".")
	bw, bf, _ := strings.Cut(b, ".")
	if len(aw) != len(bw) {
		if len(aw) < len(bw) {
			return -1
		}
		return 1
	}
	if c := strings.Compare(aw, bw); c != 0 {
		return c
	}
	return strings.Compare(af, bf)
}

func (d Decimal) Add(other Decimal) (Decimal, error) {
	return DecimalFromRat(new(big.Rat).Add(d.Rat(), other.Rat()))
}

func (d Decimal) Sub(other Decimal) (Decimal, error) {
	return DecimalFromRat(new(big.Rat).Sub(d.Rat(), other.Rat()))
}

func (d Decimal) Mul(other Decimal) (Decimal, error) {
	return DecimalFromRat(new(big.Rat).Mul(d.Rat(), other.Rat()))
}

func (d Decimal) Round(digits int) (Decimal, error) {
	if digits < -18 || digits > 18 {
		return Decimal{}, fmt.Errorf("round precision %d exceeds 18 digits", digits)
	}
	exp := digits
	if exp < 0 {
		exp = -exp
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exp)), nil)
	factor := new(big.Rat).SetInt(scale)
	x := d.Rat()
	if digits >= 0 {
		x.Mul(x, factor)
	} else {
		x.Quo(x, factor)
	}
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(x.Num(), x.Denom(), remainder)
	if new(big.Int).Lsh(new(big.Int).Abs(remainder), 1).Cmp(x.Denom()) >= 0 {
		if x.Sign() < 0 {
			quotient.Sub(quotient, big.NewInt(1))
		} else {
			quotient.Add(quotient, big.NewInt(1))
		}
	}
	out := new(big.Rat).SetInt(quotient)
	if digits >= 0 {
		out.Quo(out, factor)
	} else {
		out.Mul(out, factor)
	}
	return DecimalFromRat(out)
}

func (d Decimal) MarshalJSON() ([]byte, error) {
	return []byte(d.String()), nil
}

func (d *Decimal) UnmarshalJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty decimal JSON")
	}
	if bytes.Equal(trimmed, []byte("null")) {
		*d = Decimal{}
		return nil
	}
	if !validRFC8259Number(trimmed) {
		return fmt.Errorf("decimal requires a JSON number")
	}
	parsed, err := ParseDecimal(string(trimmed))
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

func validRFC8259Number(tok []byte) bool {
	if len(tok) == 0 || len(tok) > MaxDecimalBytes {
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

package store

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestJSONBTextMatchesPostgres(t *testing.T) {
	url := os.Getenv("PLATFORM_BENCH_DATABASE")
	if url == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	corpus := []string{
		`{"z":1,"a":"hello","m":[true,false,null,3.14]}`,
		`{"b": 2, "a": "A<>&", "b": 99, "nested": {"y": [1e10, -0, 0.00010], "x": ""}}`,
		`{"emoji":"🚀","lineSep":"\u2028","escaped":"quote\"slash\\tab\t\u0001\u001f\/"}`,
		`[1E+2,-1.5e-7,12345678901234567890123,-0.0,1.50,0e5,2.5E3,7e-1]`,
		`{"":"","a\"b":"\\/","aa":{},"b":[]}`, `[]`, `{}`, `"x"`, `0`, `-12.000`, `true`, `null`,
	}
	random := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		raw, _ := json.Marshal(randomJSON(random, 0))
		corpus = append(corpus, string(raw))
	}
	for _, raw := range corpus {
		var want string
		if err := conn.QueryRow(ctx, `select $1::jsonb::text`, raw).Scan(&want); err != nil {
			if _, ok := jsonbText([]byte(raw)); ok {
				t.Fatalf("%q: PostgreSQL rejects it (%v) but jsonbText accepts it", raw, err)
			}
			continue
		}
		got, ok := jsonbText([]byte(raw))
		if !ok {
			t.Fatalf("%q: jsonbText declined input PostgreSQL stores as %q", raw, want)
		}
		if string(got) != want {
			t.Fatalf("%q:\n got %q\nwant %q", raw, got, want)
		}
	}
}

func randomJSON(r *rand.Rand, depth int) any {
	switch k := r.IntN(8); {
	case depth > 3 || k == 0:
		return json.Number(randomNumber(r))
	case k == 1:
		return randomString(r)
	case k == 2:
		return r.IntN(2) == 0
	case k == 3:
		return nil
	case k <= 5:
		items := make([]any, r.IntN(4))
		for i := range items {
			items[i] = randomJSON(r, depth+1)
		}
		return items
	default:
		object := map[string]any{}
		for range r.IntN(5) {
			object[randomString(r)] = randomJSON(r, depth+1)
		}
		return object
	}
}

func randomNumber(r *rand.Rand) string {
	n := strconv.Itoa(r.IntN(100000))
	if r.IntN(2) == 0 {
		n = "-" + n
	}
	if r.IntN(2) == 0 {
		n += "." + strings.Repeat("0", r.IntN(3)) + strconv.Itoa(r.IntN(1000))
	}
	if r.IntN(3) == 0 {
		n += []string{"e", "E", "e+", "e-"}[r.IntN(4)] + strconv.Itoa(r.IntN(12))
	}
	return n
}

func randomString(r *rand.Rand) string {
	runes := []rune{'a', 'Z', '"', '\\', '/', '\n', '\t', 0x01, 0x1f, 0x7f, 'é', '中', '🚀', '<', '&', 0x2028, ' '}
	var b strings.Builder
	for range r.IntN(8) {
		b.WriteRune(runes[r.IntN(len(runes))])
	}
	return b.String()
}

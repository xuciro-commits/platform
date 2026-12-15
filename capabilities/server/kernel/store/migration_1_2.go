package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
)

func init() {
	Migrations[1] = Migration{
		From:  1,
		Name:  "exact-decimal-and-float-split",
		Apply: migrateEpoch1To2,
	}
}

func migrateEpoch1To2(e Entry) (Entry, error) {
	if e.Kind != "accepted-result" {
		return Entry{}, fmt.Errorf("unsupported journal entry kind %q", e.Kind)
	}
	if err := validateEpoch1JSONValue(e.Principal, 0); err != nil {
		return Entry{}, fmt.Errorf("principal: %w", err)
	}
	if err := validateEpoch1JSONValue(e.Body, 0); err != nil {
		return Entry{}, fmt.Errorf("body: %w", err)
	}
	out := e
	out.At = e.At.UTC()
	out.Principal = bytes.Clone(e.Principal)
	out.Body = bytes.Clone(e.Body)
	if e.Versions != nil {
		out.Versions = maps.Clone(e.Versions)
	}
	return out, nil
}

func validateEpoch1JSONValue(raw []byte, pos int) error {
	if len(raw) == 0 || !json.Valid(raw) {
		return fmt.Errorf("invalid JSON")
	}
	end, err := scanEpoch1JSONTokens(raw, pos)
	if err != nil {
		return err
	}
	if skipJSONBWS(raw, end) != len(raw) {
		return fmt.Errorf("trailing tokens")
	}
	return nil
}

func scanEpoch1JSONTokens(raw []byte, pos int) (int, error) {
	pos = skipJSONBWS(raw, pos)
	if pos >= len(raw) {
		return 0, fmt.Errorf("unexpected end of JSON")
	}
	switch raw[pos] {
	case '"':
		end, _, ok := scanJSONBString(raw, pos)
		if !ok {
			return 0, fmt.Errorf("invalid string")
		}
		return end, nil
	case '[':
		pos = skipJSONBWS(raw, pos+1)
		if pos < len(raw) && raw[pos] == ']' {
			return pos + 1, nil
		}
		for {
			var err error
			pos, err = scanEpoch1JSONTokens(raw, pos)
			if err != nil {
				return 0, err
			}
			pos = skipJSONBWS(raw, pos)
			if pos >= len(raw) {
				return 0, fmt.Errorf("unterminated array")
			}
			if raw[pos] == ']' {
				return pos + 1, nil
			}
			if raw[pos] != ',' {
				return 0, fmt.Errorf("expected array separator")
			}
			pos = skipJSONBWS(raw, pos+1)
		}
	case '{':
		pos = skipJSONBWS(raw, pos+1)
		if pos < len(raw) && raw[pos] == '}' {
			return pos + 1, nil
		}
		for {
			kEnd, _, ok := scanJSONBString(raw, pos)
			if !ok {
				return 0, fmt.Errorf("invalid object key")
			}
			pos = skipJSONBWS(raw, kEnd)
			if pos >= len(raw) || raw[pos] != ':' {
				return 0, fmt.Errorf("expected key separator")
			}
			var err error
			pos, err = scanEpoch1JSONTokens(raw, pos+1)
			if err != nil {
				return 0, err
			}
			pos = skipJSONBWS(raw, pos)
			if pos >= len(raw) {
				return 0, fmt.Errorf("unterminated object")
			}
			if raw[pos] == '}' {
				return pos + 1, nil
			}
			if raw[pos] != ',' {
				return 0, fmt.Errorf("expected object separator")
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
		tok := raw[pos:end]
		switch string(tok) {
		case "true", "false", "null":
			return end, nil
		default:
			if !validJSONBNumber(tok) {
				return 0, fmt.Errorf("invalid numeric token %q", string(tok))
			}
			return end, nil
		}
	}
}

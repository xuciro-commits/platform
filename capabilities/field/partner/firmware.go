// Package partner implements independent second-brand drivers and upgrade
// guards using only the public Meridian driver/1 wire contracts.
package partner

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Version [3]int

func ParseVersion(raw string) (Version, error) {
	s := strings.TrimSpace(raw)
	for _, prefix := range []string{"FW ", "fw ", "VER ", "ver ", "V", "v"} {
		if after, ok := strings.CutPrefix(s, prefix); ok {
			s = strings.TrimSpace(after)
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return Version{}, fmt.Errorf("invalid firmware version %q", raw)
	}
	var v Version
	for i, p := range parts {
		if p == "" {
			return Version{}, fmt.Errorf("invalid firmware version %q", raw)
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("invalid firmware version %q", raw)
		}
		v[i] = n
	}
	return v, nil
}

func (v Version) Compare(o Version) int {
	for i := range v {
		if v[i] != o[i] {
			if v[i] < o[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

type FirmwareRange struct {
	Min Version
	Max Version
}

func ParseRange(minRaw, maxRaw string) (FirmwareRange, error) {
	lo, err := ParseVersion(minRaw)
	if err != nil {
		return FirmwareRange{}, err
	}
	hi, err := ParseVersion(maxRaw)
	if err != nil {
		return FirmwareRange{}, err
	}
	if lo.Compare(hi) >= 0 {
		return FirmwareRange{}, errors.New("firmware range min must be below max")
	}
	return FirmwareRange{Min: lo, Max: hi}, nil
}

func (r FirmwareRange) Check(banner string) (string, Version, error) {
	model, fwRaw, ok := strings.Cut(strings.TrimSpace(banner), ",")
	model = strings.TrimSpace(model)
	if !ok || model == "" {
		return "", Version{}, fmt.Errorf("malformed firmware banner %q", banner)
	}
	v, err := ParseVersion(fwRaw)
	if err != nil {
		return "", Version{}, err
	}
	if v.Compare(r.Min) < 0 || v.Compare(r.Max) >= 0 {
		return model, v, fmt.Errorf("firmware %s outside certified range [%s, %s)", v, r.Min, r.Max)
	}
	return model, v, nil
}

type Profile struct {
	Role        string `json:"role"`
	Brand       string `json:"brand"`
	Source      string `json:"source"`
	Capability  string `json:"capability,omitempty"`
	Listen      string `json:"listen"`
	Upstream    string `json:"upstream"`
	ScaleUnit   string `json:"scaleUnit,omitempty"`
	PollMS      int    `json:"pollMs,omitempty"`
	MinFirmware string `json:"minFirmware"`
	MaxFirmware string `json:"maxFirmware"`
}

func dialUpstream(endpoint string, timeout time.Duration) (net.Conn, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "tcp" || u.Hostname() == "" || u.Port() == "" || u.Path != "" {
		return nil, errors.New("partner upstream requires tcp://host:port")
	}
	conn, err := net.DialTimeout("tcp", u.Host, timeout)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	return conn, nil
}

func ProbeProfile(p Profile) (string, Version, error) {
	rng, err := ParseRange(p.MinFirmware, p.MaxFirmware)
	if err != nil {
		return "", Version{}, err
	}
	query := "\x1bx9_\r\n"
	switch p.Role {
	case "sbi":
	case "tspl":
		query = "~!T\r\n"
	default:
		return "", Version{}, fmt.Errorf("unsupported partner role %q", p.Role)
	}
	conn, err := dialUpstream(p.Upstream, 2*time.Second)
	if err != nil {
		return "", Version{}, err
	}
	defer conn.Close()
	if _, err := conn.Write([]byte(query)); err != nil {
		return "", Version{}, err
	}
	r := bufio.NewReader(conn)
	line, err := r.ReadString('\n')
	if err != nil {
		return "", Version{}, err
	}
	model, ver, err := rng.Check(line)
	if err != nil {
		return model, ver, err
	}
	if p.Role == "tspl" {
		if _, err := conn.Write([]byte("~!S\r\n")); err != nil {
			return model, ver, err
		}
		status, err := r.ReadString('\n')
		if err != nil {
			return model, ver, err
		}
		if code := strings.TrimSpace(status); code != "00" {
			return model, ver, fmt.Errorf("printer status not ready: %s", code)
		}
	}
	return model, ver, nil
}

func writeAtomic(dir, name string, v any) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".partner-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := json.NewEncoder(f).Encode(v); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, name))
}

func Activate(dir string, candidate Profile) (string, Version, error) {
	model, ver, err := ProbeProfile(candidate)
	if err != nil {
		return model, ver, err
	}
	cur := filepath.Join(dir, "current.json")
	if raw, err := os.ReadFile(cur); err == nil {
		var prev Profile
		if json.Unmarshal(raw, &prev) == nil {
			if err := writeAtomic(dir, "previous.json", prev); err != nil {
				return "", Version{}, err
			}
		}
	}
	return model, ver, writeAtomic(dir, "current.json", candidate)
}

func Rollback(dir string) (Profile, string, Version, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "previous.json"))
	if err != nil {
		return Profile{}, "", Version{}, errors.New("no previous partner profile available")
	}
	var prev Profile
	if err := json.Unmarshal(raw, &prev); err != nil {
		return Profile{}, "", Version{}, err
	}
	model, ver, err := ProbeProfile(prev)
	if err != nil {
		return prev, model, ver, err
	}
	return prev, model, ver, writeAtomic(dir, "current.json", prev)
}

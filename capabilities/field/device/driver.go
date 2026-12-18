package device

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"strings"

	"platformfield"
)

// Select once at connection time. Only the adapter reads the wire. The
// capture loop owns binding, timing, continuity checks and terminal states.
type nextSample func(*field.Sample) error
type driver struct {
	poll bool
	open func(Reader, Port, field.Binding) (nextSample, error)
}

var drivers = map[string]driver{
	"modbus-tcp": {true, registerDriver},
	"modbus-rtu": {true, registerDriver},
	"sics":       {true, scaleDriver},
	"mqtt":       {false, subscriptionDriver},
	"opcua-json": {false, subscriptionDriver},
	"driver/1":   {false, externalDriver},
}

func registerDriver(d Reader, c Port, _ field.Binding) (nextSample, error) {
	d.Register.RTU = d.Protocol == "modbus-rtu"
	return func(s *field.Sample) error {
		v, err := d.Register.Read(c, uint16(s.Sequence))
		s.Value = v
		return err
	}, nil
}

func scaleDriver(_ Reader, c Port, b field.Binding) (nextSample, error) {
	r := bufio.NewReader(c)
	return func(s *field.Sample) error {
		v, stable, err := ReadSICS(c, r, b.Unit)
		s.Value = v
		if !stable {
			s.Quality = field.Dynamic
		}
		return err
	}, nil
}

func subscriptionDriver(d Reader, c Port, b field.Binding) (nextSample, error) {
	m, err := Subscribe(c, d.Topic)
	if err != nil {
		return nil, err
	}
	decode := d.DataSet.Decode
	if d.Protocol == "mqtt" {
		decode = func(data []byte) (uint64, int64, int64, error) { return parseSample(data, b.Unit) }
	}
	return func(s *field.Sample) error {
		data, err := m.publish()
		if err != nil {
			return err
		}
		s.Sequence, s.AtUS, s.Value, err = decode(data)
		return err
	}, nil
}

// The partner process never receives a tenant token, job ID or business
// payload. The locally selected channel and generation identify the stream.
func externalDriver(_ Reader, c Port, b field.Binding) (nextSample, error) {
	for _, s := range []string{b.Contract, b.Unit, b.Source, b.Generation} {
		if strings.ContainsAny(s, " \t\r\n,") {
			return nil, errors.New("driver identity must use nonempty single tokens")
		}
	}
	if _, err := fmt.Fprintf(c, "meridian/1 %s %s %s %s\n", b.Contract, b.Unit, b.Source, b.Generation); err != nil {
		return nil, err
	}
	r := bufio.NewReader(c)
	return func(s *field.Sample) error {
		line, err := r.ReadSlice('\n')
		if err != nil {
			return err
		}
		raw := bytes.TrimRight(line, "\r\n")
		if bytes.Count(raw, []byte(",")) == 4 {
			idx := bytes.LastIndexByte(raw, ',')
			switch string(raw[idx+1:]) {
			case "stable":
				s.Quality = field.Good
			case "dynamic":
				s.Quality = field.Dynamic
			default:
				return errors.New("driver sample state must be stable or dynamic")
			}
			raw = raw[:idx]
		}
		s.Sequence, s.AtUS, s.Value, err = parseSample(raw, b.Unit)
		return err
	}, nil
}

package device

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"time"

	"platformfield"
)

type Reader struct {
	Preview  func(field.Sample, bool) `json:"-"`
	DataSet  DataSet                  `json:"dataset,omitempty"`
	Protocol string                   `json:"protocol"`
	Endpoint string                   `json:"endpoint"`
	PollMS   int                      `json:"pollMs,omitempty"`
	Register Register                 `json:"register,omitempty"`
	Topic    string                   `json:"topic,omitempty"`
	Baud     int                      `json:"baud,omitempty"`
}

type Port interface {
	io.ReadWriteCloser
	SetDeadline(time.Time) error
}

func Connect(endpoint string, baud int, deadline time.Time) (Port, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid device endpoint")
	}
	if u.Scheme == "serial" && u.Host == "" {
		return openSerial(u.Path, baud)
	}
	d := &net.Dialer{Deadline: deadline}
	if u.Path != "" || u.Hostname() == "" || u.Port() == "" {
		return nil, errors.New("device endpoint needs host and port")
	}
	switch u.Scheme {
	case "tcp":
		return d.Dial("tcp", u.Host)
	case "tls":
		return tls.DialWithDialer(d, "tcp", u.Host, &tls.Config{MinVersion: tls.VersionTLS12})
	default:
		return nil, errors.New("expected serial, tcp or tls endpoint")
	}
}

// Capture opens a fresh connection per operation. Polling clocks come from
// the local adapter, MQTT carries source times and sequence numbers.
func (d Reader) Capture(op field.Operation, b field.Binding) (field.Result, error) {
	c, err := field.Open(op, b)
	if err != nil {
		return field.Result{}, err
	}
	end := op.UntilUS
	if b.UntilUS != 0 {
		end = min(end, b.UntilUS)
	}
	now := time.Now().UnixMicro()
	if c.Advance(now) {
		return c.Result(), nil
	}
	err = d.Stream(b, op.FromUS, end, op.Need.MaxGapUS, func(s field.Sample) bool {
		done := c.Observe(s)
		if d.Preview != nil && (!done || c.Result().State == field.Captured) {
			d.Preview(s, done)
		}
		return !done
	})
	if err != nil && !c.Advance(time.Now().UnixMicro()) {
		return field.Result{}, err
	}
	return c.Result(), nil
}

// Stream owns one physical connection. The consumer attaches and detaches
// work without renegotiating the protocol or restarting device sequencing.
func (d Reader) Stream(b field.Binding, start, end, gap int64, observe func(field.Sample) bool) error {
	driver, ok := drivers[d.Protocol]
	if !ok {
		return errors.New("unknown measurement protocol")
	}
	if driver.poll && (d.PollMS <= 0 || d.PollMS > 3600000 || int64(d.PollMS)*1000 >= gap) {
		return errors.New("poll interval outside sampling policy")
	}
	until := func(at int64) time.Time {
		return time.UnixMicro(at + min(gap, end-at))
	}
	deadline := until(start)
	conn, err := Connect(d.Endpoint, d.Baud, deadline)
	if err != nil {
		return fmt.Errorf("connect %s: %w", b.Source, err)
	}
	defer conn.Close()
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}
	read, err := driver.open(d, conn, b)
	if err != nil {
		return err
	}
	for i := uint64(1); ; i++ {
		s := field.Sample{Binding: b.ID, Sequence: i, Quality: field.Good}
		err = read(&s)
		if err != nil {
			return fmt.Errorf("%s read: %w", d.Protocol, err)
		}
		now := time.Now().UnixMicro()
		if driver.poll {
			s.AtUS = now
		} else if s.AtUS > now || s.AtUS < now-gap {
			s.Quality = field.UnknownClock
		}
		if !observe(s) {
			return nil
		}
		deadline = until(s.AtUS)
		if err = conn.SetDeadline(deadline); err != nil {
			return err
		}
		if driver.poll {
			time.Sleep(min(time.Duration(d.PollMS)*time.Millisecond, time.Until(deadline)))
		}
	}
}

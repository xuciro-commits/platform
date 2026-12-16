// Package device implements the device wire formats used by Meridian.
// Network addresses and serial settings stay outside the measurement engine.
package device

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Register reads a single 16-bit value or two consecutive words, most significant first.
type Register struct {
	frame    [16]byte
	Unit     byte   `json:"unit"`
	Function byte   `json:"function"`
	Address  uint16 `json:"address"`
	Wide     bool   `json:"wide"`
	Signed   bool   `json:"signed"`
	RTU      bool   `json:"-"`
}

func crc(data []byte) uint16 {
	v := uint16(0xffff)
	for _, b := range data {
		v ^= uint16(b)
		for range 8 {
			if v&1 != 0 {
				v = v>>1 ^ 0xa001
			} else {
				v >>= 1
			}
		}
	}
	return v
}

func (r *Register) Read(port io.ReadWriter, tx uint16) (int64, error) {
	if r.Function != 3 && r.Function != 4 || r.RTU && (r.Unit == 0 || r.Unit > 247) || r.Wide && r.Address == 65535 {
		return 0, errors.New("invalid Modbus read configuration")
	}
	words := byte(1)
	if r.Wide {
		words = 2
	}
	buf := &r.frame
	*buf = [16]byte{byte(tx >> 8), byte(tx), 0, 0, 0, 6, r.Unit, r.Function, byte(r.Address >> 8), byte(r.Address), 0, words}
	req := buf[:12]
	if r.RTU {
		binary.LittleEndian.PutUint16(buf[12:], crc(buf[6:12]))
		req = buf[6:14]
	}
	if n, err := port.Write(req); err != nil {
		return 0, err
	} else if n != len(req) {
		return 0, io.ErrShortWrite
	}
	if !r.RTU {
		if _, err := io.ReadFull(port, buf[:6]); err != nil {
			return 0, err
		}
		if binary.BigEndian.Uint16(buf[:]) != tx || binary.BigEndian.Uint16(buf[2:]) != 0 {
			return 0, errors.New("Modbus transaction mismatch")
		}
	}
	body := buf[6:]
	if _, err := io.ReadFull(port, body[:3]); err != nil {
		return 0, err
	}
	if body[0] != r.Unit || body[1]&0x7f != r.Function {
		return 0, errors.New("Modbus source mismatch")
	}
	size := 3
	if body[1] == r.Function {
		if body[2] != 2*words {
			return 0, errors.New("Modbus byte count mismatch")
		}
		size += int(body[2])
	}
	if r.RTU {
		size += 2
	} else if binary.BigEndian.Uint16(buf[4:]) != uint16(size) {
		return 0, errors.New("Modbus length mismatch")
	}
	if _, err := io.ReadFull(port, body[3:size]); err != nil {
		return 0, err
	}
	if r.RTU && crc(body[:size]) != 0 {
		return 0, errors.New("Modbus CRC mismatch")
	}
	if body[1] != r.Function {
		return 0, fmt.Errorf("Modbus exception %d", body[2])
	}
	if r.Wide {
		v := binary.BigEndian.Uint32(body[3:])
		if r.Signed {
			return int64(int32(v)), nil
		}
		return int64(v), nil
	}
	v := binary.BigEndian.Uint16(body[3:])
	if r.Signed {
		return int64(int16(v)), nil
	}
	return int64(v), nil
}

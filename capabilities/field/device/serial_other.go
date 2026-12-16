//go:build !darwin && !linux

package device

import "errors"

func openSerial(string, int) (Port, error) {
	return nil, errors.New("use a serial TCP bridge on this OS")
}

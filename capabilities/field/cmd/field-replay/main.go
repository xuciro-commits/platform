// Command field-replay evaluates one isolated trace from stdin. No device or host I/O.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"platformfield"
)

func main() {
	if err := replay(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func replay(in io.Reader, out io.Writer) error {
	d := json.NewDecoder(in)
	d.DisallowUnknownFields()
	var header struct {
		Operation field.Operation `json:"operation"`
		Binding   field.Binding   `json:"binding"`
	}
	if err := d.Decode(&header); err != nil {
		return fmt.Errorf("trace header: %w", err)
	}
	c, err := field.Open(header.Operation, header.Binding)
	if err != nil {
		return err
	}
	for i := 1; ; i++ {
		// Missing is different from a measured zero.
		var row struct {
			field.Sample
			Reading *int64 `json:"value,string"`
		}
		if err := d.Decode(&row); err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("sample %d: %w", i, err)
		}
		if row.Reading == nil {
			return fmt.Errorf("sample %d: missing value", i)
		}
		row.Value = *row.Reading
		c.Observe(row.Sample)
	}
	return json.NewEncoder(out).Encode(c.Result())
}

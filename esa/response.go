package esa

import (
	"encoding/json"
	"fmt"
	"io"
)

// A complete JSON value can precede a second document or a transfer error.
// Do not report success until the response has ended cleanly.
func decodeResponse(reader io.Reader, dst any) error {
	dec := json.NewDecoder(reader)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		if err != nil {
			return fmt.Errorf("trailing data: %w", err)
		}
		return fmt.Errorf("multiple JSON values")
	}
	return nil
}

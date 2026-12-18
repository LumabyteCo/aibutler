// Package jsonio provides bounded, strict JSON reading for HTTP handlers
// and remote API clients.
//
// Two habits it replaces:
//
//   - io.ReadAll(io.LimitReader(body, N)), which silently TRUNCATES. A valid
//     JSON prefix followed by an ignored tail is then accepted as if it were
//     the whole document, and a proxy and the application can disagree about
//     what was sent.
//   - json.NewDecoder(body).Decode(&v) with no cap at all, which lets a
//     remote peer stream an unbounded body and exhaust memory.
package jsonio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	// DefaultRequestLimit caps inbound HTTP request bodies at 1 MiB.
	DefaultRequestLimit = 1 << 20
	// DefaultResponseLimit caps remote API responses at 16 MiB. Model and
	// embedding responses can be large but sit far below this in practice.
	DefaultResponseLimit = 16 << 20
)

// ErrTooLarge reports that the input exceeded the configured byte limit.
var ErrTooLarge = errors.New("json: input exceeds the size limit")

// ErrTrailingData reports a second JSON value or garbage after the first.
var ErrTrailingData = errors.New("json: unexpected data after the first JSON value")

// IsTooLarge reports whether err is a size-limit rejection, so handlers can
// answer 413 rather than 400.
func IsTooLarge(err error) bool { return errors.Is(err, ErrTooLarge) }

// ReadAll reads r up to limit bytes (default DefaultRequestLimit when
// limit <= 0).
//
// It reads limit+1 so an oversized input is DETECTED instead of silently
// truncated: a truncated valid prefix is otherwise indistinguishable from
// the whole document.
func ReadAll(r io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = DefaultRequestLimit
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w (%d bytes)", ErrTooLarge, limit)
	}
	return data, nil
}

// Decode reads exactly one JSON value from r with a hard byte cap and
// rejects trailing data.
func Decode(r io.Reader, limit int64, out any) error {
	return decode(r, limit, out, false)
}

// DecodeStrict is Decode plus DisallowUnknownFields, for structs whose
// fields drive security decisions (capabilities, device IDs, tokens).
func DecodeStrict(r io.Reader, limit int64, out any) error {
	return decode(r, limit, out, true)
}

func decode(r io.Reader, limit int64, out any, strict bool) error {
	data, err := ReadAll(r, limit)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(out); err != nil {
		return err
	}
	// A single JSON value must be the entire payload: a valid prefix with a
	// second value or garbage behind it lets two components disagree about
	// the request.
	if dec.More() {
		return ErrTrailingData
	}
	return nil
}

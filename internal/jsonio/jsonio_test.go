package jsonio

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// infiniteReader yields the same byte forever, simulating a peer that never
// stops sending.
type infiniteReader struct{}

func (infiniteReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

func TestReadAllUnderAtAndOverLimit(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		limit   int64
		wantErr bool
	}{
		{name: "well under the limit", input: "abc", limit: 10},
		{name: "exactly at the limit", input: "abcdefghij", limit: 10},
		{name: "one byte over", input: "abcdefghijk", limit: 10, wantErr: true},
		{name: "far over", input: strings.Repeat("x", 100), limit: 10, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := ReadAll(strings.NewReader(tc.input), tc.limit)
			if tc.wantErr {
				if !IsTooLarge(err) {
					t.Fatalf("err = %v, want a size-limit rejection", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(data) != tc.input {
				t.Errorf("data = %q, want the exact input (no truncation)", data)
			}
		})
	}
}

// TestReadAllTerminatesOnEndlessInput is the DoS case: an unbounded stream
// must be cut off at the cap rather than read until memory runs out.
func TestReadAllTerminatesOnEndlessInput(t *testing.T) {
	_, err := ReadAll(infiniteReader{}, 1024)
	if !IsTooLarge(err) {
		t.Fatalf("err = %v, want the endless stream to be rejected at the cap", err)
	}
}

func TestDecodeSingleValueOnly(t *testing.T) {
	var v struct {
		A int `json:"a"`
	}
	if err := Decode(strings.NewReader(`{"a":1}`), 100, &v); err != nil {
		t.Fatalf("valid single value: %v", err)
	}
	if v.A != 1 {
		t.Errorf("A = %d, want 1", v.A)
	}
	// Trailing whitespace is fine.
	if err := Decode(strings.NewReader("{\"a\":2}\n  \t"), 100, &v); err != nil {
		t.Errorf("trailing whitespace should be accepted: %v", err)
	}
	// A second value behind a valid first one is not.
	if err := Decode(strings.NewReader(`{"a":1}{"a":2}`), 100, &v); !errors.Is(err, ErrTrailingData) {
		t.Errorf("two values: err = %v, want ErrTrailingData", err)
	}
	// Garbage behind a valid value is rejected too.
	if err := Decode(strings.NewReader(`{"a":1} this-is-not-json`), 100, &v); err == nil {
		t.Error("trailing garbage was accepted")
	}
	// Empty body.
	if err := Decode(strings.NewReader(""), 100, &v); err == nil {
		t.Error("empty body was accepted")
	}
}

func TestDecodeStrictRejectsUnknownFields(t *testing.T) {
	var v struct {
		DeviceID string `json:"device_id"`
	}
	payload := `{"device_id":"cover.living_room","entity_id":"cover.garage_door"}`
	// Permissive decode tolerates the extra field...
	if err := Decode(strings.NewReader(payload), 1000, &v); err != nil {
		t.Fatalf("permissive decode: %v", err)
	}
	// ...strict decode refuses it, which is what a security-relevant struct
	// should ask for when an extra key could change the operation's meaning.
	if err := DecodeStrict(strings.NewReader(payload), 1000, &v); err == nil {
		t.Fatal("strict decode accepted an unknown field")
	}
}

func TestDecodeEnforcesLimitBeforeParsing(t *testing.T) {
	var v map[string]any
	huge := `{"a":"` + strings.Repeat("x", 4096) + `"}`
	err := Decode(bytes.NewBufferString(huge), 64, &v)
	if !IsTooLarge(err) {
		t.Fatalf("err = %v, want a size-limit rejection", err)
	}
}

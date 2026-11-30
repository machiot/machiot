package msg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
)

var ulidRe = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

// JSONCodec is the v1 codec. MaxBytes <= 0 means DefaultMaxBytes.
type JSONCodec struct{ MaxBytes int }

var _ Codec = JSONCodec{}

func (c JSONCodec) max() int {
	if c.MaxBytes <= 0 {
		return DefaultMaxBytes
	}
	return c.MaxBytes
}

// wire mirrors Envelope with pointers so that missing fields are detectable.
type wire struct {
	V   *int            `json:"v"`
	ID  *string         `json:"id"`
	T   *Type           `json:"t"`
	TS  *int64          `json:"ts"`
	Seq *uint64         `json:"seq"`
	Exp *int64          `json:"exp"`
	B   json.RawMessage `json:"b"`
}

// Decode parses and validates one envelope. Unknown top-level fields are ignored.
func (c JSONCodec) Decode(data []byte) (Envelope, error) {
	if len(data) > c.max() {
		return Envelope{}, fmt.Errorf("%w: %d bytes, limit %d", ErrTooLarge, len(data), c.max())
	}
	// encoding/json matches struct keys case-insensitively; go through a map so
	// only the exact lowercase keys count (protocol §2).
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Envelope{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	var w wire
	for key, dst := range map[string]any{"v": &w.V, "id": &w.ID, "t": &w.T, "ts": &w.TS, "seq": &w.Seq, "exp": &w.Exp, "b": &w.B} {
		if v, ok := raw[key]; ok {
			if err := json.Unmarshal(v, dst); err != nil {
				return Envelope{}, fmt.Errorf("%w: field %q: %v", ErrMalformed, key, err)
			}
		}
	}
	if err := w.validate(); err != nil {
		return Envelope{}, err
	}
	e := Envelope{V: *w.V, ID: *w.ID, T: *w.T, TS: *w.TS, Seq: *w.Seq, B: w.B}
	if w.Exp != nil {
		e.Exp = *w.Exp
	}
	return e, nil
}

// Encode serialises an envelope. It refuses anything Decode would reject.
func (c JSONCodec) Encode(e Envelope) ([]byte, error) {
	if e.B == nil {
		e.B = json.RawMessage("{}")
	}
	data, err := json.Marshal(e)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if _, err := c.Decode(data); err != nil {
		return nil, err
	}
	return data, nil
}

func (w wire) validate() error {
	switch {
	case w.V == nil:
		return missing("v")
	case w.ID == nil:
		return missing("id")
	case w.T == nil:
		return missing("t")
	case w.TS == nil:
		return missing("ts")
	case w.Seq == nil:
		return missing("seq")
	case w.B == nil:
		return missing("b")
	}
	if *w.V < 1 {
		return bad("v", "must be >= 1")
	}
	if !ulidRe.MatchString(*w.ID) {
		return bad("id", "must be a ULID")
	}
	if *w.T == "" {
		return bad("t", "must not be empty")
	}
	if *w.Seq < 1 {
		return bad("seq", "must be >= 1")
	}
	if b := bytes.TrimSpace(w.B); len(b) == 0 || b[0] != '{' {
		return bad("b", "must be an object")
	}
	if *w.T == TypeCmd && w.Exp == nil {
		return missing("exp")
	}
	return nil
}

func missing(field string) error {
	return fmt.Errorf("%w: missing field %q", ErrMalformed, field)
}

func bad(field, why string) error {
	return fmt.Errorf("%w: field %q %s", ErrMalformed, field, why)
}

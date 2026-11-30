package msg

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const validID = "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D"

func TestDecode(t *testing.T) {
	id := `"id":"` + validID + `"`
	tests := []struct {
		name    string
		in      string
		wantErr error
	}{
		{"valid telem", `{"v":1,` + id + `,"t":"telem","ts":1731052800,"seq":1,"b":{}}`, nil},
		{"valid cmd", `{"v":1,` + id + `,"t":"cmd","ts":1,"seq":1,"exp":30,"b":{}}`, nil},
		{"unknown top-level field ignored", `{"v":1,` + id + `,"t":"telem","ts":1,"seq":1,"b":{},"zz":5}`, nil},
		{"unknown type accepted at envelope level", `{"v":1,` + id + `,"t":"future","ts":1,"seq":1,"b":{}}`, nil},
		{"missing v", `{` + id + `,"t":"telem","ts":1,"seq":1,"b":{}}`, ErrMalformed},
		{"missing id", `{"v":1,"t":"telem","ts":1,"seq":1,"b":{}}`, ErrMalformed},
		{"missing t", `{"v":1,` + id + `,"ts":1,"seq":1,"b":{}}`, ErrMalformed},
		{"missing ts", `{"v":1,` + id + `,"t":"telem","seq":1,"b":{}}`, ErrMalformed},
		{"missing seq", `{"v":1,` + id + `,"t":"telem","ts":1,"b":{}}`, ErrMalformed},
		{"missing b", `{"v":1,` + id + `,"t":"telem","ts":1,"seq":1}`, ErrMalformed},
		{"v as string", `{"v":"1",` + id + `,"t":"telem","ts":1,"seq":1,"b":{}}`, ErrMalformed},
		{"v zero", `{"v":0,` + id + `,"t":"telem","ts":1,"seq":1,"b":{}}`, ErrMalformed},
		{"id not a ULID", `{"v":1,"id":"nope","t":"telem","ts":1,"seq":1,"b":{}}`, ErrMalformed},
		{"empty t", `{"v":1,` + id + `,"t":"","ts":1,"seq":1,"b":{}}`, ErrMalformed},
		{"seq zero", `{"v":1,` + id + `,"t":"telem","ts":1,"seq":0,"b":{}}`, ErrMalformed},
		{"b is array", `{"v":1,` + id + `,"t":"telem","ts":1,"seq":1,"b":[]}`, ErrMalformed},
		{"b is null", `{"v":1,` + id + `,"t":"telem","ts":1,"seq":1,"b":null}`, ErrMalformed},
		{"cmd without exp", `{"v":1,` + id + `,"t":"cmd","ts":1,"seq":1,"b":{}}`, ErrMalformed},
		{"uppercase keys are not envelope fields", `{"V":1,"ID":"` + validID + `","T":"cmd","TS":1,"SEQ":1,"EXP":5,"B":{}}`, ErrMalformed},
		{"not json", `{`, ErrMalformed},
		{"top level array", `[]`, ErrMalformed},
		{"too large", `{"v":1,` + id + `,"t":"telem","ts":1,"seq":1,"b":{"x":"` + strings.Repeat("x", 4100) + `"}}`, ErrTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := JSONCodec{}.Decode([]byte(tt.in))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got error %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestDecodeExactKeyWins(t *testing.T) {
	in := `{"v":1,"V":99,"id":"` + validID + `","t":"telem","ts":1,"seq":1,"b":{}}`
	e, err := JSONCodec{}.Decode([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if e.V != 1 {
		t.Fatalf("V = %d, want 1", e.V)
	}
}

func TestDecodeHonoursMaxBytes(t *testing.T) {
	in := `{"v":1,"id":"` + validID + `","t":"telem","ts":1,"seq":1,"b":{}}`
	_, err := JSONCodec{MaxBytes: 10}.Decode([]byte(in))
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v, want ErrTooLarge", err)
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	in := Envelope{V: 1, ID: validID, T: TypeCmd, TS: 100, Seq: 7, Exp: 130, B: json.RawMessage(`{"n":"ping","a":{}}`)}
	data, err := JSONCodec{}.Encode(in)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	out, err := JSONCodec{}.Decode(data)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.V != in.V || out.ID != in.ID || out.T != in.T || out.TS != in.TS || out.Seq != in.Seq || out.Exp != in.Exp || string(out.B) != string(in.B) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", out, in)
	}
}

func TestEncodeDefaultsEmptyBody(t *testing.T) {
	data, err := JSONCodec{}.Encode(Envelope{V: 1, ID: validID, T: TypeTelem, TS: 1, Seq: 1})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if !strings.Contains(string(data), `"b":{}`) {
		t.Fatalf("want empty object body, got %s", data)
	}
}

func TestEncodeRejectsInvalid(t *testing.T) {
	_, err := JSONCodec{}.Encode(Envelope{V: 1, ID: "bad", T: TypeTelem, TS: 1, Seq: 1})
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("got %v, want ErrMalformed", err)
	}
}

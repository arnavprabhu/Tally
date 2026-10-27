package idekit

import (
	"math"
	"testing"
)

// lenField builds a length-delimited field header (field 1, wire 2) with length l
// followed by body. It is how a hostile server would craft an oversized length.
func lenField(l uint64, body []byte) []byte {
	b := appendVarint(nil, uint64(1<<3|2))
	b = appendVarint(b, l)
	return append(b, body...)
}

// TestProtoDecodeHostileLengths: crafted length varints must be rejected with an
// error, never panic (int(l) overflows to negative for l >= 2^63, and n+int(l)
// can wrap before the old `int(l) < 0` check ran).
func TestProtoDecodeHostileLengths(t *testing.T) {
	cases := map[string][]byte{
		"len=2^63+9 (wraps to n+int(l) < 0)": lenField(1<<63+9, []byte("abc")),
		"len=2^63 (int(l) negative)":         lenField(1<<63, []byte("abc")),
		"len=MaxUint64 (int(l) == -1)":       lenField(math.MaxUint64, []byte("abc")),
		"len=MaxInt64":                       lenField(math.MaxInt64, []byte("abc")),
		"len=MaxInt64-1":                     lenField(math.MaxInt64-1, []byte("abc")),
		"len one past end":                   lenField(4, []byte("abc")),
		"len header truncated":               {0x0a, 0x80},
		"len missing":                        {0x0a},
		"fixed64 truncated":                  {0x09, 1, 2, 3},
		"fixed32 truncated":                  {0x0d, 1, 2},
		"varint truncated":                   {0x08, 0xff},
		"varint 11 bytes":                    {0x08, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01},
		"key truncated":                      {0x80},
		"unknown wire type 3":                {0x0b},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("ProtoDecode panicked: %v", r)
				}
			}()
			if _, err := ProtoDecode(in); err == nil {
				t.Fatalf("want error for %x", in)
			}
		})
	}
	// Boundary: a length that exactly consumes the rest is fine.
	fs, err := ProtoDecode(lenField(3, []byte("abc")))
	if err != nil || len(fs) != 1 || string(fs[0].Bytes) != "abc" {
		t.Fatalf("exact-length field: %v %+v", err, fs)
	}
	if fs, err := ProtoDecode(lenField(0, nil)); err != nil || len(fs) != 1 || len(fs[0].Bytes) != 0 {
		t.Fatalf("empty field: %v %+v", err, fs)
	}
}

// FuzzProtoDecode: arbitrary bytes must never panic, and any decoded slice must
// lie within the input.
func FuzzProtoDecode(f *testing.F) {
	f.Add(lenField(1<<63+9, []byte("abc")))
	f.Add(ProtoAppendVarint(ProtoAppendBytes(nil, 1, []byte("x")), 2, 7))
	f.Fuzz(func(t *testing.T, b []byte) {
		fs, _ := ProtoDecode(b)
		for _, f := range fs {
			if len(f.Bytes) > len(b) {
				t.Fatalf("field longer than input")
			}
		}
	})
}

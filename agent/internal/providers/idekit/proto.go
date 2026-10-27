package idekit

import "errors"

// Minimal protobuf wire-format support (used by Windsurf's ConnectRPC endpoint).

// ProtoField is one decoded field.
type ProtoField struct {
	Num    int
	Wire   int
	Varint uint64
	Bytes  []byte
}

var errProto = errors.New("malformed protobuf")

func readVarint(b []byte, i int) (uint64, int, error) {
	var v uint64
	for shift := uint(0); shift < 64; shift += 7 {
		if i >= len(b) {
			return 0, i, errProto
		}
		c := b[i]
		i++
		v |= uint64(c&0x7f) << shift
		if c < 0x80 {
			return v, i, nil
		}
	}
	return 0, i, errProto
}

// ProtoDecode decodes one message level into fields (unknown wire types error).
func ProtoDecode(b []byte) ([]ProtoField, error) {
	var out []ProtoField
	i := 0
	for i < len(b) {
		key, n, err := readVarint(b, i)
		if err != nil {
			return out, err
		}
		i = n
		f := ProtoField{Num: int(key >> 3), Wire: int(key & 7)}
		switch f.Wire {
		case 0:
			f.Varint, i, err = readVarint(b, i)
			if err != nil {
				return out, err
			}
		case 1:
			if i+8 > len(b) {
				return out, errProto
			}
			f.Bytes = b[i : i+8]
			i += 8
		case 2:
			l, n, err := readVarint(b, i)
			// Compare in uint64 against the bytes remaining *before* converting:
			// int(l) can be negative, and n+int(l) can wrap, for hostile lengths.
			if err != nil || l > uint64(len(b)-n) {
				return out, errProto
			}
			f.Bytes = b[n : n+int(l)]
			i = n + int(l)
		case 5:
			if i+4 > len(b) {
				return out, errProto
			}
			f.Bytes = b[i : i+4]
			i += 4
		default:
			return out, errProto
		}
		out = append(out, f)
	}
	return out, nil
}

// ProtoAppendVarint appends a varint field.
func ProtoAppendVarint(dst []byte, num int, v uint64) []byte {
	dst = appendVarint(dst, uint64(num<<3))
	return appendVarint(dst, v)
}

// ProtoAppendBytes appends a length-delimited field.
func ProtoAppendBytes(dst []byte, num int, v []byte) []byte {
	dst = appendVarint(dst, uint64(num<<3|2))
	dst = appendVarint(dst, uint64(len(v)))
	return append(dst, v...)
}

func appendVarint(dst []byte, v uint64) []byte {
	for v >= 0x80 {
		dst = append(dst, byte(v)|0x80)
		v >>= 7
	}
	return append(dst, byte(v))
}

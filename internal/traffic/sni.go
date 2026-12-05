package traffic

import "errors"

var ErrNotTLS = errors.New("traffic: not a TLS ClientHello")

const maxHello = 16 * 1024

var ErrShort = errors.New("traffic: need more bytes")

type Hello struct {
	SNI  string
	ALPN []string
	ECH  bool
}

func ParseClientHello(b []byte) (Hello, error) {
	var h Hello
	if len(b) < 5 {
		return h, ErrShort
	}
	if b[0] != 0x16 || b[1] != 0x03 {
		return h, ErrNotTLS
	}
	n := int(b[3])<<8 | int(b[4])
	if n > maxHello {
		return h, ErrNotTLS
	}
	if len(b) < 5+n {
		return h, ErrShort
	}
	p := b[5 : 5+n]
	if len(p) < 4 || p[0] != 0x01 {
		return h, ErrNotTLS
	}
	hl := int(p[1])<<16 | int(p[2])<<8 | int(p[3])
	if hl > len(p)-4 {
		return h, ErrNotTLS
	}
	p = p[4 : 4+hl]
	r := reader{b: p}
	r.skip(2 + 32)
	r.skip(int(r.u8()))
	r.skip(int(r.u16()))
	r.skip(int(r.u8()))
	if r.bad {
		return h, ErrNotTLS
	}
	if r.left() == 0 {
		return h, nil
	}
	ext := reader{b: r.bytes(int(r.u16()))}
	if r.bad {
		return h, ErrNotTLS
	}
	for ext.left() > 0 && !ext.bad {
		typ := ext.u16()
		data := reader{b: ext.bytes(int(ext.u16()))}
		switch typ {
		case 0x0000:
			list := reader{b: data.bytes(int(data.u16()))}
			for list.left() > 0 && !list.bad {
				kind := list.u8()
				name := list.bytes(int(list.u16()))
				if kind == 0 && !list.bad && h.SNI == "" && len(name) <= 253 {
					h.SNI = string(name)
				}
			}
		case 0x0010:
			list := reader{b: data.bytes(int(data.u16()))}
			for list.left() > 0 && !list.bad && len(h.ALPN) < 16 {
				p := list.bytes(int(list.u8()))
				if !list.bad {
					h.ALPN = append(h.ALPN, string(p))
				}
			}
		case 0xfe0d:
			h.ECH = true
		}
	}
	if ext.bad {
		return h, ErrNotTLS
	}
	return h, nil
}

type reader struct {
	b   []byte
	bad bool
}

func (r *reader) left() int { return len(r.b) }

func (r *reader) bytes(n int) []byte {
	if r.bad || n < 0 || n > len(r.b) {
		r.bad = true
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) skip(n int) { r.bytes(n) }

func (r *reader) u8() byte {
	b := r.bytes(1)
	if b == nil {
		return 0
	}
	return b[0]
}

func (r *reader) u16() uint16 {
	b := r.bytes(2)
	if b == nil {
		return 0
	}
	return uint16(b[0])<<8 | uint16(b[1])
}

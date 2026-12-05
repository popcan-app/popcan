package deviceapi

import "bytes"

const (
	DefaultMaxAccessUnit = 4 << 20
	nalSlice             = 1
	nalIDR               = 5
	nalSEI               = 6
	nalSPS               = 7
	nalPPS               = 8
	nalAUD               = 9
)

var startCode = []byte{0, 0, 1}

type AccessUnit struct {
	Data     []byte
	SPS      []byte
	Config   []byte
	Keyframe bool
	Gap      bool
}

type Splitter struct {
	max      int
	pend     []byte
	scan     int
	inNAL    bool
	au       []byte
	sps      []int
	vcl      bool
	vclAt    int
	idr      bool
	pps      bool
	dropping bool
	gap      bool
}

func NewSplitter(maxUnit int) *Splitter {
	if maxUnit <= 0 {
		maxUnit = DefaultMaxAccessUnit
	}
	return &Splitter{max: maxUnit}
}

func (s *Splitter) Pending() bool { return s.inNAL && len(s.pend) > 0 || s.vcl }

func (s *Splitter) Write(p []byte, emit func(AccessUnit)) {
	s.pend = append(s.pend, p...)
	for {
		from := max(s.scan, 0)
		i := bytes.Index(s.pend[from:], startCode)
		if i < 0 {
			if !s.inNAL {
				s.discard(len(s.pend) - 2)
				return
			}
			s.scan = max(len(s.pend)-2, 0)
			if len(s.pend)-2 > 2*s.max {
				s.overflow(emit)
				s.inNAL = false
				s.discard(len(s.pend) - 2)
			}
			return
		}
		i += from
		switch {
		case s.inNAL && i > 2*s.max:
			s.overflow(emit)
		case s.inNAL:
			s.addNAL(bytes.TrimRight(s.pend[:i], "\x00"), emit)
		case nonZero(s.pend[:i]):
			s.gap = true
		}
		s.inNAL = true
		s.pend = s.pend[i+len(startCode):]
		s.scan = 0
	}
}

func (s *Splitter) Flush(emit func(AccessUnit)) {
	if s.inNAL && len(s.pend) > 0 {
		s.addNAL(bytes.TrimRight(s.pend, "\x00"), emit)
	}
	s.pend, s.scan, s.inNAL = nil, 0, false
	if s.vcl && !s.dropping {
		s.emit(emit)
	}
}

func (s *Splitter) overflow(emit func(AccessUnit)) {
	s.addNAL(s.pend[:min(len(s.pend), 2)], emit)
	s.lose()
}

func (s *Splitter) discard(n int) {
	if n <= 0 {
		return
	}
	n = min(n, len(s.pend))
	if nonZero(s.pend[:n]) {
		s.gap = true
	}
	s.pend = s.pend[:copy(s.pend, s.pend[n:])]
	s.scan = 0
}

func nonZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return true
		}
	}
	return false
}

func (s *Splitter) lose() {
	s.gap, s.dropping = true, true
	s.reset()
}

func (s *Splitter) reset() {
	s.au, s.sps, s.vcl, s.idr, s.pps = nil, nil, false, false, false
}

func (s *Splitter) addNAL(nal []byte, emit func(AccessUnit)) {
	if len(nal) == 0 || nal[0]&0x80 != 0 {
		return
	}
	typ := nal[0] & 0x1f
	vcl := typ == nalSlice || typ == nalIDR
	if s.vcl || s.dropping {
		starts := typ == nalSEI || typ == nalSPS || typ == nalPPS || typ == nalAUD || (typ >= 14 && typ <= 18) ||
			vcl && len(nal) > 1 && nal[1]&0x80 != 0
		if starts {
			if s.dropping {
				s.dropping = false
			} else {
				s.emit(emit)
			}
		}
	}
	if s.dropping {
		return
	}
	if len(s.au)+4+len(nal) > s.max {
		s.lose()
		return
	}
	if typ == nalSPS && s.sps == nil {
		s.sps = []int{len(s.au) + 4, len(s.au) + 4 + len(nal)}
	}
	s.au = append(s.au, 0, 0, 0, 1)
	s.au = append(s.au, nal...)
	if vcl && !s.vcl {
		s.vclAt = len(s.au) - 4 - len(nal)
	}
	s.vcl = s.vcl || vcl
	s.idr = s.idr || typ == nalIDR
	s.pps = s.pps || typ == nalPPS
}

func (s *Splitter) emit(emit func(AccessUnit)) {
	if len(s.au) == 0 {
		return
	}
	u := AccessUnit{Data: s.au, Keyframe: s.idr || s.sps != nil && s.pps && s.vcl, Gap: s.gap}
	if s.sps != nil {
		u.SPS = s.au[s.sps[0]:s.sps[1]:s.sps[1]]
		if s.pps && s.sps[1] <= s.vclAt {
			u.Config = s.au[:s.vclAt:s.vclAt]
		}
	}
	s.gap = false
	s.reset()
	emit(u)
}

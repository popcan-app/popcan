// Package gitpack reads the pack of a git push into memory within limits.
package gitpack

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"crypto/sha1" //nolint:gosec // git names objects and sums packs with SHA-1
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
)

var (
	ErrCorrupt = errors.New("gitpack: the pack is damaged")
	ErrTooBig  = errors.New("gitpack: the pack is too big")
)

// Limits bound what one pack may take. Zero fields get the defaults.
type Limits struct {
	// Wire is the size of the pack as sent, Kept what its objects hold together, Inflated what is unpacked on the way.
	Wire     int64
	Kept     int64
	Inflated int64
	Objects  int
	// Blob is the largest file that is kept. A larger one is only counted, so that a push can name it.
	Blob int64
}

const maxObject = 16 << 20

func (l Limits) filled() Limits {
	def := func(v *int64, d int64) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&l.Wire, 32<<20)
	def(&l.Kept, 64<<20)
	def(&l.Inflated, 256<<20)
	def(&l.Blob, 512<<10)
	if l.Objects <= 0 {
		l.Objects = 20000
	}
	return l
}

type Object struct {
	Type plumbing.ObjectType
	Data []byte
}

// Pack is what a push brought. Big names the files over Limits.Blob with their sizes.
type Pack struct {
	Objects map[plumbing.Hash]Object
	Big     map[plumbing.Hash]int64
}

// Base finds an object the sender left out because the server has it.
type Base func(h plumbing.Hash) (Object, error)

type source struct {
	r    *bufio.Reader
	n    int64
	max  int64
	sum  hash.Hash
	pend []byte
}

func (s *source) flush() {
	_, _ = s.sum.Write(s.pend)
	s.pend = s.pend[:0]
}

func (s *source) ReadByte() (byte, error) {
	if s.n >= s.max {
		return 0, ErrTooBig
	}
	b, err := s.r.ReadByte()
	if err != nil {
		return 0, err
	}
	s.n++
	if s.pend = append(s.pend, b); len(s.pend) == cap(s.pend) {
		s.flush()
	}
	return b, nil
}

func (s *source) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if s.n >= s.max {
		return 0, ErrTooBig
	}
	if left := s.max - s.n; int64(len(p)) > left {
		p = p[:left]
	}
	n, err := s.r.Read(p)
	s.n += int64(n)
	s.flush()
	_, _ = s.sum.Write(p[:n])
	return n, err
}

// damaged tells a pack that is over a limit from one that is cut short or wrong.
func damaged(err error) error {
	if errors.Is(err, ErrTooBig) {
		return ErrTooBig
	}
	return ErrCorrupt
}

type delta struct {
	data []byte
	ref  plumbing.Hash
}

type reader struct {
	in    *source
	l     Limits
	zr    io.ReadCloser
	kept  int64
	spent int64
	out   *Pack

	at       map[int64]plumbing.Hash
	byOffset map[int64][]int
	byHash   map[plumbing.Hash][]int
	deltas   []delta
	offsets  []int64
	resolved []bool
}

// Read takes one pack from r, which it reads no further than the pack goes. base may be nil.
func Read(r *bufio.Reader, base Base, l Limits) (*Pack, error) {
	l = l.filled()
	p := &reader{
		in:  &source{r: r, max: l.Wire, sum: sha1.New(), pend: make([]byte, 0, 512)}, //nolint:gosec // see the import
		l:   l,
		out: &Pack{Objects: map[plumbing.Hash]Object{}, Big: map[plumbing.Hash]int64{}},
		at:  map[int64]plumbing.Hash{}, byOffset: map[int64][]int{}, byHash: map[plumbing.Hash][]int{},
	}
	var head [12]byte
	if _, err := io.ReadFull(p.in, head[:]); err != nil {
		return nil, damaged(err)
	}
	if v := binary.BigEndian.Uint32(head[4:]); string(head[:4]) != "PACK" || v != 2 && v != 3 {
		return nil, ErrCorrupt
	}
	count := binary.BigEndian.Uint32(head[8:])
	if int64(count) > int64(l.Objects) {
		return nil, fmt.Errorf("%w: %d objects, at most %d", ErrTooBig, count, l.Objects)
	}
	for range count {
		if err := p.object(); err != nil {
			return nil, err
		}
	}
	p.in.flush()
	want := p.in.sum.Sum(nil)
	var got [sha1.Size]byte
	if _, err := io.ReadFull(r, got[:]); err != nil || !bytes.Equal(got[:], want) {
		return nil, ErrCorrupt
	}
	if err := p.resolve(base); err != nil {
		return nil, err
	}
	return p.out, nil
}

func (p *reader) header() (plumbing.ObjectType, int64, error) {
	c, err := p.in.ReadByte()
	if err != nil {
		return 0, 0, damaged(err)
	}
	t, size, shift := plumbing.ObjectType(c>>4&7), int64(c&15), 4
	for c&0x80 != 0 {
		if c, err = p.in.ReadByte(); err != nil {
			return 0, 0, damaged(err)
		}
		if shift > 46 {
			return 0, 0, ErrCorrupt
		}
		size |= int64(c&0x7f) << shift
		shift += 7
	}
	return t, size, nil
}

func (p *reader) object() error {
	start := p.in.n
	t, size, err := p.header()
	if err != nil {
		return err
	}
	d := delta{}
	from := int64(0)
	switch t {
	case plumbing.CommitObject, plumbing.TreeObject, plumbing.BlobObject, plumbing.TagObject:
		data, err := p.inflate(t, size)
		if err != nil || data == nil {
			return err
		}
		return p.keep(start, t, data)
	case plumbing.OFSDeltaObject:
		back, err := p.offset()
		if err != nil {
			return err
		}
		if from = start - back; back <= 0 || from < 0 {
			return ErrCorrupt
		}
	case plumbing.REFDeltaObject:
		if _, err := io.ReadFull(p.in, d.ref[:]); err != nil {
			return damaged(err)
		}
	default:
		return ErrCorrupt
	}
	if d.data, err = p.inflate(t, size); err != nil {
		return err
	}
	i := len(p.deltas)
	p.deltas, p.offsets, p.resolved = append(p.deltas, d), append(p.offsets, start), append(p.resolved, false)
	if t == plumbing.OFSDeltaObject {
		p.byOffset[from] = append(p.byOffset[from], i)
	} else {
		p.byHash[d.ref] = append(p.byHash[d.ref], i)
	}
	return nil
}

func (p *reader) offset() (int64, error) {
	c, err := p.in.ReadByte()
	if err != nil {
		return 0, damaged(err)
	}
	n := int64(c & 0x7f)
	for c&0x80 != 0 {
		if c, err = p.in.ReadByte(); err != nil {
			return 0, damaged(err)
		}
		if n > 1<<40 {
			return 0, ErrCorrupt
		}
		n = (n+1)<<7 | int64(c&0x7f)
	}
	return n, nil
}

// inflate answers no data for a file that is too big to keep, once it has its name.
func (p *reader) inflate(t plumbing.ObjectType, size int64) ([]byte, error) {
	if p.spent += size; p.spent > p.l.Inflated {
		return nil, ErrTooBig
	}
	big := t == plumbing.BlobObject && size > p.l.Blob
	if !big && size > maxObject {
		return nil, ErrTooBig
	}
	if p.zr == nil {
		zr, err := zlib.NewReader(p.in)
		if err != nil {
			return nil, damaged(err)
		}
		p.zr = zr
	} else if err := p.zr.(zlib.Resetter).Reset(p.in, nil); err != nil {
		return nil, damaged(err)
	}
	var data bytes.Buffer
	var w io.Writer = &data
	sum := sha1.New() //nolint:gosec // see the import
	if big {
		_, _ = io.WriteString(sum, "blob "+strconv.FormatInt(size, 10)+"\x00")
		w = sum
	} else if p.kept += size; p.kept > p.l.Kept {
		return nil, ErrTooBig
	}
	n, err := io.Copy(w, io.LimitReader(p.zr, size))
	if err != nil {
		return nil, damaged(err)
	}
	var one [1]byte
	if extra, err := io.ReadFull(p.zr, one[:]); n != size || extra != 0 || !errors.Is(err, io.EOF) {
		return nil, damaged(err)
	}
	if big {
		p.out.Big[plumbing.Hash(sum.Sum(nil))] = size
		return nil, nil
	}
	if data.Len() == 0 {
		return []byte{}, nil
	}
	return data.Bytes(), nil
}

func (p *reader) keep(at int64, t plumbing.ObjectType, data []byte) error {
	h := plumbing.ComputeHash(t, data)
	if t == plumbing.BlobObject && int64(len(data)) > p.l.Blob {
		p.out.Big[h] = int64(len(data))
	}
	p.at[at] = h
	p.out.Objects[h] = Object{Type: t, Data: data}
	return nil
}

// resolve turns the deltas into objects. Each is applied once, so chains and fans cost what they hold.
func (p *reader) resolve(base Base) error {
	type ready struct {
		h  plumbing.Hash
		at int64
		o  Object
	}
	var queue []ready
	for at, h := range p.at {
		queue = append(queue, ready{h, at, p.out.Objects[h]})
	}
	left := len(p.deltas)
	run := func() error {
		for len(queue) > 0 {
			r := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			children := append(append([]int{}, p.byOffset[r.at]...), p.byHash[r.h]...)
			for _, i := range children {
				if p.resolved[i] {
					continue
				}
				data, err := p.patch(r.o, p.deltas[i].data)
				if err != nil {
					return err
				}
				p.resolved[i], p.deltas[i].data = true, nil
				left--
				if err := p.keep(p.offsets[i], r.o.Type, data); err != nil {
					return err
				}
				h := p.at[p.offsets[i]]
				queue = append(queue, ready{h, p.offsets[i], p.out.Objects[h]})
			}
		}
		return nil
	}
	if err := run(); err != nil {
		return err
	}
	if left > 0 && base != nil {
		for h := range p.byHash {
			if _, have := p.out.Objects[h]; have {
				continue
			}
			if o, err := base(h); err == nil {
				queue = append(queue, ready{h, -1, o})
				// One at a time: the bases are not counted as what the push brought.
				if err := run(); err != nil {
					return err
				}
			}
		}
	}
	// What is left hangs on a file that was too big to keep; without one the pack is wrong.
	if left > 0 && len(p.out.Big) == 0 {
		return ErrCorrupt
	}
	for h := range p.out.Big {
		delete(p.out.Objects, h)
	}
	return nil
}

func (p *reader) patch(base Object, d []byte) ([]byte, error) {
	src, n := binary.Uvarint(d)
	if n <= 0 || src != uint64(len(base.Data)) {
		return nil, ErrCorrupt
	}
	size, m := binary.Uvarint(d[n:])
	if m <= 0 {
		return nil, ErrCorrupt
	}
	if size > maxObject {
		return nil, ErrTooBig
	}
	p.spent, p.kept = p.spent+int64(size), p.kept+int64(size)
	if p.spent > p.l.Inflated || p.kept > p.l.Kept {
		return nil, ErrTooBig
	}
	out, err := packfile.PatchDelta(base.Data, d)
	if err != nil || uint64(len(out)) != size {
		return nil, ErrCorrupt
	}
	if out == nil {
		out = []byte{}
	}
	return out, nil
}

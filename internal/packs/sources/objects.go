package sources

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"container/list"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
)

type limits struct {
	wire     int64
	unpacked int64
	object   int64
	objects  int
	depth    int
	work     int64
}

var packLimits = limits{wire: 256 << 20, unpacked: 256 << 20, object: 16 << 20, objects: 200_000, depth: 512, work: 4 << 30}

var listLimits = limits{wire: 1 << 20, unpacked: 4 << 20, object: 1 << 20, objects: 1000, depth: 64, work: 64 << 20}

const keptBytes = 12 << 20

var errDamaged = errors.New("sources: the objects are damaged")

type gitObject struct {
	Hash  plumbing.Hash
	Kind  uint8
	Depth uint16
	Base  int32
	At    int64
	Size  int64
}

// pile reads git objects out of one pack on disk. It holds a few of them in memory and is not safe for concurrent use.
type pile struct {
	f      *os.File
	end    int64
	limits limits
	list   []gitObject
	byHash map[plumbing.Hash]int32
	zlib   io.ReadCloser
	buf    *bufio.Reader
	worked int64
	kept   map[int32]*list.Element
	order  *list.List
	bytes  int64
}

type keptObject struct {
	i    int32
	data []byte
}

func newPile(f *os.File, l limits) (*pile, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > l.wire {
		return nil, ErrTooBig
	}
	if st.Size() < 12+sha1.Size {
		return nil, errDamaged
	}
	return &pile{f: f, end: st.Size() - sha1.Size, limits: l, buf: bufio.NewReaderSize(nil, 32<<10), kept: map[int32]*list.Element{}, order: list.New()}, nil
}

type counted struct {
	r *bufio.Reader
	n int64
}

func (c *counted) ReadByte() (byte, error) {
	b, err := c.r.ReadByte()
	if err == nil {
		c.n++
	}
	return b, err
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// index names every object of the pack by what is in it, never by what the sender says.
func (p *pile) index(ctx context.Context) error {
	if err := p.checkSum(); err != nil {
		return err
	}
	c := &counted{r: bufio.NewReaderSize(io.NewSectionReader(p.f, 0, p.end), 64<<10)}
	var head [12]byte
	if _, err := io.ReadFull(c, head[:]); err != nil || string(head[:4]) != "PACK" || binary.BigEndian.Uint32(head[4:]) != 2 {
		return errDamaged
	}
	count := binary.BigEndian.Uint32(head[8:])
	if int64(count) > int64(p.limits.objects) {
		return ErrTooBig
	}
	p.list = make([]gitObject, 0, count)
	p.byHash = make(map[plumbing.Hash]int32, count)
	heads := make([]int64, 0, count)
	waiting := map[plumbing.Hash][]int32{}
	children := map[int32][]int32{}
	var total, changes int64
	var delta bytes.Buffer
	for i := range int32(count) {
		if err := ctx.Err(); err != nil {
			return err
		}
		heads = append(heads, c.n)
		o := gitObject{Base: -1}
		kind, size, err := objectHead(c)
		if err != nil {
			return err
		}
		o.Kind = uint8(kind)
		at := heads[i]
		switch kind {
		case plumbing.CommitObject, plumbing.TreeObject, plumbing.BlobObject, plumbing.TagObject:
		case plumbing.OFSDeltaObject:
			back, err := offset(c)
			if err != nil {
				return err
			}
			base, ok := slices.BinarySearch(heads[:i], at-back)
			if !ok {
				return errDamaged
			}
			o.Base = int32(base)
			children[o.Base] = append(children[o.Base], i)
		case plumbing.REFDeltaObject:
			var h plumbing.Hash
			if _, err := io.ReadFull(c, h[:]); err != nil {
				return errDamaged
			}
			waiting[h] = append(waiting[h], i)
		default:
			return errDamaged
		}
		o.At, o.Size = c.n, size
		if size > p.limits.object {
			return ErrTooBig
		}
		if kind.IsDelta() {
			changes += size
		} else {
			total += size
		}
		if max(total, changes) > p.limits.unpacked {
			return ErrTooBig
		}
		z, err := p.inflater(c)
		if err != nil {
			return err
		}
		if kind.IsDelta() {
			delta.Reset()
			if n, err := io.Copy(&delta, io.LimitReader(z, size+1)); err != nil || n != size {
				return errDamaged
			}
			if o.Size, err = deltaTarget(delta.Bytes()); err != nil {
				return err
			}
			if o.Size > p.limits.object {
				return ErrTooBig
			}
			if total += o.Size; total > p.limits.unpacked {
				return ErrTooBig
			}
		} else {
			h := plumbing.NewHasher(kind, size)
			if n, err := io.Copy(h, io.LimitReader(z, size+1)); err != nil || n != size {
				return errDamaged
			}
			o.Hash = h.Sum()
		}
		p.list = append(p.list, o)
	}
	if c.n != p.end {
		return errDamaged
	}
	return p.settle(ctx, children, waiting)
}

func (p *pile) checkSum() error {
	h := sha1.New()
	if _, err := io.Copy(h, io.NewSectionReader(p.f, 0, p.end)); err != nil {
		return err
	}
	var want [sha1.Size]byte
	if _, err := p.f.ReadAt(want[:], p.end); err != nil || !bytes.Equal(want[:], h.Sum(nil)) {
		return errDamaged
	}
	return nil
}

func objectHead(c *counted) (plumbing.ObjectType, int64, error) {
	b, err := c.ReadByte()
	if err != nil {
		return 0, 0, errDamaged
	}
	kind, size := plumbing.ObjectType(b>>4&7), int64(b&15)
	for shift := 4; b&0x80 != 0; shift += 7 {
		if b, err = c.ReadByte(); err != nil || shift > 40 {
			return 0, 0, errDamaged
		}
		size |= int64(b&0x7f) << shift
	}
	return kind, size, nil
}

func offset(c *counted) (int64, error) {
	b, err := c.ReadByte()
	if err != nil {
		return 0, errDamaged
	}
	n := int64(b & 0x7f)
	for b&0x80 != 0 {
		if b, err = c.ReadByte(); err != nil || n > 1<<40 {
			return 0, errDamaged
		}
		n = (n+1)<<7 | int64(b&0x7f)
	}
	return n, nil
}

func deltaTarget(d []byte) (int64, error) {
	_, n := binary.Uvarint(d)
	if n <= 0 {
		return 0, errDamaged
	}
	size, m := binary.Uvarint(d[n:])
	if m <= 0 || size > 1<<40 {
		return 0, errDamaged
	}
	return int64(size), nil
}

func (p *pile) settle(ctx context.Context, children map[int32][]int32, waiting map[plumbing.Hash][]int32) error {
	named := 0
	stack := make([]int32, 0, 64)
	for i := range p.list {
		if p.list[i].Base >= 0 || plumbing.ObjectType(p.list[i].Kind).IsDelta() {
			continue
		}
		stack = append(stack, int32(i))
		for len(stack) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			o := &p.list[j]
			if o.Base >= 0 {
				base := p.list[o.Base]
				o.Kind, o.Depth = base.Kind, base.Depth+1
				if int(o.Depth) > p.limits.depth {
					return ErrTooBig
				}
				data, err := p.content(j)
				if err != nil {
					return err
				}
				o.Hash = plumbing.ComputeHash(plumbing.ObjectType(o.Kind), data)
			}
			named++
			p.byHash[o.Hash] = j
			for _, k := range waiting[o.Hash] {
				p.list[k].Base = j
				stack = append(stack, k)
			}
			delete(waiting, o.Hash)
			stack = append(stack, children[j]...)
		}
	}
	if named != len(p.list) {
		return errDamaged
	}
	return nil
}

func (p *pile) inflater(r io.Reader) (io.Reader, error) {
	if p.zlib == nil {
		z, err := zlib.NewReader(r)
		if err != nil {
			return nil, errDamaged
		}
		p.zlib = z
		return z, nil
	}
	if err := p.zlib.(zlib.Resetter).Reset(r, nil); err != nil {
		return nil, errDamaged
	}
	return p.zlib, nil
}

func (p *pile) inflate(o gitObject, limit int64) ([]byte, error) {
	p.buf.Reset(io.NewSectionReader(p.f, o.At, p.end-o.At))
	z, err := p.inflater(p.buf)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if o.Base < 0 {
		b.Grow(int(o.Size))
	}
	if n, err := io.Copy(&b, io.LimitReader(z, limit+1)); err != nil || n > limit {
		return nil, errDamaged
	}
	if p.worked += int64(b.Len()); p.worked > p.limits.work {
		return nil, ErrTooBig
	}
	return b.Bytes(), nil
}

func (p *pile) content(i int32) ([]byte, error) {
	var chain []int32
	var data []byte
	for {
		if e, ok := p.kept[i]; ok {
			p.order.MoveToFront(e)
			data = e.Value.(keptObject).data
			break
		}
		if i < 0 || int(i) >= len(p.list) || len(chain) > p.limits.depth+1 {
			return nil, errDamaged
		}
		chain = append(chain, i)
		if p.list[i].Base < 0 {
			break
		}
		i = p.list[i].Base
	}
	for _, j := range slices.Backward(chain) {
		o := p.list[j]
		raw, err := p.inflate(o, p.limits.object)
		if err != nil {
			return nil, err
		}
		if o.Base >= 0 {
			if raw, err = packfile.PatchDelta(data, raw); err != nil {
				return nil, errDamaged
			}
			if p.worked += int64(len(raw)); p.worked > p.limits.work {
				return nil, ErrTooBig
			}
		}
		if int64(len(raw)) != o.Size {
			return nil, errDamaged
		}
		data = raw
		p.keep(j, data)
	}
	return data, nil
}

func (p *pile) keep(i int32, data []byte) {
	if len(data) > keptBytes/3 {
		return
	}
	p.kept[i] = p.order.PushFront(keptObject{i, data})
	for p.bytes += int64(len(data)); p.bytes > keptBytes; {
		last := p.order.Remove(p.order.Back()).(keptObject)
		delete(p.kept, last.i)
		p.bytes -= int64(len(last.data))
	}
}

func (p *pile) size(h plumbing.Hash, kind plumbing.ObjectType) (int64, bool) {
	i, ok := p.byHash[h]
	if !ok || p.list[i].Kind != uint8(kind) {
		return 0, false
	}
	return p.list[i].Size, true
}

func (p *pile) read(h plumbing.Hash, kind plumbing.ObjectType, limit int64) ([]byte, error) {
	size, ok := p.size(h, kind)
	if !ok {
		return nil, errDamaged
	}
	if size > limit {
		return nil, ErrTooBig
	}
	data, err := p.content(p.byHash[h])
	if err != nil {
		return nil, err
	}
	if plumbing.ComputeHash(kind, data) != h {
		return nil, errDamaged
	}
	return data, nil
}

func (p *pile) save(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for i := range p.list {
		if err = binary.Write(w, binary.LittleEndian, &p.list[i]); err != nil {
			break
		}
	}
	return errors.Join(err, w.Flush(), f.Close())
}

func (p *pile) load(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	each := int64(binary.Size(gitObject{}))
	n := st.Size() / each
	if st.Size()%each != 0 || n > int64(p.limits.objects) {
		return errDamaged
	}
	p.list = make([]gitObject, n)
	p.byHash = make(map[plumbing.Hash]int32, n)
	r := bufio.NewReaderSize(f, 64<<10)
	for i := range p.list {
		if err := binary.Read(r, binary.LittleEndian, &p.list[i]); err != nil {
			return err
		}
		if o := p.list[i]; o.At < 0 || o.At > p.end || o.Size < 0 || o.Size > p.limits.object {
			return errDamaged
		}
		p.byHash[p.list[i].Hash] = int32(i)
	}
	return nil
}

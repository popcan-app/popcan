package carry

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
)

const (
	maxDifferences = 100
	maxName        = 300
	listEnd        = "."
)

// entry is one name of a folder. Text is a digest of what is in a file or of where a link leads, Link one of the first
// name of the same file.
type entry struct {
	Name  []byte `json:"n"`
	Mode  uint32 `json:"m"`
	UID   uint32 `json:"u"`
	GID   uint32 `json:"g"`
	Size  int64  `json:"s"`
	Sec   int64  `json:"t"`
	Nsec  int64  `json:"f"`
	Attrs string `json:"a,omitempty"`
	Link  string `json:"l,omitempty"`
	Text  string `json:"c,omitempty"`
}

const (
	typeBits = 0o170000
	regular  = 0o100000
)

// list writes every entry of a folder as a line, and a last line that says it is whole.
func list(ctx context.Context, dir string, contents, devices bool, to io.Writer) (int64, error) {
	w := bufio.NewWriterSize(to, 32<<10)
	left, err := each(ctx, dir, contents, devices, func(e entry) error { return writeLine(w, e) })
	if err != nil {
		return left, err
	}
	_, err = w.WriteString(listEnd + "\n")
	return left, errors.Join(err, w.Flush())
}

type reader struct {
	in   *bufio.Reader
	last []byte
	done bool
}

func newReader(r io.Reader) *reader { return &reader{in: bufio.NewReaderSize(r, maxLine)} }

// next is nil at the end of the list. A list that ends early or is out of order is an error.
func (r *reader) next() (*entry, error) {
	if r.done {
		return nil, nil
	}
	for {
		b, err := r.in.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			return nil, ErrMessage
		}
		if err != nil {
			return nil, errCut
		}
		b = b[:len(b)-1]
		if len(b) == 0 {
			continue
		}
		if string(b) == listEnd {
			r.done = true
			return nil, nil
		}
		var e entry
		if json.Unmarshal(b, &e) != nil || len(e.Name) == 0 || e.Size < 0 || r.last != nil && order(r.last, e.Name) >= 0 {
			return nil, ErrMessage
		}
		r.last = e.Name
		return &e, nil
	}
}

// order is that of walk: the top first, and a folder's own names before a neighbour that begins with its name.
func order(a, b []byte) int {
	if top := string(a) == "."; top || string(b) == "." {
		switch {
		case string(a) == string(b):
			return 0
		case top:
			return -1
		}
		return 1
	}
	for i := range min(len(a), len(b)) {
		x, y := a[i], b[i]
		if x == y {
			continue
		}
		if x == '/' || y != '/' && x < y {
			return -1
		}
		return 1
	}
	return len(a) - len(b)
}

func (r *Report) differ(name []byte, what string) {
	r.Different++
	if len(r.Differences) < maxDifferences {
		quoted := strconv.QuoteToASCII(string(name[:min(len(name), maxName)]))
		r.Differences = append(r.Differences, Difference{Name: quoted[1 : len(quoted)-1], What: what})
	}
}

func (r *Report) Same() bool { return r.Different == 0 }

func what(a, b *entry) string {
	switch {
	case a.Mode&typeBits != b.Mode&typeBits:
		return "kind"
	case a.Mode != b.Mode:
		return "mode"
	case a.UID != b.UID || a.GID != b.GID:
		return "owner"
	case a.Size != b.Size:
		return "size"
	case a.Link != b.Link:
		return "link"
	case a.Text != b.Text:
		return "contents"
	case a.Attrs != b.Attrs:
		return "attributes"
	case a.Sec != b.Sec || a.Nsec != b.Nsec:
		return "time"
	}
	return ""
}

// compare holds the folder against the list of the other side.
func compare(ctx context.Context, dir string, contents bool, other io.Reader) (Report, error) {
	r := Report{Deep: contents}
	in := newReader(other)
	theirs, err := in.next()
	if err != nil {
		return r, err
	}
	r.LeftOut, err = each(ctx, dir, contents, false, func(e entry) error {
		r.Files++
		if e.Mode&typeBits == regular && e.Link == "" {
			r.Bytes += e.Size
		}
		for theirs != nil && order(theirs.Name, e.Name) < 0 {
			r.differ(theirs.Name, "extra")
			if theirs, err = in.next(); err != nil {
				return err
			}
		}
		if theirs == nil || !bytes.Equal(theirs.Name, e.Name) {
			r.differ(e.Name, "missing")
			return nil
		}
		if w := what(&e, theirs); w != "" {
			r.differ(e.Name, w)
		}
		theirs, err = in.next()
		return err
	})
	for err == nil && theirs != nil {
		r.differ(theirs.Name, "extra")
		theirs, err = in.next()
	}
	return r, err
}

// Compare holds one folder of this machine against another.
func Compare(ctx context.Context, a, b string, contents bool) (Report, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	in, out := io.Pipe()
	defer in.Close()
	go func() {
		_, err := list(ctx, b, contents, true, out)
		out.CloseWithError(err)
	}()
	return compare(ctx, a, contents, in)
}

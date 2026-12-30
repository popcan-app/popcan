package gate

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"hash"
	"hash/crc32"
	"hash/crc64"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/objects/s3"
)

const (
	checksum = "x-amz-checksum-"
	maxLine  = 4096
	maxChunk = 5 << 30
)

var castagnoli, nvme = sync.OnceValue(func() *crc32.Table { return crc32.MakeTable(crc32.Castagnoli) }),
	sync.OnceValue(func() *crc64.Table { return crc64.MakeTable(0x9A6C9329AC4BC9B5) })

func newSum(name string) hash.Hash {
	switch name {
	case "crc32":
		return crc32.NewIEEE()
	case "crc32c":
		return crc32.New(castagnoli())
	case "crc64nvme":
		return crc64.New(nvme())
	case "sha1":
		return sha1.New()
	case "sha256":
		return sha256.New()
	}
	return nil
}

// aside are headers that begin like a checksum and are none.
var aside = []string{"mode", "algorithm", "type"}

// check is a hash over a body and what it has to be. want is empty while a trailer still has to bring it.
type check struct {
	hash.Hash
	name string
	want []byte
	no   *fault
}

// body gives what a request brings, taken out of Amazon's form. At its end it has compared every signature, hash and
// checksum, and ends with an error instead of io.EOF when one is wrong.
type body struct {
	io.Reader
	size   int64
	mu     sync.Mutex
	checks []*check
	chunks *chunks
	over   bool
}

func decoded(text string, size int) ([]byte, bool) {
	raw, err := base64.StdEncoding.DecodeString(text)
	return raw, err == nil && len(raw) == size
}

// newBody reads the headers. With ofFile a checksum in them is that of a file and not of this body.
func newBody(h http.Header, src io.Reader, length int64, c claim, signer s3.Signer, ofFile bool) (*body, error) {
	b := &body{Reader: src, size: length}
	trailer := ""
	switch c.payload {
	case s3.Unsigned:
	case streamSigned, streamSignedTrailer, streamTrailer:
		n, err := strconv.ParseInt(h.Get("X-Amz-Decoded-Content-Length"), 10, 64)
		if err != nil || n < 0 {
			return nil, errLength
		}
		b.size = n
		if c.payload != streamSigned {
			trailer = strings.ToLower(strings.TrimSpace(h.Get("X-Amz-Trailer")))
			if !strings.HasPrefix(trailer, checksum) {
				return nil, errUnsupported
			}
		}
		b.chunks = &chunks{in: bufio.NewReaderSize(src, maxLine), trailer: trailer, stamp: c.stamp, before: c.signature}
		if c.payload != streamTrailer {
			b.chunks.signer, b.chunks.hash = &signer, sha256.New()
		}
		b.Reader = b.chunks
	default:
		want, err := hex.DecodeString(c.payload)
		if err != nil || !isHex(c.payload, 64) {
			return nil, errNoHash
		}
		b.checks = append(b.checks, &check{Hash: sha256.New(), want: want, no: errHash})
	}
	if b.size < 0 {
		return nil, errLength
	}
	if text := h.Get("Content-Md5"); text != "" {
		want, ok := decoded(text, md5.Size)
		if !ok {
			return nil, errDigestForm
		}
		b.checks = append(b.checks, &check{Hash: md5.New(), want: want, no: errDigest})
	}
	if ofFile {
		return b, nil
	}
	for name := range h {
		sum, ok := strings.CutPrefix(strings.ToLower(name), checksum)
		if !ok || slices.Contains(aside, sum) {
			continue
		}
		of := newSum(sum)
		if of == nil {
			return nil, errUnsupported
		}
		want, ok := decoded(h.Get(name), of.Size())
		if !ok {
			return nil, errDigestForm
		}
		b.checks = append(b.checks, &check{Hash: of, name: name, want: want, no: errDigest})
	}
	if trailer != "" {
		of := newSum(strings.TrimPrefix(trailer, checksum))
		if of == nil {
			return nil, errUnsupported
		}
		b.checks = append(b.checks, &check{Hash: of, name: trailer, no: errDigest})
	}
	return b, nil
}

func (b *body) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.Reader.Read(p)
	for _, c := range b.checks {
		_, _ = c.Write(p[:n])
	}
	switch {
	case err == nil:
		return n, nil
	case !errors.Is(err, io.EOF):
		if f, ok := errors.AsType[*fault](err); ok {
			return n, f
		}
		return n, errBody
	}
	if !b.over {
		for _, c := range b.checks {
			if c.want == nil {
				var ok bool
				if c.want, ok = decoded(b.chunks.brought, c.Size()); !ok {
					return n, errDigestForm
				}
			}
			if !bytes.Equal(c.Sum(nil), c.want) {
				return n, c.no
			}
		}
		b.over = true
	}
	return n, io.EOF
}

// tell writes the checksums that were compared into an answer. The storage does not keep them.
func (b *body) tell(h http.Header) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.checks {
		if b.over && c.name != "" {
			h.Set(c.name, base64.StdEncoding.EncodeToString(c.want))
			h.Set("X-Amz-Checksum-Type", "FULL_OBJECT")
		}
	}
}

// chunks takes Amazon's aws-chunked form apart. A chunk is given on before its signature was compared, so whoever reads
// must not use anything before the end.
type chunks struct {
	in      *bufio.Reader
	signer  *s3.Signer
	hash    hash.Hash
	stamp   string
	before  string
	want    string
	trailer string
	brought string
	left    int64
	inside  bool
	err     error
}

func (c *chunks) line() (string, error) {
	raw, err := c.in.ReadSlice('\n')
	if err != nil {
		return "", errBody
	}
	text, ok := strings.CutSuffix(string(raw), "\r\n")
	if !ok {
		return "", errBody
	}
	return text, nil
}

func (c *chunks) Read(p []byte) (int, error) {
	for c.err == nil {
		if !c.inside {
			c.err = c.open()
			continue
		}
		if c.left == 0 {
			c.err = c.shut()
			continue
		}
		if len(p) == 0 {
			return 0, nil
		}
		n, err := c.in.Read(p[:min(int64(len(p)), c.left)])
		c.left -= int64(n)
		if c.hash != nil {
			_, _ = c.hash.Write(p[:n])
		}
		if err != nil {
			c.err = errBody
		}
		if n > 0 {
			return n, nil
		}
	}
	return 0, c.err
}

func (c *chunks) open() error {
	text, err := c.line()
	if err != nil {
		return err
	}
	size, sig, found := strings.Cut(text, ";")
	if found != (c.signer != nil) || len(size) > 16 {
		return errBody
	}
	n, err := strconv.ParseUint(size, 16, 63)
	if err != nil || n > maxChunk || strings.ContainsAny(size, "+-_") {
		return errBody
	}
	if found {
		var ok bool
		if c.want, ok = strings.CutPrefix(sig, "chunk-signature="); !ok || !isHex(c.want, 64) {
			return errBody
		}
		c.hash.Reset()
	}
	if n > 0 {
		c.left, c.inside = int64(n), true
		return nil
	}
	if err := c.compare(); err != nil {
		return err
	}
	return c.end()
}

func (c *chunks) compare() error {
	if c.signer == nil {
		return nil
	}
	is := c.signer.Sign(s3.Algorithm+"-PAYLOAD", c.stamp, c.before, s3.EmptySHA256, hex.EncodeToString(c.hash.Sum(nil)))
	if !same(is, c.want) {
		return errSignature
	}
	c.before = is
	return nil
}

func (c *chunks) shut() error {
	if text, err := c.line(); err != nil || text != "" {
		return errBody
	}
	c.inside = false
	return c.compare()
}

func (c *chunks) end() error {
	if c.trailer != "" {
		text, err := c.line()
		if err != nil {
			return err
		}
		name, value, ok := strings.Cut(text, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(name), c.trailer) {
			return errBody
		}
		c.brought = strings.TrimSpace(value)
		if c.signer != nil {
			text, err := c.line()
			if err != nil {
				return err
			}
			sig, ok := strings.CutPrefix(text, "x-amz-trailer-signature:")
			is := c.signer.Sign(s3.Algorithm+"-TRAILER", c.stamp, c.before, s3.Hash([]byte(c.trailer+":"+c.brought+"\n")))
			if !ok || !same(is, strings.TrimSpace(sig)) {
				return errSignature
			}
		}
	}
	if text, err := c.line(); err != nil || text != "" {
		return errBody
	}
	if _, err := c.in.ReadByte(); !errors.Is(err, io.EOF) {
		return errBody
	}
	return io.EOF
}

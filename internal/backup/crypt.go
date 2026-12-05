package backup

import (
	"bufio"
	"bytes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/curve25519"
)

const (
	cryptMagic    = "PCBK"
	cryptVersion  = 1
	keyIDLen      = 8
	prefixLen     = 15
	headerLen     = len(cryptMagic) + 1 + keyIDLen + 32 + prefixLen
	chunkSize     = 64 << 10
	sealedChunk   = chunkSize + chacha20poly1305.Overhead
	recoveryHead  = "PCBK1"
	recoveryCheck = 2
	cryptInfo     = "popcan backup v1"
)

var (
	ErrKey      = errors.New("backup: the recovery key is missing, malformed or does not match")
	recoveryEnc = base32.StdEncoding.WithPadding(base32.NoPadding)
)

type PublicKey [32]byte

func (p PublicKey) ID() string {
	h := sha256.Sum256(p[:])
	return hex.EncodeToString(h[:keyIDLen])
}

func GenerateKey(rand io.Reader) (string, PublicKey, error) {
	var priv [32]byte
	if _, err := io.ReadFull(rand, priv[:]); err != nil {
		return "", PublicKey{}, err
	}
	pub, err := publicOf(priv[:])
	if err != nil {
		return "", PublicKey{}, err
	}
	sum := sha256.Sum256(priv[:])
	raw := recoveryEnc.EncodeToString(append(priv[:], sum[:recoveryCheck]...))
	var b strings.Builder
	b.WriteString(recoveryHead)
	for i := 0; i < len(raw); i += 4 {
		b.WriteByte('-')
		b.WriteString(raw[i:min(i+4, len(raw))])
	}
	return b.String(), pub, nil
}

func ParseRecoveryKey(s string) ([]byte, PublicKey, error) {
	if len(s) > 256 {
		return nil, PublicKey{}, ErrKey
	}
	s = strings.ToUpper(strings.Join(strings.Fields(s), ""))
	s = strings.ReplaceAll(s, "-", "")
	rest, ok := strings.CutPrefix(s, recoveryHead)
	if !ok {
		return nil, PublicKey{}, ErrKey
	}
	raw, err := recoveryEnc.DecodeString(rest)
	if err != nil || len(raw) != 32+recoveryCheck {
		return nil, PublicKey{}, ErrKey
	}
	priv := raw[:32]
	sum := sha256.Sum256(priv)
	if !bytes.Equal(sum[:recoveryCheck], raw[32:]) {
		return nil, PublicKey{}, ErrKey
	}
	pub, err := publicOf(priv)
	if err != nil {
		return nil, PublicKey{}, ErrKey
	}
	return priv, pub, nil
}

func publicOf(priv []byte) (PublicKey, error) {
	b, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		return PublicKey{}, err
	}
	return PublicKey(b), nil
}

func fileKey(shared []byte, eph, pub []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, shared, append(append([]byte{}, eph...), pub...), cryptInfo, chacha20poly1305.KeySize)
}

type sealer struct {
	w      io.Writer
	header []byte
	prefix []byte
	aead   cipher.AEAD
	buf    []byte
	n      uint64
	err    error
}

func nonceFor(prefix []byte, n uint64, last bool) []byte {
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	copy(nonce, prefix)
	binary.BigEndian.PutUint64(nonce[prefixLen:], n)
	if last {
		nonce[len(nonce)-1] = 1
	}
	return nonce
}

func newSealer(w io.Writer, pub PublicKey, rand io.Reader) (*sealer, error) {
	var eph [32]byte
	if _, err := io.ReadFull(rand, eph[:]); err != nil {
		return nil, err
	}
	ephPub, err := curve25519.X25519(eph[:], curve25519.Basepoint)
	if err != nil {
		return nil, err
	}
	shared, err := curve25519.X25519(eph[:], pub[:])
	if err != nil {
		return nil, ErrKey
	}
	prefix := make([]byte, prefixLen)
	if _, err := io.ReadFull(rand, prefix); err != nil {
		return nil, err
	}
	key, err := fileKey(shared, ephPub, pub[:])
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	id, _ := hex.DecodeString(pub.ID())
	header := make([]byte, 0, headerLen)
	header = append(header, cryptMagic...)
	header = append(header, cryptVersion)
	header = append(header, id...)
	header = append(header, ephPub...)
	header = append(header, prefix...)
	if _, err := w.Write(header); err != nil {
		return nil, err
	}
	return &sealer{w: w, header: header, prefix: prefix, aead: aead, buf: make([]byte, 0, chunkSize)}, nil
}

func (s *sealer) flush(last bool) error {
	out := s.aead.Seal(nil, nonceFor(s.prefix, s.n, last), s.buf, s.header)
	s.n++
	s.buf = s.buf[:0]
	_, err := s.w.Write(out)
	return err
}

func (s *sealer) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	n := 0
	for len(p) > 0 {
		if len(s.buf) == chunkSize {
			if s.err = s.flush(false); s.err != nil {
				return n, s.err
			}
		}
		k := min(chunkSize-len(s.buf), len(p))
		s.buf = append(s.buf, p[:k]...)
		p = p[k:]
		n += k
	}
	return n, nil
}

func (s *sealer) Close() error {
	if s.err != nil {
		return s.err
	}
	s.err = errors.New("backup: sealer closed")
	return s.flush(true)
}

type opener struct {
	r      *bufio.Reader
	header []byte
	prefix []byte
	aead   cipher.AEAD
	plain  []byte
	sealed []byte
	n      uint64
	done   bool
}

func ReadKeyID(r *bufio.Reader) (string, bool) {
	h, err := r.Peek(headerLen)
	if err != nil || string(h[:len(cryptMagic)]) != cryptMagic || h[len(cryptMagic)] != cryptVersion {
		return "", false
	}
	start := len(cryptMagic) + 1
	return hex.EncodeToString(h[start : start+keyIDLen]), true
}

func newOpener(r io.Reader, priv []byte) (*opener, error) {
	br := bufio.NewReaderSize(r, sealedChunk+1)
	header := make([]byte, headerLen)
	if _, err := io.ReadFull(br, header); err != nil {
		return nil, ErrArchive
	}
	if string(header[:len(cryptMagic)]) != cryptMagic || header[len(cryptMagic)] != cryptVersion {
		return nil, ErrArchive
	}
	pub, err := publicOf(priv)
	if err != nil {
		return nil, ErrKey
	}
	off := len(cryptMagic) + 1
	if hex.EncodeToString(header[off:off+keyIDLen]) != pub.ID() {
		return nil, ErrKey
	}
	off += keyIDLen
	ephPub := header[off : off+32]
	prefix := header[off+32:]
	shared, err := curve25519.X25519(priv, ephPub)
	if err != nil {
		return nil, ErrArchive
	}
	key, err := fileKey(shared, ephPub, pub[:])
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	return &opener{r: br, header: header, prefix: prefix, aead: aead, sealed: make([]byte, sealedChunk)}, nil
}

func (o *opener) Read(p []byte) (int, error) {
	for len(o.plain) == 0 {
		if o.done {
			return 0, io.EOF
		}
		if err := o.next(); err != nil {
			return 0, err
		}
	}
	n := copy(p, o.plain)
	o.plain = o.plain[n:]
	return n, nil
}

func (o *opener) next() error {
	n, err := io.ReadFull(o.r, o.sealed)
	last := false
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		last = true
	case err != nil:
		return ErrArchive
	default:
		if _, perr := o.r.Peek(1); errors.Is(perr, io.EOF) {
			last = true
		}
	}
	if n < chacha20poly1305.Overhead {
		return ErrArchive
	}
	plain, err := o.aead.Open(nil, nonceFor(o.prefix, o.n, last), o.sealed[:n], o.header)
	if err != nil {
		return ErrArchive
	}
	o.n++
	o.plain = plain
	o.done = last
	return nil
}

func Decrypt(dst io.Writer, src io.Reader, recovery string) error {
	priv, _, err := ParseRecoveryKey(recovery)
	if err != nil {
		return err
	}
	o, err := newOpener(src, priv)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, o); err != nil {
		if errors.Is(err, ErrArchive) || errors.Is(err, ErrKey) {
			return err
		}
		return ErrArchive
	}
	return nil
}

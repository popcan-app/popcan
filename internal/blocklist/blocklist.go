package blocklist

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"slices"
	"strings"
)

const (
	MaxDomains = 500000
	MaxBytes   = 32 << 20
	maxLine    = 4096
	maxDomain  = 253
)

var (
	ErrList     = errors.New("blocklist: invalid list")
	ErrTooLarge = errors.New("blocklist: list too large")
)

type List struct {
	Domains []string
	SHA256  string
}

var skipNames = map[string]bool{
	"localhost": true, "localhost.localdomain": true, "local": true, "broadcasthost": true,
	"ip6-localhost": true, "ip6-loopback": true, "ip6-localnet": true, "ip6-mcastprefix": true,
	"ip6-allnodes": true, "ip6-allrouters": true, "ip6-allhosts": true, "0.0.0.0": true,
}

func Parse(r io.Reader) (List, error) {
	set := map[string]struct{}{}
	err := lines(r, func(line []byte) error {
		for _, name := range names(line) {
			if d, ok := Normalize(name); ok {
				set[d] = struct{}{}
				if len(set) > MaxDomains {
					return ErrTooLarge
				}
			}
		}
		return nil
	})
	if err != nil {
		return List{}, err
	}
	domains := make([]string, 0, len(set))
	for d := range set {
		domains = append(domains, d)
	}
	slices.Sort(domains)
	return newList(domains), nil
}

func newList(domains []string) List {
	l := List{Domains: domains}
	sum := sha256.Sum256(l.Encode())
	l.SHA256 = hex.EncodeToString(sum[:])
	return l
}

func lines(r io.Reader, each func([]byte) error) error {
	lr := &io.LimitedReader{R: r, N: MaxBytes + 1}
	br := bufio.NewReaderSize(lr, maxLine)
	skipping := false
	for {
		line, err := br.ReadSlice('\n')
		if lr.N <= 0 {
			return ErrTooLarge
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			skipping = true
			continue
		case skipping:
			skipping = false
		case len(line) > 0:
			if e := each(line); e != nil {
				return e
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return ErrList
		}
	}
}

func names(line []byte) []string {
	s := string(bytes.TrimSpace(line))
	if i := strings.IndexByte(s, '#'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "" || s[0] == '!' || s[0] == '[' {
		return nil
	}
	if rule, ok := strings.CutPrefix(s, "||"); ok {
		s = rule
		i := strings.IndexAny(s, "^$/")
		if i < 0 || s[i] != '^' || i+1 != len(s) {
			return nil
		}
		return []string{s[:i]}
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return nil
	}
	if _, err := netip.ParseAddr(fields[0]); err == nil {
		return fields[1:]
	}
	if len(fields) != 1 {
		return nil
	}
	return fields
}

func Normalize(name string) (string, bool) {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	if len(name) == 0 || len(name) > maxDomain || skipNames[name] || !strings.Contains(name, ".") {
		return "", false
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return "", false
	}
	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for i := range len(label) {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') { //nolint:staticcheck // reads as the allowed set
				return "", false
			}
		}
	}
	return name, true
}

func (l List) Encode() []byte {
	n := 0
	for _, d := range l.Domains {
		n += len(d) + 1
	}
	b := make([]byte, 0, n)
	for _, d := range l.Domains {
		b = append(b, d...)
		b = append(b, '\n')
	}
	return b
}

func Decode(r io.Reader) (List, error) {
	var domains []string
	prev := ""
	lr := &io.LimitedReader{R: r, N: MaxBytes + 1}
	br := bufio.NewReaderSize(lr, maxLine)
	for {
		line, err := br.ReadSlice('\n')
		if lr.N <= 0 {
			return List{}, ErrTooLarge
		}
		if errors.Is(err, io.EOF) && len(line) == 0 {
			break
		}
		if err != nil {
			return List{}, ErrList
		}
		d := string(line[:len(line)-1])
		if n, ok := Normalize(d); !ok || n != d || d <= prev {
			return List{}, ErrList
		}
		if len(domains) == MaxDomains {
			return List{}, ErrTooLarge
		}
		domains = append(domains, d)
		prev = d
	}
	return newList(domains), nil
}

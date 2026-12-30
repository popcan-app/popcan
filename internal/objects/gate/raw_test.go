package gate_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

// call is a request written byte by byte, so nothing between the test and the gate tidies it.
type call struct {
	method, path string
	query        string
	header       map[string]string
	body         []byte
	payload      string
	chunked      [][]byte
	trailer      bool
	spoil        func(raw []byte) []byte
	at           time.Time
	host         string
	secret       string
	cut          int
}

type said struct {
	status int
	header http.Header
	body   string
}

func (s said) code() string {
	_, rest, _ := strings.Cut(s.body, "<Code>")
	code, _, _ := strings.Cut(rest, "</Code>")
	return code
}

func crc32c(data []byte) string {
	return base64.StdEncoding.EncodeToString(binary.BigEndian.AppendUint32(nil, crc32.Checksum(data, crc32.MakeTable(crc32.Castagnoli))))
}

func (c call) bytes(k objects.Key, at string) []byte {
	if c.at.IsZero() {
		c.at = time.Now()
	}
	if c.host == "" {
		c.host = at
	}
	secret := k.Secret.Open()
	if c.secret != "" {
		secret = c.secret
	}
	stamp := c.at.UTC().Format(s3.Stamp)
	signer := s3.NewSigner(secret, stamp[:8], objects.Region)
	h := map[string]string{"host": c.host, "x-amz-date": stamp}
	maps.Copy(h, c.header)
	length := len(c.body)
	switch {
	case c.payload != "":
	case c.chunked != nil:
		c.payload = "STREAMING-AWS4-HMAC-SHA256-PAYLOAD"
		h["x-amz-decoded-content-length"] = strconv.Itoa(len(bytes.Join(c.chunked, nil)))
		h["content-encoding"] = "aws-chunked"
		if c.trailer {
			c.payload += "-TRAILER"
			h["x-amz-trailer"] = "x-amz-checksum-crc32c"
		}
		length = len(stream(signer, stamp, strings.Repeat("0", 64), c.chunked, c.trailer))
	default:
		sum := sha256.Sum256(c.body)
		c.payload = hex.EncodeToString(sum[:])
	}
	h["x-amz-content-sha256"] = c.payload
	names := slices.Sorted(maps.Keys(h))
	path, err := url.PathUnescape(c.path)
	if err != nil {
		path = c.path
	}
	q, _ := url.ParseQuery(c.query)
	a := s3.Asked{Method: c.method, Path: path, Query: s3.Query(q), Signed: names, Payload: c.payload}
	for _, n := range names {
		a.Headers = append(a.Headers, s3.Trim([]string{h[n]}))
	}
	sig := signer.Sign(s3.Algorithm, stamp, a.Sum())
	if c.chunked != nil {
		c.body = stream(signer, stamp, sig, c.chunked, c.trailer)
	}
	if c.spoil != nil {
		c.body = c.spoil(c.body)
	}
	var out bytes.Buffer
	target := c.path
	if c.query != "" {
		target += "?" + c.query
	}
	fmt.Fprintf(&out, "%s %s HTTP/1.1\r\n", c.method, target)
	for _, n := range names {
		fmt.Fprintf(&out, "%s: %s\r\n", n, h[n])
	}
	fmt.Fprintf(&out, "Authorization: %s Credential=%s/%s, SignedHeaders=%s, Signature=%s\r\n", s3.Algorithm, k.ID, signer.Scope, strings.Join(names, ";"), sig)
	fmt.Fprintf(&out, "Content-Length: %d\r\nConnection: close\r\n\r\n", length)
	out.Write(c.body[:len(c.body)-c.cut])
	return out.Bytes()
}

func stream(s s3.Signer, stamp, before string, chunks [][]byte, trailer bool) []byte {
	var b bytes.Buffer
	for _, c := range append(slices.Clone(chunks), nil) {
		before = s.Sign("AWS4-HMAC-SHA256-PAYLOAD", stamp, before, s3.EmptySHA256, s3.Hash(c))
		fmt.Fprintf(&b, "%x;chunk-signature=%s\r\n", len(c), before)
		if len(c) > 0 {
			b.Write(c)
			b.WriteString("\r\n")
		}
	}
	if trailer {
		line := "x-amz-checksum-crc32c:" + crc32c(bytes.Join(chunks, nil))
		fmt.Fprintf(&b, "%s\r\nx-amz-trailer-signature:%s\r\n", line, s.Sign("AWS4-HMAC-SHA256-TRAILER", stamp, before, s3.Hash([]byte(line+"\n"))))
	}
	b.WriteString("\r\n")
	return b.Bytes()
}

// send gives the answer, or a zero one when the connection just ended.
func send(t testing.TB, at string, k objects.Key, c call) said {
	t.Helper()
	conn, err := net.Dial("tcp", at)
	must(t, err)
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	_, _ = conn.Write(c.bytes(k, at))
	if c.cut > 0 {
		if x, ok := conn.(*net.TCPConn); ok {
			_ = x.CloseWrite()
		}
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: c.method})
	if err != nil {
		return said{}
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return said{res.StatusCode, res.Header, string(raw)}
}

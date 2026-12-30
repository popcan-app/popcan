package gate

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/popcan-app/popcan/internal/objects/s3"
)

// Amazon's published examples of a body in signed chunks.
const (
	exampleSecret = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	seed          = "4f232c4386841ef735655705268965c44a0e4690baa4adea153f7db9fa80a0a9"
	seedTrailer   = "106e2a8a18243abcf37539882f36619c00e2dfc72633413f02d3b74544bfeb8e"
)

func exampleBody() string {
	return "10000;chunk-signature=ad80c730a21e5b8d04586a2213dd63b9a0e99e0e2307b0ade35a65485a288648\r\n" + strings.Repeat("a", 65536) + "\r\n" +
		"400;chunk-signature=0055627c9e194cb4542bae2aa5492e3c1575bbb81b612b7d234b86a503ef5497\r\n" + strings.Repeat("a", 1024) + "\r\n" +
		"0;chunk-signature=b6c6ea8a5354eaf15b3cb7646744f4275b71ea724fed81ceb9323e279d449df9\r\n\r\n"
}

func exampleTrailer() string {
	return "10000;chunk-signature=b474d8862b1487a5145d686f57f013e54db672cee1c953b3010fb58501ef5aa2\r\n" + strings.Repeat("a", 65536) + "\r\n" +
		"400;chunk-signature=1c1344b170168f8e65b41376b44b20fe354e373826ccbbe2c1d40a8cae51e5c7\r\n" + strings.Repeat("a", 1024) + "\r\n" +
		"0;chunk-signature=2ca2aba2005185cf7159c6277faf83795951dd77a3a99e6e65d5c9f85863f992\r\n" +
		"x-amz-checksum-crc32c:sOO8/Q==\r\n" +
		"x-amz-trailer-signature:d81f82fc3505edab99d459891051a732e8730629a2e4a59689829ca17fe2e435\r\n\r\n"
}

func example(raw io.Reader, trailer bool) (*body, error) {
	h := http.Header{"X-Amz-Decoded-Content-Length": {"66560"}}
	c := claim{stamp: "20130524T000000Z", payload: streamSigned, signature: seed}
	if trailer {
		h.Set("X-Amz-Trailer", "x-amz-checksum-crc32c")
		c.payload, c.signature = streamSignedTrailer, seedTrailer
	}
	return newBody(h, raw, -1, c, s3.NewSigner(exampleSecret, "20130524", "us-east-1"), false)
}

func TestAmazonsChunks(t *testing.T) {
	t.Parallel()
	for _, trailer := range []bool{false, true} {
		text := exampleBody()
		if trailer {
			text = exampleTrailer()
		}
		for _, slow := range []func(io.Reader) io.Reader{func(r io.Reader) io.Reader { return r }, iotest.OneByteReader, iotest.DataErrReader} {
			b, err := example(slow(strings.NewReader(text)), trailer)
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(b)
			if err != nil || !bytes.Equal(got, bytes.Repeat([]byte("a"), 66560)) {
				t.Fatal(trailer, len(got), err)
			}
			h := http.Header{}
			if b.tell(h); trailer && h.Get("X-Amz-Checksum-Crc32c") != "sOO8/Q==" {
				t.Fatal(h)
			}
		}
		for _, x := range []struct{ old, instead string }{
			{"\r\n0;", "\r\n1;"},
			{"5a288648", "5a288649"},
			{"aa\r\n400", "ab\r\n400"},
			{"\r\n\r\n", "\r\n"},
			{"\r\n\r\n", "\r\n\r\nx"},
			{"400;", "+400;"},
			{"400;", "0x400;"},
			{"400;chunk-signature=", "400;chunk-signature= "},
			{"0;chunk", "0 ;chunk"},
			{"sOO8/Q==", "sOO8/A=="},
			{"checksum-crc32c:", "checksum-crc32:"},
		} {
			bad := strings.Replace(text, x.old, x.instead, 1)
			if bad == text {
				continue
			}
			b, err := example(strings.NewReader(bad), trailer)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadAll(b); err == nil {
				t.Errorf("%q instead of %q was taken", x.instead, x.old)
			}
		}
	}
}

func FuzzChunks(f *testing.F) {
	f.Add([]byte("3\r\nabc\r\n0\r\nx-amz-checksum-crc32:NSRBwg==\r\n\r\n"), "3")
	f.Add([]byte("0\r\nx-amz-checksum-crc32:AAAAAA==\r\n\r\n"), "0")
	f.Add([]byte("ffffffffffffffff\r\n"), "9223372036854775807")
	f.Fuzz(func(t *testing.T, raw []byte, size string) {
		h := http.Header{"X-Amz-Decoded-Content-Length": {size}, "X-Amz-Trailer": {"x-amz-checksum-crc32"}}
		b, err := newBody(h, bytes.NewReader(raw), -1, claim{payload: streamTrailer}, s3.Signer{}, false)
		if err != nil {
			return
		}
		got, err := io.ReadAll(b)
		if err == nil && (!b.over || len(got) > len(raw)) {
			t.Fatal("ended without a comparison")
		}
		if err != nil {
			if _, ok := errors.AsType[*fault](err); !ok {
				t.Fatal(err)
			}
		}
		signed, err := newBody(h, bytes.NewReader(raw), -1, claim{payload: streamSignedTrailer, stamp: "20130524T000000Z"}, s3.NewSigner("s", "20130524", "us-east-1"), false)
		if err != nil {
			return
		}
		if _, err := io.ReadAll(signed); err == nil {
			t.Fatal("a body nobody signed was taken")
		}
	})
}

func FuzzClaim(f *testing.F) {
	f.Add("AWS4-HMAC-SHA256 Credential=PCa/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature="+seed, "20130524T000000Z", "")
	f.Add("", "", "X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=PCa%2F20130524%2Fus-east-1%2Fs3%2Faws4_request&X-Amz-Date=20130524T000000Z&X-Amz-Expires=60&X-Amz-SignedHeaders=host&X-Amz-Signature="+seed)
	f.Fuzz(func(t *testing.T, auth, date, query string) {
		r, err := http.NewRequest(http.MethodGet, "http://host/files/x", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.URL.RawQuery = query
		r.Header.Set("X-Amz-Date", date)
		r.Header.Set("X-Amz-Content-Sha256", s3.Unsigned)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		q := r.URL.Query()
		c, err := readClaim(r.Header, q)
		if err != nil {
			return
		}
		if c.key == "" || !isHex(c.signature, 64) {
			t.Fatalf("%+v", c)
		}
		if _, good := c.verify(r, q, "a secret nobody knows", []string{"host"}); good {
			t.Fatal("it was signed by nobody")
		}
		_ = c.inTime(time.Unix(1369353600, 0))
	})
}

func FuzzMarks(f *testing.F) {
	f.Add(mark{Gen: 1, Last: "a/b", Token: "t"}.String())
	f.Fuzz(func(t *testing.T, text string) {
		m, err := readMark(text)
		if err != nil || text == "" {
			return
		}
		if again, err := readMark(m.String()); err != nil || !reflect.DeepEqual(again, m) {
			t.Fatalf("%+v %+v %v", m, again, err)
		}
	})
}

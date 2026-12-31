package s3

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

const (
	exampleSecret = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	exampleStamp  = "20130524T000000Z"
)

func TestAmazonsExamples(t *testing.T) {
	t.Parallel()
	host := "examplebucket.s3.amazonaws.com"
	for _, x := range []struct {
		a    Asked
		want string
	}{
		{Asked{"GET", "/test.txt", "", []string{"host", "range", "x-amz-content-sha256", "x-amz-date"}, []string{host, "bytes=0-9", EmptySHA256, exampleStamp}, EmptySHA256}, "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"},
		{Asked{
			"PUT", "/test$file.text", "",
			[]string{"date", "host", "x-amz-content-sha256", "x-amz-date", "x-amz-storage-class"},
			[]string{"Fri, 24 May 2013 00:00:00 GMT", host, "44ce7dd67c959e0d3524ffac1771dfbba87d2b6b4b4e99e42034a8b803f8b072", exampleStamp, "REDUCED_REDUNDANCY"},
			"44ce7dd67c959e0d3524ffac1771dfbba87d2b6b4b4e99e42034a8b803f8b072",
		}, "98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd"},
		{Asked{"GET", "/", Query(url.Values{"lifecycle": {""}}), []string{"host", "x-amz-content-sha256", "x-amz-date"}, []string{host, EmptySHA256, exampleStamp}, EmptySHA256}, "fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543"},
		{Asked{"GET", "/", Query(url.Values{"prefix": {"J"}, "max-keys": {"2"}}), []string{"host", "x-amz-content-sha256", "x-amz-date"}, []string{host, EmptySHA256, exampleStamp}, EmptySHA256}, "34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"},
		{Asked{"GET", "/test.txt", Query(url.Values{
			"X-Amz-Algorithm": {Algorithm}, "X-Amz-Credential": {"AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request"}, "X-Amz-Date": {exampleStamp},
			"X-Amz-Expires": {"86400"}, "X-Amz-SignedHeaders": {"host"}, "X-Amz-Signature": {"no"},
		}, "X-Amz-Signature"), []string{"host"}, []string{host}, Unsigned}, "aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"},
	} {
		if got := NewSigner(exampleSecret, "20130524", "us-east-1").Sign(Algorithm, exampleStamp, x.a.Sum()); got != x.want {
			t.Errorf("%s %s?%s: %s", x.a.Method, x.a.Path, x.a.Query, got)
		}
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	for name, ok := range map[string]bool{
		"a": true, "a/b c/ü": true, "a/": true, "..a/b..": true, "...": true, "a\\b": true, "a\\..b": true, "%2e%2e/a": true, "line\nend": true,
		"a\\..\\b": false, "..\\b": false, "a/..\\b": false, "a\\.": false, "\\a": false, "a\\\\b": false, "a/\\b": false,
		"": false, "/a": false, "a//b": false, ".": false, "..": false, "a/../b": false, "a/..": false, "./a": false, "a/.": false,
		"a\x00": false, "a\x1b": false, "a\xff": false, strings.Repeat("a", 1024): true, strings.Repeat("a", 1025): false,
	} {
		if Name(name) != ok {
			t.Errorf("%.40q", name)
		}
	}
	for name, ok := range map[string]bool{"abc": true, "a-b.c1": true, "ab": false, "a/b": false, "..": false, "...": false, "a..b": false, "Abc": false, "-abc": false, "abc.": false} {
		if Bucket(name) != ok {
			t.Errorf("bucket %q", name)
		}
	}
}

func TestExactHoldsTheEndBack(t *testing.T) {
	t.Parallel()
	bad := errors.New("wrong at the end")
	for _, size := range []int{0, 1, 100, hold - 1, hold, hold + 1, 3*hold + 17} {
		data := bytes.Repeat([]byte("abcdefg"), size/7+1)[:size]
		for _, whole := range []func(io.Reader) io.Reader{func(r io.Reader) io.Reader { return r }, iotest.DataErrReader} {
			e, err := newExact(whole(bytes.NewReader(data)), int64(size))
			if err != nil {
				t.Fatal(size, err)
			}
			if got, err := io.ReadAll(e); err != nil || !bytes.Equal(got, data) {
				t.Fatal(size, len(got), err)
			}
		}
		for _, x := range []struct {
			src  io.Reader
			size int
			is   error
		}{
			{io.MultiReader(bytes.NewReader(data), iotest.ErrReader(bad)), size, bad},
			{bytes.NewReader(data), size + 1, objects.ErrInvalid},
			{bytes.NewReader(append(bytes.Clone(data), 'x')), size, objects.ErrInvalid},
		} {
			e, err := newExact(x.src, int64(x.size))
			if err == nil {
				var got []byte
				got, err = io.ReadAll(e)
				if len(got) >= size {
					t.Fatalf("%d of %d were given on", len(got), size)
				}
			}
			if !errors.Is(err, x.is) {
				t.Fatal(size, err)
			}
		}
	}
}

func to(t *testing.T, h http.HandlerFunc) *Caller {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return Open(Options{Key: "key", Secret: objects.NewSecret("secret"), Dial: func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}})
}

func TestWhatAnAnswerMeans(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		status    int
		code      string
		read, put error
	}{
		{404, "NoSuchKey", objects.ErrNotFound, objects.ErrNotFound},
		{404, "", objects.ErrNotFound, objects.ErrNotFound},
		{403, "RequestTimeTooSkewed", objects.ErrClock, objects.ErrClock},
		{403, "SignatureDoesNotMatch", objects.ErrDenied, objects.ErrDenied},
		{412, "PreconditionFailed", objects.ErrCondition, objects.ErrCondition},
		{501, "NotImplemented", objects.ErrUnsupported, objects.ErrUnsupported},
		{503, "SlowDown", objects.ErrSlow, objects.ErrSlow},
		{503, "", objects.ErrSlow, objects.ErrUnclear},
		{507, "", objects.ErrFull, objects.ErrFull},
		{500, "InternalError", objects.ErrStorage, objects.ErrUnclear},
		{502, "", objects.ErrAway, objects.ErrUnclear},
		{301, "PermanentRedirect", objects.ErrStorage, objects.ErrStorage},
	} {
		calls := 0
		c := to(t, func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set("Location", "http://127.0.0.1:1/")
			w.WriteHeader(x.status)
			_, _ = io.WriteString(w, "<Error><Code>"+x.code+"</Code><Message>real-bucket</Message></Error>")
		})
		_, _, err := c.Get(t.Context(), "bucket", "k", objects.Range{})
		_, bad := c.Put(t.Context(), "bucket", "k", strings.NewReader("x"), 1, objects.Object{}, objects.Condition{})
		if !errors.Is(err, x.read) || !errors.Is(bad, x.put) || calls != 2 {
			t.Errorf("%d %s: %v, %v, %d calls", x.status, x.code, err, bad, calls)
		}
		if strings.Contains(err.Error()+bad.Error(), "real") {
			t.Error("words of the storage in an error")
		}
	}
}

func TestSilence(t *testing.T) {
	t.Parallel()
	gone := Open(Options{Dial: func(context.Context) (net.Conn, error) { return nil, errors.New("no way") }})
	if _, err := gone.Put(t.Context(), "bucket", "k", strings.NewReader("x"), 1, objects.Object{}, objects.Condition{}); !errors.Is(err, objects.ErrAway) {
		t.Fatal(err)
	}
	c := to(t, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	if _, err := c.Put(t.Context(), "bucket", "k", strings.NewReader("x"), 1, objects.Object{}, objects.Condition{}); !errors.Is(err, objects.ErrUnclear) {
		t.Fatal(err)
	}
	if _, err := c.Head(t.Context(), "bucket", "k"); !errors.Is(err, objects.ErrAway) {
		t.Fatal(err)
	}
	_, err := c.Put(t.Context(), "bucket", "k", io.MultiReader(bytes.NewReader(make([]byte, 3*hold)), iotest.ErrReader(io.ErrClosedPipe)), 4*hold, objects.Object{}, objects.Condition{})
	if cut, ok := errors.AsType[*Cut](err); !ok || !errors.Is(cut, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	if _, err := c.Put(t.Context(), "bucket", "../other/k", strings.NewReader("x"), 1, objects.Object{}, objects.Condition{}); !errors.Is(err, objects.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestCompleteBelievesOnlyTheFingerprint(t *testing.T) {
	t.Parallel()
	for there, is := range map[string]error{`"new-1"`: nil, `"old"`: objects.ErrUnclear, "": objects.ErrUnclear} {
		c := to(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead {
				if there == "" {
					w.WriteHeader(http.StatusNotFound)
				}
				w.Header().Set("ETag", there)
				return
			}
			_, _ = io.WriteString(w, "   <CompleteMultipartUploadResult><ETag>&quot;new-1&quot;</ETag></CompleteMultipartUploadResult>")
		})
		tag, err := c.Complete(t.Context(), objects.Upload{Bucket: "bucket", Key: "k", ID: "1"}, []objects.Part{{Number: 1, ETag: "x"}}, objects.Condition{})
		if !errors.Is(err, is) || err == nil && tag != "new-1" {
			t.Fatal(there, tag, err)
		}
	}
	c := to(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<Error><Code>InternalError</Code></Error>")
	})
	if _, err := c.Complete(t.Context(), objects.Upload{Bucket: "bucket", Key: "k", ID: "1"}, []objects.Part{{Number: 1, ETag: "x"}}, objects.Condition{}); !errors.Is(err, objects.ErrUnclear) {
		t.Fatal(err)
	}
}

func TestACertificateNobodyKnowsIsRefused(t *testing.T) {
	t.Parallel()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("it was asked") }))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	defer srv.Close()
	c := Open(Options{Address: "https://example.com", Dial: func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}})
	if _, err := c.Put(t.Context(), "bucket", "k", strings.NewReader("x"), 1, objects.Object{}, objects.Condition{}); !errors.Is(err, objects.ErrAway) {
		t.Fatal(err)
	}
}

func TestTheClockOfTheStorage(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_000_000_000, 0)
	c := to(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Date", at.UTC().Format(http.TimeFormat)) })
	if !c.Clock().IsZero() {
		t.Fatal("a time before the first answer")
	}
	if _, err := c.Head(t.Context(), "bucket", "k"); err != nil || !c.Clock().Equal(at) {
		t.Fatal(err, c.Clock())
	}
}

func FuzzAnswers(f *testing.F) {
	f.Add(200, "<ListBucketResult><EncodingType>url</EncodingType><Contents><Key>a%2Fb</Key><Size>3</Size></Contents><IsTruncated>true</IsTruncated><NextContinuationToken>x</NextContinuationToken></ListBucketResult>")
	f.Add(200, "<ListPartsResult><Part><PartNumber>1</PartNumber></Part><IsTruncated>true</IsTruncated></ListPartsResult>")
	f.Add(200, "<ListMultipartUploadsResult><Upload><Key>a</Key><UploadId>1</UploadId></Upload><IsTruncated>true</IsTruncated><NextKeyMarker>a</NextKeyMarker></ListMultipartUploadsResult>")
	f.Add(403, "<Error><Code>AccessDenied</Code></Error>")
	f.Fuzz(func(t *testing.T, status int, text string) {
		if status < 200 || status > 599 {
			t.Skip()
		}
		n := 0
		c := Open(Options{Dial: func(context.Context) (net.Conn, error) {
			if n++; n > 40 {
				return nil, io.EOF
			}
			a, b := net.Pipe()
			go func() {
				defer b.Close()
				r, err := http.ReadRequest(bufio.NewReader(b))
				if err != nil {
					return
				}
				_ = (&http.Response{StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Request: r, Close: true, Body: io.NopCloser(strings.NewReader(text)), ContentLength: -1}).Write(b)
			}()
			return a, nil
		}})
		_, _ = c.List(t.Context(), "bucket", "", "", "", 0)
		_, _ = c.Uploads(t.Context(), "bucket")
		_, _ = c.Parts(t.Context(), objects.Upload{Bucket: "bucket", Key: "k", ID: "1"})
		_, _ = c.Tags(t.Context(), "bucket", "k")
		_, _ = c.Keeps(t.Context(), "bucket")
		_, _ = c.Delete(t.Context(), "bucket", []string{"k"})
	})
}

package gate_test

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/gate"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

func TestAppsComeInByTheirPipe(t *testing.T) {
	t.Parallel()
	l, _ := imagined(t)
	a, b := l.key(t, "PCa", "a", all("files")...), l.key(t, "PCb", "b", all("foreign")...)
	in := gate.NewInward(l.gate, func() []string { return []string{host} }, slog.New(slog.DiscardHandler))
	enter := func(app string, k objects.Key, path string) int {
		mine, theirs := net.Pipe()
		in.Take(t.Context(), app, "storage", theirs)
		defer mine.Close()
		_ = mine.SetDeadline(time.Now().Add(10 * time.Second))
		_, err := mine.Write(call{method: "GET", path: path, host: host}.bytes(k, host))
		must(t, err)
		res, err := http.ReadResponse(bufio.NewReader(mine), nil)
		must(t, err)
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode
	}
	for _, x := range []struct {
		app    string
		k      objects.Key
		path   string
		status int
	}{{"a", a, "/files/x", 200}, {"b", b, "/foreign/x", 200}, {"b", a, "/files/x", 403}, {"", a, "/files/x", 403}} {
		if got := enter(x.app, x.k, x.path); got != x.status {
			t.Errorf("%s %s: %d", x.app, x.path, got)
		}
	}
	must(t, in.Close())
	mine, theirs := net.Pipe()
	in.Take(t.Context(), "a", "storage", theirs)
	if _, err := mine.Read(make([]byte, 1)); err == nil {
		t.Fatal("still open")
	}
}

func signedAddress(k objects.Key, method, bucket, key string, at time.Time, seconds string, more url.Values) string {
	stamp := at.UTC().Format(s3.Stamp)
	s := s3.NewSigner(k.Secret.Open(), stamp[:8], objects.Region)
	q := url.Values{
		"X-Amz-Algorithm": {s3.Algorithm}, "X-Amz-Credential": {k.ID + "/" + s.Scope}, "X-Amz-Date": {stamp}, "X-Amz-Expires": {seconds}, "X-Amz-SignedHeaders": {"host"},
	}
	for name, x := range more {
		q[name] = x
	}
	path := "/" + bucket + "/" + key
	a := s3.Asked{Method: method, Path: path, Query: s3.Query(q), Signed: []string{"host"}, Headers: []string{host}, Payload: s3.Unsigned}
	q.Set("X-Amz-Signature", s.Sign(s3.Algorithm, stamp, a.Sum()))
	return s3.Encode(path, true) + "?" + s3.Query(q)
}

func TestSignedAddresses(t *testing.T) {
	t.Parallel()
	l, s := imagined(t)
	k, now := l.key(t, "PCa", "a", all("files")...), time.Now()
	outside, inside, other := objects.From{Outside: true, Hosts: []string{host}}, objects.From{App: "a", Hosts: []string{host}}, objects.From{App: "b", Hosts: []string{host}}
	good := signedAddress(k, "GET", "files", "a b", now, "60", nil)
	for name, x := range map[string]struct {
		from           objects.From
		method, target string
		header         string
		ok             bool
	}{
		"by a browser":            {outside, "GET", good, "", true},
		"by the app":              {inside, "GET", good, "", true},
		"by another app":          {other, "GET", good, "", false},
		"another method":          {outside, "PUT", good, "", false},
		"another file":            {outside, "GET", strings.Replace(good, "a%20b", "a%20c", 1), "", false},
		"one more word":           {outside, "GET", good + "&response-content-type=text%2Fhtml", "", false},
		"a header nobody signed":  {outside, "GET", good, "X-Amz-Request-Payer", false},
		"over":                    {outside, "GET", signedAddress(k, "GET", "files", "x", now.Add(-2*time.Minute), "60", nil), "", false},
		"for longer than allowed": {outside, "GET", signedAddress(k, "GET", "files", "x", now, "604801", nil), "", false},
		"from the future":         {outside, "GET", signedAddress(k, "GET", "files", "x", now.Add(time.Hour), "60", nil), "", false},
		"a foreign bucket":        {outside, "GET", signedAddress(k, "GET", "foreign", "x", now, "60", nil), "", false},
		"headers in the address":  {outside, "PUT", signedAddress(k, "PUT", "files", "x", now, "60", url.Values{"x-amz-meta-who": {"me"}}), "", true},
		"a copy in the address":   {outside, "PUT", signedAddress(k, "PUT", "files", "x", now, "60", url.Values{"X-Amz-Copy-Source": {"foreign/x"}}), "", false},
		"a lock in the address":   {outside, "PUT", signedAddress(k, "PUT", "files", "x", now, "60", url.Values{"X-Amz-Object-Lock-Mode": {"GOVERNANCE"}}), "", false},
	} {
		n := len(s.all())
		r := httptest.NewRequest(x.method, x.target, bytes.NewReader(nil))
		r.Host = host
		if x.header != "" {
			r.Header.Set(x.header, "x")
		}
		out := httptest.NewRecorder()
		l.gate.Serve(x.from, out, r)
		if (out.Code == http.StatusOK) != x.ok || x.ok == (len(s.all()) == n) {
			t.Errorf("%s: %d %s", name, out.Code, out.Body)
		}
	}
}

func FuzzTexts(f *testing.F) {
	f.Add("delete", "<Delete><Object><Key>a</Key></Object><Object><Key>../foreign/x</Key></Object></Delete>")
	f.Add("tagging", "<Tagging><TagSet><Tag><Key>a</Key><Value>b</Value></Tag></TagSet></Tagging>")
	f.Add("uploadId=1.1", "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>a</ETag></Part></CompleteMultipartUpload>")
	f.Fuzz(func(t *testing.T, query, text string) {
		l, s := imagined(t)
		k := l.key(t, "PCa", "a", objects.Right{Bucket: "files", Folder: "mine/", Write: true})
		for _, c := range []call{
			{method: "POST", path: "/files", query: query, body: []byte(text)},
			{method: "PUT", path: "/files/mine/x", query: query, body: []byte(text)}, {method: "POST", path: "/files/mine/x", query: query, body: []byte(text)},
		} {
			r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(c.bytes(k, host))))
			if err != nil {
				t.Skip()
			}
			l.gate.Serve(objects.From{App: "a", Hosts: []string{host}}, httptest.NewRecorder(), r.WithContext(context.Background()))
		}
		noForeign(t, s, query)
		for _, x := range s.bodiesOf("<Delete>") {
			for _, part := range strings.Split(x, "<Key>")[1:] {
				if !strings.HasPrefix(part, "mine/") {
					t.Fatalf("%q was asked for", x)
				}
			}
		}
	})
}

func (s *told) bodiesOf(begin string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for _, b := range s.bodies {
		if strings.HasPrefix(b, begin) {
			out = append(out, b)
		}
	}
	return out
}

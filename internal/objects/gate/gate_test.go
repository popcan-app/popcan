package gate_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

// told is a storage that says yes to everything and remembers what it was asked.
type told struct {
	mu     sync.Mutex
	asked  []string
	bodies []string
	answer func(w http.ResponseWriter, r *http.Request) bool
}

func (s *told) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	s.mu.Lock()
	s.asked = append(s.asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("X-Amz-Copy-Source"))
	if err == nil && len(raw) > 0 {
		s.bodies = append(s.bodies, string(raw))
	}
	answer := s.answer
	s.mu.Unlock()
	if err != nil || answer != nil && answer(w, r) {
		return
	}
	w.Header().Set("ETag", `"1"`)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, "<Yes><ETag>1</ETag><UploadId>1</UploadId></Yes>")
	}
}

func (s *told) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked)
}

func imagined(t testing.TB) (*land, *told) {
	t.Helper()
	s := &told{}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	l := newLand(t)
	l.add("sto_a", srv.Listener.Addr().String(), allYes)
	for _, b := range []string{"files", "foreign"} {
		l.Set(objects.Bucket{Name: b, At: objects.Side{Storage: "sto_a", Bucket: "real-" + b, Gen: 1}})
	}
	return l, s
}

var spellings = []string{
	"/foreign/x", "/files/../foreign/x", "/files/%2e%2e/foreign/x", "/files/%2E./foreign/x", "/files%2F..%2Fforeign/x", "/files/..%2Fforeign/x",
	"/files/a/../../foreign/x", "/./foreign/x", "//foreign/x", "/%2Fforeign/x", "/files/..", "/files/../foreign", "/../real-foreign/x", "/real-foreign/x",
	"/files/%00/../foreign/x", "/files/x%00", "/files//x", "/files/%2Fx", "/files%00/x", "/files\\..\\foreign/x", "/Files/x", "/files%20/x", "/files./x",
	"/files/%252e%252e/foreign/x", "/files/..;/foreign/x", "/files/%c0%ae%c0%ae/foreign/x", "/files/\xc0\xae\xc0\xae/foreign/x", "/%66oreign/x", "/files/x?foreign",
	"http://foreign/foreign/x", "/files/.", "/files/./x", "/files/x/..", "/foreign", "/foreign/", "/foreign/?list-type=2", "*",
}

// noForeign fails when anything but the bucket of the key was asked for.
func noForeign(t *testing.T, s *told, what string) {
	t.Helper()
	for _, x := range s.all() {
		words := strings.SplitN(x, " ", 3)
		p := strings.ReplaceAll(words[1], `\`, "/")
		if p != "/real-files" && !strings.HasPrefix(p, "/real-files/") || strings.Contains(p, "/../") || strings.HasSuffix(p, "/..") ||
			words[2] != "" && !strings.HasPrefix(words[2], "real-files/") {
			t.Fatalf("%q asked the storage %q", what, x)
		}
	}
}

func TestNoSpellingReachesAnotherBucket(t *testing.T) {
	t.Parallel()
	l, s := imagined(t)
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	for _, path := range spellings {
		for _, method := range []string{"GET", "HEAD", "PUT", "DELETE", "POST"} {
			p, q, _ := strings.Cut(path, "?")
			got := send(t, at, k, call{method: method, path: p, query: q})
			noForeign(t, s, method+" "+path)
			if strings.Contains(p, "oreign") && !strings.Contains(p, "%25") && !strings.Contains(p, "\\") && !strings.Contains(p, "..;") && got.status == http.StatusOK {
				t.Errorf("%s %q was let through", method, path)
			}
		}
		source, _, _ := strings.Cut(path, "?")
		send(t, at, k, call{method: "PUT", path: "/files/copy", header: map[string]string{"x-amz-copy-source": source}})
		noForeign(t, s, "copy "+path)
	}
	if len(s.all()) == 0 {
		t.Fatal("nothing was asked at all")
	}
}

func TestListsStayInTheirBucket(t *testing.T) {
	t.Parallel()
	l, s := imagined(t)
	s.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if from := r.URL.Query().Get("prefix") + r.URL.Query().Get("start-after"); strings.Contains(from, "foreign") {
			t.Errorf("the storage was asked for %q", from)
		}
		_, _ = io.WriteString(w, `<ListBucketResult><Contents><Key>a</Key></Contents><Contents><Key>..\foreign\x</Key></Contents><Contents><Key>b/../c</Key></Contents>`+
			`<Contents><Key>d</Key></Contents><CommonPrefixes><Prefix>../</Prefix></CommonPrefixes></ListBucketResult>`)
		return true
	}
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	for _, q := range []string{"prefix=../foreign/", "prefix=..%5Cforeign%5C", "prefix=a/..%5C../foreign", "prefix=./../foreign/x"} {
		got := send(t, at, k, call{method: "GET", path: "/files", query: "list-type=2&" + q})
		if got.status != http.StatusOK || strings.Contains(string(got.body), "<Key>") {
			t.Errorf("%s: %d %s", q, got.status, got.body)
		}
	}
	for _, q := range []string{"", "&start-after=../foreign/a", "&start-after=..%5Cforeign"} {
		got := send(t, at, k, call{method: "GET", path: "/files", query: "list-type=2" + q})
		if body := string(got.body); !strings.Contains(body, "<Key>d</Key>") || strings.Contains(body, "<Key>..") || strings.Contains(body, "b/../c") || strings.Contains(body, "<Prefix>../") {
			t.Errorf("%s: %s", q, body)
		}
	}
}

func TestAForgedMarkIsNotPassedOn(t *testing.T) {
	t.Parallel()
	l, s := imagined(t)
	var mu sync.Mutex
	var tokens []string
	s.answer = func(w http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		tokens = append(tokens, r.URL.Query().Get("continuation-token"))
		_, _ = fmt.Fprintf(w, `<ListBucketResult><Contents><Key>b%d</Key></Contents><IsTruncated>true</IsTruncated><NextContinuationToken>real</NextContinuationToken></ListBucketResult>`, len(tokens))
		return true
	}
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	page := func(token string) string {
		got := send(t, at, k, call{method: "GET", path: "/files", query: "list-type=2&continuation-token=" + token})
		_, rest, _ := strings.Cut(string(got.body), "<NextContinuationToken>")
		next, _, _ := strings.Cut(rest, "<")
		return next
	}
	code := base64.RawURLEncoding
	given, err := code.DecodeString(page(code.EncodeToString([]byte(`{"g":1,"l":"a","t":"../foreign"}`))))
	must(t, err)
	page(code.EncodeToString(bytes.Replace(given, []byte(`"real"`), []byte(`"../foreign"`), 1)))
	page(code.EncodeToString(given))
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(tokens[:3], []string{"", "", "real"}) || slices.Contains(tokens, "../foreign") {
		t.Fatal(tokens)
	}
}

func FuzzPath(f *testing.F) {
	for _, p := range spellings {
		f.Add(p, p, "")
	}
	f.Add("/files/a", "files/b", "list-type=2&prefix=../foreign")
	f.Fuzz(func(t *testing.T, path, source, query string) {
		for _, x := range []string{path, source, query} {
			if strings.ContainsAny(x, "\r\n ") || len(x) > 3000 {
				t.Skip()
			}
		}
		if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") || strings.Contains(query, "#") {
			t.Skip()
		}
		l, s := imagined(t)
		k := l.key(t, "PCa", "a", all("files")...)
		for _, c := range []call{{method: "GET", path: path, query: query}, {method: "PUT", path: path, header: map[string]string{"x-amz-copy-source": source}}} {
			r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(c.bytes(k, host))))
			if err != nil {
				t.Skip()
			}
			l.gate.Serve(objects.From{App: "a", Hosts: []string{host}}, httptest.NewRecorder(), r)
		}
		noForeign(t, s, path+" "+source)
	})
}

func TestAKeyWorksForItsAppAlone(t *testing.T) {
	t.Parallel()
	l, s := imagined(t)
	a, b := l.key(t, "PCa", "a", all("files")...), l.key(t, "PCb", "b", all("foreign")...)
	atA, atB, atNobody := l.serve(t, objects.From{App: "a"}), l.serve(t, objects.From{App: "b"}), l.serve(t, objects.From{})
	if got := send(t, atA, a, call{method: "GET", path: "/files/x"}); got.status != http.StatusOK {
		t.Fatal(got)
	}
	n := len(s.all())
	for _, x := range []struct {
		at string
		k  objects.Key
		c  call
	}{
		{atB, a, call{method: "GET", path: "/files/x"}},
		{atNobody, a, call{method: "GET", path: "/files/x"}},
		{atA, b, call{method: "GET", path: "/foreign/x"}},
		{atA, a, call{method: "GET", path: "/foreign/x"}},
		{atA, a, call{method: "PUT", path: "/files/x", header: map[string]string{"x-amz-copy-source": "foreign/x"}}},
		{atA, a, call{method: "PUT", path: "/files/x", header: map[string]string{"x-amz-copy-source": "real-foreign/x"}}},
		{atA, a, call{method: "PUT", path: "/files/x", query: "partNumber=1&uploadId=1.1", header: map[string]string{"x-amz-copy-source": "/foreign/x"}}},
		{atA, a, call{method: "GET", path: "/files/x", secret: "wrong"}},
		{atA, a, call{method: "GET", path: "/files/x", host: "elsewhere:9000"}},
		{atA, a, call{method: "GET", path: "/files/x", at: time.Now().Add(-16 * time.Minute)}},
		{atA, a, call{method: "GET", path: "/files/x", at: time.Now().Add(16 * time.Minute)}},
		{atA, objects.Key{ID: "PCnobody", Secret: a.Secret}, call{method: "GET", path: "/files/x"}},
		{atA, a, call{method: "PUT", path: "/files/" + objects.Mark + "1", body: []byte("x")}},
		{atA, a, call{method: "PUT", path: "/files/x", body: []byte("x"), payload: s3.EmptySHA256}},
	} {
		if got := send(t, x.at, x.k, x.c); got.status/100 != 4 {
			t.Errorf("%+v: %d %s", x.c, got.status, got.body)
		}
	}
	if got := s.all(); len(got) != n {
		t.Fatal("the storage was asked:", got[n:])
	}
	if got := send(t, atA, a, call{method: "GET", path: "/files/x", host: host}); got.status != http.StatusOK {
		t.Fatal("another address of ours:", got)
	}
}

func TestAFolderIsNotItsNeighbour(t *testing.T) {
	t.Parallel()
	l, _ := imagined(t)
	k := l.key(t, "PCa", "a", objects.Right{Bucket: "files", Folder: "photos/"}, objects.Right{Bucket: "files", Folder: "odd", Write: true})
	at := l.serve(t, objects.From{App: "a"})
	for _, x := range []struct {
		c  call
		ok bool
	}{
		{call{method: "GET", path: "/files/photos/1"}, true},
		{call{method: "GET", path: "/files/", query: "list-type=2&prefix=photos/"}, true},
		{call{method: "GET", path: "/files/photos-private/1"}, false},
		{call{method: "GET", path: "/files/", query: "list-type=2&prefix=photos"}, false},
		{call{method: "GET", path: "/files/", query: "list-type=2"}, false},
		{call{method: "GET", path: "/files/", query: "uploads"}, false},
		{call{method: "PUT", path: "/files/photos/1"}, false},
		{call{method: "PUT", path: "/files/odd/1"}, false},
		{call{method: "DELETE", path: "/files/photos/1"}, false},
	} {
		if got := send(t, at, k, x.c); (got.status == http.StatusOK) != x.ok {
			t.Errorf("%s %s?%s: %d", x.c.method, x.c.path, x.c.query, got.status)
		}
	}
}

func TestWhatIsNotUnderstoodIsRefused(t *testing.T) {
	t.Parallel()
	l, s := imagined(t)
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	n := len(s.all())
	put := func(q string, h map[string]string) call {
		return call{method: "PUT", path: "/files/x", query: q, header: h, body: []byte("body")}
	}
	for _, c := range []call{
		put("acl", nil), put("retention", nil), put("legal-hold", nil), put("versionId=1", nil), put("append&position=0", nil), put("tagging&versionId=1", nil),
		put("", map[string]string{"x-amz-write-offset-bytes": "4"}), put("", map[string]string{"x-amz-object-lock-mode": "COMPLIANCE"}),
		put("", map[string]string{"x-amz-server-side-encryption": "aws:kms"}), put("", map[string]string{"x-amz-server-side-encryption-customer-algorithm": "AES256"}),
		put("", map[string]string{"x-amz-expected-bucket-owner": "1"}), put("", map[string]string{"if-none-match": `"a"`}), put("", map[string]string{"if-match": "*"}),
		{method: "GET", path: "/files/", query: "versions"},
		{method: "PUT", path: "/files/", query: "policy", body: []byte("{}")},
		{method: "GET", path: "/files/", query: "acl"},
		{method: "PUT", path: "/files/", query: "versioning"},
		{method: "POST", path: "/files/", body: []byte("form")},
		{method: "GET", path: "/files/x", query: "attributes"},
		{method: "DELETE", path: "/files/x", header: map[string]string{"if-match": `"1"`}},
		{method: "PATCH", path: "/files/x"},
		{method: "OPTIONS", path: "/files/x"},
	} {
		if got := send(t, at, k, c); got.status != http.StatusNotImplemented {
			t.Errorf("%s ?%s %v: %d %s", c.method, c.query, c.header, got.status, got.body)
		}
	}
	if got := s.all(); len(got) != n {
		t.Fatal("the storage was asked:", got[n:])
	}
}

func TestAConditionNobodyKeepsIsRefused(t *testing.T) {
	t.Parallel()
	l, s := imagined(t)
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	x, _ := l.Storage("sto_a")
	x.Can.IfNoneMatch, x.Can.Tags, x.Can.IfMatch = objects.No, objects.Unknown, objects.No
	l.Add(x)
	for _, h := range []map[string]string{{"if-none-match": "*"}, {"if-match": `"1"`}, {"x-amz-tagging": "a=b"}} {
		if got := send(t, at, k, call{method: "PUT", path: "/files/x", header: h, body: []byte("x")}); got.status != http.StatusNotImplemented {
			t.Errorf("%v: %d", h, got.status)
		}
	}
	if len(s.all()) != 0 {
		t.Fatal(s.all())
	}
}

func TestNoWordOfTheStorageInAnAnswer(t *testing.T) {
	t.Parallel()
	l, s := imagined(t)
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	for _, code := range []string{"NoSuchBucket", "AccessDenied", "SignatureDoesNotMatch", "InvalidArgument", "Whatever", "NoSuchKey", "SlowDown"} {
		for _, status := range []int{400, 403, 404, 500, 503} {
			s.mu.Lock()
			s.answer = func(w http.ResponseWriter, _ *http.Request) bool {
				w.Header().Set("X-Amz-Meta-Fine", "yes")
				w.Header().Set("X-Real", "real-files")
				w.WriteHeader(status)
				_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code><Message>real-files root</Message><BucketName>real-files</BucketName><AWSAccessKeyId>root</AWSAccessKeyId></Error>", code)
				return true
			}
			s.mu.Unlock()
			for _, method := range []string{"GET", "PUT", "DELETE"} {
				got := send(t, at, k, call{method: method, path: "/files/x"})
				if text := got.body + fmt.Sprint(got.header); strings.Contains(text, "real") || strings.Contains(text, "root") || got.code() == "NoSuchBucket" {
					t.Errorf("%s %d %s: %s", method, status, code, text)
				}
			}
		}
	}
}

func put(t testing.TB, l *land, bucket, key, text string) {
	t.Helper()
	_, err := l.gate.Inside().Put(t.Context(), bucket, key, strings.NewReader(text), int64(len(text)), objects.Object{}, objects.Condition{})
	must(t, err)
}

func text(t testing.TB, c objects.Client, bucket, key string) string {
	t.Helper()
	f, _, err := c.Get(t.Context(), bucket, key, objects.Range{})
	if errors.Is(err, objects.ErrNotFound) {
		return "nothing"
	}
	must(t, err)
	defer f.Close()
	raw, err := io.ReadAll(f)
	must(t, err)
	return string(raw)
}

func TestABodyThatIsWrongLeavesTheOldFile(t *testing.T) {
	t.Parallel()
	address, _ := versity(t)
	l := newLand(t)
	l.add("sto_a", address, allYes)
	l.bucket(t, "files", "sto_a")
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	put(t, l, "files", "x", "old")

	small := [][]byte{[]byte("first chunk"), []byte("second"), []byte("3")}
	large := [][]byte{bytes.Repeat([]byte("a"), 70000), bytes.Repeat([]byte("b"), 90000), bytes.Repeat([]byte("c"), 65536)}
	wrong := func(name string, c call) {
		t.Helper()
		c.method, c.path = "PUT", "/files/x"
		if got := send(t, at, k, c); got.status == http.StatusOK {
			t.Errorf("%s: was taken", name)
		}
		if is := text(t, l.gate.Inside(), "files", "x"); is != "old" {
			t.Fatalf("%s: the file is now %.20q", name, is)
		}
	}
	for _, trailer := range []bool{false, true} {
		whole := len(call{method: "PUT", path: "/files/x", chunked: small, trailer: trailer}.bytes(k, at))
		head := bytes.Index(call{method: "PUT", path: "/files/x", chunked: small, trailer: trailer}.bytes(k, at), []byte("\r\n\r\n")) + 4
		for cut := 1; cut <= whole-head; cut++ {
			wrong(fmt.Sprint("cut ", cut, " trailer ", trailer), call{chunked: small, trailer: trailer, cut: cut})
		}
		for _, cut := range []int{1, 2, 86, 87, 88, 100, 65536, 65700, 130000, 160000} {
			wrong(fmt.Sprint("large cut ", cut), call{chunked: large, trailer: trailer, cut: cut})
		}
		for name, spoil := range map[string]func([]byte) []byte{
			"a byte of the last chunk": func(raw []byte) []byte { raw[bytes.LastIndexByte(raw, 'c')] = 'C'; return raw },
			"a byte of the first":      func(raw []byte) []byte { raw[200] = 'A'; return raw },
			"the last signature": func(raw []byte) []byte {
				i := bytes.LastIndex(raw, []byte("signature")) + len("signature") + 1
				raw[i] = "01"[bytes.IndexByte([]byte("10"), raw[i])&1]
				return raw
			},
			"a chunk left out": func(raw []byte) []byte {
				i := bytes.Index(raw[100:], []byte("\r\n15f90;")) + 102
				j := bytes.Index(raw[i:], []byte("\r\n10000;")) + i + 2
				return append(append(raw[:i:i], raw[j:]...), make([]byte, j-i)...)
			},
		} {
			wrong(name, call{chunked: large, trailer: trailer, spoil: spoil})
		}
	}
	big := bytes.Repeat([]byte("z"), 300000)
	sum := sha256.Sum256([]byte("other"))
	for name, c := range map[string]call{
		"another hash":     {body: big, payload: hex.EncodeToString(sum[:])},
		"another md5":      {body: big, header: map[string]string{"content-md5": "XUFAKrxLKna5cZ2REBfFkg=="}},
		"another checksum": {body: big, header: map[string]string{"x-amz-checksum-crc32c": crc32c([]byte("other"))}},
		"half a checksum":  {body: big, header: map[string]string{"x-amz-checksum-sha256": base64.StdEncoding.EncodeToString(sum[:7])}},
		"a cut body":       {body: big, cut: 1},
		"a cut small body": {body: []byte("zz"), cut: 1},
		"unsigned and cut": {body: big, payload: s3.Unsigned, cut: 70000},
	} {
		wrong(name, c)
	}
	good := call{method: "PUT", path: "/files/x", chunked: large, trailer: true}
	if got := send(t, at, k, good); got.status != http.StatusOK || got.header.Get("X-Amz-Checksum-Crc32c") != crc32c(bytes.Join(large, nil)) {
		t.Fatal(got)
	}
	if text(t, l.gate.Inside(), "files", "x") != string(bytes.Join(large, nil)) {
		t.Fatal("the good one is not there")
	}
}

func TestAListGoesOnAcrossASwitch(t *testing.T) {
	t.Parallel()
	address, _ := versity(t)
	l := newLand(t)
	a := l.add("sto_a", address, allYes)
	l.bucket(t, "files", "sto_a")
	other, _ := versity(t)
	b := l.add("sto_b", other, allYes)
	must(t, b.MakeBucket(t.Context(), "real-files"))
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	wantKeys := []string{}
	for i := range 12 {
		for _, name := range []string{fmt.Sprintf("d%02d/x", i), fmt.Sprintf("d%02d/y", i), fmt.Sprintf("d%02d.txt", i)} {
			for _, c := range []*s3.Caller{a, b} {
				_, err := c.Put(t.Context(), "real-files", name, strings.NewReader("1"), 1, objects.Object{}, objects.Condition{})
				must(t, err)
			}
		}
		wantKeys = append(wantKeys, fmt.Sprintf("d%02d.txt", i), fmt.Sprintf("d%02d/", i))
	}
	_, err := a.Put(t.Context(), "real-files", objects.Mark+"1", strings.NewReader("1"), 1, objects.Object{}, objects.Condition{})
	must(t, err)
	sides := []string{"sto_b", "sto_a"}
	between := func(n int) {
		if n%3 != 1 {
			return
		}
		h, err := l.gate.Hold(t.Context(), "files", time.Second)
		must(t, err)
		must(t, l.switchTo(t.Context(), "files", sides[n/3%2], h))
	}
	for _, size := range []int{1, 2, 5, 7} {
		seen, next := []string{}, ""
		for n := 0; ; n++ {
			p, err := l.gate.Inside().List(t.Context(), "files", "", "/", next, size)
			must(t, err)
			for _, o := range p.Objects {
				seen = append(seen, o.Key)
			}
			seen = append(seen, p.Folders...)
			if next = p.Next; next == "" {
				break
			}
			between(n)
		}
		slices.Sort(seen)
		if !slices.Equal(seen, wantKeys) {
			t.Fatalf("inside by %d: %v", size, seen)
		}
		for _, form := range []string{"list-type=2&continuation-token=", "marker="} {
			seen, next := []string{}, ""
			for n := 0; ; n++ {
				q := form + url.QueryEscape(next)
				got := send(t, at, k, call{method: "GET", path: "/files", query: q + fmt.Sprintf("&delimiter=%%2F&max-keys=%d", size)})
				if got.status != http.StatusOK {
					t.Fatal(got)
				}
				for _, x := range strings.Split(got.body, "<Contents><Key>")[1:] {
					name, _, _ := strings.Cut(x, "<")
					seen = append(seen, name)
				}
				for _, x := range strings.Split(got.body, "<CommonPrefixes><Prefix>")[1:] {
					name, _, _ := strings.Cut(x, "<")
					seen = append(seen, name)
				}
				_, next, _ = strings.Cut(got.body, map[bool]string{true: "<NextMarker>", false: "<NextContinuationToken>"}[form == "marker="])
				next, _, _ = strings.Cut(next, "<")
				if !strings.Contains(got.body, "<IsTruncated>true") {
					break
				}
				between(n)
			}
			slices.Sort(seen)
			if !slices.Equal(seen, wantKeys) {
				t.Fatalf("%s by %d: %v", form, size, seen)
			}
		}
	}
}

func TestOneOfManyWritersWins(t *testing.T) {
	t.Parallel()
	address, _ := versity(t)
	l := newLand(t)
	l.add("sto_a", address, allYes)
	l.bucket(t, "files", "sto_a")
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	for round := range 5 {
		var wg sync.WaitGroup
		codes := make([]int, 32)
		for i := range codes {
			wg.Go(func() {
				codes[i] = send(t, at, k, call{method: "PUT", path: fmt.Sprintf("/files/one-%d", round), body: fmt.Append(nil, i), header: map[string]string{"if-none-match": "*"}}).status
			})
		}
		wg.Wait()
		won := 0
		for i, code := range codes {
			switch code {
			case http.StatusOK:
				won++
				if is := text(t, l.gate.Inside(), "files", fmt.Sprintf("one-%d", round)); is != strconv.Itoa(i) {
					t.Errorf("%d won, the file is of %s", i, is)
				}
			case http.StatusPreconditionFailed, http.StatusConflict:
			default:
				t.Errorf("answer %d", code)
			}
		}
		if won != 1 {
			t.Fatalf("%d won", won)
		}
	}
	if b, _ := l.Bucket("files"); !b.Asked {
		t.Fatal("nobody noted the condition")
	}
}

func TestAnUploadOfTheOldSideIsGone(t *testing.T) {
	t.Parallel()
	address, _ := versity(t)
	l := newLand(t)
	l.add("sto_a", address, allYes)
	l.bucket(t, "files", "sto_a")
	in := l.gate.Inside()
	u, err := in.Upload(t.Context(), "files", "big", objects.Object{})
	must(t, err)
	p, err := in.PutPart(t.Context(), u, 1, strings.NewReader("part"), 4)
	must(t, err)
	if w, n := l.gate.Busy("files"); w != 0 || n != 1 {
		t.Fatal(w, n)
	}
	h, err := l.gate.Hold(t.Context(), "files", time.Second)
	must(t, err)
	must(t, l.switchTo(t.Context(), "files", "sto_a", h))
	_, err = in.Complete(t.Context(), u, []objects.Part{p}, objects.Condition{})
	want(t, err, objects.ErrNotFound)
	if _, n := l.gate.Busy("files"); n != 0 {
		t.Fatal(n, "uploads still count")
	}
	k := l.key(t, "PCa", "a", all("files")...)
	at := l.serve(t, objects.From{App: "a"})
	if got := send(t, at, k, call{method: "PUT", path: "/files/big", query: "partNumber=2&uploadId=" + u.ID, body: []byte("x")}); got.code() != "NoSuchUpload" {
		t.Fatal(got)
	}
}

func TestWrongKeysFromOneAddress(t *testing.T) {
	t.Parallel()
	l, _ := imagined(t)
	k, err := l.Give(context.Background(), objects.Key{ID: "PCp", Secret: objects.NewSecret("s"), Kind: objects.KeyProgram, Rights: all("files")})
	must(t, err)
	at := l.serve(t, objects.From{Outside: true})
	for range 20 {
		if got := send(t, at, k, call{method: "GET", path: "/files/x", secret: "wrong"}); got.code() != "SignatureDoesNotMatch" {
			t.Fatal(got)
		}
	}
	if got := send(t, at, k, call{method: "GET", path: "/files/x"}); got.code() != "SlowDown" {
		t.Fatal(got)
	}
	if got := send(t, l.serve(t, objects.From{App: "a"}), k, call{method: "GET", path: "/files/x"}); got.code() != "InvalidAccessKeyId" {
		t.Fatal("a key of a program works inside:", got)
	}
}

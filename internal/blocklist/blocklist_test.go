package blocklist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseFormats(t *testing.T) {
	in := strings.Join([]string{
		"# hosts file",
		"127.0.0.1 localhost",
		"::1 ip6-localhost",
		"0.0.0.0 0.0.0.0",
		"0.0.0.0 Ads.Example.com tracker.example.com # trailing",
		"0.0.0.0 ads.example.com",
		"   ",
		"! adblock comment",
		"[Adblock Plus 2.0]",
		"||adblock.example.net^",
		"||path.example.net/x^",
		"||opt.example.net^$third-party",
		"plain.example.org.",
		"two words.example.org",
		"bad_-label-.example.org",
		"-bad.example.org",
		"single",
		"192.0.2.1",
		"0.0.0.0 192.0.2.5",
		"under_score.example.org",
		"0.0.0.0\tTAB.EXAMPLE.ORG",
		"ünicode.example.org",
		"",
	}, "\n")
	l, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"adblock.example.net", "ads.example.com", "plain.example.org", "tab.example.org", "tracker.example.com", "under_score.example.org"}
	if !slices.Equal(l.Domains, want) {
		t.Fatalf("got %q", l.Domains)
	}
	if len(l.SHA256) != 64 {
		t.Fatal(l.SHA256)
	}
	again, _ := Parse(strings.NewReader("0.0.0.0 tracker.example.com\n" + in))
	if again.SHA256 != l.SHA256 {
		t.Fatal("equal sets must hash equal")
	}
}

func TestDecodeRoundTrip(t *testing.T) {
	l, _ := Parse(strings.NewReader("a.example.com\nb.example.com\n"))
	got, err := Decode(bytes.NewReader(l.Encode()))
	if err != nil || got.SHA256 != l.SHA256 || !slices.Equal(got.Domains, l.Domains) {
		t.Fatal(err, got)
	}
	empty, err := Decode(strings.NewReader(""))
	if err != nil || len(empty.Domains) != 0 {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"unsorted":   "b.example.com\na.example.com\n",
		"duplicate":  "a.example.com\na.example.com\n",
		"no newline": "a.example.com",
		"upper":      "A.example.com\n",
		"comment":    "# x\n",
		"ip":         "192.0.2.1\n",
		"blank":      "\n",
	} {
		if _, err := Decode(strings.NewReader(bad)); !errors.Is(err, ErrList) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type endless struct{ line []byte }

func (e endless) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		n += copy(p[n:], e.line)
	}
	return n, nil
}

func TestCaps(t *testing.T) {
	if _, err := Parse(io.LimitReader(endless{[]byte("0.0.0.0 same.example.com\n")}, MaxBytes+100)); !errors.Is(err, ErrTooLarge) {
		t.Fatal("byte cap", err)
	}
	var b bytes.Buffer
	for i := range MaxDomains + 1 {
		fmt.Fprintf(&b, "d%d.example.com\n", i)
	}
	if _, err := Parse(&b); !errors.Is(err, ErrTooLarge) {
		t.Fatal("domain cap", err)
	}
	long := strings.Repeat("x", 100000) + "\nok.example.com\n"
	l, err := Parse(strings.NewReader(long))
	if err != nil || !slices.Equal(l.Domains, []string{"ok.example.com"}) {
		t.Fatal("a long line is skipped, the rest kept", err, l.Domains)
	}
	if _, err := Decode(io.LimitReader(endless{[]byte("a.example.com\n")}, MaxBytes+100)); !errors.Is(err, ErrTooLarge) && !errors.Is(err, ErrList) {
		t.Fatal(err)
	}
}

func TestFetcher(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch r.URL.Path {
		case "/ads":
			_, _ = io.WriteString(w, "0.0.0.0 ads.example.com\n")
		case "/huge":
			_, _ = io.Copy(w, io.LimitReader(endless{[]byte("0.0.0.0 x.example.com\n")}, MaxBytes+10))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := &Fetcher{Client: srv.Client(), Sources: []Source{{"ads", srv.URL + "/ads"}, {"malware", srv.URL + "/missing"}, {"adult", srv.URL + "/huge"}, {"Bad", srv.URL}}}
	got := map[string]error{}
	var ads List
	f.FetchAll(t.Context(), func(id string, l List, err error) {
		got[id] = err
		if id == "ads" {
			ads = l
		}
	})
	if got["ads"] != nil || !slices.Equal(ads.Domains, []string{"ads.example.com"}) {
		t.Fatal(got, ads)
	}
	if !errors.Is(got["malware"], ErrFetch) || !errors.Is(got["adult"], ErrTooLarge) || !errors.Is(got["Bad"], ErrSource) {
		t.Fatal(got)
	}
	for _, u := range []string{"file:///etc/hosts", "https://user:pw@example.com/x", "ftp://example.com/x", "https:///x"} {
		if _, err := f.Fetch(t.Context(), Source{"ads", u}); !errors.Is(err, ErrSource) {
			t.Fatal(u, err)
		}
	}
}

func TestFetchRefusesEmptyOrShrunk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			_, _ = io.WriteString(w, "<html><body>Too many requests</body></html>\n")
		case "/empty":
		default:
			_, _ = io.WriteString(w, "a.example.com\nb.example.com\n")
		}
	}))
	defer srv.Close()
	prev := 0
	f := &Fetcher{Client: srv.Client(), Previous: func(string) int { return prev }}
	for _, p := range []string{"/html", "/empty"} {
		if _, err := f.Fetch(t.Context(), Source{"ads", srv.URL + p}); !errors.Is(err, ErrShrunk) || !errors.Is(err, ErrFetch) {
			t.Fatal(p, err)
		}
	}
	prev = 21
	if _, err := f.Fetch(t.Context(), Source{"ads", srv.URL + "/two"}); !errors.Is(err, ErrShrunk) {
		t.Fatal(err)
	}
	prev = 20
	if l, err := f.Fetch(t.Context(), Source{"ads", srv.URL + "/two"}); err != nil || len(l.Domains) != 2 {
		t.Fatal(l, err)
	}
}

func TestSchedule(t *testing.T) {
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		if r.URL.Path == "/malware" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, "a.example.com\n")
	}))
	defer srv.Close()
	now := time.Unix(1_800_000_000, 0)
	var on []string
	seeded := now.Add(-time.Hour)
	f := &Fetcher{Client: srv.Client(), Sources: []Source{{"ads", srv.URL + "/ads"}, {"malware", srv.URL + "/malware"}, {"adult", srv.URL + "/adult"}}}
	sc := f.schedule(Schedule{
		Every:   24 * time.Hour,
		Retry:   time.Hour,
		Enabled: func(context.Context) []string { return on },
		Fetched: func(id string) time.Time {
			if id == "adult" {
				return seeded
			}
			return time.Time{}
		},
		Now: func() time.Time { return now },
	})
	sunk := map[string]error{}
	poll := func(d time.Duration, enabled ...string) {
		now, on = now.Add(d), enabled
		clear(sunk)
		sc.poll(t.Context(), func(id string, _ List, err error) { sunk[id] = err })
	}
	poll(0)
	if len(hits) != 0 {
		t.Fatal("fetched with nothing enabled", hits)
	}
	poll(0, "ads", "malware", "adult")
	if hits["/ads"] != 1 || hits["/malware"] != 1 || hits["/adult"] != 0 || sunk["ads"] != nil || !errors.Is(sunk["malware"], ErrFetch) {
		t.Fatal(hits, sunk)
	}
	poll(59*time.Minute, "ads", "malware", "adult")
	if len(sunk) != 0 {
		t.Fatal(sunk)
	}
	poll(time.Minute, "ads", "malware", "adult")
	if hits["/malware"] != 2 || hits["/ads"] != 1 {
		t.Fatal(hits)
	}
	poll(22*time.Hour, "ads", "adult")
	if hits["/adult"] != 1 || hits["/ads"] != 1 || hits["/malware"] != 2 {
		t.Fatal(hits)
	}
	poll(time.Hour, "ads")
	if hits["/ads"] != 2 {
		t.Fatal(hits)
	}
	fresh := now.Add(time.Minute)
	sc.s.Fetched = func(id string) time.Time {
		if id == "ads" {
			return fresh
		}
		return time.Time{}
	}
	poll(24*time.Hour, "ads")
	if hits["/ads"] != 2 {
		t.Fatal("a list another fetch saved was fetched again", hits)
	}
	poll(2*time.Minute, "ads")
	if hits["/ads"] != 3 {
		t.Fatal(hits)
	}

	clear(sunk)
	f.Refresh(t.Context(), []string{"adult", "nosuch"}, func(id string, _ List, err error) { sunk[id] = err })
	if hits["/adult"] != 2 || hits["/ads"] != 3 || len(sunk) != 1 || sunk["adult"] != nil {
		t.Fatal(hits, sunk)
	}

	ctx, cancel := context.WithCancel(t.Context())
	runs := 0
	f.Run(ctx, Schedule{Enabled: func(context.Context) []string { return []string{"ads"} }}, func(string, List, error) {
		runs++
		cancel()
	})
	if runs != 1 {
		t.Fatal(runs)
	}
}

func TestAFailedRefreshIsRetriedHourly(t *testing.T) {
	down := true
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if down {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, "a.example.com\n")
	}))
	defer srv.Close()
	now := time.Unix(1_800_000_000, 0)
	saved := now.Add(-24 * time.Hour)
	f := &Fetcher{Client: srv.Client(), Sources: []Source{{"ads", srv.URL + "/ads"}}}
	sc := f.schedule(Schedule{
		Every:   7 * 24 * time.Hour,
		Retry:   time.Hour,
		Enabled: func(context.Context) []string { return []string{"ads"} },
		Fetched: func(string) time.Time { return saved },
		Now:     func() time.Time { return now },
	})
	poll := func(d time.Duration) {
		now = now.Add(d)
		sc.poll(t.Context(), func(string, List, error) {})
	}
	poll(0)
	f.Refresh(t.Context(), []string{"ads"}, func(string, List, error) {})
	if hits != 1 {
		t.Fatal(hits)
	}
	poll(0)
	poll(59 * time.Minute)
	if hits != 1 {
		t.Fatal("retried at once", hits)
	}
	down = false
	poll(time.Minute)
	if hits != 2 {
		t.Fatal("a failed refresh waited for the weekly fetch", hits)
	}
}

func TestDir(t *testing.T) {
	d := Dir{Path: t.TempDir() + "/lists"}
	l, _ := Parse(strings.NewReader("a.example.com\nb.example.com\n"))
	if err := d.Save("ads", l); err != nil {
		t.Fatal(err)
	}
	got, err := d.Load("ads")
	if err != nil || got.SHA256 != l.SHA256 {
		t.Fatal(err)
	}
	if err := d.Save("../x", l); !errors.Is(err, ErrSource) {
		t.Fatal(err)
	}
	if _, err := d.Load("../x"); !errors.Is(err, ErrSource) {
		t.Fatal(err)
	}
	if _, err := d.Load("malware"); err == nil {
		t.Fatal("missing list loaded")
	}
	if d.Count("ads") != 2 || d.Count("malware") != 0 || d.Fetched("ads").IsZero() || !d.Fetched("malware").IsZero() || !d.Fetched("../x").IsZero() {
		t.Fatal("count or fetched time")
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"0.0.0.0 a.example.com b.example.com\n", "||x.example.net^\n", "# c\nplain.example.org", "\xff\x00\n", strings.Repeat("a", 5000) + "\nb.example.com"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		l, err := Parse(bytes.NewReader(b))
		if err != nil {
			return
		}
		if !slices.IsSorted(l.Domains) || len(l.Domains) > MaxDomains {
			t.Fatal("unsorted or over cap")
		}
		back, err := Decode(bytes.NewReader(l.Encode()))
		if err != nil || back.SHA256 != l.SHA256 {
			t.Fatal("normalized form must decode", err)
		}
	})
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte("a.example.com\nb.example.com\n"))
	f.Add([]byte("b\na\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		l, err := Decode(bytes.NewReader(b))
		if err == nil && !bytes.Equal(l.Encode(), b) {
			t.Fatal("decode must accept only the normalized form")
		}
	})
}

func TestAnOlderFailureNeverLandsOnANewerList(t *testing.T) {
	var calls atomic.Int32
	asked, answer := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			close(asked)
			<-answer
			w.WriteHeader(http.StatusGone)
			return
		}
		_, _ = io.WriteString(w, "0.0.0.0 bad.example.com\n")
	}))
	defer srv.Close()
	f := &Fetcher{Client: srv.Client(), Sources: []Source{{ID: "malware", URL: srv.URL}}}
	enabled := []string{"malware"}
	var mu sync.Mutex
	var got []bool
	sink := func(_ string, _ List, err error) { mu.Lock(); got = append(got, err == nil); mu.Unlock() }
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() {
		f.Run(ctx, Schedule{Poll: time.Hour, Enabled: func(context.Context) []string { return enabled }}, sink)
	})
	<-asked
	time.AfterFunc(100*time.Millisecond, func() { close(answer) })
	f.Refresh(ctx, enabled, sink)
	cancel()
	wg.Wait()
	if !slices.Equal(got, []bool{false, true}) {
		t.Fatal("the last thing recorded is not the last thing fetched", got)
	}
}

func TestRunAndRefreshTakeTurns(t *testing.T) {
	for name, status := range map[string]int{"a list that was fetched meanwhile": http.StatusOK, "a failure meanwhile": http.StatusGone} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			asked, answer := make(chan struct{}), make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if calls.Add(1) == 1 {
					close(asked)
					<-answer
				}
				w.WriteHeader(status)
				_, _ = io.WriteString(w, "0.0.0.0 bad.example.com\n")
			}))
			defer srv.Close()
			f := &Fetcher{Client: srv.Client(), Sources: []Source{{ID: "malware", URL: srv.URL}}}
			var fetched atomic.Int64
			sink := func(_ string, _ List, err error) {
				if err == nil {
					fetched.Store(time.Now().UnixNano())
				}
			}
			sc := f.schedule(Schedule{Enabled: func(context.Context) []string { return []string{"malware"} }, Fetched: func(string) time.Time {
				if n := fetched.Load(); n > 0 {
					return time.Unix(0, n)
				}
				return time.Time{}
			}})
			var wg sync.WaitGroup
			wg.Go(func() { f.Refresh(t.Context(), []string{"malware"}, sink) })
			<-asked

			late, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			gaveUp := make(chan struct{})
			go func() { f.Refresh(late, []string{"malware"}, sink); close(gaveUp) }()
			select {
			case <-gaveUp:
			case <-time.After(5 * time.Second):
				t.Error("a cancelled refresh waits for the fetch of another")
			}

			time.AfterFunc(100*time.Millisecond, func() { close(answer) })
			sc.poll(t.Context(), sink)
			wg.Wait()
			if n := calls.Load(); n != 1 {
				t.Fatalf("%d fetches of one list", n)
			}
		})
	}
}

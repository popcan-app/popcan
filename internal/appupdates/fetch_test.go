package appupdates

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIndexAndFetch(t *testing.T) {
	r := &repo{index: indexDoc(), apk: apk, entryOK: true}
	srv := httptest.NewTLSServer(http.HandlerFunc(r.handler))
	defer srv.Close()
	s := newService(t, srv)
	ctx := t.Context()
	idx, err := s.Index(ctx, srv.URL+"/repo/", map[string]bool{"com.example.notes": true})
	if err != nil || len(idx) != 1 || len(idx["com.example.notes"]) != 2 {
		t.Fatal(idx, err)
	}
	v := idx["com.example.notes"][1]
	body, err := s.Fetch(ctx, srv.URL+"/repo", v)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	_ = body.Close()
	if string(got) != string(apk) {
		t.Fatal("body")
	}
	cases := []struct {
		name string
		base string
		v    Version
		want error
	}{
		{"http", "http://example.com/repo", v, ErrInvalid},
		{"bad file", srv.URL + "/repo", Version{File: "/../x.apk", Size: 3}, ErrInvalid},
		{"no size", srv.URL + "/repo", Version{File: "/x.apk"}, ErrInvalid},
		{"missing", srv.URL + "/repo", Version{File: "/missing.apk", Size: 3}, ErrFetch},
		{"size mismatch", srv.URL + "/repo", Version{File: v.File, Size: v.Size + 1}, ErrFetch},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if b, err := s.Fetch(ctx, c.base, c.v); !errors.Is(err, c.want) {
				if b != nil {
					_ = b.Close()
				}
				t.Fatal(err)
			}
		})
	}
	if _, err := s.Index(ctx, "ftp://example.com", nil); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	r.entryOK = false
	if _, err := s.Index(ctx, srv.URL+"/repo", map[string]bool{"com.example.notes": true}); !errors.Is(err, ErrIndex) {
		t.Fatal(err)
	}
}

package filesapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func (e *env) save(path, was, text string) int {
	e.T.Helper()
	req, _ := http.NewRequestWithContext(e.T.Context(), http.MethodPut, e.Server.URL+"/api/v1/files/content?path="+q(path), strings.NewReader(text))
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.Header.Set("If-Match", was)
	res, err := e.Server.Client().Do(req)
	if err != nil {
		e.T.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}

func TestASaveReplacesOnlyTheVersionThatWasRead(t *testing.T) {
	e := newEnv(t, Options{})
	_, dev := e.device()
	const p = "/Download/notes.txt"
	read := func() string {
		t.Helper()
		code, hdr, _ := e.raw(http.MethodGet, "/api/v1/files/content?path="+q(p), nil, 0)
		if code != http.StatusOK || hdr.Get("ETag") == "" {
			t.Fatalf("%d %v", code, hdr)
		}
		return hdr.Get("ETag")
	}
	kept := func(want string) {
		t.Helper()
		if d, _ := dev.FileData(p); string(d) != want {
			t.Fatalf("the phone has %q, want %q", d, want)
		}
	}

	was := read()
	if code := e.save(p, was, "mine"); code != http.StatusOK {
		t.Fatalf("save of an unchanged file: %d", code)
	}
	kept("mine")
	if code := e.save(p, "W/"+read(), "mine"); code != http.StatusOK {
		t.Fatalf("save behind a proxy that made the version weak: %d", code)
	}
	if code := e.save(p, was, "again"); code != http.StatusPreconditionFailed {
		t.Fatalf("save over a newer size: %d", code)
	}
	kept("mine")

	was = read()
	dev.PutFile(p, []byte("your"))
	dev.TouchFile(p, 1765263600001)
	if code := e.save(p, was, "mine"); code != http.StatusPreconditionFailed {
		t.Fatalf("save over a change of the same size: %d", code)
	}
	kept("your")

	was = read()
	e.json(http.MethodDelete, "/api/v1/files?path="+q(p), "", http.StatusOK, nil)
	if code := e.save(p, was, "mine"); code != http.StatusPreconditionFailed {
		t.Fatalf("save of a deleted file: %d", code)
	}
	if _, ok := dev.FileData(p); ok {
		t.Fatal("a refused save made the file again")
	}
}

func TestASaveOfAVersionIsBounded(t *testing.T) {
	e := newEnv(t, Options{})
	e.device()
	if code := e.save("/Download/notes.txt", `"x"`, strings.Repeat("a", maxEdited+1)); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("%d", code)
	}
	if code := e.save("/Download", `"x"`, "a"); code != http.StatusPreconditionFailed {
		t.Fatalf("over a folder: %d", code)
	}
}

func TestASaveIsRefusedByThePhoneWhenAnAppWasFaster(t *testing.T) {
	e := newEnv(t, Options{})
	_, dev := e.device()
	const p = "/Download/notes.txt"
	_, hdr, _ := e.raw(http.MethodGet, "/api/v1/files/content?path="+q(p), nil, 0)
	stat := dev.Handler("files.stat")
	dev.Handle("files.stat", func(c *deviceapitest.Call) (any, error) {
		fi, err := stat(c)
		dev.PutFile(p, []byte("written by an app"))
		return fi, err
	})
	if code := e.save(p, hdr.Get("ETag"), "mine"); code != http.StatusPreconditionFailed {
		t.Fatalf("save over what an app wrote after the check: %d", code)
	}
	if d, _ := dev.FileData(p); string(d) != "written by an app" {
		t.Fatalf("the phone has %q", d)
	}
}

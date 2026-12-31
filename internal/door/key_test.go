package door_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/devicekeys"
	"github.com/popcan-app/popcan/internal/door"
)

type anyApp struct{}

func (anyApp) ForKeys(context.Context, string) (devicekeys.AppFacts, error) {
	return devicekeys.AppFacts{}, nil
}

const keyHead = devicekeys.Header + ": "

// key is the head of a device of the owner, or of anna.
func (h *house) key(person, app string) (head, id string) {
	h.t.Helper()
	session := ""
	if person != "" {
		session = "session of " + person
		now := time.Now().Unix()
		_, err := h.store.DB.ExecContext(h.t.Context(), "INSERT OR IGNORE INTO people_sessions (token_hash, person, created_at, expires_at, used_at) VALUES (?, ?, ?, ?, ?)", auth.HashToken(session), person, now, now+1e6, now)
		h.must(err)
	}
	k, err := h.keys.Create(h.t.Context(), person, session, app, "Phone")
	h.must(err)
	return keyHead + k.Value, k.Key.ID
}

func TestAKeyOpensItsAppAndNothingElse(t *testing.T) {
	t.Parallel()
	h := build(t)
	key, id := h.key("", "notes")
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "immich_access_token", Value: "t", Path: "/"})
		_, _ = io.WriteString(w, "the app")
	}
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		a := h.ask(method, notes, "/x", key, "X_Popcan_Key: y", "Cookie: immich_access_token=t; popcan_door=x", "Authorization: Bearer t")
		if a.StatusCode != http.StatusOK || a.body != "the app" || a.cookie("immich_access_token").Value != "t" || len(a.Cookies()) != 1 {
			t.Fatal(method, a.StatusCode, a.body, a.Header)
		}
		got := h.last().Header
		for name, values := range got {
			if strings.Contains(strings.ToLower(name), "popcan") || strings.Contains(strings.Join(values, ""), "pcd_") {
				t.Error("the app hears of the key", name)
			}
		}
		if got.Get("Cookie") != "immich_access_token=t" || got.Get("Authorization") != "Bearer t" {
			t.Error(got)
		}
	}

	before := h.reached()
	value := strings.TrimPrefix(key, keyHead)
	for what, a := range map[string]answer{
		"another app":                h.ask(http.MethodGet, photos, "/", key),
		"another app as a page":      h.ask(http.MethodGet, photos, "/", key, page),
		"another app, a folder up":   h.ask(http.MethodGet, photos, "/..;/x", key),
		"another app, a slash in it": h.ask(http.MethodGet, photos, "/%2F..//api%2fx", key),
		"twice":                      h.ask(http.MethodGet, notes, "/", key, key),
		"cut":                        h.ask(http.MethodGet, notes, "/", key[:len(key)-1]),
		"empty":                      h.ask(http.MethodGet, notes, "/", keyHead),
		"long":                       h.ask(http.MethodGet, notes, "/", key+strings.Repeat("a", 5000)),
		"without the head":           h.ask(http.MethodGet, notes, "/", "Authorization: Bearer "+value),
		"in a cookie":                h.ask(http.MethodGet, notes, "/", "Cookie: "+theDoor+"="+value),
		"in the address":             h.ask(http.MethodGet, notes, "/?"+devicekeys.Header+"="+value),
	} {
		if a.StatusCode != http.StatusUnauthorized || a.Header.Get("Location") != "" {
			t.Errorf("%s: %d", what, a.StatusCode)
		}
	}
	if a := h.ask(http.MethodGet, notes, "/.popcan/enter", key); a.StatusCode == http.StatusOK || len(a.Cookies()) != 0 {
		t.Error("a key opens a page of the door", a.StatusCode)
	}
	if a := h.ask(http.MethodGet, notes, "/", "X_Popcan_Key: "+value); a.StatusCode != http.StatusUnauthorized {
		t.Error("another spelling", a.StatusCode)
	}
	if h.reached() != before {
		t.Error("something reached an app")
	}

	rows, err := h.store.Q.DeviceKeysOfApp(t.Context(), nullText("notes"))
	if h.must(err); len(rows) != 1 || rows[0].UsedAt == 0 {
		t.Errorf("%+v", rows)
	}
	h.must(h.keys.End(t.Context(), "", "notes", id))
	if a := h.ask(http.MethodGet, notes, "/", key, "Cookie: immich_access_token=t"); a.StatusCode != http.StatusUnauthorized {
		t.Error("an ended key opens", a.StatusCode)
	}
}

func TestAKeyOfAMemberFollowsTheirRight(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.anna()
	key, _ := h.key("anna", "notes")
	if a := h.ask(http.MethodGet, notes, "/", key); a.StatusCode != http.StatusOK {
		t.Fatal(a.StatusCode)
	}
	h.must(h.store.Q.PersonAppsClear(t.Context(), "anna"))
	if a := h.ask(http.MethodGet, notes, "/", key); a.StatusCode != http.StatusUnauthorized {
		t.Error(a.StatusCode)
	}
}

func TestEndingAKeyEndsItsOpenConnections(t *testing.T) {
	t.Parallel()
	h := build(t)
	h.app = echo
	key, id := h.key("", "notes")
	c, _, err := websocket.Dial(t.Context(), "ws://"+h.at+"/live", &websocket.DialOptions{Host: notes, HTTPHeader: http.Header{devicekeys.Header: {strings.TrimPrefix(key, keyHead)}}})
	h.must(err)
	defer c.CloseNow() //nolint:errcheck // the test is over
	h.must(c.Write(t.Context(), websocket.MessageText, []byte("hello")))
	if _, b, err := c.Read(t.Context()); err != nil || string(b) != "hello" {
		t.Fatal(string(b), err)
	}
	h.must(h.keys.End(t.Context(), "", "notes", id))
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	if _, _, err := c.Read(ctx); err == nil || ctx.Err() != nil {
		t.Error("the socket stayed open", err)
	}
}

func TestAKeyCarriesLongBodiesAndParts(t *testing.T) {
	t.Parallel()
	h := build(t)
	key, _ := h.key("", "photos")
	h.app = func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.ServeContent(w, r, "film", time.Time{}, strings.NewReader("0123456789"))
			return
		}
		n, _ := io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprint(w, n)
	}
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+h.at+"/api/assets", io.LimitReader(zeros{}, 40<<20))
	r.Host = photos
	r.Header.Set(devicekeys.Header, strings.TrimPrefix(key, keyHead))
	res, err := plain.Do(r)
	h.must(err)
	defer res.Body.Close()
	if b, _ := io.ReadAll(res.Body); string(b) != "41943040" {
		t.Error(res.StatusCode, string(b))
	}
	if a := h.ask(http.MethodGet, photos, "/film", key, "Range: bytes=2-4"); a.StatusCode != http.StatusPartialContent || a.body != "234" {
		t.Error(a.StatusCode, a.body)
	}
}

func TestWrongKeysAreCounted(t *testing.T) {
	t.Parallel()
	h := build(t)
	key, id := h.key("", "notes")
	other, _ := h.key("", "notes")
	h.must(h.keys.End(t.Context(), "", "notes", id))
	for range 3 * door.MaxWrong {
		if a := h.ask(http.MethodGet, notes, "/", key); a.StatusCode != http.StatusUnauthorized {
			t.Fatal("a phone with an ended key counts more than once", a.StatusCode)
		}
	}
	for i := range door.MaxWrong - 1 {
		if a := h.ask(http.MethodGet, notes, "/", keyHead+"pcd_"+strconv.Itoa(i)); a.StatusCode != http.StatusUnauthorized {
			t.Fatal(i, a.StatusCode)
		}
	}
	if a := h.ask(http.MethodGet, notes, "/", keyHead+"pcd_x"); a.StatusCode != http.StatusTooManyRequests || a.Header.Get("Retry-After") == "" {
		t.Error(a.StatusCode, a.Header)
	}
	if a := h.ask(http.MethodGet, notes, "/", keyHead+"pcd_x", "X-Forwarded-For: 198.51.100.9"); a.StatusCode != http.StatusUnauthorized {
		t.Error("another visitor is stopped", a.StatusCode)
	}
	if a := h.ask(http.MethodGet, notes, "/", other); a.StatusCode != http.StatusOK {
		t.Error("a good key at the same address is stopped", a.StatusCode)
	}
	if a := h.ask(http.MethodGet, notes, "/", h.in(door.Visitor{Session: h.owner}, "notes")); a.StatusCode != http.StatusOK {
		t.Error("the owner is stopped", a.StatusCode)
	}
}

func TestAKeyAtAPortKeepsTheNamesOfCookies(t *testing.T) {
	t.Parallel()
	h := atHome(t)
	h.app = signsIn
	key, _ := h.key("", "notes")
	b := h.browser()
	if a := b.ask(http.MethodPost, notesAt+"/api/assets", key, "Cookie: immich_access_token=t"); a.StatusCode != http.StatusOK {
		t.Fatal(a.StatusCode, a.body)
	}
	if got := h.heard(); got != "immich_access_token=t" {
		t.Error(got)
	}
	if a := b.ask(http.MethodGet, photosAt+"/", key); a.StatusCode != http.StatusUnauthorized {
		t.Error("another port", a.StatusCode)
	}
	if a := b.ask(http.MethodGet, notesAt+"/", key, "X-Forwarded-For: 192.168.1.9"); a.StatusCode != http.StatusForbidden {
		t.Error("a key opens a port to a proxy", a.StatusCode)
	}
}

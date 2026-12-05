package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/store"
)

func TestMailImagesRefusePrivateAndOddURLs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
		}
	}))
	defer srv.Close()
	m := newMailImages()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, u := range []string{
		srv.URL + "/a.png",
		srv.URL + "/redirect",
		"http://127.0.0.1/a.png",
		"http://localhost/a.png",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]/a.png",
		"http://[::ffff:127.0.0.1]/a.png",
		"http://10.0.0.1/a.png",
		"http://192.168.1.1/a.png",
		"http://100.64.0.1/a.png",
		"http://0.0.0.0/a.png",
		"file:///etc/passwd",
		"ftp://img.example.com/a.png",
		"data:image/png;base64,AAAA",
		"http://user:pw@img.example.com/a.png",
	} {
		if b, err := m.Image(ctx, u); err == nil {
			t.Errorf("%s fetched %d bytes", u, len(b))
		}
	}
}

func TestBridgeCollectsCodes(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b := &bridge{a: a, watched: map[string]bool{}, seen: map[string][32]byte{}}
	b.post(ctx, fleet.Device{ID: "d1", Name: "Phone"}, deviceapi.Notification{Key: "k1", Package: "com.example.bank", AppLabel: "Bank", Title: "Bank", Text: "Your sign-in code is 381 204"})
	b.post(ctx, fleet.Device{ID: "d1", Name: "Phone"}, deviceapi.Notification{Key: "k2", Package: "com.example.chat", AppLabel: "Chat", Title: "Ann", Text: "Lunch at 12?"})
	l, err := a.Surfaces.Codes.List(ctx, codes.Access{Allowed: true})
	if err != nil || len(l.Items) != 1 || l.Items[0].Code != "381 204" || l.Items[0].App != "com.example.bank" || l.Items[0].Device != "Phone" {
		t.Fatalf("codes %+v %v", l, err)
	}
}

func TestMailApprovalsReachInbox(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	id, err := a.approveMail(ctx, mail.Approval{Ref: "mo_1", Sender: "Claude", Title: "Send mail to a@example.com", Body: "b", Details: "d"})
	if err != nil || !strings.HasPrefix(id, "inb_") {
		t.Fatalf("approval %q %v", id, err)
	}
	items, _, _ := a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if len(items) != 1 || items[0].Status != inbox.StatusPending || items[0].Sender != "Claude" {
		t.Fatalf("inbox %+v", items)
	}
}

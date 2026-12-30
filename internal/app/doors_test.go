package app

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/rest"
	"github.com/popcan-app/popcan/internal/tunnel/fence"
)

func TestTheRunsOfBackupsReachTheDoorAndNotThisServer(t *testing.T) {
	t.Parallel()
	door := rest.New(time.Now)
	defer door.Close()
	dial := backupsWay(door)
	c, err := dial(t.Context(), net.JoinHostPort(rest.Host, "8000"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("GET /unknown/config HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 64)
	if n, _ := c.Read(b); !strings.HasPrefix(string(b[:n]), "HTTP/1.1 40") {
		t.Errorf("a run nobody opened: %q", b[:n])
	}
	_ = c.Close()
	here := httptest.NewServer(http.NotFoundHandler())
	defer here.Close()
	for _, at := range []string{here.Listener.Addr().String(), "169.254.169.254:80"} {
		if _, err := dial(t.Context(), at); !errors.Is(err, fence.ErrRefused) {
			t.Errorf("%s: %v", at, err)
		}
	}
}

func TestALostSignInSaysWhatToDo(t *testing.T) {
	t.Parallel()
	title, body := backupWords(backup.Notice{Place: "p", Name: "Drive", Why: backup.TroubleSignedOut})
	if title != "Sign in again for backups" || !strings.Contains(body, "in Drive") || !strings.Contains(body, "sign in again") {
		t.Errorf("%q %q", title, body)
	}
}

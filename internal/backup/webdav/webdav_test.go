package webdav_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/webdav"
	"github.com/popcan-app/popcan/internal/backup/webdav/webdavtest"
)

func server() webdav.Server {
	return webdav.Server{Address: webdavtest.Address, User: webdavtest.User, Password: engine.NewSecret(webdavtest.Password)}
}

func start(nextcloud bool, folder string) cloudtest.Start {
	return func(t *testing.T) (*cloudtest.World, func() clouds.Drive) {
		w := webdavtest.New(t, nextcloud)
		s := server()
		s.Folder = folder
		return w, func() clouds.Drive { return webdav.Open(s, w.Client()) }
	}
}

func TestFiles(t *testing.T) {
	t.Parallel()
	t.Run("plain", func(t *testing.T) { t.Parallel(); cloudtest.Files(t, start(false, "")) })
	t.Run("Nextcloud", func(t *testing.T) { t.Parallel(); cloudtest.Files(t, start(true, "Back ups/Phone")) })
}

func TestTheProgram(t *testing.T) {
	t.Parallel()
	cloudtest.Engine(t, "Backups/", start(true, "Backups"))
}

func TestWhoIsNotLetIn(t *testing.T) {
	t.Parallel()
	w := webdavtest.New(t, false)
	s := server()
	s.Password = engine.NewSecret("another")
	if _, err := webdav.Open(s, w.Client()).Knock(t.Context()); !errors.Is(err, webdav.ErrSignIn) {
		t.Fatal(err)
	}
}

func TestThePasswordGoesNowhereElse(t *testing.T) {
	t.Parallel()
	w := webdavtest.New(t, false)
	w.Fault(func(rw http.ResponseWriter, _ *http.Request) bool {
		rw.Header().Set("Location", "http://other.example/")
		rw.WriteHeader(http.StatusFound)
		return true
	})
	if _, err := webdav.Open(server(), w.Client()).Knock(t.Context()); !errors.Is(err, webdav.ErrProtocol) {
		t.Fatal(err)
	}
	if n := len(w.Asked()); n != 2 {
		t.Errorf("%d requests", n)
	}
}

func TestAnAnswerThatIsNoWebDAV(t *testing.T) {
	t.Parallel()
	w := webdavtest.New(t, false)
	for _, say := range []string{"", "<html>", `<!DOCTYPE x [<!ENTITY a "b">]><multistatus xmlns="DAV:"><response><href>&a;</href></response></multistatus>`, strings.Repeat("<a>", 100_000)} {
		w.Fault(func(rw http.ResponseWriter, _ *http.Request) bool {
			rw.WriteHeader(http.StatusMultiStatus)
			_, _ = rw.Write([]byte(say))
			return true
		})
		if _, err := webdav.Open(server(), w.Client()).Folders(t.Context(), ""); !errors.Is(err, webdav.ErrProtocol) {
			t.Errorf("%.20q: %v", say, err)
		}
	}
}

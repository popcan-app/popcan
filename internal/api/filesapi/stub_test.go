package filesapi

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

type stubFleet struct{ srv *deviceapitest.Server }

func (s stubFleet) Do(ctx context.Context, _ string, f func(*deviceapi.Client) error) error {
	c, err := deviceapi.New(ctx, s.srv.Pipe(), deviceapi.Options{})
	if err != nil {
		return err
	}
	defer c.Close()
	return f(c)
}

func (s stubFleet) Socket(context.Context, string, string) (net.Conn, error) {
	c, ok := s.srv.SidePipe("files")
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

func (stubFleet) Upload(context.Context, string, deviceapi.UploadHeader, io.Reader) (deviceapi.UploadResult, error) {
	return deviceapi.UploadResult{}, net.ErrClosed
}

func stubEnv(t *testing.T, st deviceapitest.State, o Options) (*env, *deviceapitest.Server, *Handler) {
	t.Helper()
	e := apitest.New(t)
	srv := deviceapitest.New(st)
	h := Register(e.API, stubFleet{srv}, o)
	e.Start()
	e.Owner()
	return &env{Env: e}, srv, h
}

func TestDeviceWithoutFilesFeature(t *testing.T) {
	st := deviceapitest.Default()
	st.Features = slices.DeleteFunc(st.Features, func(f string) bool { return f == "files" })
	e, _, _ := stubEnv(t, st, Options{})
	e.json(http.MethodGet, "/api/v1/devices/ab/files", "", http.StatusNotImplemented, nil)
}

func TestBusyAndDeviceRefusals(t *testing.T) {
	e, srv, h := stubEnv(t, deviceapitest.Default(), Options{MaxTransfers: 1})
	if !h.acquire() {
		t.Fatal("slot")
	}
	if code, _, _ := e.raw(http.MethodGet, "/api/v1/devices/ab/files/content?path=%2FDownload%2Fnotes.txt", nil, 0); code != http.StatusServiceUnavailable {
		t.Fatalf("busy download: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, "/api/v1/devices/ab/files/content?path=%2Fa", strings.NewReader("x"), 1); code != http.StatusServiceUnavailable {
		t.Fatalf("busy upload: %d", code)
	}
	h.release()
	refuse := func(code string) {
		srv.HandleSocket("files", func(c net.Conn) {
			_, _ = bufio.NewReader(c).ReadString('\n')
			_, _ = c.Write([]byte(`{"ok":false,"error":{"code":"` + code + `","message":"x"}}` + "\n"))
		})
	}
	refuse("storage")
	if code, _, _ := e.raw(http.MethodPut, "/api/v1/devices/ab/files/content?path=%2Fa", strings.NewReader("x"), 1); code != http.StatusInsufficientStorage {
		t.Fatalf("full storage: %d", code)
	}
	refuse("rejected")
	if code, _, _ := e.raw(http.MethodGet, "/api/v1/devices/ab/files/content?path=%2Fa", nil, 0); code != http.StatusForbidden {
		t.Fatalf("rejected: %d", code)
	}
	if len(h.slots) != 0 {
		t.Fatal("slot leaked")
	}
}

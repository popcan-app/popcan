package deviceapi_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

var allParts = []string{deviceapi.AppPartData, deviceapi.AppPartUserDE, deviceapi.AppPartKeystore}

func TestAnAppsDataLeavesThePhoneAndComesBack(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	const pkg = "com.example.notes"
	srv.Update(func(s *deviceapitest.State) {
		s.Packages = append(s.Packages, deviceapi.Package{Package: pkg, VersionCode: 1})
	})
	srv.PutAppData(pkg, "data/files/a", []byte("one"))
	srv.PutAppData(pkg, "user_de/b", []byte("two"))
	srv.PutAppData(pkg, "keystore/keys.json", []byte("{}"))
	before := srv.AppFiles(pkg)
	dial := func() net.Conn {
		t.Helper()
		c, ok := srv.SidePipe("appdata")
		if !ok {
			t.Fatal("no appdata socket")
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	var kept bytes.Buffer
	if err := deviceapi.ExportApp(t.Context(), dial(), pkg, allParts, &kept); err != nil {
		t.Fatal(err)
	}
	size := int64(kept.Len())
	srv.PutAppData(pkg, "data/files/new", []byte("x"))
	srv.PutAppData(pkg, "keystore/keys.json", []byte("new"))
	if err := deviceapi.ImportApp(t.Context(), dial(), pkg, allParts[:2], size, bytes.NewReader(kept.Bytes())); err == nil {
		t.Error("an archive with a part nobody named was taken")
	}
	srv.CutAppImports(1)
	if err := deviceapi.ImportApp(t.Context(), dial(), pkg, allParts, size, bytes.NewReader(kept.Bytes())); !errors.Is(err, deviceapi.ErrClosed) {
		t.Errorf("a cut import: %v", err)
	}
	broken := errors.New("disk")
	if err := deviceapi.ImportApp(t.Context(), dial(), pkg, allParts, size, io.MultiReader(bytes.NewReader(kept.Bytes()[:100]), failing{broken})); !errors.Is(err, broken) {
		t.Errorf("a file that cannot be read: %v", err)
	}
	if err := deviceapi.ImportApp(t.Context(), dial(), pkg, allParts, size, bytes.NewReader(kept.Bytes()[:512])); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a short file: %v", err)
	}
	if err := deviceapi.ImportApp(t.Context(), dial(), pkg, allParts, size, bytes.NewReader(kept.Bytes())); err != nil {
		t.Fatal(err)
	}
	if got := srv.AppFiles(pkg); !maps.Equal(got, before) {
		t.Errorf("%v came back as %v", before, got)
	}
	var gone *deviceapi.Error
	if err := deviceapi.ExportApp(t.Context(), dial(), "com.example.gone", allParts, io.Discard); !errors.As(err, &gone) || gone.Code != "not_found" {
		t.Errorf("an app that is gone: %v", err)
	}
	for name, err := range map[string]error{
		"package": deviceapi.ExportApp(t.Context(), dial(), "../x", allParts, io.Discard),
		"part":    deviceapi.ExportApp(t.Context(), dial(), pkg, []string{"external"}, io.Discard),
		"parts":   deviceapi.ImportApp(t.Context(), dial(), pkg, nil, 1024, nil),
		"size":    deviceapi.ImportApp(t.Context(), dial(), pkg, allParts, 1000, nil),
	} {
		if !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

type answers struct{ io.Reader }

func (answers) Write(p []byte) (int, error) { return len(p), nil }

func TestAnArchiveThatWasCutIsAnError(t *testing.T) {
	const ok = "{\"ok\":true}\n"
	end := string(make([]byte, 1024))
	block := string(bytes.Repeat([]byte("a"), 512))
	for name, c := range map[string]struct {
		said string
		err  error
	}{
		"whole":         {ok + block + end, nil},
		"nothing":       {ok, deviceapi.ErrClosed},
		"no end":        {ok + block, deviceapi.ErrClosed},
		"half an end":   {ok + block + end[:512], deviceapi.ErrClosed},
		"half a block":  {ok + block[:100] + end, deviceapi.ErrClosed},
		"zeros earlier": {ok + end + block, deviceapi.ErrClosed},
		"no answer":     {"", deviceapi.ErrClosed},
		"no json":       {"x\n", deviceapi.ErrProtocol},
	} {
		if err := deviceapi.ExportApp(t.Context(), answers{bytes.NewReader([]byte(c.said))}, "com.example.app", allParts, io.Discard); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := deviceapi.ExportApp(ctx, answers{bytes.NewReader([]byte(ok + end))}, "com.example.app", allParts, io.Discard); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end: %v", err)
	}
}

type wrappedEnd struct{ answers }

func (w wrappedEnd) Read(p []byte) (int, error) {
	n, err := w.answers.Read(p)
	if err != nil {
		err = fmt.Errorf("the tunnel ended: %w", err)
	}
	return n, err
}

func TestAnExportThatIsWholeMayEndWithTheTunnel(t *testing.T) {
	t.Parallel()
	whole := strings.Repeat("\x00", 1024)
	for end, want := range map[string]error{whole: nil, whole[:512]: deviceapi.ErrClosed, "": deviceapi.ErrClosed} {
		conn := wrappedEnd{answers{strings.NewReader("{\"ok\":true}\n" + end)}}
		if err := deviceapi.ExportApp(t.Context(), conn, "com.example.app", allParts, io.Discard); !errors.Is(err, want) {
			t.Errorf("%d bytes: %v", len(end), err)
		}
	}
}

package deviceapitest

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

// AppMoves lists each export and import that was asked for, as "import com.example data,user_de".
func (s *Server) AppMoves() []string {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	return slices.Clone(s.apps.moves)
}

// CutAppImports lets the next n imports break after the old data is gone.
func (s *Server) CutAppImports(n int) {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	s.apps.cuts = n
}

// AppFiles are all files of an app, as data/<path>, user_de/<path> and keystore/keys.json.
func (s *Server) AppFiles(pkg string) map[string]string {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	out := map[string]string{}
	for name, b := range s.apps.files[pkg] {
		out[name] = string(b)
	}
	return out
}

func (s *Server) moveAppData(conn net.Conn, r io.Reader, line []byte) {
	var h struct {
		Op, Package string
		User        int
		Size        int64
		Parts       []string
	}
	if json.Unmarshal(line, &h) != nil || !deviceapi.ValidPackage(h.Package) || h.User != 0 || h.Size < 0 || len(h.Parts) == 0 {
		refuse(conn, "bad_params")
		return
	}
	s.mu.Lock()
	there := slices.ContainsFunc(s.st.Packages, func(p deviceapi.Package) bool { return p.Package == h.Package })
	s.mu.Unlock()
	if !there {
		refuse(conn, "not_found")
		return
	}
	s.apps.mu.Lock()
	s.apps.moves = append(s.apps.moves, h.Op+" "+h.Package+" "+strings.Join(h.Parts, ","))
	s.apps.mu.Unlock()
	if _, err := io.WriteString(conn, `{"ok":true}`+"\n"); err != nil {
		return
	}
	of := func(name string) bool {
		part, _, _ := strings.Cut(name, "/")
		return slices.Contains(h.Parts, part)
	}
	if h.Op == "export" {
		_, _ = conn.Write(s.appArchive(h.Package, of))
		return
	}
	s.apps.mu.Lock()
	maps.DeleteFunc(s.apps.files[h.Package], func(name string, _ []byte) bool { return of(name) })
	cut := s.apps.cuts > 0
	if cut {
		s.apps.cuts--
	}
	s.apps.mu.Unlock()
	if cut {
		return
	}
	b, err := io.ReadAll(io.LimitReader(r, h.Size))
	if err != nil || int64(len(b)) != h.Size {
		return
	}
	files := map[string][]byte{}
	for tr := tar.NewReader(bytes.NewReader(b)); ; {
		x, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || !of(x.Name) || strings.Contains(x.Name, "..") {
			refuse(conn, "invalid")
			return
		}
		if x.Typeflag == tar.TypeReg {
			if files[x.Name], err = io.ReadAll(tr); err != nil {
				refuse(conn, "invalid")
				return
			}
		}
	}
	s.apps.mu.Lock()
	if s.apps.files[h.Package] == nil {
		s.apps.files[h.Package] = map[string][]byte{}
	}
	maps.Copy(s.apps.files[h.Package], files)
	s.apps.mu.Unlock()
	out, _ := json.Marshal(map[string]any{"ok": true, "entries": len(files), "bytes": len(b), "skipped": 0})
	_, _ = conn.Write(append(out, '\n'))
}

func (s *Server) appArchive(pkg string, of func(string) bool) []byte {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, name := range slices.Sorted(maps.Keys(s.apps.files[pkg])) {
		if data := s.apps.files[pkg][name]; of(name) {
			_ = w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Size: int64(len(data)), Mode: 0o600})
			_, _ = w.Write(data)
		}
	}
	_ = w.Close()
	return b.Bytes()
}

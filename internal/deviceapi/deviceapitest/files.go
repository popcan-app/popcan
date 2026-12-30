package deviceapitest

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const fileMtime = 1765263600000

type fileNode struct {
	dir   bool
	data  []byte
	mtime int64
}

type storage struct {
	mu    sync.Mutex
	nodes map[string]*fileNode
	// users are the storages of the other Android profiles, saved what files.recent answers.
	users map[int]*storage
	saved []deviceapi.SavedFile
}

func (st *storage) of(user int) (*storage, error) {
	if user == 0 {
		return st, nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if u, ok := st.users[user]; ok {
		return u, nil
	}
	return nil, notFound()
}

// SaveFile puts a file on the shared storage as an app would and announces it. RecordFile does it while nobody listens.
func (s *Server) SaveFile(f deviceapi.SavedFile, data []byte) deviceapi.SavedFile {
	f = s.RecordFile(f, data)
	s.Emit(deviceapi.EventFilesSaved, deviceapi.SavedFiles{Files: []deviceapi.SavedFile{f}, Last: f.ID})
	return f
}

func (s *Server) RecordFile(f deviceapi.SavedFile, data []byte) deviceapi.SavedFile {
	st := s.files
	st.mu.Lock()
	to := st
	if f.User > 0 {
		if st.users == nil {
			st.users = map[int]*storage{}
		}
		if st.users[f.User] == nil {
			st.users[f.User] = newStorage()
		}
		to = st.users[f.User]
	}
	st.mu.Unlock()
	to.mu.Lock()
	to.put(f.Path, slices.Clone(data))
	to.mu.Unlock()
	return s.note(f, int64(len(data)))
}

func (s *Server) note(f deviceapi.SavedFile, size int64) deviceapi.SavedFile {
	st := s.files
	st.mu.Lock()
	defer st.mu.Unlock()
	f.ID, f.Size = 1, size
	if n := len(st.saved); n > 0 {
		f.ID = st.saved[n-1].ID + 1
	}
	if f.Time == 0 {
		f.Time = time.Now().UnixMilli()
	}
	st.saved = append(st.saved, f)
	return f
}

// ForgetSaved makes the phone count its saved files from the start, as after a reset.
func (s *Server) ForgetSaved() {
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	s.files.saved = nil
}

// StopUser takes the storage of an Android profile away, as when the profile stops.
func (s *Server) StopUser(user int) {
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	delete(s.files.users, user)
}

func newStorage() *storage {
	st := &storage{nodes: map[string]*fileNode{"/": {dir: true, mtime: fileMtime}}}
	for _, d := range []string{"/DCIM/Camera", "/Download", "/Documents", "/Pictures", "/Android/data", "/Android/obb"} {
		st.mkdirAll(d)
	}
	st.put("/Download/notes.txt", []byte("Buy milk\nCall the clinic\n"))
	st.put("/Pictures/frame.png", Frame(8, 8, 1))
	return st
}

func (st *storage) mkdirAll(p string) {
	for i := 1; i <= len(p); i++ {
		if i < len(p) && p[i] != '/' {
			continue
		}
		if _, ok := st.nodes[p[:i]]; !ok {
			st.nodes[p[:i]] = &fileNode{dir: true, mtime: fileMtime}
		}
	}
}

func (st *storage) put(p string, data []byte) {
	dir, _ := deviceapi.SplitPath(p)
	if dir != "/" {
		st.mkdirAll(dir)
	}
	st.nodes[p] = &fileNode{data: data, mtime: fileMtime}
}

func (st *storage) children(p string) []string {
	prefix := p + "/"
	if p == "/" {
		prefix = "/"
	}
	var out []string
	for k := range st.nodes {
		if k != "/" && strings.HasPrefix(k, prefix) && !strings.Contains(k[len(prefix):], "/") {
			out = append(out, k[len(prefix):])
		}
	}
	slices.Sort(out)
	return out
}

func (st *storage) subtree(p string) []string {
	var out []string
	for k := range st.nodes {
		if k == p || strings.HasPrefix(k, p+"/") {
			out = append(out, k)
		}
	}
	return out
}

func rejected() error { return &deviceapi.Error{Code: "rejected"} }

func conflict() error { return &deviceapi.Error{Code: "conflict"} }

func clean(p string) (string, error) {
	if p == "" {
		return "/", nil
	}
	c, err := deviceapi.CleanPath(p)
	if err != nil {
		return "", rejected()
	}
	return c, nil
}

func entryOf(name string, n *fileNode) map[string]any {
	t, size := "file", int64(len(n.data))
	if n.dir {
		t, size = "dir", 0
	}
	return map[string]any{"name": name, "type": t, "size": size, "mtime": n.mtime}
}

func (s *Server) PutFile(p string, data []byte) {
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	s.files.put(p, slices.Clone(data))
}

// TouchFile gives a file another time of change.
func (s *Server) TouchFile(p string, mtime int64) {
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	if n, ok := s.files.nodes[p]; ok {
		n.mtime = mtime
	}
}

func (s *Server) FileData(p string) ([]byte, bool) {
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	n, ok := s.files.nodes[p]
	if !ok || n.dir {
		return nil, false
	}
	return slices.Clone(n.data), true
}

func (s *Server) fileHandlers() {
	root := s.files
	s.handlers["files.list"] = func(c *Call) (any, error) {
		var p struct {
			User   int    `json:"user"`
			Path   string `json:"path"`
			Offset int    `json:"offset"`
			Limit  int    `json:"limit"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		dir, err := clean(p.Path)
		if err != nil {
			return nil, err
		}
		st, err := root.of(p.User)
		if err != nil {
			return nil, err
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		n, ok := st.nodes[dir]
		if !ok {
			return nil, notFound()
		}
		if !n.dir {
			return nil, conflict()
		}
		names := st.children(dir)
		limit := p.Limit
		if limit <= 0 {
			limit = 500
		}
		entries := []map[string]any{}
		for i := p.Offset; i < len(names) && len(entries) < limit; i++ {
			k := dir + "/" + names[i]
			if dir == "/" {
				k = "/" + names[i]
			}
			entries = append(entries, entryOf(names[i], st.nodes[k]))
		}
		return map[string]any{"path": dir, "entries": entries, "total": len(names)}, nil
	}
	s.handlers["files.stat"] = func(c *Call) (any, error) {
		var p struct {
			User int    `json:"user"`
			Path string `json:"path"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		fp, err := clean(p.Path)
		if err != nil {
			return nil, err
		}
		st, err := root.of(p.User)
		if err != nil {
			return nil, err
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		n, ok := st.nodes[fp]
		if !ok {
			return nil, notFound()
		}
		e := entryOf("", n)
		delete(e, "name")
		e["path"] = fp
		return e, nil
	}
	s.handlers["files.mkdir"] = func(c *Call) (any, error) {
		var p struct {
			User int    `json:"user"`
			Path string `json:"path"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		fp, err := clean(p.Path)
		if err != nil {
			return nil, err
		}
		st, err := root.of(p.User)
		if err != nil {
			return nil, err
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		if n, ok := st.nodes[fp]; ok {
			if !n.dir {
				return nil, conflict()
			}
			return map[string]any{"path": fp, "created": false}, nil
		}
		for cur := fp; cur != "/"; cur, _ = deviceapi.SplitPath(cur) {
			if n, ok := st.nodes[cur]; ok && !n.dir {
				return nil, conflict()
			}
		}
		st.mkdirAll(fp)
		return map[string]any{"path": fp, "created": true}, nil
	}
	s.handlers["files.move"] = func(c *Call) (any, error) {
		var p struct {
			User      int    `json:"user"`
			From      string `json:"from"`
			To        string `json:"to"`
			Overwrite bool   `json:"overwrite"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		from, err := clean(p.From)
		if err != nil {
			return nil, err
		}
		to, err := clean(p.To)
		if err != nil {
			return nil, err
		}
		if from == "/" || to == "/" || to == from || strings.HasPrefix(to, from+"/") {
			return nil, bad()
		}
		st, err := root.of(p.User)
		if err != nil {
			return nil, err
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		src, ok := st.nodes[from]
		if !ok {
			return nil, notFound()
		}
		if dst, ok := st.nodes[to]; ok {
			if !p.Overwrite || dst.dir != src.dir || (dst.dir && len(st.children(to)) > 0) {
				return nil, conflict()
			}
			delete(st.nodes, to)
		}
		dir, _ := deviceapi.SplitPath(to)
		st.mkdirAll(dir)
		for _, k := range st.subtree(from) {
			st.nodes[to+k[len(from):]] = st.nodes[k]
			delete(st.nodes, k)
		}
		return map[string]any{"from": from, "to": to}, nil
	}
	s.handlers["files.delete"] = func(c *Call) (any, error) {
		var p struct {
			User      int    `json:"user"`
			Path      string `json:"path"`
			Recursive bool   `json:"recursive"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		fp, err := clean(p.Path)
		if err != nil {
			return nil, err
		}
		if fp == "/" {
			return nil, rejected()
		}
		st, err := root.of(p.User)
		if err != nil {
			return nil, err
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		n, ok := st.nodes[fp]
		if !ok {
			return nil, notFound()
		}
		if n.dir && !p.Recursive && len(st.children(fp)) > 0 {
			return nil, conflict()
		}
		gone := st.subtree(fp)
		for _, k := range gone {
			delete(st.nodes, k)
		}
		return map[string]any{"path": fp, "deleted": len(gone)}, nil
	}
	s.handlers["files.recent"] = func(c *Call) (any, error) {
		var p struct {
			After int64 `json:"after"`
			Limit int   `json:"limit"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		root.mu.Lock()
		defer root.mu.Unlock()
		out := deviceapi.SavedFiles{Files: []deviceapi.SavedFile{}}
		for _, f := range root.saved {
			out.Last = f.ID
			switch {
			case f.ID <= p.After:
			case len(out.Files) == p.Limit:
				out.More = true
			default:
				out.Files = append(out.Files, f)
			}
		}
		return out, nil
	}
	s.sockets["files"] = s.serveFiles
}

func refuse(w io.Writer, code string) {
	_, _ = fmt.Fprintf(w, `{"ok":false,"error":{"code":%q,"message":%q}}`+"\n", code, code)
}

func (s *Server) serveFiles(conn net.Conn) {
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var h struct {
		User   int    `json:"user"`
		Op     string `json:"op"`
		Path   string `json:"path"`
		Offset *int64 `json:"offset"`
		Size   *int64 `json:"size"`
		Mkdirs *bool  `json:"mkdirs"`

		Expect *deviceapi.FileExpect `json:"expect"`
	}
	if json.Unmarshal(line, &h) != nil {
		refuse(conn, "bad_params")
		return
	}
	p, err := deviceapi.CleanPath(h.Path)
	if err != nil || p == "/" {
		refuse(conn, "rejected")
		return
	}
	st, err := s.files.of(h.User)
	if err != nil {
		refuse(conn, "not_found")
		return
	}
	switch h.Op {
	case "read":
		st.mu.Lock()
		n, ok := st.nodes[p]
		var data []byte
		if ok && !n.dir {
			data = n.data
		}
		st.mu.Unlock()
		if !ok {
			refuse(conn, "not_found")
			return
		}
		if n.dir {
			refuse(conn, "conflict")
			return
		}
		off := int64(0)
		if h.Offset != nil {
			off = *h.Offset
		}
		if off < 0 || off > int64(len(data)) {
			refuse(conn, "bad_params")
			return
		}
		part := data[off:]
		if h.Size != nil && *h.Size >= 0 && *h.Size < int64(len(part)) {
			part = part[:*h.Size]
		}
		if _, err := fmt.Fprintf(conn, `{"ok":true,"size":%d,"total":%d,"offset":%d}`+"\n", len(part), len(data), off); err != nil {
			return
		}
		_, _ = conn.Write(part)
	case "write":
		if h.Size == nil || *h.Size < 0 || *h.Size > 64<<20 {
			refuse(conn, "bad_params")
			return
		}
		st.mu.Lock()
		cur, exists := st.nodes[p]
		dir, _ := deviceapi.SplitPath(p)
		parent, hasParent := st.nodes[dir]
		st.mu.Unlock()
		same := func(n *fileNode) bool {
			return h.Expect == nil || n != nil && *h.Expect == deviceapi.FileExpect{Size: int64(len(n.data)), Mtime: n.mtime}
		}
		if exists && cur.dir || !same(cur) {
			refuse(conn, "conflict")
			return
		}
		if (!hasParent && h.Mkdirs != nil && !*h.Mkdirs) || (hasParent && !parent.dir) {
			refuse(conn, "not_found")
			return
		}
		var keep []byte
		if h.Offset != nil {
			if !exists || *h.Offset < 0 || *h.Offset > int64(len(cur.data)) {
				refuse(conn, "bad_params")
				return
			}
			keep = slices.Clone(cur.data)
		}
		if _, err := conn.Write([]byte(`{"ok":true}` + "\n")); err != nil {
			return
		}
		buf := make([]byte, *h.Size)
		if _, err := io.ReadFull(br, buf); err != nil {
			return
		}
		data := buf
		if h.Offset != nil {
			off := *h.Offset
			data = slices.Concat(keep[:off], buf)
			if end := off + int64(len(buf)); end < int64(len(keep)) {
				data = append(data, keep[end:]...)
			}
		}
		sum := sha256.Sum256(buf)
		st.mu.Lock()
		if !same(st.nodes[p]) {
			st.mu.Unlock()
			refuse(conn, "conflict")
			return
		}
		st.put(p, data)
		st.mu.Unlock()
		own := s.note(deviceapi.SavedFile{User: h.User, Path: p, Kind: deviceapi.SavedDownload, Own: true}, int64(len(data)))
		s.Emit(deviceapi.EventFilesSaved, deviceapi.SavedFiles{Files: []deviceapi.SavedFile{own}, Last: own.ID})
		_, _ = fmt.Fprintf(conn, `{"ok":true,"path":%q,"size":%d,"total":%d,"sha256":%q}`+"\n", p, len(buf), len(data), hex.EncodeToString(sum[:]))
	default:
		refuse(conn, "bad_params")
	}
}

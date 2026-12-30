package deviceapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxPathLen     = 4096
	MaxNameLen     = 255
	MaxFileEntries = 1000
	MaxFileSize    = 1 << 40
	maxFileReply   = 64 << 10
)

const (
	FileTypeFile  = "file"
	FileTypeDir   = "dir"
	FileTypeLink  = "link"
	FileTypeOther = "other"
)

type FileEntry struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

type FileList struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
	Total   int         `json:"total"`
	Skipped int         `json:"skipped"`
}

type FileInfo struct {
	Path  string `json:"path"`
	Type  string `json:"type"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

func HostileRune(r rune) bool {
	switch {
	case r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0:
		return true
	case r == '\\', r == utf8.RuneError:
		return true
	case r == 0x200e, r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x061c:
		return true
	case r == 0xfeff:
		return true
	}
	return false
}

func ValidFileName(name string) bool {
	if name == "" || len(name) > MaxNameLen || name == "." || name == ".." || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if r == '/' || HostileRune(r) {
			return false
		}
	}
	return true
}

func CleanPath(p string) (string, error) {
	if p == "" || len(p) > MaxPathLen || p[0] != '/' || !utf8.ValidString(p) {
		return "", ErrInvalid
	}
	if p == "/" {
		return p, nil
	}
	p = strings.TrimSuffix(p, "/")
	segs := strings.Split(p[1:], "/")
	for _, s := range segs {
		if !ValidFileName(s) {
			return "", ErrInvalid
		}
	}
	if Restricted(segs) {
		return "", ErrInvalid
	}
	return p, nil
}

func Restricted(segs []string) bool {
	return len(segs) >= 2 && strings.EqualFold(segs[0], "Android") && (strings.EqualFold(segs[1], "data") || strings.EqualFold(segs[1], "obb"))
}

func JoinPath(dir, name string) (string, error) {
	d, err := CleanPath(dir)
	if err != nil || !ValidFileName(name) {
		return "", ErrInvalid
	}
	if d == "/" {
		return CleanPath("/" + name)
	}
	return CleanPath(d + "/" + name)
}

func SplitPath(p string) (string, string) {
	i := strings.LastIndexByte(p, '/')
	if i <= 0 {
		return "/", p[i+1:]
	}
	return p[:i], p[i+1:]
}

func fileType(t string) string {
	switch t {
	case FileTypeFile, FileTypeDir, FileTypeLink:
		return t
	}
	return FileTypeOther
}

func sanitizeEntry(e FileEntry) FileEntry {
	e.Type = fileType(e.Type)
	if e.Size < 0 || e.Size > MaxFileSize || e.Type == FileTypeDir {
		e.Size = 0
	}
	if e.Mtime < 0 || e.Mtime > 1<<53 {
		e.Mtime = 0
	}
	return e
}

func DecodeFileList(data []byte, dir string) (FileList, error) {
	var w struct {
		Entries []json.RawMessage `json:"entries"`
		Total   int               `json:"total"`
	}
	if len(data) > DefaultMaxLine || json.Unmarshal(data, &w) != nil {
		return FileList{}, ErrProtocol
	}
	segs := []string{}
	if dir != "/" {
		segs = strings.Split(strings.TrimPrefix(dir, "/"), "/")
	}
	out := FileList{Path: dir, Entries: []FileEntry{}}
	for i, raw := range w.Entries {
		if i >= MaxFileEntries {
			out.Skipped += len(w.Entries) - i
			break
		}
		var e FileEntry
		if json.Unmarshal(raw, &e) != nil || !ValidFileName(e.Name) || Restricted(append(slices.Clip(segs), e.Name)) {
			out.Skipped++
			continue
		}
		out.Entries = append(out.Entries, sanitizeEntry(e))
	}
	out.Total = max(w.Total, len(w.Entries))
	return out, nil
}

func DecodeFileInfo(data []byte, p string) (FileInfo, error) {
	var e FileEntry
	if len(data) > maxFileReply || json.Unmarshal(data, &e) != nil {
		return FileInfo{}, ErrProtocol
	}
	e = sanitizeEntry(e)
	return FileInfo{Path: p, Type: e.Type, Size: e.Size, Mtime: e.Mtime}, nil
}

func (c *Client) Files(ctx context.Context, dir string, offset, limit int) (FileList, error) {
	dir, err := CleanPath(dir)
	if err != nil || offset < 0 || limit < 0 || limit > MaxFileEntries {
		return FileList{}, ErrInvalid
	}
	p := map[string]any{"path": dir}
	if offset > 0 {
		p["offset"] = offset
	}
	if limit > 0 {
		p["limit"] = limit
	}
	var raw json.RawMessage
	if err := c.filesCall(ctx, "files.list", p, &raw); err != nil {
		return FileList{}, err
	}
	return DecodeFileList(raw, dir)
}

func (c *Client) StatFile(ctx context.Context, p string) (FileInfo, error) {
	p, err := CleanPath(p)
	if err != nil {
		return FileInfo{}, err
	}
	var raw json.RawMessage
	if err := c.filesCall(ctx, "files.stat", map[string]any{"path": p}, &raw); err != nil {
		return FileInfo{}, err
	}
	return DecodeFileInfo(raw, p)
}

func (c *Client) Mkdir(ctx context.Context, p string) (bool, error) {
	p, err := CleanPath(p)
	if err != nil || p == "/" {
		return false, ErrInvalid
	}
	var out struct {
		Created bool `json:"created"`
	}
	err = c.filesCall(ctx, "files.mkdir", map[string]any{"path": p}, &out)
	return out.Created, err
}

func (c *Client) MoveFile(ctx context.Context, from, to string, overwrite bool) error {
	from, err := CleanPath(from)
	if err != nil || from == "/" {
		return ErrInvalid
	}
	to, err = CleanPath(to)
	if err != nil || to == "/" || to == from || strings.HasPrefix(to, from+"/") {
		return ErrInvalid
	}
	return c.filesCall(ctx, "files.move", map[string]any{"from": from, "to": to, "overwrite": overwrite}, nil)
}

func (c *Client) DeleteFile(ctx context.Context, p string, recursive bool) (int, error) {
	p, err := CleanPath(p)
	if err != nil || p == "/" {
		return 0, ErrInvalid
	}
	var out struct {
		Deleted int `json:"deleted"`
	}
	err = c.filesCall(ctx, "files.delete", map[string]any{"path": p, "recursive": recursive}, &out)
	return max(out.Deleted, 0), err
}

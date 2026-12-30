package deviceapi

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"time"
)

type FileRead struct {
	User   int
	Path   string
	Offset int64
	Size   int64
}

type FileReadInfo struct {
	Size   int64
	Total  int64
	Offset int64
}

type FileWrite struct {
	Path    string
	Size    int64
	Offset  *int64
	NoMkdir bool
	// Expect replaces the file only while it is still this one; the phone answers conflict otherwise.
	Expect *FileExpect
}

type FileExpect struct {
	Size  int64 `json:"size"`
	Mtime int64 `json:"mtime"`
}

type FileWriteResult struct {
	Path   string
	Size   int64
	Total  int64
	SHA256 string
}

type FileReply struct {
	OK     bool
	Size   int64
	Total  int64
	Offset int64
	SHA256 string
}

func DecodeFileReply(line []byte) (FileReply, error) {
	var w struct {
		OK     *bool  `json:"ok"`
		Size   int64  `json:"size"`
		Total  int64  `json:"total"`
		Offset int64  `json:"offset"`
		SHA256 string `json:"sha256"`
		Error  *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if len(line) > maxFileReply || json.Unmarshal(line, &w) != nil || w.OK == nil {
		return FileReply{}, ErrProtocol
	}
	if !*w.OK {
		code := "internal"
		if w.Error != nil && validCode(w.Error.Code) {
			code = w.Error.Code
		}
		return FileReply{}, &Error{Code: code}
	}
	if w.Size < 0 || w.Size > MaxFileSize || w.Total < 0 || w.Total > MaxFileSize || w.Offset < 0 || w.Offset > MaxFileSize || len(w.SHA256) > 128 {
		return FileReply{}, ErrProtocol
	}
	return FileReply{OK: true, Size: w.Size, Total: w.Total, Offset: w.Offset, SHA256: w.SHA256}, nil
}

func cancelOnDone(ctx context.Context, conn any) func() bool {
	if d, ok := conn.(deadlineConn); ok {
		return context.AfterFunc(ctx, func() { _ = d.SetDeadline(time.Unix(1, 0)) })
	}
	return func() bool { return false }
}

func ReadFile(ctx context.Context, conn io.ReadWriter, r FileRead) (FileReadInfo, io.Reader, error) {
	p, err := CleanPath(r.Path)
	if err != nil || p == "/" || r.Offset < 0 || r.Offset > MaxFileSize || r.Size < 0 || r.Size > MaxFileSize {
		return FileReadInfo{}, nil, ErrInvalid
	}
	cancelOnDone(ctx, conn)
	head := map[string]any{"op": "read", "path": p}
	if r.User > 0 {
		head["user"] = r.User
	}
	if r.Offset > 0 {
		head["offset"] = r.Offset
	}
	if r.Size > 0 {
		head["size"] = r.Size
	}
	b, _ := json.Marshal(head)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return FileReadInfo{}, nil, ErrClosed
	}
	br := bufio.NewReaderSize(conn, 32<<10)
	line, err := readLine(br, maxFileReply)
	if err != nil {
		return FileReadInfo{}, nil, classify(err)
	}
	rep, err := DecodeFileReply(line)
	if err != nil {
		return FileReadInfo{}, nil, err
	}
	if rep.Offset != r.Offset || (r.Size > 0 && rep.Size > r.Size) || rep.Total < rep.Offset+rep.Size {
		return FileReadInfo{}, nil, ErrProtocol
	}
	return FileReadInfo{Size: rep.Size, Total: rep.Total, Offset: rep.Offset}, &exactReader{r: br, left: rep.Size}, nil
}

type exactReader struct {
	r    io.Reader
	left int64
}

func (e *exactReader) Read(p []byte) (int, error) {
	if e.left <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > e.left {
		p = p[:e.left]
	}
	n, err := e.r.Read(p)
	e.left -= int64(n)
	if errors.Is(err, io.EOF) && e.left > 0 {
		return n, io.ErrUnexpectedEOF
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return n, ErrClosed
	}
	if e.left == 0 {
		return n, io.EOF
	}
	return n, nil
}

func WriteFile(ctx context.Context, conn io.ReadWriter, w FileWrite, body io.Reader) (FileWriteResult, error) {
	p, err := CleanPath(w.Path)
	if err != nil || p == "/" || w.Size < 0 || w.Size > MaxFileSize || (w.Offset != nil && (*w.Offset < 0 || *w.Offset > MaxFileSize)) {
		return FileWriteResult{}, ErrInvalid
	}
	stop := cancelOnDone(ctx, conn)
	defer stop()
	head := map[string]any{"op": "write", "path": p, "size": w.Size}
	if w.Offset != nil {
		head["offset"] = *w.Offset
	}
	if w.NoMkdir {
		head["mkdirs"] = false
	}
	if w.Expect != nil {
		head["expect"] = w.Expect
	}
	res, err := sendFile(ctx, conn, head, w.Size, body)
	res.Path = p
	if err != nil {
		return FileWriteResult{}, err
	}
	return res, nil
}

func sendFile(ctx context.Context, conn io.ReadWriter, head map[string]any, size int64, body io.Reader) (FileWriteResult, error) {
	b, _ := json.Marshal(head)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return FileWriteResult{}, ErrClosed
	}
	br := bufio.NewReaderSize(conn, 4096)
	line, err := readLine(br, maxFileReply)
	if err != nil {
		return FileWriteResult{}, classify(err)
	}
	if _, err := DecodeFileReply(line); err != nil {
		return FileWriteResult{}, err
	}
	h := sha256.New()
	n, err := io.CopyN(conn, io.TeeReader(body, h), size)
	if err != nil || n != size {
		if ctx.Err() != nil {
			return FileWriteResult{}, ctx.Err()
		}
		return FileWriteResult{}, ErrClosed
	}
	line, err = readLine(br, maxFileReply)
	if err != nil {
		return FileWriteResult{}, classify(err)
	}
	rep, err := DecodeFileReply(line)
	if err != nil {
		return FileWriteResult{}, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if rep.Size != size || rep.SHA256 != sum || rep.Total < rep.Size {
		return FileWriteResult{}, ErrProtocol
	}
	return FileWriteResult{Size: rep.Size, Total: rep.Total, SHA256: sum}, nil
}

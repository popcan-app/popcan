package deviceapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"
	"unicode"
)

const (
	MaxUploadSize  = 4 << 30
	maxUploadReply = 64 << 10
)

// ownUpload starts the ids of files Popcan itself brings to the phone and checks before it installs them.
const ownUpload = "popcan-apk-"

func OwnUpload(id string) string { return ownUpload + id }

// IsOwnUpload keeps clients from replacing or installing such a file by its id.
func IsOwnUpload(id string) bool { return strings.HasPrefix(id, ownUpload) }

type UploadHeader struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size"`
}

type UploadResult struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func ValidUploadID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := range len(id) {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func (h UploadHeader) Validate() error {
	if !ValidUploadID(h.ID) || h.Size < 1 || h.Size > MaxUploadSize || len(h.Name) > 256 {
		return ErrInvalid
	}
	for _, r := range h.Name {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return ErrInvalid
		}
	}
	return nil
}

type uploadReply struct {
	OK     bool   `json:"ok"`
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Error  *struct {
		Code string `json:"code"`
	} `json:"error"`
}

func DecodeUploadReply(line []byte) (UploadResult, error) {
	var r uploadReply
	if len(line) > maxUploadReply || json.Unmarshal(line, &r) != nil {
		return UploadResult{}, ErrProtocol
	}
	if !r.OK {
		code := "internal"
		if r.Error != nil && validCode(r.Error.Code) {
			code = r.Error.Code
		}
		return UploadResult{}, &Error{Code: code}
	}
	if len(r.SHA256) > 128 || len(r.ID) > 64 {
		return UploadResult{}, ErrProtocol
	}
	return UploadResult{ID: r.ID, Size: r.Size, SHA256: r.SHA256}, nil
}

type deadlineConn interface {
	SetDeadline(t time.Time) error
}

func Upload(ctx context.Context, conn io.ReadWriter, h UploadHeader, body io.Reader) (UploadResult, error) {
	if err := h.Validate(); err != nil {
		return UploadResult{}, err
	}
	if d, ok := conn.(deadlineConn); ok {
		stop := context.AfterFunc(ctx, func() { _ = d.SetDeadline(time.Unix(1, 0)) })
		defer stop()
	}
	head, err := json.Marshal(h)
	if err != nil {
		return UploadResult{}, ErrInvalid
	}
	if _, err := conn.Write(append(head, '\n')); err != nil {
		return UploadResult{}, ErrClosed
	}
	br := bufio.NewReaderSize(conn, 4096)
	line, err := readLine(br, maxUploadReply)
	if err != nil {
		return UploadResult{}, classify(err)
	}
	if _, err := DecodeUploadReply(line); err != nil {
		return UploadResult{}, err
	}
	n, err := io.CopyN(conn, body, h.Size)
	if err != nil || n != h.Size {
		if ctx.Err() != nil {
			return UploadResult{}, ctx.Err()
		}
		return UploadResult{}, ErrClosed
	}
	line, err = readLine(br, maxUploadReply)
	if err != nil {
		return UploadResult{}, classify(err)
	}
	res, err := DecodeUploadReply(line)
	if err == nil && res.Size != h.Size {
		return UploadResult{}, ErrProtocol
	}
	return res, err
}

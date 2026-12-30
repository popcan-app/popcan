package places

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	// MaxNote is the most a note of a server takes.
	MaxNote = 4 << 10

	sftpOpen   = 3
	sftpRead   = 5
	sftpWrite  = 6
	sftpData   = 103
	flagRead   = 1
	flagAnew   = 2 | 8 | 16
	permission = 4
)

var noteForm = regexp.MustCompile(`^popcan-main-[0-9a-f]{32}$`)

// ReadNote is the small file beside the folders of the servers in a place that says which server is the main one. It is nil
// without one. It takes no lock and says nothing of who wrote it.
func (b *Book) ReadNote(ctx context.Context, p Place, name string) ([]byte, error) {
	if !noteForm.MatchString(name) {
		return nil, engine.ErrInvalid
	}
	switch at := join(p.Folder, name); p.Kind {
	case KindDisk:
		return b.onDisk(ctx, p.Folder, func() ([]byte, error) {
			raw, err := readSmall(filepath.Join(b.o.Disks, filepath.FromSlash(at)), MaxNote)
			if errors.Is(err, fs.ErrNotExist) {
				if _, err := os.ReadDir(filepath.Join(b.o.Disks, filepath.FromSlash(p.Folder))); err != nil {
					return nil, refused(err)
				}
				return nil, nil
			}
			return raw, err
		})
	case KindSFTP:
		l, done, err := b.speakSFTP(ctx, p)
		if err != nil {
			return nil, err
		}
		defer done()
		return l.readFile(at)
	case KindS3:
		return p.objectS3(ctx, b.clientS3(), http.MethodGet, at, nil)
	}
	if p.Kind.Door() {
		return b.o.Doors.ReadNote(ctx, p, name)
	}
	return nil, wrong("kind")
}

// WriteNote puts that file there in one piece where the place can do so.
func (b *Book) WriteNote(ctx context.Context, p Place, name string, raw []byte) error {
	if !noteForm.MatchString(name) || len(raw) > MaxNote {
		return engine.ErrInvalid
	}
	switch at := join(p.Folder, name); p.Kind {
	case KindDisk:
		_, err := b.onDisk(ctx, p.Folder, func() ([]byte, error) {
			if err := put(filepath.Join(b.o.Disks, filepath.FromSlash(at)), raw, 0o600); err != nil {
				return nil, refused(err)
			}
			return nil, nil
		})
		return err
	case KindSFTP:
		l, done, err := b.speakSFTP(ctx, p)
		if err != nil {
			return err
		}
		defer done()
		return l.writeFile(at, raw)
	case KindS3:
		_, err := p.objectS3(ctx, b.clientS3(), http.MethodPut, at, raw)
		return err
	}
	if p.Kind.Door() {
		return b.o.Doors.WriteNote(ctx, p, name, raw)
	}
	return wrong("kind")
}

// onDisk leaves a disk alone that does not answer, such as the mounted folder of a NAS that is off: nothing ends such a call,
// so no second one is made before the first came back.
func (b *Book) onDisk(ctx context.Context, folder string, do func() ([]byte, error)) ([]byte, error) {
	if _, hangs := b.hangs.LoadOrStore(folder, true); hangs {
		return nil, engine.ErrPlaceGone
	}
	type said struct {
		raw []byte
		err error
	}
	c := make(chan said, 1)
	go func() {
		raw, err := do()
		b.hangs.Delete(folder)
		c <- said{raw, err}
	}()
	select {
	case x := <-c:
		return x.raw, x.err
	case <-ctx.Done():
		return nil, engine.ErrPlaceGone
	}
}

func (l *sftpLister) open(at string, flags, mode uint32) (string, error) {
	rest := binary.BigEndian.AppendUint32(nil, flags)
	if mode == 0 {
		rest = binary.BigEndian.AppendUint32(rest, 0)
	} else {
		rest = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(rest, permission), mode)
	}
	kind, body, err := l.ask(sftpOpen, at, rest...)
	if err != nil {
		return "", err
	}
	if kind == sftpStatus {
		if len(body) >= 4 && binary.BigEndian.Uint32(body) == sftpNoFile {
			return "", fs.ErrNotExist
		}
		return "", engine.ErrRefused
	}
	handle, _, ok := word(body)
	if kind != sftpHandle || !ok {
		return "", ErrProtocol
	}
	return handle, nil
}

func (l *sftpLister) readFile(at string) ([]byte, error) {
	handle, err := l.open(at, flagRead, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _, _, _ = l.ask(sftpClose, handle) }()
	raw := []byte{}
	for len(raw) <= MaxNote {
		rest := binary.BigEndian.AppendUint64(nil, uint64(len(raw)))
		kind, body, err := l.ask(sftpRead, handle, binary.BigEndian.AppendUint32(rest, MaxNote+1)...)
		switch {
		case err != nil:
			return nil, err
		case kind == sftpStatus && len(body) >= 4 && binary.BigEndian.Uint32(body) == sftpEOF:
			return raw, nil
		case kind != sftpData:
			return nil, ErrProtocol
		}
		data, _, ok := word(body)
		if !ok || data == "" {
			return nil, ErrProtocol
		}
		raw = append(raw, data...)
	}
	return nil, ErrFile
}

func (l *sftpLister) writeFile(at string, raw []byte) error {
	handle, err := l.open(at, flagAnew, 0o600)
	if errors.Is(err, fs.ErrNotExist) {
		return engine.ErrRefused
	}
	if err != nil {
		return err
	}
	rest := binary.BigEndian.AppendUint64(nil, 0)
	rest = append(binary.BigEndian.AppendUint32(rest, uint32(len(raw))), raw...) //nolint:gosec // a note is small
	kept := did(l.ask(sftpWrite, handle, rest...))
	return errors.Join(kept, did(l.ask(sftpClose, handle)))
}

func did(kind byte, body []byte, err error) error {
	if err != nil {
		return err
	}
	if kind != sftpStatus || len(body) < 4 {
		return ErrProtocol
	}
	if binary.BigEndian.Uint32(body) != 0 {
		return engine.ErrRefused
	}
	return nil
}

func (p Place) objectS3(ctx context.Context, c *http.Client, method, at string, raw []byte) ([]byte, error) {
	u, err := url.Parse(p.Address)
	if err != nil {
		return nil, engine.ErrInvalid
	}
	u.Path = "/" + p.Bucket + "/" + at
	u.RawPath = escaped(u.Path)
	r, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(raw))
	if err != nil {
		return nil, engine.ErrInvalid
	}
	p.sign(r, raw, time.Now().UTC())
	res, err := c.Do(r)
	if err != nil {
		return nil, engine.ErrPlaceGone
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound && method == http.MethodGet:
		return nil, nil
	case res.StatusCode >= 500:
		return nil, engine.ErrPlaceGone
	case res.StatusCode != http.StatusOK:
		return nil, engine.ErrRefused
	case method != http.MethodGet:
		return nil, nil
	}
	got, err := io.ReadAll(io.LimitReader(res.Body, MaxNote+1))
	if err != nil {
		return nil, engine.ErrPlaceGone
	}
	if len(got) > MaxNote {
		return nil, ErrFile
	}
	return got, nil
}

// escaped is a path as Amazon's signature wants it, which is stricter than a URL.
func escaped(at string) string {
	var out strings.Builder
	for _, c := range []byte(at) {
		if c == '/' || c == '-' || c == '.' || c == '_' || c == '~' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			out.WriteByte(c)
			continue
		}
		_, _ = fmt.Fprintf(&out, "%%%02X", c)
	}
	return out.String()
}

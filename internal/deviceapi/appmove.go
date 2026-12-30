package deviceapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
)

// The parts of an app's data that ExportApp and ImportApp know.
const (
	AppPartData     = "data"
	AppPartUserDE   = "user_de"
	AppPartKeystore = "keystore"

	MaxAppArchive = 1 << 40
	tarBlock      = 512
	tarEnd        = 2 * tarBlock
)

func validAppParts(parts []string) bool {
	return len(parts) > 0 && !slices.ContainsFunc(parts, func(p string) bool {
		return p != AppPartData && p != AppPartUserDE && p != AppPartKeystore
	})
}

// ExportApp stops an app and writes the tar of its data to w. It answers an error for an archive that was cut off.
func ExportApp(ctx context.Context, conn io.ReadWriter, pkg string, parts []string, w io.Writer) error {
	if !ValidPackage(pkg) || !validAppParts(parts) {
		return ErrInvalid
	}
	defer cancelOnDone(ctx, conn)()
	br, err := appSocket(conn, map[string]any{"op": "export", "package": pkg, "parts": parts})
	if err != nil {
		return err
	}
	in, end := &source{r: io.LimitReader(br, MaxAppArchive+1)}, &archiveEnd{}
	_, err = io.Copy(io.MultiWriter(w, end), in)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case in.err != nil:
		return ErrClosed
	case err != nil:
		return err
	case end.size > MaxAppArchive:
		return ErrProtocol
	case end.size%tarBlock != 0 || end.zeros < tarEnd:
		return ErrClosed
	}
	return nil
}

// ImportApp stops an app and puts the tar of size bytes in place of its parts, which the phone empties first. After an
// error they may be half full.
func ImportApp(ctx context.Context, conn io.ReadWriter, pkg string, parts []string, size int64, body io.Reader) error {
	if !ValidPackage(pkg) || !validAppParts(parts) || size < tarEnd || size > MaxAppArchive || size%tarBlock != 0 {
		return ErrInvalid
	}
	defer cancelOnDone(ctx, conn)()
	br, err := appSocket(conn, map[string]any{"op": "import", "package": pkg, "parts": parts, "size": size})
	if err != nil {
		return err
	}
	in := &source{r: body}
	n, sent := io.CopyN(conn, in, size)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case in.err != nil:
		return in.err
	case n < size && errors.Is(sent, io.EOF):
		return io.ErrUnexpectedEOF
	}
	// The phone may refuse in the middle, and says why before it closes.
	line, err := readLine(br, maxFileReply)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrClosed
	}
	if _, err := DecodeFileReply(line); err != nil {
		return err
	}
	if sent != nil {
		return ErrClosed
	}
	return nil
}

func appSocket(conn io.ReadWriter, head map[string]any) (*bufio.Reader, error) {
	b, _ := json.Marshal(head)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return nil, ErrClosed
	}
	br := bufio.NewReaderSize(conn, 32<<10)
	line, err := readLine(br, maxFileReply)
	if err != nil {
		return nil, classify(err)
	}
	_, err = DecodeFileReply(line)
	return br, err
}

// source remembers that reading failed, so that it is told from a failed write.
type source struct {
	r   io.Reader
	err error
}

func (s *source) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if errors.Is(err, io.EOF) {
		// A tunnel wraps it when the phone closes first. Whether all came is told by the end of the archive.
		return n, io.EOF
	}
	if err != nil {
		s.err = err
	}
	return n, err
}

// archiveEnd counts the zeros at the end: a tar without two empty blocks there was cut off.
type archiveEnd struct{ size, zeros int64 }

func (e *archiveEnd) Write(p []byte) (int, error) {
	e.size += int64(len(p))
	z := 0
	for z < len(p) && p[len(p)-1-z] == 0 {
		z++
	}
	if z < len(p) {
		e.zeros = 0
	}
	e.zeros += int64(z)
	return len(p), nil
}

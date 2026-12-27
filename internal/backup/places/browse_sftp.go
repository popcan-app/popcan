package places

import (
	"context"
	"encoding/binary"
	"io"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	sftpInit    = 1
	sftpVersion = 2
	sftpClose   = 4
	sftpOpenDir = 11
	sftpReadDir = 12
	sftpStatus  = 101
	sftpHandle  = 102
	sftpName    = 104

	sftpEOF    = 1
	sftpNoFile = 2

	maxSFTP  = 256 << 10
	maxNames = 20_000
)

// sftpLister speaks the few words of SFTP that list a folder and keep a note.
type sftpLister struct {
	in   io.Writer
	out  io.Reader
	next uint32
}

func (b *Book) listSFTP(ctx context.Context, p Place) (listing, func(), error) {
	l, done, err := b.speakSFTP(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	return l.list, done, nil
}

func (b *Book) speakSFTP(ctx context.Context, p Place) (*sftpLister, func(), error) {
	want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(p.HostKey))
	if err != nil {
		return nil, nil, wrong("hostKey")
	}
	auth := []ssh.AuthMethod{ssh.Password(p.Password.Open()), ssh.KeyboardInteractive(answer(p.Password))}
	if p.ByKey {
		s, err := ssh.ParsePrivateKey([]byte(p.Key.Open()))
		if err != nil {
			return nil, nil, wrong("byKey")
		}
		auth = []ssh.AuthMethod{ssh.PublicKeys(s)}
	}
	c, err := b.ssh(ctx, p.Host, p.Port, &ssh.ClientConfig{User: p.User, Auth: auth, HostKeyAlgorithms: algorithms(want), HostKeyCallback: ssh.FixedHostKey(want)})
	if err != nil {
		return nil, nil, err
	}
	done := func() { _ = c.Close() }
	s, err := c.NewSession()
	if err != nil {
		done()
		return nil, nil, ErrNoSFTP
	}
	in, err1 := s.StdinPipe()
	out, err2 := s.StdoutPipe()
	if err1 != nil || err2 != nil || s.RequestSubsystem("sftp") != nil {
		done()
		return nil, nil, ErrNoSFTP
	}
	l := &sftpLister{in: in, out: out}
	if err := l.send(sftpInit, binary.BigEndian.AppendUint32(nil, 3)); err != nil {
		done()
		return nil, nil, engine.ErrPlaceGone
	}
	if kind, _, err := l.read(); err != nil || kind != sftpVersion {
		done()
		return nil, nil, ErrNoSFTP
	}
	return l, done, nil
}

func (l *sftpLister) send(kind byte, body []byte) error {
	m := binary.BigEndian.AppendUint32(nil, uint32(len(body)+1)) //nolint:gosec // paths are capped
	_, err := l.in.Write(append(append(m, kind), body...))
	return err
}

func (l *sftpLister) read() (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(l.out, head[:]); err != nil {
		return 0, nil, engine.ErrPlaceGone
	}
	n := binary.BigEndian.Uint32(head[:4])
	if n < 1 || n > maxSFTP {
		return 0, nil, ErrProtocol
	}
	body := make([]byte, n-1)
	if _, err := io.ReadFull(l.out, body); err != nil {
		return 0, nil, engine.ErrPlaceGone
	}
	return head[4], body, nil
}

// ask sends one request, with rest behind its text, and answers what follows its number.
func (l *sftpLister) ask(kind byte, text string, rest ...byte) (byte, []byte, error) {
	l.next++
	body := binary.BigEndian.AppendUint32(nil, l.next)
	body = append(binary.BigEndian.AppendUint32(body, uint32(len(text))), text...) //nolint:gosec // paths are capped
	if err := l.send(kind, append(body, rest...)); err != nil {
		return 0, nil, engine.ErrPlaceGone
	}
	got, answer, err := l.read()
	if err != nil {
		return 0, nil, err
	}
	if len(answer) < 4 || binary.BigEndian.Uint32(answer) != l.next {
		return 0, nil, ErrProtocol
	}
	return got, answer[4:], nil
}

func (l *sftpLister) list(ctx context.Context, folder string) ([]string, error) {
	if folder == "" {
		folder = "."
	}
	kind, body, err := l.ask(sftpOpenDir, folder)
	if err != nil {
		return nil, err
	}
	if kind == sftpStatus {
		if len(body) >= 4 && binary.BigEndian.Uint32(body) == sftpNoFile {
			return nil, nil
		}
		return nil, engine.ErrRefused
	}
	handle, _, ok := word(body)
	if kind != sftpHandle || !ok {
		return nil, ErrProtocol
	}
	defer func() { _, _, _ = l.ask(sftpClose, handle) }()
	var out []string
	for ctx.Err() == nil && len(out) < maxNames {
		kind, body, err := l.ask(sftpReadDir, handle)
		switch {
		case err != nil:
			return nil, err
		case kind == sftpStatus && len(body) >= 4 && binary.BigEndian.Uint32(body) == sftpEOF:
			return out, nil
		case kind != sftpName:
			return nil, ErrProtocol
		}
		names, ok := namesOf(body)
		if !ok || len(names) == 0 {
			return nil, ErrProtocol
		}
		out = append(out, names...)
	}
	return out, ctx.Err()
}

func word(b []byte) (string, []byte, bool) {
	if len(b) < 4 {
		return "", nil, false
	}
	n := uint64(binary.BigEndian.Uint32(b))
	if n > uint64(len(b)-4) {
		return "", nil, false
	}
	return string(b[4 : 4+n]), b[4+n:], true
}

func namesOf(b []byte) ([]string, bool) {
	if len(b) < 4 {
		return nil, false
	}
	n := binary.BigEndian.Uint32(b)
	b = b[4:]
	var out []string
	for range n {
		name, rest, ok := word(b)
		if !ok {
			return nil, false
		}
		_, rest, ok = word(rest)
		if !ok {
			return nil, false
		}
		if b, ok = skipAttrs(rest); !ok {
			return nil, false
		}
		out = append(out, name)
	}
	return out, true
}

func skipAttrs(b []byte) ([]byte, bool) {
	if len(b) < 4 {
		return nil, false
	}
	flags := binary.BigEndian.Uint32(b)
	b = b[4:]
	skip := 0
	for _, x := range []struct {
		flag uint32
		size int
	}{{1, 8}, {2, 8}, {4, 4}, {8, 8}} {
		if flags&x.flag != 0 {
			skip += x.size
		}
	}
	if len(b) < skip {
		return nil, false
	}
	b = b[skip:]
	if flags&0x80000000 == 0 {
		return b, true
	}
	if len(b) < 4 {
		return nil, false
	}
	n := binary.BigEndian.Uint32(b)
	b = b[4:]
	for range n {
		for range 2 {
			var ok bool
			if _, b, ok = word(b); !ok {
				return nil, false
			}
		}
	}
	return b, true
}

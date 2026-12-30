package places

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/ids"
)

const (
	// marker lies beside the areas of a disk. Its dot keeps it from being the name of an area.
	marker    = ".popcan-place"
	prefix    = "popcan-"
	fileSFTP  = "sftp"
	fileS3    = "s3"
	maxMarker = 64
)

var thingForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type door struct {
	b *Book
	p Place
}

// At is the way to the areas of a place, also of one that is not saved yet or was only found in a backup.
func (b *Book) At(p Place) engine.Place { return door{b, p} }

// Area is the area of a thing in a place, for one piece of work.
func (b *Book) Area(ctx context.Context, p Place, thing string, key engine.Secret, hint string) (engine.Area, error) {
	r, err := b.At(p).Reach(ctx, thing)
	if err != nil {
		return engine.Area{}, err
	}
	return engine.Area{Name: thing + "-" + p.ID, Reach: r, Key: key, Hint: hint}, nil
}

func (d door) Reach(ctx context.Context, thing string) (engine.Reach, error) {
	if err := ctx.Err(); err != nil {
		return engine.Reach{}, err
	}
	if !thingForm.MatchString(thing) {
		return engine.Reach{}, engine.ErrInvalid
	}
	switch d.p.Kind {
	case KindHere:
		if err := os.MkdirAll(d.b.o.Areas, 0o700); err != nil {
			return engine.Reach{}, engine.ErrPlaceGone
		}
		return below(d.b.o.Areas, thing)
	case KindDisk:
		base := filepath.Join(d.b.o.Disks, filepath.FromSlash(d.p.Folder))
		own := prefix + d.p.Server
		if raw, err := readSmall(filepath.Join(base, own, marker), maxMarker); err != nil || strings.TrimSpace(string(raw)) != d.p.ID {
			return engine.Reach{}, engine.ErrPlaceGone
		}
		return below(base, filepath.Join(own, thing))
	case KindSFTP:
		return d.p.reachSFTP(thing)
	case KindS3:
		return d.p.reachS3(thing)
	}
	if d.p.Kind.Door() {
		return d.b.o.Doors.Reach(ctx, d.p, thing)
	}
	return engine.Reach{}, engine.ErrInvalid
}

// below makes the folder of an area. A link on the way there would let the run write somewhere else.
func below(base, rel string) (engine.Reach, error) {
	real, err := filepath.EvalSymlinks(base)
	if err != nil {
		return engine.Reach{}, engine.ErrPlaceGone
	}
	at, own := filepath.Join(base, rel), filepath.Dir(rel)
	if got, err := filepath.EvalSymlinks(filepath.Join(base, own)); err != nil || got != filepath.Join(real, own) {
		return engine.Reach{}, engine.ErrPlaceGone
	}
	if err := os.Mkdir(at, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return engine.Reach{}, refused(err)
	}
	if st, err := os.Lstat(at); err != nil || !st.IsDir() {
		return engine.Reach{}, engine.ErrPlaceGone
	}
	return engine.Reach{Folder: at}, nil
}

// Marked makes a place out of a folder on a disk that has areas of a server in it already. own is that of the server.
func Marked(own string) error {
	return os.WriteFile(filepath.Join(own, marker), []byte(ids.New("")), 0o600)
}

// mark writes the marker of a new disk. undo takes it away again when nothing came of the place.
func (b *Book) mark(p Place) (undo func(), err error) {
	base := filepath.Join(b.o.Disks, filepath.FromSlash(p.Folder))
	root, err := filepath.EvalSymlinks(b.o.Disks)
	if err != nil {
		return nil, engine.ErrPlaceGone
	}
	real, err := filepath.EvalSymlinks(base)
	if err != nil {
		return nil, engine.ErrPlaceGone
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() || real != filepath.Join(root, filepath.FromSlash(p.Folder)) {
		return nil, wrong("folder")
	}
	own := filepath.Join(base, prefix+p.Server)
	made := os.Mkdir(own, 0o700)
	if made != nil && !errors.Is(made, fs.ErrExist) {
		return nil, refused(made)
	}
	if st, err := os.Lstat(own); err != nil || !st.IsDir() {
		return nil, engine.ErrPlaceGone
	}
	at := filepath.Join(own, marker)
	before, _ := readSmall(at, maxMarker)
	if err := put(at, []byte(p.ID+"\n"), 0o600); err != nil {
		return nil, refused(err)
	}
	return func() {
		if before != nil {
			_ = put(at, before, 0o600)
			return
		}
		_ = os.Remove(at)
		_ = os.Remove(own)
	}, nil
}

func (p Place) reachSFTP(thing string) (engine.Reach, error) {
	f, err := p.sftp().File(fileSFTP)
	if err != nil {
		return engine.Reach{}, err
	}
	u := url.URL{Scheme: "sftp", User: url.User(p.User), Host: hostPort(p.Host, p.Port), Path: "/" + path.Join(p.Folder, prefix+p.Server, thing)}
	return engine.Reach{
		URL:     u.String(),
		Options: []engine.Word{{Text: "sftp.command=" + engine.SFTPCommand, Path: fileSFTP}},
		Files:   []engine.File{f},
		Ends:    p.ends(),
	}, nil
}

func (p Place) sftp() engine.SFTP {
	return engine.SFTP{Host: p.Host, Port: p.Port, User: p.User, HostKey: p.HostKey, Key: p.Key, Password: p.Password}
}

func (p Place) reachS3(thing string) (engine.Reach, error) {
	u, err := url.Parse(p.Address)
	if err != nil {
		return engine.Reach{}, engine.ErrInvalid
	}
	u.Path = "/" + path.Join(p.Bucket, p.Folder, prefix+p.Server, thing)
	return engine.Reach{
		URL:     "s3:" + u.String(),
		Options: []engine.Word{engine.Text("s3.bucket-lookup=path"), engine.Text("s3.region=" + p.Region)},
		Env:     []engine.Var{{Name: "AWS_SHARED_CREDENTIALS_FILE", Value: engine.PathOf(fileS3)}},
		Files: []engine.File{{Name: fileS3, Data: engine.NewSecret("[default]\naws_access_key_id = " + p.AccessKey +
			"\naws_secret_access_key = " + p.Secret.Open() + "\n")}},
		Ends: p.ends(),
	}, nil
}

// ends are the addresses restic asks for: Amazon's under the name for both kinds of addresses, where a region has one.
func (p Place) ends() []engine.End {
	if p.Kind == KindSFTP {
		return []engine.End{{Host: p.Host, Port: p.Port}}
	}
	u, err := url.Parse(p.Address)
	if p.Kind != KindS3 || err != nil {
		return nil
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port, _ = strconv.Atoi(usual(u.Scheme))
	}
	ends := []engine.End{{Host: u.Hostname(), Port: port}}
	if u.Hostname() == amazonHost(p.Region, "") {
		ends = append(ends, engine.End{Host: amazonHost(p.Region, "dualstack."), Port: port})
	}
	return ends
}

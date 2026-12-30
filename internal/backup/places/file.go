package places

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/ids"
)

const (
	fileList   = "places.json"
	fileFound  = "places.found.json"
	version    = 1
	maxFile    = 1 << 20
	unfinished = "-tmp-"
	serverLen  = 8
)

type list struct {
	Version int     `json:"version"`
	Server  string  `json:"server"`
	Writer  string  `json:"writer"`
	Places  []Place `json:"-"`

	key engine.Secret
}

type listFile struct {
	list
	SSH    string      `json:"ssh"`
	Places []placeFile `json:"places"`
}

type placeFile struct {
	Place
	Key      string `json:"key,omitempty"`
	Password string `json:"password,omitempty"`
	Secret   string `json:"secret,omitempty"`

	Grant        string `json:"grant,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
}

func (l list) encode() ([]byte, error) {
	l.Version = version
	f := listFile{list: l, SSH: l.key.Open(), Places: []placeFile{}}
	for _, p := range l.Places {
		f.Places = append(f.Places, placeFile{p, p.Key.Open(), p.Password.Open(), p.Secret.Open(), p.Grant.Open(), p.ClientSecret.Open()})
	}
	return json.MarshalIndent(f, "", "  ")
}

// decode reads a list of this server or one out of a backup. One wrong place spoils it: half a list would look whole.
func decode(raw []byte) (list, error) {
	var f listFile
	if len(raw) > maxFile || json.Unmarshal(raw, &f) != nil || f.Version != version || len(f.Places) > Max ||
		!validServer(f.Server) || !ids.Valid(f.Writer, "") {
		return list{}, ErrFile
	}
	l := f.list
	l.key = engine.NewSecret(f.SSH)
	if _, err := publicLine(l.key); err != nil {
		return list{}, ErrFile
	}
	seen := map[string]bool{}
	for _, x := range f.Places {
		p := x.Place
		p.Key, p.Password, p.Secret = engine.NewSecret(x.Key), engine.NewSecret(x.Password), engine.NewSecret(x.Secret)
		p.Grant, p.ClientSecret = engine.NewSecret(x.Grant), engine.NewSecret(x.ClientSecret)
		if !ids.Valid(p.ID, "") || !validServer(p.Server) || seen[p.ID] || p.tidy() != nil || p.secrets() != nil || seen[p.spot()] {
			return list{}, ErrFile
		}
		seen[p.ID], seen[p.spot()] = true, true
		l.Places = append(l.Places, p)
	}
	return l, nil
}

func validServer(s string) bool {
	return len(s) == serverLen && ids.Valid(s+s, "")
}

func read(at string) (list, error) {
	raw, err := readSmall(at, maxFile)
	if errors.Is(err, fs.ErrNotExist) {
		return list{}, nil
	}
	if err != nil {
		return list{}, ErrFile
	}
	return decode(raw)
}

func readSmall(at string, limit int64) ([]byte, error) {
	f, err := os.OpenFile(at, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, ErrFile
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(raw)) > limit {
		err = ErrFile
	}
	return raw, err
}

// sweep removes what a write that was cut left beside a list: it may hold secrets.
func sweep(dir string) {
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if strings.HasPrefix(f.Name(), fileList+unfinished) || strings.HasPrefix(f.Name(), fileFound+unfinished) {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}

// put lets a file appear whole, and on the disk before it is answered.
func put(at string, raw []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(at), filepath.Base(at)+unfinished)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), at)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return syncDir(filepath.Dir(at))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

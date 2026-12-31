package packs

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	doAdd    = "add"
	doUpdate = "update"
	doBack   = "back"

	kindWork   = "work"
	kindBefore = "before"
	kindJoin   = "join"
	// kindGone is what a server app was of when it left. One that was put away may come back.
	kindGone = "gone"

	inPack = "pack/"
	inLand = "land/"

	maxKept = 64 << 20
)

// job is a yes of the owner on its way. It has all it needs, so that a source that changes meanwhile changes nothing.
type job struct {
	Do         string          `json:"do"`
	Source     string          `json:"source"`
	SourceName string          `json:"sourceName"`
	Header     packfile.Header `json:"header"`
	Digest     string          `json:"digest"`
	Commit     string          `json:"commit"`
	CanHash    string          `json:"canHash"`
	Slots      []string        `json:"slots,omitempty"`
	Delete     []string        `json:"delete,omitempty"`
	Settings   map[string]any  `json:"settings,omitempty"`
	Fresh      bool            `json:"fresh,omitempty"`
	Skipped    []string        `json:"skipped,omitempty"`
	// Mine are the sums of the files of the owner at the yes, by path.
	Mine map[string]string `json:"mine,omitempty"`
	// Served and Landed are the halves that are done, Settled says that the version counts as installed.
	Served  bool `json:"served,omitempty"`
	Landed  bool `json:"landed,omitempty"`
	Settled bool `json:"settled,omitempty"`
	// Away says that the server app was put away or removed, so only the code of the pack is updated.
	Away bool `json:"away,omitempty"`

	pack map[string]string
	land map[string]string
}

// before is what an update replaced.
type before struct {
	Row db.Pack `json:"row"`
	// Landed are the sums of the files the update left, by path.
	Landed map[string]string `json:"landed,omitempty"`

	pack map[string]string
	mine map[string]string
}

type joining struct {
	Chat   string `json:"chat"`
	Digest string `json:"digest"`
	Mine   string `json:"mine"`
}

func packed(parts map[string]map[string]string) ([]byte, error) {
	all := map[string][]byte{}
	for at, files := range parts {
		for p, s := range files {
			all[at+p] = []byte(s)
		}
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if err := json.NewEncoder(z).Encode(all); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func unpacked(b []byte) (pack, land map[string]string, err error) {
	pack, land = map[string]string{}, map[string]string{}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, nil, err
	}
	all := map[string][]byte{}
	if err := json.NewDecoder(io.LimitReader(z, maxKept)).Decode(&all); err != nil {
		return nil, nil, err
	}
	for p, s := range all {
		if at, ok := strings.CutPrefix(p, inPack); ok {
			pack[at] = string(s)
		} else if at, ok := strings.CutPrefix(p, inLand); ok {
			land[at] = string(s)
		}
	}
	return pack, land, nil
}

func (s *Service) row(ctx context.Context, id string) (*db.Pack, error) {
	r, err := s.o.Store.Q.PackGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func headerOf(r db.Pack) packfile.Header {
	var h packfile.Header
	_ = json.Unmarshal([]byte(r.Header), &h)
	h.ID = r.ID
	return h
}

func (s *Service) record(ctx context.Context, pack, kind string, about any) (pk, land map[string]string, ok bool, err error) {
	r, err := s.o.Store.Q.PackWorkGet(ctx, db.PackWorkGetParams{Pack: pack, Kind: kind})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(r.About), about)
	}
	if err != nil {
		return nil, nil, false, err
	}
	pk, land, err = unpacked(r.Files)
	return pk, land, err == nil, err
}

func (s *Service) work(ctx context.Context, id string) (*job, error) {
	var j job
	var ok bool
	var err error
	if j.pack, j.land, ok, err = s.record(ctx, id, kindWork, &j); err != nil || !ok {
		return nil, err
	}
	return &j, nil
}

func (s *Service) earlier(ctx context.Context, id string) (*before, error) {
	var b before
	var ok bool
	var err error
	if b.pack, b.mine, ok, err = s.record(ctx, id, kindBefore, &b); err != nil || !ok {
		return nil, err
	}
	return &b, nil
}

func (s *Service) joining(ctx context.Context, id string) (*joining, error) {
	var j joining
	_, _, ok, err := s.record(ctx, id, kindJoin, &j)
	if err != nil || !ok {
		return nil, err
	}
	return &j, nil
}

func keep(ctx context.Context, q *db.Queries, id, kind string, about any, pack, land map[string]string) error {
	a, err := json.Marshal(about)
	if err != nil {
		return err
	}
	files, err := packed(map[string]map[string]string{inPack: pack, inLand: land})
	if err != nil {
		return err
	}
	return q.PackWorkPut(ctx, db.PackWorkPutParams{Pack: id, Kind: kind, About: string(a), Files: files})
}

func (s *Service) note(ctx context.Context, id string, j *job) error {
	a, err := json.Marshal(j)
	if err != nil {
		return err
	}
	_, err = s.o.Store.Q.PackWorkAboutSet(ctx, db.PackWorkAboutSetParams{About: string(a), Pack: id, Kind: kindWork})
	return err
}

func texts(files map[string][]byte) map[string]string {
	out := make(map[string]string, len(files))
	for p, b := range files {
		out[p] = string(b)
	}
	return out
}

// filesOf are the files of a pack as they are installed.
func filesOf(id string, files map[string]string) map[string]string {
	all := raw(files)
	h, _ := packfile.Parse(id, all[packfile.File])
	in, _ := packfile.Installed(h, all)
	return texts(in)
}

func raw(files map[string]string) map[string][]byte {
	out := make(map[string][]byte, len(files))
	for p, s := range files {
		out[p] = []byte(s)
	}
	return out
}

func takesOf(files map[string]string) map[string]string {
	out := map[string]string{}
	for p, s := range files {
		if at, ok := strings.CutPrefix(p, packfile.TakesFolder+"/"); ok {
			out[at] = s
		}
	}
	return out
}

func sums(files map[string]string) map[string]string {
	out := make(map[string]string, len(files))
	for p, text := range files {
		out[p] = sum(text)
	}
	return out
}

func (j *job) skipped(step string) bool { return slices.Contains(j.Skipped, step) }

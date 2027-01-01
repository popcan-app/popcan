package runtest

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

var _ run.Data = (*Fake)(nil)

// ownData is what owners put into the own folders of their apps, and what is on its way there.
type ownData struct {
	files   map[string][]byte
	uploads map[string]*sending
}

type sending struct {
	run.DataOrder
	got []byte
}

func (f *Fake) Data(ctx context.Context, app string, placement int64, o run.DataOrder) (run.DataAnswer, error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return run.DataAnswer{}, err
	}
	defer leave()
	if o.Check() != nil {
		return run.DataAnswer{}, run.ErrInvalid
	}
	if _, err := f.find(app, placement); err != nil {
		return run.DataAnswer{}, err
	}
	if err := f.ready(f.seats[app]); err != nil {
		return run.DataAnswer{}, err
	}
	d := f.own[app]
	if d == nil {
		d = &ownData{files: map[string][]byte{}, uploads: map[string]*sending{}}
		f.own[app] = d
	}
	if o.Do == run.DataList {
		return d.list(o.Path)
	}
	_, there := d.files[o.Path]
	if o.Do == run.DataBegin {
		if there && !o.Over {
			return run.DataAnswer{}, run.ErrThere
		}
		d.uploads[o.ID] = &sending{DataOrder: o}
	}
	u := d.uploads[o.ID]
	if u == nil {
		return run.DataAnswer{}, run.ErrNotFound
	}
	switch o.Do {
	case run.DataPart:
		if n := len(u.got); o.At+int64(len(o.Part)) != int64(n) || len(o.Part) == 0 {
			if o.At != int64(n) || o.At+int64(len(o.Part)) > u.Size {
				return run.DataAnswer{}, run.ErrPart
			}
			u.got = append(u.got, o.Part...)
		}
	case run.DataFinish:
		if int64(len(u.got)) != u.Size {
			return run.DataAnswer{}, run.ErrPart
		}
		if _, there := d.files[u.Path]; there && !u.Over {
			return run.DataAnswer{}, run.ErrThere
		}
		d.files[u.Path] = u.got
		delete(d.uploads, o.ID)
		return d.list(path.Dir(u.Path))
	case run.DataDrop:
		delete(d.uploads, o.ID)
	}
	return run.DataAnswer{Path: u.Path, Size: u.Size, Done: int64(len(u.got))}, nil
}

func (d *ownData) list(dir string) (run.DataAnswer, error) {
	out := run.DataAnswer{Path: dir, Free: 1 << 40, Entries: []run.DataEntry{}}
	for name, b := range d.files {
		rest := name
		if dir != "." {
			var in bool
			if rest, in = strings.CutPrefix(name, dir+"/"); !in {
				continue
			}
		}
		top, _, deep := strings.Cut(rest, "/")
		e := run.DataEntry{Name: top, Folder: deep, Size: int64(len(b))}
		if deep {
			e.Size = 0
		}
		if !slices.Contains(out.Entries, e) {
			out.Entries = append(out.Entries, e)
		}
	}
	slices.SortFunc(out.Entries, func(a, b run.DataEntry) int { return strings.Compare(a.Name, b.Name) })
	if len(out.Entries) == 0 && dir != "." {
		return run.DataAnswer{}, run.ErrNotFound
	}
	return out, nil
}

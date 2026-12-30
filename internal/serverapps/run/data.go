package run

import (
	"context"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// DataDo is one thing to do in the own folder of an app.
type DataDo string

const (
	DataList DataDo = "list"
	// DataBegin takes a new upload, DataState says how far it is, DataPart adds to it, DataFinish gives it its name, and
	// DataDrop forgets it.
	DataBegin  DataDo = "begin"
	DataState  DataDo = "state"
	DataPart   DataDo = "part"
	DataFinish DataDo = "finish"
	DataDrop   DataDo = "drop"
)

const (
	// MaxDataPart is the largest part a runtime takes at once.
	MaxDataPart = 16 << 20
	MaxDataPath = 1000
	// MaxDataNames is how much of a folder is listed.
	MaxDataNames = 1000
)

type DataOrder struct {
	Do DataDo `json:"do"`
	// Path is in the own folder of the app, for list "." too.
	Path string `json:"path,omitempty"`
	ID   string `json:"id,omitempty"`
	Size int64  `json:"size,omitempty"`
	Over bool   `json:"over,omitempty"`
	At   int64  `json:"at,omitempty"`
	Part []byte `json:"part,omitempty"`
}

type DataEntry struct {
	Name   string `json:"name"`
	Folder bool   `json:"folder,omitempty"`
	Size   int64  `json:"size"`
	At     int64  `json:"at"`
}

// DataAnswer has the upload it is about, or a folder with what is in it.
type DataAnswer struct {
	Path    string      `json:"path"`
	Size    int64       `json:"size,omitempty"`
	Done    int64       `json:"done,omitempty"`
	Entries []DataEntry `json:"entries,omitempty"`
	More    bool        `json:"more,omitempty"`
	Free    int64       `json:"free,omitempty"`
}

// Data is what a Runtime can do in the own folder of an app for its owner. It follows no link, and an upload shows under
// its name only when it is whole. One nobody goes on with for a day is dropped.
type Data interface {
	Data(ctx context.Context, app string, placement int64, o DataOrder) (DataAnswer, error)
}

func DataOf(r Runtime) (Data, error) { return part[Data](r) }

// ValidDataPath takes a plain path in the own folder of an app, outside what Popcan keeps there itself.
func ValidDataPath(p string) bool {
	return p != "" && p != "." && p != ".." && len(p) <= MaxDataPath && utf8.ValidString(p) && path.Clean(p) == p && p[0] != '/' && !strings.HasPrefix(p, "../") &&
		p != spec.KeptDir && !strings.HasPrefix(p, spec.KeptDir+"/") && !strings.ContainsFunc(p, unicode.IsControl)
}

func ValidUpload(id string) bool {
	return len(id) == 26 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func (o DataOrder) Check() error {
	ok := o.Size >= 0 && o.At >= 0 && len(o.Part) <= MaxDataPart
	switch o.Do {
	case DataList:
		ok = ok && (o.Path == "." || ValidDataPath(o.Path)) && o.ID == ""
	case DataBegin:
		ok = ok && ValidDataPath(o.Path) && ValidUpload(o.ID)
	case DataState, DataPart, DataFinish, DataDrop:
		ok = ok && o.Path == "" && ValidUpload(o.ID)
	default:
		ok = false
	}
	if !ok || o.Do != DataBegin && (o.Size != 0 || o.Over) || o.Do != DataPart && (o.At != 0 || len(o.Part) > 0) {
		return ErrInvalid
	}
	return nil
}

func (a DataAnswer) Check() error {
	if a.Size < 0 || a.Done < 0 || a.Done > a.Size || a.Free < 0 || len(a.Entries) > MaxDataNames || len(a.Path) > MaxDataPath {
		return ErrInvalid
	}
	for _, e := range a.Entries {
		if e.Name == "" || strings.Contains(e.Name, "/") || e.Size < 0 {
			return ErrInvalid
		}
	}
	return nil
}

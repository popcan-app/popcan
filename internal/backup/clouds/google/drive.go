package google

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

const (
	top        = "Popcan"
	folderType = "application/vnd.google-apps.folder"
	fileType   = "application/octet-stream"
	pageSize   = 1000
	// atOnce is how many folders one question names; a question has a limit of length.
	atOnce   = 40
	idsAhead = 50
	maxNote  = 64 << 10
	// small is what goes up in one request.
	small = 4 << 20
	// maxPages keeps an answer without an end from filling the memory.
	maxPages = 2000
)

// drive knows folders by their ids. Google allows two folders and two files of one name, so a path may have several.
type drive struct {
	call    call.Caller
	account string

	mu      sync.Mutex
	folders map[string][]string
	ids     []string
	// making is held while a folder is made, so that two uploads do not make it twice.
	making sync.Mutex
}

func newDrive(c call.Caller) *drive { return &drive{call: c, folders: map[string][]string{}} }

type item struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Size    int64    `json:"size,string"`
	Parents []string `json:"parents"`
}

func quote(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// ask lists what a question finds, the oldest first.
func (d *drive) ask(ctx context.Context, q string) ([]item, error) {
	var out []item
	token := ""
	for range maxPages {
		v := url.Values{
			"q": {q + " and trashed = false"}, "fields": {"nextPageToken,files(id,name,size,parents)"}, "pageSize": {strconv.Itoa(pageSize)},
			"orderBy": {"createdTime"}, "spaces": {"drive"},
		}
		if token != "" {
			v.Set("pageToken", token)
		}
		var got struct {
			Next  string `json:"nextPageToken"`
			Files []item `json:"files"`
		}
		if err := d.call.JSON(ctx, get(filesAt+"?"+v.Encode()), &got); err != nil {
			return nil, err
		}
		out = append(out, got.Files...)
		if token = got.Next; token == "" {
			return out, nil
		}
	}
	return nil, engine.ErrPlaceGone
}

func below(parents []string) string {
	all := make([]string, 0, len(parents))
	for _, p := range parents {
		all = append(all, quote(p)+" in parents")
	}
	return "(" + strings.Join(all, " or ") + ")"
}

func (d *drive) known(path string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.folders[path]
}

func (d *drive) know(path string, ids []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.folders[path] = ids
}

// folder answers the ids of a path below Popcan's own folder, none when it is not there.
func (d *drive) folder(ctx context.Context, path string) ([]string, error) {
	if ids := d.known(path); len(ids) > 0 {
		return ids, nil
	}
	parents, name, err := []string{"root"}, top, error(nil)
	if path != "" {
		up, last := "", path
		if i := strings.LastIndexByte(path, '/'); i >= 0 {
			up, last = path[:i], path[i+1:]
		}
		if parents, err = d.folder(ctx, up); err != nil || len(parents) == 0 {
			return nil, err
		}
		name = last
	}
	got, err := d.ask(ctx, "name = "+quote(name)+" and mimeType = "+quote(folderType)+" and "+below(parents))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, f := range got {
		ids = append(ids, f.ID)
	}
	if len(ids) > 0 {
		d.know(path, ids)
	}
	return ids, nil
}

// folderMade answers where to write.
func (d *drive) folderMade(ctx context.Context, path string) (string, error) {
	if ids := d.known(path); len(ids) > 0 {
		return ids[0], nil
	}
	d.making.Lock()
	defer d.making.Unlock()
	return d.make(ctx, path)
}

func (d *drive) make(ctx context.Context, path string) (string, error) {
	if ids, err := d.folder(ctx, path); err != nil || len(ids) > 0 {
		return append(ids, "")[0], err
	}
	parent, name := "root", top
	if path != "" {
		up, last := "", path
		if i := strings.LastIndexByte(path, '/'); i >= 0 {
			up, last = path[:i], path[i+1:]
		}
		var err error
		if parent, err = d.make(ctx, up); err != nil {
			return "", err
		}
		name = last
	}
	id, err := d.newID(ctx)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(map[string]any{"id": id, "name": name, "mimeType": folderType, "parents": []string{parent}})
	if err := d.call.JSON(ctx, send(http.MethodPost, filesAt+"?fields=id", "application/json", raw), nil); err != nil && !errors.Is(err, errThere) {
		return "", err
	}
	d.know(path, []string{id})
	return id, nil
}

func send(method, at, kind string, raw []byte) call.Request {
	return func(ctx context.Context) (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, method, at, bytes.NewReader(raw))
		if err == nil {
			r.Header.Set("Content-Type", kind)
		}
		return r, err
	}
}

// newID is one of Google's, asked for before an upload: the same one sent twice makes one file.
func (d *drive) newID(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.ids) == 0 {
		var got struct {
			IDs []string `json:"ids"`
		}
		if err := d.call.JSON(ctx, get(filesAt+"/generateIds?space=drive&count="+strconv.Itoa(idsAhead)), &got); err != nil {
			return "", err
		}
		if d.ids = got.IDs; len(d.ids) == 0 {
			return "", engine.ErrPlaceGone
		}
	}
	id := d.ids[0]
	d.ids = d.ids[1:]
	return id, nil
}

func (d *drive) Folders(ctx context.Context, folder string) ([]string, error) {
	ids, err := d.folder(ctx, folder)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	got, err := d.ask(ctx, "mimeType = "+quote(folderType)+" and "+below(ids))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range got {
		if !slices.Contains(out, f.Name) {
			out = append(out, f.Name)
		}
	}
	return out, nil
}

func (d *drive) note(ctx context.Context, name string) ([]item, error) {
	ids, err := d.folder(ctx, "")
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return d.ask(ctx, "name = "+quote(name)+" and mimeType != "+quote(folderType)+" and "+below(ids))
}

func (d *drive) Note(ctx context.Context, name string) ([]byte, error) {
	got, err := d.note(ctx, name)
	if err != nil || len(got) == 0 {
		return nil, err
	}
	res, err := d.call.Do(ctx, get(filesAt+"/"+url.PathEscape(got[0].ID)+"?alt=media"))
	if errors.Is(err, engine.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxNote))
	if err != nil {
		return nil, engine.ErrPlaceGone
	}
	return raw, nil
}

func (d *drive) PutNote(ctx context.Context, name string, raw []byte) error {
	got, err := d.note(ctx, name)
	if err != nil {
		return err
	}
	if len(got) > 0 {
		return d.call.JSON(ctx, send(http.MethodPatch, uploadAt+"/"+url.PathEscape(got[0].ID)+"?uploadType=media&fields=id", "text/plain; charset=utf-8", raw), nil)
	}
	parent, err := d.folderMade(ctx, "")
	if err != nil {
		return err
	}
	id, err := d.newID(ctx)
	if err != nil {
		return err
	}
	return d.putSmall(ctx, meta{ID: id, Name: name, Parents: []string{parent}}, "text/plain; charset=utf-8", raw)
}

type meta struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Parents []string `json:"parents"`
}

// putSmall sends a file and its name in one request.
func (d *drive) putSmall(ctx context.Context, m meta, kind string, raw []byte) error {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	about, _ := json.Marshal(m)
	for _, part := range []struct {
		kind string
		raw  []byte
	}{{"application/json; charset=UTF-8", about}, {kind, raw}} {
		p, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {part.kind}})
		if err != nil {
			return err
		}
		_, _ = p.Write(part.raw)
	}
	_ = w.Close()
	err := d.call.JSON(ctx, send(http.MethodPost, uploadAt+"?uploadType=multipart&fields=id", "multipart/related; boundary="+w.Boundary(), b.Bytes()), nil)
	if errors.Is(err, errThere) {
		return nil
	}
	return err
}

func (d *drive) Area(_ context.Context, folder string) (rest.Files, error) {
	return &area{d: d, at: folder, files: map[string][]item{}, ids: map[string]string{}}, nil
}

var _ clouds.Drive = (*drive)(nil)

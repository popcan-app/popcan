package dropbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

const (
	small    = 4 << 20
	maxNote  = 64 << 10
	maxPages = 2000
)

type drive struct {
	call    call.Caller
	account string
	// writes has one place: Dropbox refuses two changes of one account at once.
	writes chan struct{}
}

func newDrive(c call.Caller) *drive { return &drive{call: c, writes: make(chan struct{}, 1)} }

func (d *drive) alone(ctx context.Context, do func() error) error {
	select {
	case d.writes <- struct{}{}:
		defer func() { <-d.writes }()
		return do()
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (d *drive) api(ctx context.Context, what string, in, out any) error {
	raw := []byte("null")
	if in != nil {
		raw, _ = json.Marshal(in)
	}
	return d.call.JSON(ctx, func(ctx context.Context) (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, apiAt+what, bytes.NewReader(raw))
		if err == nil {
			r.Header.Set("Content-Type", "application/json")
		}
		return r, err
	}, out)
}

func content(what string, arg any, body []byte) call.Request {
	raw, _ := json.Marshal(arg)
	return func(ctx context.Context) (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, contentAt+what, bytes.NewReader(body))
		if err == nil {
			r.Header.Set("Dropbox-Api-Arg", string(raw))
			r.Header.Set("Content-Type", "application/octet-stream")
		}
		return r, err
	}
}

type owner struct {
	ID   string `json:"account_id"`
	Mail string `json:"email"`
}

func (d *drive) who(ctx context.Context) (owner, error) {
	var got owner
	err := d.api(ctx, "users/get_current_account", nil, &got)
	if err == nil && got.ID == "" {
		err = engine.ErrPlaceGone
	}
	return got, err
}

func (d *drive) Knock(ctx context.Context) (clouds.Room, error) {
	who, err := d.who(ctx)
	if err != nil {
		return clouds.Room{}, err
	}
	if d.account != "" && who.ID != d.account {
		return clouds.Room{}, engine.ErrRefused
	}
	var got struct {
		Used int64 `json:"used"`
		Of   struct {
			Allocated int64 `json:"allocated"`
		} `json:"allocation"`
	}
	err = d.api(ctx, "users/get_space_usage", nil, &got)
	return clouds.Room{Used: got.Used, Total: got.Of.Allocated}, err
}

type entry struct {
	Tag  string `json:".tag"`
	Name string `json:"name"`
	Path string `json:"path_lower"`
	Size int64  `json:"size"`
}

// at is a path in Dropbox's form, where the top has an empty one.
func at(parts ...string) string {
	if p := path.Join(parts...); p != "" {
		return "/" + p
	}
	return ""
}

func (d *drive) list(ctx context.Context, folder string, deep bool) ([]entry, error) {
	var got struct {
		Entries []entry `json:"entries"`
		Cursor  string  `json:"cursor"`
		More    bool    `json:"has_more"`
	}
	err := d.api(ctx, "files/list_folder", map[string]any{"path": folder, "recursive": deep, "limit": 2000}, &got)
	if errors.Is(err, engine.ErrNotFound) {
		return nil, nil
	}
	out := got.Entries
	for range maxPages {
		if err != nil || !got.More {
			return out, err
		}
		cursor := got.Cursor
		got.Entries, got.More = nil, false
		err = d.api(ctx, "files/list_folder/continue", map[string]any{"cursor": cursor}, &got)
		out = append(out, got.Entries...)
	}
	return nil, engine.ErrPlaceGone
}

func (d *drive) Folders(ctx context.Context, folder string) ([]string, error) {
	got, err := d.list(ctx, at(folder), false)
	var out []string
	for _, e := range got {
		if e.Tag == "folder" {
			out = append(out, e.Name)
		}
	}
	return out, err
}

func (d *drive) Note(ctx context.Context, name string) ([]byte, error) {
	res, err := d.call.Do(ctx, content("files/download", map[string]string{"path": at(name)}, nil))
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
	return d.alone(ctx, func() error {
		return d.call.JSON(ctx, content("files/upload", commit{Path: at(name), Mode: "overwrite", Mute: true}, raw), nil)
	})
}

type commit struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	// Mute keeps the owner's computers from telling of every file.
	Mute bool `json:"mute"`
}

func (d *drive) Area(_ context.Context, folder string) (rest.Files, error) {
	return &area{d, folder}, nil
}

type area struct {
	d  *drive
	at string
}

func (a *area) List(ctx context.Context, folder string) ([]rest.File, error) {
	got, err := a.d.list(ctx, at(a.at, folder), folder == "data")
	if err != nil {
		return nil, err
	}
	out, top := make([]rest.File, 0, len(got)), strings.ToLower(at(a.at))+"/"
	for _, e := range got {
		if name, ok := strings.CutPrefix(e.Path, top); ok && e.Tag == "file" {
			out = append(out, rest.File{Name: name, Size: e.Size})
		}
	}
	return out, nil
}

func (a *area) Stat(ctx context.Context, name string) (rest.File, error) {
	var got entry
	if err := a.d.api(ctx, "files/get_metadata", map[string]string{"path": at(a.at, name)}, &got); err != nil {
		return rest.File{}, err
	}
	if got.Tag != "file" {
		return rest.File{}, engine.ErrNotFound
	}
	return rest.File{Name: name, Size: got.Size}, nil
}

func (a *area) Open(ctx context.Context, name string, offset, length int64) (io.ReadCloser, error) {
	res, err := a.d.call.Do(ctx, func(ctx context.Context) (*http.Request, error) { //nolint:bodyclose // its reader closes it
		r, err := content("files/download", map[string]string{"path": at(a.at, name)}, nil)(ctx)
		if part := call.Range(offset, length); err == nil && part != "" {
			r.Header.Set("Range", part)
		}
		return r, err
	})
	if err != nil {
		return nil, err
	}
	return call.Part(res.Body, res.StatusCode == http.StatusOK, offset, length)
}

func (a *area) Put(ctx context.Context, name string, size int64, from io.Reader) error {
	to := commit{Path: at(a.at, name), Mode: "add", Mute: true}
	var err error
	if size <= small {
		var raw []byte
		if raw, err = call.All(from, size); err != nil {
			return err
		}
		err = a.d.alone(ctx, func() error { return a.d.call.JSON(ctx, content("files/upload", to, raw), nil) })
	} else {
		err = a.d.large(ctx, to, size, from)
	}
	if !errors.Is(err, errThere) {
		return err
	}
	if got, err := a.Stat(ctx, name); err != nil || got.Size != size {
		return errors.Join(engine.ErrRefused, err)
	}
	return nil
}

type cursor struct {
	ID string `json:"session_id"`
	At int64  `json:"offset"`
}

// large sends pieces that change nothing in the account; only the end of it is a change.
func (d *drive) large(ctx context.Context, to commit, size int64, from io.Reader) error {
	var s struct {
		ID string `json:"session_id"`
	}
	if err := d.call.JSON(ctx, content("files/upload_session/start", map[string]bool{"close": false}, nil), &s); err != nil {
		return err
	}
	once := d.call
	once.Once = true
	add := func(ctx context.Context, c call.Caller, begin int64, piece []byte) (int64, error) {
		res, err := c.Do(ctx, content("files/upload_session/append_v2", map[string]any{"cursor": cursor{s.ID, begin}}, piece))
		if off, ok := errors.AsType[*behind](err); ok {
			return off.has, nil
		}
		if errors.Is(err, engine.ErrNotFound) {
			return 0, call.ErrAgain
		}
		if err != nil {
			return 0, err
		}
		return begin + int64(len(piece)), res.Body.Close()
	}
	var sent int64
	err := call.Upload{
		Size: size, Wait: d.call.Wait,
		Send: func(ctx context.Context, at int64, piece []byte) (int64, error) {
			sent = at
			return add(ctx, once, at, piece)
		},
		// Dropbox has no question for it, but answers a piece at the wrong place with the right one.
		Has: func(ctx context.Context) (int64, error) { return add(ctx, d.call, sent, nil) },
	}.Go(ctx, from)
	if err != nil {
		return err
	}
	return d.alone(ctx, func() error {
		err := d.call.JSON(ctx, content("files/upload_session/finish", map[string]any{"cursor": cursor{s.ID, size}, "commit": to}, nil), nil)
		if errors.Is(err, engine.ErrNotFound) {
			return call.ErrAgain
		}
		return err
	})
}

func (a *area) Remove(ctx context.Context, name string) error {
	return a.d.alone(ctx, func() error {
		err := a.d.api(ctx, "files/delete_v2", map[string]string{"path": at(a.at, name)}, nil)
		if errors.Is(err, engine.ErrNotFound) {
			return nil
		}
		return err
	})
}

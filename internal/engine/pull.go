package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

var (
	ErrFull     = errors.New("engine: no room for the image")
	ErrDownload = errors.New("engine: the image could not be downloaded")
)

// DownloadError is an ErrDownload with the words of the engine, for the log and for telling one trouble from another.
type DownloadError struct {
	// Status is that of the answer, 0 when the trouble came later.
	Status int
	Said   string
}

func (e *DownloadError) Error() string        { return ErrDownload.Error() }
func (e *DownloadError) Is(target error) bool { return target == ErrDownload }

// Fetched is how far a download is.
type Fetched struct {
	Bytes     int64
	Total     int64
	Unpacking bool
}

type pullLine struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  string `json:"error"`
	Detail struct {
		Current int64 `json:"current"`
		Total   int64 `json:"total"`
	} `json:"progressDetail"`
}

const maxLayers = 512

type layer struct {
	bytes, total, step int64
	done               bool
}

// here says that nothing of the layer is on its way. Podman tells a layer's bytes once a second and its end only after
// it was unpacked, so a layer whose rest is no more than two such steps counts as here.
func (l layer) here() bool {
	return l.done || l.total > 0 && l.total-l.bytes <= 2*l.step
}

type layers map[string]layer

func (l layers) add(m pullLine) {
	now, known := l[m.ID]
	if m.ID == "" || !known && len(l) >= maxLayers {
		return
	}
	switch m.Status {
	case "Pulling fs layer":
		now = layer{total: now.total}
	case "Downloading":
		at := max(m.Detail.Current, 0)
		step := at - now.bytes
		if step < 0 {
			step = at
		}
		now = layer{bytes: at, total: max(m.Detail.Total, at), step: step}
	case "Already exists", "Verifying Checksum", "Download complete", "Extracting", "Pull complete":
		now.bytes, now.done = now.total, true
	default:
		return
	}
	l[m.ID] = now
}

func (l layers) sum() Fetched {
	var out Fetched
	here := true
	for _, f := range l {
		out.Bytes, out.Total, here = out.Bytes+f.bytes, out.Total+f.total, here && f.here()
	}
	out.Unpacking = here && out.Total > 0
	return out
}

// Pull downloads an image. A name without a tag or digest would mean every tag of it.
func (e *Engine) Pull(ctx context.Context, ref string, said func(Fetched)) error {
	return e.pull(ctx, "/images/create", url.Values{"fromImage": {ref}}, said)
}

// PullQuietly is Pull at Podman, which then writes no line for each layer into the log of its machine.
func (e *Engine) PullQuietly(ctx context.Context, ref string, said func(Fetched)) error {
	if !e.Podman(ctx) {
		return e.Pull(ctx, ref, said)
	}
	return e.pull(ctx, "/libpod/images/pull", url.Values{"reference": {ref}, "compatMode": {"true"}}, said)
}

func (e *Engine) pull(ctx context.Context, path string, q url.Values, said func(Fetched)) error {
	failed, full, parts, last := "", false, layers{}, Fetched{}
	err := e.Stream(ctx, http.MethodPost, path, q, nil, func(line []byte) error {
		var m pullLine
		_ = json.Unmarshal(line, &m)
		if m.Error != "" {
			failed, full = m.Error, full || strings.Contains(m.Error, "no space left")
		}
		if parts.add(m); said != nil && parts.sum() != last {
			last = parts.sum()
			said(last)
		}
		return nil
	})
	switch {
	case full:
		return ErrFull
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil || failed != "":
		out := &DownloadError{Said: failed}
		if e, ok := errors.AsType[*Error](err); ok {
			out.Status, out.Said = e.Status, e.Message
		} else if errors.Is(err, ErrMissing) {
			out.Status = http.StatusNotFound
		}
		return out
	}
	return nil
}

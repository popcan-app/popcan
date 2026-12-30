package rest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	config   = "config"
	listType = "application/vnd.x.restic.rest.v2"
	maxPack  = 200 << 20
	maxNote  = 16 << 20
	maxLock  = 64 << 10
	// quiet is how long a request may move nothing.
	quiet = 5 * time.Minute
)

// most is how large an object of each folder may be.
var most = map[string]int64{"data": maxPack, "index": maxPack, "keys": maxLock, "locks": maxLock, "snapshots": maxNote}

var idForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

var errChanged = errors.New("rest: the object is not what its name says")

// Path is where an object lies below its area.
func Path(folder, id string) string {
	if folder == "data" {
		return folder + "/" + id[:2] + "/" + id
	}
	return folder + "/" + id
}

func (r *Run) serve(w http.ResponseWriter, q *http.Request, at string) {
	folder, id, inside := strings.Cut(at, "/")
	switch {
	case at == "" && q.Method == http.MethodPost && q.URL.RawQuery == "create=true":
		return
	case at == config:
		r.object(w, q, config, config, maxLock)
		return
	case !inside || most[folder] == 0:
	case id == "" && q.Method == http.MethodGet:
		r.list(w, q, folder)
		return
	case idForm.MatchString(id):
		r.object(w, q, Path(folder, id), id, most[folder])
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (r *Run) object(w http.ResponseWriter, q *http.Request, name, id string, limit int64) {
	switch q.Method {
	case http.MethodHead:
		f, err := r.files.Stat(q.Context(), name)
		if err != nil {
			r.fail(w, q, err)
			return
		}
		r.well()
		w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	case http.MethodGet:
		r.read(w, q, name)
	case http.MethodPost:
		r.add(w, q, name, id, limit)
	case http.MethodDelete:
		if err := r.files.Remove(q.Context(), name); err != nil && !errors.Is(err, engine.ErrNotFound) {
			r.fail(w, q, err)
			return
		}
		r.well()
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// status is what the program does with a failure: it ends with 401, 403, 404, 416 and 507, and tries again after 503.
func status(err error) int {
	switch {
	case errors.Is(err, engine.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, engine.ErrSignedOut):
		return http.StatusUnauthorized
	case errors.Is(err, engine.ErrRefused):
		return http.StatusForbidden
	case errors.Is(err, engine.ErrNoSpace):
		return http.StatusInsufficientStorage
	case errors.Is(err, engine.ErrDamaged):
		return http.StatusRequestedRangeNotSatisfiable
	}
	return http.StatusServiceUnavailable
}

func (r *Run) fail(w http.ResponseWriter, q *http.Request, err error) {
	code := status(err)
	if code != http.StatusNotFound && code != http.StatusRequestedRangeNotSatisfiable && q.Context().Err() == nil {
		r.saw(err)
	}
	w.WriteHeader(code)
}

type listed struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (r *Run) list(w http.ResponseWriter, q *http.Request, folder string) {
	files, err := r.files.List(q.Context(), folder)
	if err != nil && !errors.Is(err, engine.ErrNotFound) {
		r.fail(w, q, err)
		return
	}
	r.well()
	out, seen := []listed{}, map[string]bool{}
	for _, f := range files {
		id := f.Name[strings.LastIndexByte(f.Name, '/')+1:]
		if !idForm.MatchString(id) || f.Name != Path(folder, id) || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, listed{id, f.Size})
	}
	w.Header().Set("Content-Type", listType)
	_ = json.NewEncoder(w).Encode(out)
}

// part reads the one form of a range the program asks for. A length of 0 is all that follows.
func part(h string) (offset, length int64, ok bool) {
	if h == "" {
		return 0, 0, true
	}
	from, to, cut := strings.Cut(strings.TrimPrefix(h, "bytes="), "-")
	offset, err := strconv.ParseInt(from, 10, 64)
	if !cut || err != nil || offset < 0 || !strings.HasPrefix(h, "bytes=") {
		return 0, 0, false
	}
	if to == "" {
		return offset, 0, true
	}
	last, err := strconv.ParseInt(to, 10, 64)
	if err != nil || last < offset || last-offset >= maxPack {
		return 0, 0, false
	}
	return offset, last - offset + 1, true
}

func (r *Run) read(w http.ResponseWriter, q *http.Request, name string) {
	offset, length, ok := part(q.Header.Get("Range"))
	if !ok {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	body, err := r.files.Open(q.Context(), name, offset, length)
	if err != nil {
		r.fail(w, q, err)
		return
	}
	defer func() { _ = body.Close() }()
	w.Header().Set("Content-Type", "application/octet-stream")
	if length > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	}
	if q.Header.Get("Range") != "" {
		w.Header().Set("Content-Range", "bytes "+strconv.FormatInt(offset, 10)+"-"+strconv.FormatInt(offset+max(length, 1)-1, 10)+"/*")
		w.WriteHeader(http.StatusPartialContent)
	}
	from := io.Reader(body)
	if length > 0 {
		from = io.LimitReader(body, length)
	}
	n, err := io.Copy(moving{w, http.NewResponseController(w)}, from)
	if err == nil && length > 0 && n != length {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		if q.Context().Err() == nil {
			r.saw(engine.ErrPlaceGone)
		}
		panic(http.ErrAbortHandler) //nolint:forbidigo // half of a file must not end like a whole one
	}
	r.well()
}

// moving gives every write its own time.
type moving struct {
	w io.Writer
	c *http.ResponseController
}

func (m moving) Write(b []byte) (int, error) {
	_ = m.c.SetWriteDeadline(time.Now().Add(quiet))
	return m.w.Write(b)
}

func (r *Run) add(w http.ResponseWriter, q *http.Request, name, id string, limit int64) {
	switch {
	case q.ContentLength <= 0:
		w.WriteHeader(http.StatusLengthRequired)
		return
	case q.ContentLength > limit:
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if name == config {
		_, err := r.files.Stat(q.Context(), name)
		if err == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !errors.Is(err, engine.ErrNotFound) {
			r.fail(w, q, err)
			return
		}
	}
	body := &whole{r: q.Body, c: http.NewResponseController(w), left: q.ContentLength, sum: sha256.New()}
	if name != config {
		body.want = id
	}
	if err := r.files.Put(q.Context(), name, q.ContentLength, body); err != nil {
		if body.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.fail(w, q, err)
		return
	}
	r.well()
}

// whole holds the last byte back until all of it is what the name says.
type whole struct {
	r    io.Reader
	c    *http.ResponseController
	left int64
	sum  hash.Hash
	want string
	// err is a failure of what came from the program, not of where it goes.
	err error
}

func (b *whole) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	if b.left == 0 {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p = p[:min(int64(len(p)), max(b.left-1, 1))]
	_ = b.c.SetReadDeadline(time.Now().Add(quiet))
	n, err := b.r.Read(p)
	b.left -= int64(n)
	b.sum.Write(p[:n])
	switch {
	case b.left == 0:
		if b.want != "" && hex.EncodeToString(b.sum.Sum(nil)) != b.want {
			b.err = errChanged
			return 0, b.err
		}
		return n, nil
	case errors.Is(err, io.EOF):
		b.err = io.ErrUnexpectedEOF
	case err != nil:
		b.err = err
	}
	return n, b.err
}

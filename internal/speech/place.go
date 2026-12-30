package speech

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	wire "github.com/popcan-app/contracts/speech"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/speech/local"
)

// Permit says whether the owner's device may write down one use itself.
type Permit struct {
	Device bool        `json:"device" doc:"The device may do it"`
	Reason wire.Reason `json:"reason,omitempty" enum:"consent,key,here" doc:"Why not, the first that is true. consent: this may not be written down at all. key: the owner gave the work to a model by key. here: device and server are one machine, which the owner may overrule"`
}

type Permits struct {
	Chat  Permit `json:"chat"`
	Call  Permit `json:"call" doc:"The other side of a call"`
	Phone Permit `json:"phone" doc:"The sound of the phone"`
}

// Place is what the server leaves to the device that asks, and the files for it.
type Place struct {
	Here     bool                `json:"here" doc:"The request came to an address of this machine. It decides a place and gives no right"`
	Live     bool                `json:"live" doc:"The server sends the words of a phrase for the chat while it is being said"`
	Uses     Permits             `json:"uses"`
	Worker   *local.Asset        `json:"worker,omitempty" doc:"The script of the worker; absent while programs is empty"`
	Programs []local.Build       `json:"programs" doc:"The best first; empty while this version of the program brings none"`
	Models   []local.DeviceModel `json:"models" doc:"Those of the languages the owner has"`
}

// Files is the speech on this server as far as a device can do its work.
type Files interface {
	Offered() local.Offered
	// OpenOffered opens a file of Offered and of nothing else.
	OpenOffered(sha256 string) (*os.File, string, error)
}

// Uses says what may be written down now, wherever that happens.
type Uses interface {
	// MayCall is about calls in general, MayHearCall about the call this session has or hears now.
	MayCall(ctx context.Context) bool
	MayHearCall(ctx context.Context, session string) bool
	MayPhone(ctx context.Context) bool
}

// here says whether an address names the machine it is asked on. Whoever asks chooses it, so no right may follow from it.
func here(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// RegisterPlace adds what a device needs to write speech down itself. used is told that one did.
func RegisterPlace(s *api.Server, v *Service, f Files, used func()) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/speech" + path, Summary: summary + " (owner only)", Tags: []string{"Speech"}}
	}
	api.Register(s, op("speech-place", http.MethodGet, "/place", "What the server leaves to this device to write down itself, and the files for it"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Place }, error) {
			p, err := v.Place(ctx, f, api.RequestFrom(ctx).Host)
			if err != nil {
				return nil, api.Fail(err, "storage failure")
			}
			return &struct{ Body Place }{Body: p}, nil
		})
	api.Register(s, op("speech-place-used", http.MethodPost, "/place/used", "Note that this device wrote speech down today; statistics keep a yes for the day and nothing else"),
		func(context.Context, *struct{}) (*struct{}, error) {
			used()
			return nil, nil
		})
	h := s.Raw("", func(w http.ResponseWriter, r *http.Request) { serveOffered(w, r, f) })
	s.Mux.Handle("GET "+wire.PathFiles+"{sha256}", h)
	s.Mux.Handle("HEAD "+wire.PathFiles+"{sha256}", h)
}

const (
	workerPolicy = "default-src 'none'; script-src 'wasm-unsafe-eval'"
	filePolicy   = "default-src 'none'; sandbox"
)

func serveOffered(w http.ResponseWriter, r *http.Request, f Files) {
	sum := r.PathValue("sha256")
	file, kind, err := f.OpenOffered(sum)
	switch {
	case errors.Is(err, local.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
		return
	case err != nil:
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = file.Close() }()
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", filePolicy)
	if kind == local.TypeWorker {
		h.Set("Content-Security-Policy", workerPolicy)
	}
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("ETag", `"`+sum+`"`)
	http.ServeContent(w, r, "", time.Time{}, file)
}

// Place says what the device that asked at host may do itself.
func (v *Service) Place(ctx context.Context, f Files, host string) (Place, error) {
	return Place{}, nil
}

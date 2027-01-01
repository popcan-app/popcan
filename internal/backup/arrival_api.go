package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/backup/export"
)

const (
	arrivalPath = "/api/v1/session/setup/restore"
	// TokenHeader holds the setup link's token where the body is a piece of a file.
	TokenHeader = "X-Popcan-Setup"
	oneRead     = time.Minute
)

// Arrivals is what a server without an owner does with a backup of another one.
type Arrivals interface {
	Arrival(ctx context.Context) BackupArrival
	StartUpload(ctx context.Context, name string, size int64) (BackupArrival, error)
	Upload(ctx context.Context, from int64, r io.Reader) (BackupUpload, error)
	UseFile(ctx context.Context, name string) (BackupArrival, error)
	LookPlace(ctx context.Context, host string, port int) (BackupHost, error)
	UsePlace(ctx context.Context, in BackupPlaceInput) (BackupArrival, error)
	SignIns
	OpenArrival(ctx context.Context, key string) (BackupArrival, error)
	ShowArrival(ctx context.Context, id string) (BackupLeftFacts, error)
	TakeArrival(ctx context.Context, id string, phone bool) (BackupArrival, error)
	ArrivalReady() bool
	StopArrival(ctx context.Context, keep bool) error
}

type ArrivalOptions struct {
	// Check refuses every token but the one of a setup link, and that one too as soon as there is an owner.
	Check func(ctx context.Context, token string) error
	// CanRestart says whether something starts the server again after Restart.
	CanRestart func(ctx context.Context) bool
	Restart    func()
	// Disks are the connected disks of a Popcan.
	Disks func(ctx context.Context) ([]ArrivalDisk, error)
	// Opened is told where the page is open once a backup began to come in, so that it still opens after the restart.
	Opened func(page string)
}

type ArrivalToken struct {
	Token string `json:"token" maxLength:"128" doc:"Of the setup link"`
}

func (t ArrivalToken) token() string { return t.Token }

type ArrivalView struct {
	BackupArrival
	CanRestart bool `json:"canRestart" doc:"The server can restart itself; otherwise somebody restarts it by hand"`
}

// ArrivalDisk is a connected disk on which a Popcan kept something.
type ArrivalDisk struct {
	ID     string `json:"id"`
	Model  string `json:"model" doc:"The maker and the model in the words of the drive"`
	Serial string `json:"serial"`
	Size   int64  `json:"size"`
}

type ArrivalDisks struct {
	Items []ArrivalDisk `json:"items"`
}

type ArrivalFile struct {
	ArrivalToken
	Name string `json:"name" maxLength:"120"`
	Size int64  `json:"size,omitempty" minimum:"0" doc:"Only to upload it"`
}

type ArrivalHost struct {
	ArrivalToken
	Host string `json:"host" maxLength:"255"`
	Port int    `json:"port,omitempty" minimum:"0" maximum:"65535"`
}

type ArrivalPlace struct {
	ArrivalToken
	Place BackupPlaceInput `json:"place"`
}

type ArrivalKey struct {
	ArrivalToken
	Key string `json:"key" maxLength:"200"`
}

type ArrivalChoice struct {
	ArrivalToken
	ID string `json:"id" maxLength:"40"`
}

type ArrivalSignIn struct {
	ArrivalToken
	BackupSignInStart
}

type ArrivalCode struct {
	ArrivalChoice
	Code string `json:"code" maxLength:"2048"`
}

type ArrivalStart struct {
	ArrivalChoice
	Phone bool `json:"phone,omitempty" doc:"The phone too"`
}

type ArrivalStop struct {
	ArrivalToken
	Keep bool `json:"keep,omitempty" doc:"A file that came stays and waits for its key again"`
}

// RegisterArrival offers all of it to who holds the setup link, and to nobody when there is an owner.
func RegisterArrival(s *api.Server, own Arrivals, o ArrivalOptions) {
	view := func(ctx context.Context, x BackupArrival, err error) (*ownBody[ArrivalView], error) {
		return answer(ArrivalView{x, o.CanRestart(ctx)}, err)
	}
	arrivalRoute(s, o, "setup-restore-get", "", "How far a backup of another server is, before there is an owner (setup link)", func(ctx context.Context, _ ArrivalToken) (*ownBody[ArrivalView], error) {
		return view(ctx, own.Arrival(ctx), nil)
	})
	arrivalRoute(s, o, "setup-restore-upload", "/upload", "Begin to upload a file of another server, or go on with the same one (setup link)", func(ctx context.Context, in ArrivalFile) (*ownBody[ArrivalView], error) {
		x, err := own.StartUpload(ctx, in.Name, in.Size)
		return view(ctx, x, err)
	})
	arrivalRoute(s, o, "setup-restore-file", "/file", "Use a file somebody put into the folder backups by hand (setup link)", func(ctx context.Context, in ArrivalFile) (*ownBody[ArrivalView], error) {
		x, err := own.UseFile(ctx, in.Name)
		return view(ctx, x, err)
	})
	arrivalRoute(s, o, "setup-restore-look", "/look", "Ask an SFTP server for its host key, to compare it before the password is sent (setup link)", func(ctx context.Context, in ArrivalHost) (*ownBody[BackupHost], error) {
		return answer(own.LookPlace(ctx, in.Host, in.Port))
	})
	arrivalRoute(s, o, "setup-restore-place", "/place", "Look for backups in a place, writing nothing there (setup link)", func(ctx context.Context, in ArrivalPlace) (*ownBody[ArrivalView], error) {
		x, err := own.UsePlace(ctx, in.Place)
		return view(ctx, x, err)
	})
	arrivalRoute(s, o, "setup-restore-disks", "/disks", "The connected disks of a Popcan, on which backups may lie (setup link)", func(ctx context.Context, _ ArrivalToken) (*ownBody[ArrivalDisks], error) {
		out := ArrivalDisks{Items: []ArrivalDisk{}}
		if o.Disks == nil {
			return answer(out, nil)
		}
		all, err := o.Disks(ctx)
		out.Items = append(out.Items, all...)
		return answer(out, err)
	})
	arrivalRoute(s, o, "setup-restore-clouds", "/clouds", "The clouds the owner can sign in to (setup link)", func(ctx context.Context, _ ArrivalToken) (*ownBody[BackupClouds], error) {
		return answer(own.Clouds(ctx))
	})
	arrivalRoute(s, o, "setup-restore-sign-in", "/sign-in", "Begin to sign in to a cloud with backups of another server (setup link)", func(ctx context.Context, in ArrivalSignIn) (*ownBody[BackupSignIn], error) {
		return answer(own.StartSignIn(ctx, in.BackupSignInStart))
	})
	arrivalRoute(s, o, "setup-restore-sign-in-get", "/sign-in-get", "How a sign-in to a cloud stands (setup link)", func(ctx context.Context, in ArrivalChoice) (*ownBody[BackupSignIn], error) {
		return answer(own.SignIn(ctx, in.ID))
	})
	arrivalRoute(s, o, "setup-restore-sign-in-code", "/sign-in-code", "Give the code the cloud showed (setup link)", func(ctx context.Context, in ArrivalCode) (*ownBody[BackupSignIn], error) {
		return answer(own.SignInCode(ctx, in.ID, in.Code))
	})
	arrivalRoute(s, o, "setup-restore-key", "/key", "Open what was found with the backup key and list it (setup link)", func(ctx context.Context, in ArrivalKey) (*ownBody[ArrivalView], error) {
		x, err := own.OpenArrival(ctx, in.Key)
		return view(ctx, x, err)
	})
	arrivalRoute(s, o, "setup-restore-show", "/show", "What is in one of the backups found (setup link)", func(ctx context.Context, in ArrivalChoice) (*ownBody[BackupLeftFacts], error) {
		return answer(own.ShowArrival(ctx, in.ID))
	})
	arrivalRoute(s, o, "setup-restore-start", "/start", "Bring a backup here; it takes its place at the next restart (setup link)", func(ctx context.Context, in ArrivalStart) (*ownBody[ArrivalView], error) {
		x, err := own.TakeArrival(ctx, in.ID, in.Phone)
		if err == nil && o.Opened != nil {
			o.Opened(api.RequestFrom(ctx).Page)
		}
		return view(ctx, x, err)
	})
	arrivalRoute(s, o, "setup-restore-restart", "/restart", "Restart into the backup that waits (setup link)", func(ctx context.Context, _ ArrivalToken) (*none, error) {
		switch {
		case !own.ArrivalReady():
			return nil, ownErr(ErrNotDone)
		case !o.CanRestart(ctx):
			return nil, api.Coded(http.StatusConflict, "by-hand", "restart Popcan by hand")
		}
		time.AfterFunc(time.Second, o.Restart)
		return &none{}, nil
	})
	arrivalRoute(s, o, "setup-restore-stop", "/stop", "End what goes on, and forget all that came of another server unless it is to be kept (setup link)", func(ctx context.Context, in ArrivalStop) (*none, error) {
		return &none{}, ownErr(own.StopArrival(ctx, in.Keep))
	})

	up := api.Public(op("setup-restore-piece", http.MethodPut, arrivalPath+"/upload", "Add a piece of at most 64 MiB to the upload. 409 with the present length when it does not begin there (setup link)", ""))
	up.Parameters = []*huma.Param{
		{Name: TokenHeader, In: "header", Required: true, Schema: &huma.Schema{Type: "string", MaxLength: new(128)}},
		{Name: "from", In: "query", Required: true, Schema: &huma.Schema{Type: "integer", Format: "int64"}},
	}
	up.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/octet-stream": {}}}
	up.Responses = map[string]*huma.Response{"200": {Description: "How much is here", Content: map[string]*huma.MediaType{"application/json": {}}}}
	s.API.OpenAPI().AddOperation(&up)
	s.Mux.HandleFunc("PUT "+arrivalPath+"/upload", func(w http.ResponseWriter, r *http.Request) {
		if o.Check(r.Context(), r.Header.Get(TokenHeader)) != nil {
			http.Error(w, "this link does not work", http.StatusForbidden)
			return
		}
		from, err := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		if err != nil || from < 0 {
			http.Error(w, "invalid request", http.StatusUnprocessableEntity)
			return
		}
		got, err := own.Upload(r.Context(), from, patient{r.Body, http.NewResponseController(w)})
		code := http.StatusOK
		switch {
		case err == nil:
		case errors.Is(err, ErrOffset), errors.Is(err, ErrBusy):
			code = http.StatusConflict
		case errors.Is(err, ErrNotFound):
			code = http.StatusNotFound
		case errors.Is(err, export.ErrOther):
			code = http.StatusUnsupportedMediaType
		case TroubleOf(err) == TroubleNoSpace:
			code = http.StatusInsufficientStorage
		default:
			code = http.StatusInternalServerError
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(got)
	})
}

// patient waits a minute for each read, not for the whole piece.
type patient struct {
	r io.Reader
	c *http.ResponseController
}

func (p patient) Read(b []byte) (int, error) {
	_ = p.c.SetReadDeadline(time.Now().Add(oneRead))
	return p.r.Read(b)
}

func arrivalRoute[B interface{ token() string }, O any](s *api.Server, o ArrivalOptions, id, path, summary string, h func(context.Context, B) (*O, error)) {
	api.Register(s, api.Public(op(id, http.MethodPost, arrivalPath+path, summary, "")), func(ctx context.Context, in *struct{ Body B }) (*O, error) {
		if err := o.Check(ctx, in.Body.token()); err != nil {
			return nil, api.Err(err)
		}
		return h(ctx, in.Body)
	})
}

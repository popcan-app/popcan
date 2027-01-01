package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/errtext"
)

const (
	SessionCookie = "popcan_session"
	CSRFHeader    = "X-Popcan"
	Version       = "1"
)

type ctxKey int

const (
	principalKey ctxKey = iota
	requestKey
	forwardedKey
)

type Request struct {
	Host      string
	Secure    bool
	UserAgent string
	// Session is the token of the owner's session, or of the member's where one got in.
	Session string
	// Page is the address of the page that asks, as its browser gives it, or nothing.
	Page string
	// Visitor is who asks, for counting only: an IPv4 address or an IPv6 /64.
	Visitor string
}

func (r Request) Origin() string {
	if r.Secure {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// OriginOf is the address r came to.
func OriginOf(r *http.Request) string { return Request{Host: r.Host, Secure: secure(r)}.Origin() }

func (r Request) RP() auth.RP {
	host := r.Host
	if i := strings.LastIndexByte(host, ':'); i > 0 && !strings.Contains(host[i:], "]") {
		host = host[:i]
	}
	return auth.RP{ID: strings.Trim(host, "[]"), Origin: r.Origin()}
}

func WithPrincipal(ctx context.Context, p auth.Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

func PrincipalFrom(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(principalKey).(auth.Principal)
	return p, ok
}

func WithRequest(ctx context.Context, r Request) context.Context {
	return context.WithValue(ctx, requestKey, r)
}

func RequestFrom(ctx context.Context) Request {
	r, _ := ctx.Value(requestKey).(Request)
	return r
}

type Authenticator interface {
	Authenticate(ctx context.Context, token string) (auth.Principal, error)
}

type Event struct {
	Principal auth.Principal
	Operation string
	Target    string
	Status    int
}

type Server struct {
	Mux     *Mux
	API     huma.API
	auth    Authenticator
	members MemberSignIns
	observe []func(ctx context.Context, e Event)
	hide    func([]byte) []byte
	protect Protection
	limit   Limit
	rawMu   sync.Mutex
	raws    map[*rawCall]struct{}
	log     *slog.Logger

	prefixMu sync.Mutex
	prefixes map[string]string
}

func (s *Server) PrefixSchemas(pkgPath, prefix string) {
	s.prefixMu.Lock()
	s.prefixes[pkgPath] = prefix
	s.prefixMu.Unlock()
}

func (s *Server) schemaName(t reflect.Type, hint string) string {
	name := huma.DefaultSchemaNamer(t, hint)
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	s.prefixMu.Lock()
	defer s.prefixMu.Unlock()
	if p, ok := s.prefixes[t.PkgPath()]; ok && t.Name() != "" {
		return p + name
	}
	return name
}

func init() { huma.DefaultArrayNullable = false }

func New(a Authenticator) *Server {
	mux := &Mux{ServeMux: http.NewServeMux()}
	cfg := huma.DefaultConfig("Popcan API", Version)
	cfg.Info.Description = "The API of a Popcan server. The web panel, the CLI and scripts use it."
	cfg.OpenAPIPath = "/api/openapi"
	cfg.DocsPath = ""
	cfg.SchemasPath = "/api/schemas"
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"session": {Type: "apiKey", In: "cookie", Name: SessionCookie},
		"bearer":  {Type: "http", Scheme: "bearer"},
		"member":  {Type: "apiKey", In: "cookie", Name: MemberCookie},
	}
	cfg.CreateHooks = nil
	s := &Server{Mux: mux, auth: a, prefixes: map[string]string{}, log: slog.Default()}
	cfg.Transformers = append(cfg.Transformers, s.hideFrom)
	cfg.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", s.schemaName)
	h := humago.New(mux, cfg)
	s.API = h
	h.UseMiddleware(s.middleware)
	return s
}

// Hide is applied to every JSON answer that does not go to the owner's own session.
func (s *Server) Hide(f func([]byte) []byte) { s.hide = f }

// Masked is what Hide leaves of data that goes to the caller in another form than JSON.
func (s *Server) Masked(ctx context.Context, b []byte) []byte {
	if p, _ := PrincipalFrom(ctx); s.hide == nil || p.Kind == "owner" {
		return b
	}
	return s.hide(b)
}

// OwnersOwn is an answer with parts for the owner's session alone; everyone else gets what ForOthers leaves.
type OwnersOwn interface{ ForOthers() any }

func (s *Server) hideFrom(ctx huma.Context, _ string, v any) (any, error) {
	if _, raw := v.([]byte); raw || v == nil {
		return v, nil
	}
	if p, _ := PrincipalFrom(ctx.Context()); p.Kind == "owner" {
		return v, nil
	}
	if o, ok := v.(OwnersOwn); ok {
		v = o.ForOthers()
	}
	if s.hide == nil {
		return v, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if out := s.hide(b); !bytes.Equal(out, b) {
		return json.RawMessage(out), nil
	}
	return v, nil
}

func secure(r *http.Request) bool {
	return r.TLS != nil || forwardedOf(r).https
}

func (s *Server) middleware(ctx huma.Context, next func(huma.Context)) {
	r, _ := humago.Unwrap(ctx)
	req := Request{Host: ctx.Host(), UserAgent: ctx.Header("User-Agent"), Page: ctx.Header("Origin")}
	if r != nil {
		req.Secure, req.Visitor = secure(r), visitorOf(r)
	}
	token := ""
	cookieAuth := false
	if h := ctx.Header("Authorization"); strings.HasPrefix(h, "Bearer ") {
		token = strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		if strings.HasPrefix(token, auth.SessionPrefix) {
			req.Session = token
		}
	} else if r != nil {
		if v := sessionOf(r, req.Secure); v != "" {
			token, cookieAuth, req.Session = v, true, v
		}
	}
	c := huma.WithValue(ctx, requestKey, req)
	op := ctx.Operation()
	public := op != nil && op.Metadata["public"] == true
	keyed := op != nil && op.Metadata["keyed"] == true
	if keyed {
		ctx.SetHeader("Cache-Control", "private, no-store")
		ctx.SetHeader("Referrer-Policy", "no-referrer")
	}
	bearer := ctx.Header("Authorization") != ""
	if token != "" || !bearer {
		p, err := auth.Principal{}, auth.ErrUnauthorized
		if token != "" {
			p, err = s.auth.Authenticate(c.Context(), token)
		}
		if err != nil && !bearer {
			if m, session, ok := s.memberOf(c.Context(), op, r, req.Secure); ok {
				p, err, cookieAuth, req.Session = m, nil, true, session
				c = huma.WithValue(ctx, requestKey, req)
			}
		}
		if err == nil {
			if cookieAuth && ctx.Method() != http.MethodGet && ctx.Method() != http.MethodHead && ctx.Header(CSRFHeader) != "1" {
				_ = huma.WriteErr(s.API, c, http.StatusForbidden, "missing "+CSRFHeader+" header")
				return
			}
			c = huma.WithValue(c, principalKey, p)
			if !public && !mayCall(p, op.OperationID) {
				_ = huma.WriteErr(s.API, c, http.StatusForbidden, liteRefusal)
				return
			}
			scope, _ := op.Metadata["scope"].(string)
			member := p.Kind == auth.KindMember
			if scope == "" && !public && p.Kind != "owner" && !member {
				_ = huma.WriteErr(s.API, c, http.StatusForbidden, "only the owner's own session can do this")
				return
			}
			if scope != "" && !member && !p.Can(scope) {
				_ = huma.WriteErr(s.API, c, http.StatusForbidden, "token lacks scope "+scope)
				return
			}
			if s.off(c, op) {
				return
			}
			if code, why := s.refused(c.Context(), p, op.OperationID, ctx.Param); why != "" {
				_ = huma.WriteErr(s.API, c, code, why)
				return
			}
			// Limit reads the body, so it gets the request the handler gets: each value put into c made a copy.
			passed, _ := humago.Unwrap(c)
			if code, why := s.limited(c.Context(), p, op.OperationID, scope, public, passed); why != "" {
				_ = huma.WriteErr(s.API, c, code, why)
				return
			}
			next(c)
			if len(s.observe) > 0 && op != nil && ctx.Method() != http.MethodGet && ctx.Method() != http.MethodHead {
				s.tell(context.WithoutCancel(c.Context()), Event{Principal: p, Operation: op.OperationID, Target: firstParam(ctx, op), Status: ctx.Status()})
			}
			return
		}
	}
	if public || keyed {
		if !s.off(c, op) {
			next(c)
		}
		return
	}
	_ = huma.WriteErr(s.API, c, http.StatusUnauthorized, "sign in first")
}

// Observe adds one more who hears of every change that was asked for.
func (s *Server) Observe(f func(ctx context.Context, e Event)) { s.observe = append(s.observe, f) }

func (s *Server) tell(ctx context.Context, e Event) {
	for _, f := range s.observe {
		f(ctx, e)
	}
}

// Protection answers a status and a reason to refuse a request, or no reason. Raw routes have no operation.
type Protection func(ctx context.Context, operation string, param func(string) string) (int, string)

// Protect is asked for everyone but the owner's own session.
func (s *Server) Protect(f Protection) { s.protect = f }

// Limit answers a status and a reason when the owner's answers about agents stop a token. What it asks for is the request
// as the owner can read it, and false when it is too long for that.
type Limit func(ctx context.Context, p auth.Principal, operation, scope string, what func() (string, bool)) (int, string)

// Limit is asked for every token before every operation that is not public, and for raw routes, which have no operation.
func (s *Server) Limit(f Limit) { s.limit = f }

func (s *Server) refused(ctx context.Context, p auth.Principal, operation string, param func(string) string) (int, string) {
	if s.protect == nil || p.Kind == "owner" {
		return 0, ""
	}
	return s.protect(ctx, operation, param)
}

const maxShown = 4 << 10

func (s *Server) limited(ctx context.Context, p auth.Principal, operation, scope string, public bool, r *http.Request) (int, string) {
	if s.limit == nil || public || p.Kind == "owner" || p.Kind == auth.KindMember {
		return 0, ""
	}
	return s.limit(ctx, p, operation, scope, func() (string, bool) { return shown(r) })
}

// shown is the whole request as text, and leaves its body to be read again.
func shown(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	what := r.Method + " " + r.URL.RequestURI()
	if r.Body == nil {
		return what, len(what) <= maxShown
	}
	head, err := io.ReadAll(io.LimitReader(r.Body, maxShown+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
	if len(head) > 0 {
		what += "\n" + string(head)
	}
	return what, err == nil && len(what) <= maxShown && utf8.ValidString(what)
}

func (s *Server) SetLogger(l *slog.Logger) { s.log = l }

func (s *Server) LogInternal(ctx context.Context, op string, err error) {
	logInternal(ctx, s.log, op, err)
}

func firstParam(ctx huma.Context, op *huma.Operation) string {
	start := strings.IndexByte(op.Path, '{')
	end := strings.IndexByte(op.Path, '}')
	if start < 0 || end <= start+1 {
		return ""
	}
	name := strings.TrimSuffix(op.Path[start+1:end], "...")
	v := ctx.Param(name)
	if name != "package" || !slices.ContainsFunc(op.Parameters, func(p *huma.Param) bool { return p.In == "query" && p.Name == "user" }) {
		return v
	}
	if user, err := strconv.Atoi(ctx.Query("user")); err == nil && user > 0 {
		v += "@" + strconv.Itoa(user)
	}
	return v
}

func Public(op huma.Operation) huma.Operation {
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata["public"] = true
	return op
}

func Scoped(op huma.Operation, scope string) huma.Operation {
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata["scope"] = scope
	op.Security = []map[string][]string{{"session": {}}, {"bearer": {scope}}}
	return op
}

// Keyed lets a request without a session or a token through to an operation that takes a key of its own. The operation
// must refuse it when PrincipalFrom finds nobody and the key is not good; everyone else is checked as on any operation.
// Every answer, a refusal too, is private and sends no referrer, since the key may be in the address.
func Keyed(op huma.Operation) huma.Operation {
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata["keyed"] = true
	return op
}

const (
	// bodyInTime is the size up to which the five seconds of huma for a whole body are left as they are.
	bodyInTime  = 5 * slowestLine
	slowestLine = 32 << 10
)

func Register[I, O any](s *Server, op huma.Operation, h func(context.Context, *I) (*O, error)) {
	id := op.OperationID
	if op.BodyReadTimeout == 0 && op.MaxBodyBytes > bodyInTime {
		op.BodyReadTimeout = time.Duration(op.MaxBodyBytes/slowestLine) * time.Second
	}
	huma.Register(s.API, op, func(ctx context.Context, in *I) (*O, error) {
		out, err := h(ctx, in)
		if err != nil {
			logInternal(ctx, s.log, id, err)
			plain(err)
		}
		return out, err
	})
}

// plain takes the names of packages off what a caller reads.
func plain(err error) {
	var m *huma.ErrorModel
	if coded, ok := errors.AsType[*CodedError](err); ok {
		m = &coded.ErrorModel
	} else if limited, ok := errors.AsType[*LimitedError](err); ok {
		m = &limited.ErrorModel
	} else if m, ok = errors.AsType[*huma.ErrorModel](err); !ok {
		return
	}
	if text := errtext.Plain(m.Detail); text != m.Detail {
		m.Detail = text
	}
}

type Internal struct {
	*huma.ErrorModel
	cause error
}

func (e *Internal) Unwrap() error { return e.cause }

func internal(cause error) *Internal {
	return Fail(cause, "internal error")
}

func Fail(cause error, detail string) *Internal {
	return &Internal{ErrorModel: &huma.ErrorModel{Title: http.StatusText(http.StatusInternalServerError), Status: http.StatusInternalServerError, Detail: detail}, cause: cause}
}

func logInternal(ctx context.Context, log *slog.Logger, op string, err error) {
	if statusOf(err) != http.StatusInternalServerError {
		return
	}
	cause := err
	if ie, ok := errors.AsType[*Internal](err); ok && ie.cause != nil {
		cause = ie.cause
	}
	if errors.Is(cause, context.Canceled) && ctx.Err() != nil {
		return
	}
	msg := cause.Error()
	if len(msg) > 300 {
		msg = strings.ToValidUTF8(msg[:300], "")
	}
	log.ErrorContext(ctx, "api: internal error", "operation", op, "error", msg)
}

func statusOf(err error) int {
	if se, ok := errors.AsType[huma.StatusError](err); ok {
		return se.GetStatus()
	}
	return http.StatusInternalServerError
}

var (
	ErrNotFound   = errors.New("not found")
	ErrConflict   = errors.New("conflict")
	ErrBadRequest = errors.New("bad request")
)

func Err(err error) error {
	var se huma.StatusError
	var limited *auth.Limited
	switch {
	case err == nil:
		return nil
	case errors.As(err, &se):
		return err
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrBadRequest):
		return huma.Error400BadRequest(err.Error())
	case errors.As(err, &limited):
		return Limited(limited.After, err.Error())
	case errors.Is(err, auth.ErrPasskeyRefused):
		return Coded(http.StatusUnauthorized, "passkey-refused", err.Error())
	case errors.Is(err, auth.ErrBadCode):
		return Coded(http.StatusUnauthorized, "code-refused", err.Error())
	case errors.Is(err, auth.ErrCeremony):
		return Coded(http.StatusBadRequest, "passkey-expired", err.Error())
	case errors.Is(err, auth.ErrLinkUsed):
		return Coded(http.StatusBadRequest, "link-used", err.Error())
	case errors.Is(err, auth.ErrLinkExpired):
		return Coded(http.StatusBadRequest, "link-expired", err.Error())
	case errors.Is(err, auth.ErrUnauthorized), errors.Is(err, auth.ErrBadCredentials):
		return huma.Error401Unauthorized(err.Error())
	case errors.Is(err, auth.ErrRateLimited):
		return huma.Error429TooManyRequests(err.Error())
	case errors.Is(err, auth.ErrBadToken), errors.Is(err, auth.ErrWeakPassword), errors.Is(err, auth.ErrPasskey):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, auth.ErrOwnerExists), errors.Is(err, auth.ErrSessionNotExtendable):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, auth.ErrNoOwner):
		return huma.Error412PreconditionFailed(err.Error())
	}
	return internal(err)
}

func SessionCookieFor(r Request, token string, maxAge int) http.Cookie {
	return CookieFor(r, SessionCookie, token, maxAge)
}

// CodedError is an HTTP error with a machine-readable code beside its text.
type CodedError struct {
	huma.ErrorModel
	Code string `json:"code"`
}

// LimitedError is a CodedError that says in how many seconds to try again, as its Retry-After header does.
type LimitedError struct {
	CodedError
	RetryAfter int `json:"retryAfter"`
}

func Limited(after time.Duration, detail string) error {
	e := &LimitedError{RetryAfter: max(1, int((after+time.Second-1)/time.Second))}
	e.Code, e.Title, e.Status, e.Detail = "limited", http.StatusText(http.StatusTooManyRequests), http.StatusTooManyRequests, detail
	return huma.ErrorWithHeaders(e, http.Header{"Retry-After": {strconv.Itoa(e.RetryAfter)}})
}

func Coded(status int, code, detail string) error {
	e := &CodedError{Code: code}
	e.Title, e.Status, e.Detail = http.StatusText(status), status, detail
	return e
}

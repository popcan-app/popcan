package publish

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	// VisitorPerMinute is how often one visitor may call the functions of a page, PagePerMinute and PagePerDay how often all of them together.
	VisitorPerMinute = 30
	PagePerMinute    = 120
	PagePerDay       = 5000
	// PageSends is how many SMS, and apart from them mail recipients, a page may send in 24 hours. The next one is refused.
	PageSends = 20

	// CallWait leaves time to answer before the connection's own limit.
	CallWait = skills.VisitorTimeout + 5*time.Second

	callRoot = "call"
)

// Lists runs what is on a closed list (closedlist.Service).
type Lists interface {
	Call(ctx context.Context, c closedlist.Caller, name string, args json.RawMessage) (closedlist.Answer, error)
}

type SendLimits interface {
	SetTask(ctx context.Context, id string, l sendlimits.SendLimitSet) error
}

// Open lets visitors call the functions of published pages. Until then every call is a 404.
func (s *Service) Open(l Lists, limits SendLimits) {
	s.mu.Lock()
	s.lists, s.limits = l, limits
	s.mu.Unlock()
}

func (s *Service) opened() (Lists, SendLimits) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lists, s.limits
}

// Program is the server half of a page as it was published (skills.Visitors).
func (s *Service) Program(ctx context.Context, page string) (skills.Program, error) {
	r, err := s.d.Q.PublishedServer(ctx, page)
	if errors.Is(err, sql.ErrNoRows) {
		return skills.Program{}, skills.ErrNotFound
	}
	if err != nil {
		return skills.Program{}, ErrStorage
	}
	p, err := program(r.Functions, r.Hosts, r.Bookings)
	p.Version, p.Source = r.Version, r.Server
	return p, err
}

func listOf(page string) string { return "page:" + page }

func callerOf(page, visitor string, p skills.Program) closedlist.Caller {
	c := closedlist.Caller{
		Kind: skills.CallerVisitor, ID: visitor, Label: "Visitor of " + page, List: listOf(page),
		Limits: closedlist.Limits{PerCaller: VisitorPerMinute, PerMinute: PagePerMinute, PerDay: PagePerDay},
	}
	rights := p.Rights()
	for _, f := range p.Functions {
		if skills.NotForVisitors(f) == "" {
			c.Tools = append(c.Tools, closedlist.Tool{Name: f.Name, Function: skills.PageRef(page, f.Name), Input: f.Params, Mutates: f.Mutates, Rights: rights[f.Name]})
		}
	}
	return c
}

func newSalt() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

// visitor tells the visitors of a minute apart. The address itself is kept nowhere, and the name changes with each start.
func (s *Service) visitor(r *http.Request) string {
	sum := sha256.Sum256(append(append([]byte{}, s.salt...), api.VisitorOf(r)...))
	return "v_" + hex.EncodeToString(sum[:8])
}

// call answers a visitor's call of a server function with its result, or with a word of this file: nothing the function,
// a site behind it or Popcan said about a failure goes out.
func (s *Service) call(w http.ResponseWriter, r *http.Request, page, name string) bool {
	lists, _ := s.opened()
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if lists == nil || err != nil || kind != "application/json" || name == "" {
		return false
	}
	if from := r.Header.Get("Origin"); from != "" && from != s.d.Origin(r.Context()) {
		return false
	}
	p, err := s.Program(r.Context(), page)
	if err != nil {
		return false
	}
	args, err := io.ReadAll(http.MaxBytesReader(w, r.Body, closedlist.MaxArgsBytes))
	if err != nil {
		reply(w, http.StatusBadRequest, "input", 0)
		return true
	}
	a, err := lists.Call(r.Context(), callerOf(page, s.visitor(r), p), name, args)
	switch {
	case errors.Is(err, closedlist.ErrUnknownTool):
		return false
	case errors.Is(err, closedlist.ErrArgs):
		reply(w, http.StatusBadRequest, "input", 0)
	case errors.Is(err, closedlist.ErrTooFast):
		reply(w, http.StatusTooManyRequests, "often", time.Minute)
	case errors.Is(err, closedlist.ErrDayFull):
		now := s.d.Now().UTC()
		reply(w, http.StatusTooManyRequests, "day", now.Truncate(24*time.Hour).Add(24*time.Hour).Sub(now))
	case err != nil:
		reply(w, http.StatusServiceUnavailable, "later", 0)
	case a.Status == runs.StatusDone:
		answer(w, http.StatusOK, a.Result)
	case a.Status == runs.StatusFailed:
		reply(w, http.StatusInternalServerError, "failed", 0)
	default:
		reply(w, http.StatusServiceUnavailable, "later", 0)
	}
	return true
}

func reply(w http.ResponseWriter, status int, code string, after time.Duration) {
	if after > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(after.Seconds())+1))
	}
	b, _ := json.Marshal(map[string]string{"error": code})
	answer(w, status, b)
}

func answer(w http.ResponseWriter, status int, body json.RawMessage) {
	if len(body) == 0 {
		body = json.RawMessage("null")
	}
	open(w, "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func program(functions, hosts, booked string) (skills.Program, error) {
	var p skills.Program
	if errors.Join(json.Unmarshal([]byte(functions), &p.Functions), json.Unmarshal([]byte(hosts), &p.Hosts), json.Unmarshal([]byte(booked), &p.Bookings)) != nil {
		return skills.Program{}, ErrStorage
	}
	return p, nil
}

// allRights is what a page may do through any of its functions.
func allRights(fns []scripthost.FnSpec, hosts []string) (out skills.FunctionRights) {
	for _, f := range fns {
		r := skills.PageRights(f, hosts)
		out.Needs, out.Hosts = append(out.Needs, r.Needs...), append(out.Hosts, r.Hosts...)
	}
	return out
}

func more(had, has skills.FunctionRights) (needs, hosts []string) {
	added := func(old, now []string) []string {
		slices.Sort(now)
		return append([]string{}, slices.DeleteFunc(slices.Compact(now), func(x string) bool { return slices.Contains(old, x) })...)
	}
	return added(had.Needs, has.Needs), added(had.Hosts, has.Hosts)
}

func sends(f scripthost.FnSpec) bool {
	return slices.Contains(f.Needs, "mail.send") || slices.Contains(f.Needs, "sms.send")
}

// onlySends says that a function changes nothing the page, the calendar or a site on the internet keeps, and is marked mutates because it sends.
func onlySends(f scripthost.FnSpec) bool {
	has := func(needs ...string) bool {
		return slices.ContainsFunc(needs, func(n string) bool { return slices.Contains(f.Needs, n) })
	}
	return f.Mutates && sends(f) && !has("db", "kv", "calendar.book", "net")
}

// newMutates are the functions of now that change data or send, and of which the owner accepted nothing like it.
func newMutates(had, now []scripthost.FnSpec) []string {
	out := []string{}
	for _, f := range now {
		if f.Mutates && !slices.ContainsFunc(had, func(h scripthost.FnSpec) bool {
			return h.Name == f.Name && h.Mutates && (!onlySends(h) || onlySends(f))
		}) {
			out = append(out, f.Name)
		}
	}
	return out
}

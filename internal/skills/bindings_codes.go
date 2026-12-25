package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrCodeTimeout = errors.New("skills: no code arrived in time")
	ErrCodeDenied  = errors.New("skills: the owner does not let skills use codes")
)

const (
	defaultCodeWait = time.Minute
	maxCodeWait     = 3 * time.Minute
)

type CodeQuery struct {
	Kind    string `json:"kind,omitempty"`
	Channel string `json:"channel,omitempty"`
	From    string `json:"from,omitempty"`
	App     string `json:"app,omitempty"`
}

type CodeLink struct {
	Site string `json:"site"`
	Kind string `json:"kind"`
}

// OpenedLink is the page a link was opened in.
type OpenedLink struct {
	Site string `json:"site"`
	Page string `json:"page"`
}

type CodeSignal struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Channel string    `json:"channel"`
	At      int64     `json:"at"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	App     string    `json:"app,omitempty"`
	Code    string    `json:"code,omitempty"`
	Link    *CodeLink `json:"link,omitempty"`
	Excerpt string    `json:"excerpt"`
	Lure    bool      `json:"lure"`
}

type TOTPCode struct {
	Code     string `json:"code"`
	IssuedAt int64  `json:"issuedAt"`
	Period   int    `json:"period"`
}

// SiteAddress is the email address to use at a site.
type SiteAddress struct {
	Address string `json:"address"`
	Site    string `json:"site"`
	New     bool   `json:"new"`
}

// Codes is how the codes module reaches signals and Stash; the run's work is in ctx.
type Codes interface {
	Expect(ctx context.Context, c CommCaller, q CodeQuery, within time.Duration) error
	Wait(ctx context.Context, c CommCaller, q CodeQuery, timeout time.Duration) (CodeSignal, error)
	// Open opens the link of a signal this run claimed, by the rules of links; its address stays with the server.
	Open(ctx context.Context, c CommCaller, id string) (OpenedLink, error)
	TOTP(ctx context.Context, c CommCaller, slug string) (TOTPCode, error)
	// Address finds or makes the address for a site by the rules of mail_address.
	Address(ctx context.Context, c CommCaller, site string) (SiteAddress, error)
}

type codeArgs struct {
	CodeQuery
	WithinMs  *int `json:"withinMs"`
	TimeoutMs *int `json:"timeoutMs"`
}

func (q CodeQuery) valid() bool {
	return slices.Contains([]string{"", "otp", "link"}, q.Kind) && slices.Contains([]string{"", "mail", "sms", "notification"}, q.Channel) &&
		textcap.Valid(q.From, 100) && len(q.App) <= deviceapi.MaxAppTarget
}

func millis(v *int, def time.Duration) (time.Duration, bool) {
	if v == nil {
		return def, true
	}
	d := time.Duration(*v) * time.Millisecond
	return d, *v >= 0 && d <= maxCodeWait
}

func codeErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrCodeDenied):
		return fmt.Errorf("%w: %s", scripthost.ErrCapability, errtext.Of(ErrCodeDenied))
	case errors.Is(err, ErrCodeTimeout):
		return fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Of(ErrCodeTimeout))
	}
	return commErr(err)
}

func capSignal(s CodeSignal) CodeSignal {
	out := CodeSignal{
		ID: textcap.Line(s.ID, 40), Kind: textcap.Line(s.Kind, 8), Channel: textcap.Line(s.Channel, 16), At: s.At, From: textcap.Line(s.From, 320),
		To: textcap.Line(s.To, 320), App: textcap.Line(s.App, deviceapi.MaxAppTarget), Code: textcap.Line(s.Code, 32), Excerpt: textcap.Line(s.Excerpt, 160), Lure: s.Lure,
	}
	if s.Link != nil {
		out.Link = &CodeLink{Site: textcap.Line(s.Link.Site, 253), Kind: textcap.Line(s.Link.Kind, 16)}
	}
	return out
}

func codesModule(c Codes, slug string, granted []string) scripthost.Module {
	query := func(a []any, i int) (codeArgs, error) {
		var in codeArgs
		if err := optObject(a, i, &in); err != nil || !in.valid() {
			return codeArgs{}, errArgs
		}
		return in, nil
	}
	return scripthost.Module{
		"expect": {Need: "codes", Call: func(ctx context.Context, a []any) (any, error) {
			in, err := query(a, 0)
			if err != nil {
				return nil, err
			}
			within, ok := millis(in.WithinMs, maxCodeWait)
			if !ok {
				return nil, errArgs
			}
			if c == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			if err := c.Expect(ctx, commCaller(ctx, slug), in.CodeQuery, within); err != nil {
				return nil, codeErr(err)
			}
			return in.CodeQuery, nil
		}},
		"wait": {Need: "codes", Call: func(ctx context.Context, a []any) (any, error) {
			in, err := query(a, 0)
			if err != nil {
				return nil, err
			}
			var opts codeArgs
			if err := optObject(a, 1, &opts); err != nil {
				return nil, errArgs
			}
			if opts.TimeoutMs == nil {
				opts.TimeoutMs = in.TimeoutMs
			}
			timeout, ok := millis(opts.TimeoutMs, defaultCodeWait)
			if !ok {
				return nil, errArgs
			}
			if c == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			s, err := c.Wait(ctx, commCaller(ctx, slug), in.CodeQuery, timeout)
			if err != nil {
				return nil, codeErr(err)
			}
			return capSignal(s), nil
		}},
		"open": {Need: "codes", Call: func(ctx context.Context, a []any) (any, error) {
			id, err := str(a, 0)
			if err != nil || id == "" || len(id) > 40 {
				return nil, errArgs
			}
			if !slices.Contains(granted, "*") && !slices.Contains(granted, "devices.control") {
				return nil, fmt.Errorf("%w: codes.open needs devices.control", scripthost.ErrCapability)
			}
			if c == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			o, err := c.Open(ctx, commCaller(ctx, slug), id)
			if err != nil {
				return nil, codeErr(err)
			}
			return OpenedLink{Site: textcap.Line(o.Site, 253), Page: textcap.Line(o.Page, 256)}, nil
		}},
		"address": {Need: "codes", Call: func(ctx context.Context, a []any) (any, error) {
			site, err := str(a, 0)
			if err != nil || site == "" || len(site) > 253 {
				return nil, errArgs
			}
			if c == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			got, err := c.Address(ctx, commCaller(ctx, slug), site)
			if err != nil {
				return nil, codeErr(err)
			}
			return SiteAddress{Address: textcap.Line(got.Address, 320), Site: textcap.Line(got.Site, 253), New: got.New}, nil
		}},
		"totp": {Call: func(ctx context.Context, a []any) (any, error) {
			entry, err := str(a, 0)
			if err != nil || !stashSlug.MatchString(entry) {
				return nil, errArgs
			}
			if !slices.Contains(granted, "*") && !slices.Contains(granted, "stash.otp:*") && !slices.Contains(granted, "stash.otp:"+entry) {
				return nil, fmt.Errorf("%w: codes.totp needs stash.otp:%s", scripthost.ErrCapability, entry)
			}
			if c == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			t, err := c.TOTP(ctx, commCaller(ctx, slug), entry)
			if err != nil {
				return nil, codeErr(err)
			}
			return TOTPCode{Code: textcap.Line(t.Code, 10), IssuedAt: t.IssuedAt, Period: t.Period}, nil
		}},
	}
}

type memCodes struct {
	mu      sync.Mutex
	signals []CodeSignal
}

func (m *memCodes) Expect(context.Context, CommCaller, CodeQuery, time.Duration) error { return nil }

func (m *memCodes) Wait(_ context.Context, _ CommCaller, q CodeQuery, _ time.Duration) (CodeSignal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.signals {
		if (q.Kind == "" || q.Kind == s.Kind) && (q.Channel == "" || q.Channel == s.Channel) && (q.App == "" || q.App == s.App) {
			m.signals = slices.Delete(m.signals, i, i+1)
			return s, nil
		}
	}
	return CodeSignal{}, ErrCodeTimeout
}

func (m *memCodes) Open(context.Context, CommCaller, string) (OpenedLink, error) {
	return OpenedLink{Site: "shop.example", Page: "p1"}, nil
}

func (m *memCodes) Address(_ context.Context, _ CommCaller, site string) (SiteAddress, error) {
	return SiteAddress{Address: "alias@mail.example", Site: site, New: true}, nil
}

func (m *memCodes) TOTP(context.Context, CommCaller, string) (TOTPCode, error) {
	return TOTPCode{Code: "123456", Period: 30}, nil
}

func testCodes(files scripthost.Files) *memCodes {
	m := &memCodes{}
	if raw, ok := files["fixtures/codes.json"]; ok && json.Unmarshal([]byte(raw), &m.signals) == nil && len(m.signals) > 200 {
		m.signals = m.signals[:200]
	}
	return m
}

func testCodesModule(files scripthost.Files) scripthost.Module {
	return codesModule(testCodes(files), "test", []string{"*"})
}

package skills

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

type fakeCodes struct {
	expects  []CodeQuery
	timeouts []time.Duration
	callers  []CommCaller
	result   CodeSignal
	err      error
}

func (f *fakeCodes) Expect(_ context.Context, c CommCaller, q CodeQuery, _ time.Duration) error {
	f.callers = append(f.callers, c)
	f.expects = append(f.expects, q)
	return f.err
}

func (f *fakeCodes) Wait(_ context.Context, c CommCaller, _ CodeQuery, timeout time.Duration) (CodeSignal, error) {
	f.callers = append(f.callers, c)
	f.timeouts = append(f.timeouts, timeout)
	return f.result, f.err
}

func (f *fakeCodes) Open(_ context.Context, c CommCaller, _ string) (OpenedLink, error) {
	f.callers = append(f.callers, c)
	return OpenedLink{Site: "shop.example", Page: "p1"}, f.err
}

func (f *fakeCodes) TOTP(_ context.Context, c CommCaller, _ string) (TOTPCode, error) {
	f.callers = append(f.callers, c)
	return TOTPCode{Code: "081804", IssuedAt: 1, Period: 30}, f.err
}

func (f *fakeCodes) Address(_ context.Context, c CommCaller, site string) (SiteAddress, error) {
	f.callers = append(f.callers, c)
	return SiteAddress{Address: "a@alias.example", Site: site, New: true}, f.err
}

func TestCodesModule(t *testing.T) {
	t.Parallel()
	sig := CodeSignal{ID: "sg_1", Kind: "otp", Channel: "sms", From: "Greenleaf", Code: "482913", Excerpt: "Your code is <code 6>", Link: &CodeLink{Site: "shop.example", Kind: "confirm"}}
	cases := []struct {
		name    string
		granted []string
		fn      string
		args    []any
		err     error
		fail    error
		check   func(t *testing.T, out any, f *fakeCodes)
	}{
		{name: "expect returns the query", fn: "expect", args: []any{map[string]any{"channel": "sms", "app": "com.greenleaf", "withinMs": 180000.0}}, check: func(t *testing.T, out any, f *fakeCodes) {
			if out.(CodeQuery) != (CodeQuery{Channel: "sms", App: "com.greenleaf"}) || len(f.expects) != 1 {
				t.Fatal(out, f.expects)
			}
		}},
		{name: "expect bad channel", fn: "expect", args: []any{map[string]any{"channel": "fax"}}, err: scripthost.ErrScript},
		{name: "expect too long", fn: "expect", args: []any{map[string]any{"withinMs": 600000.0}}, err: scripthost.ErrScript},
		{name: "wait with options", fn: "wait", args: []any{map[string]any{"kind": "otp"}, map[string]any{"timeoutMs": 120000.0}}, check: func(t *testing.T, out any, f *fakeCodes) {
			if out.(CodeSignal).Code != "482913" || f.timeouts[0] != 2*time.Minute {
				t.Fatal(out, f.timeouts)
			}
		}},
		{name: "wait default", fn: "wait", check: func(t *testing.T, _ any, f *fakeCodes) {
			if f.timeouts[0] != time.Minute || f.callers[0].ID != "skill:demo" {
				t.Fatal(f.timeouts, f.callers)
			}
		}},
		{name: "wait timeout is a script error", fn: "wait", fail: ErrCodeTimeout, err: scripthost.ErrScript},
		{name: "wait denied", fn: "wait", fail: ErrCodeDenied, err: scripthost.ErrCapability},
		{name: "wait over the cap", fn: "wait", args: []any{nil, map[string]any{"timeoutMs": 999999.0}}, err: scripthost.ErrScript},
		{name: "wait gives a link by its site", fn: "wait", args: nil, check: func(t *testing.T, out any, _ *fakeCodes) {
			if l := out.(CodeSignal).Link; l == nil || *l != (CodeLink{Site: "shop.example", Kind: "confirm"}) {
				t.Fatal(out)
			}
		}},
		{name: "open", granted: []string{"codes", "devices.control"}, fn: "open", args: []any{"sg_1"}, check: func(t *testing.T, out any, _ *fakeCodes) {
			if out.(OpenedLink) != (OpenedLink{Site: "shop.example", Page: "p1"}) {
				t.Fatal(out)
			}
		}},
		{name: "open without the phone", granted: []string{"codes"}, fn: "open", args: []any{"sg_1"}, err: scripthost.ErrCapability},
		{name: "open without an id", granted: []string{"*"}, fn: "open", err: scripthost.ErrScript},
		{name: "address", fn: "address", args: []any{"shop.example"}, check: func(t *testing.T, out any, _ *fakeCodes) {
			if out.(SiteAddress) != (SiteAddress{Address: "a@alias.example", Site: "shop.example", New: true}) {
				t.Fatal(out)
			}
		}},
		{name: "address without a site", fn: "address", err: scripthost.ErrScript},
		{name: "totp granted", granted: []string{"codes", "stash.otp:greenleaf-2fa"}, fn: "totp", args: []any{"greenleaf-2fa"}, check: func(t *testing.T, out any, _ *fakeCodes) {
			if out.(TOTPCode).Code != "081804" {
				t.Fatal(out)
			}
		}},
		{name: "totp of another entry", granted: []string{"stash.otp:greenleaf-2fa"}, fn: "totp", args: []any{"bank-2fa"}, err: scripthost.ErrCapability},
		{name: "totp bad slug", granted: []string{"*"}, fn: "totp", args: []any{"Bad Slug"}, err: scripthost.ErrScript},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeCodes{result: sig, err: c.fail}
			out, err := codesModule(f, "demo", c.granted)[c.fn].Call(t.Context(), c.args)
			if c.err != nil && !errors.Is(err, c.err) || c.err == nil && err != nil {
				t.Fatalf("err %v, want %v", err, c.err)
			}
			if c.check != nil {
				c.check(t, out, f)
			}
		})
	}
}

func TestCodesNeeds(t *testing.T) {
	t.Parallel()
	for need, scope := range map[string]string{"codes": "codes.read", "stash.otp:greenleaf-2fa": "stash.read"} {
		if !ValidNeed(need) || NeedScope(need) != scope {
			t.Errorf("%s", need)
		}
	}
	for _, bad := range []string{"stash.otp:", "stash.otp:Bad", "stash.otp:a b", "stash.read"} {
		if ValidNeed(bad) {
			t.Errorf("%s accepted", bad)
		}
	}
	m := codesModule(nil, "demo", nil)
	if m["expect"].Need != "codes" || m["wait"].Need != "codes" || m["open"].Need != "codes" || m["address"].Need != "codes" || m["totp"].Need != "" || m["wait"].Mutates {
		t.Fatal("needs")
	}
	if _, err := m["wait"].Call(t.Context(), nil); !errors.Is(err, scripthost.ErrScript) {
		t.Fatal(err)
	}
}

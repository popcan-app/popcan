package fritzbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/totp"
)

const (
	pathUsers  = "generic/boxusers"
	pathUser   = pathUsers + "/user"
	pathRights = "generic/rights"
	pathBox    = "generic/box"

	// atHome is to read and write from the home network only.
	atHome = 3
	// codeLeft is how long a code has to be good for still when it is sent.
	codeLeft = 5 * time.Second
	// codeLate is how far into its time a new code is sent, for a box whose clock is a little behind.
	codeLate = 2 * time.Second
	maxDrift = 90 * time.Second
	maxUsers = 100
)

var (
	userName     = regexp.MustCompile(`^popcan_[a-z2-7]{8}$`)
	userPassword = regexp.MustCompile(`^[0-9A-Za-z]{16,32}$`)
	userID       = regexp.MustCompile(`^[0-9A-Za-z_-]{1,40}$`)

	errCode = errors.New("fritzbox: the code was not taken")
)

// IsUserName says whether a user of a box is one that some Popcan made.
func IsUserName(name string) bool { return userName.MatchString(name) }

// UserName is the name of Popcan's own user on a box, the same for the same seed and saying nothing about it.
func UserName(seed string) string {
	sum := sha256.Sum256([]byte("popcan user on a box\x00" + seed))
	return "popcan_" + strings.ToLower(base32.StdEncoding.EncodeToString(sum[:5]))
}

type apiAnswer struct {
	Errors []struct {
		Code word `json:"code"`
	} `json:"errors"`
}

func codeFault(code word) error {
	n, _ := strconv.Atoi(string(code))
	switch n {
	case 202, 3000, 3001:
		return errSession
	case 3008, 3009, 3010, 3011:
		return errConfirm
	case 10000:
		return errCode
	case 13184:
		return fault(FaultUsersFull, telephony.ErrRejected)
	case 302, 303, 304, 3003:
		return fault(FaultBox, telephony.ErrProvider)
	}
	return fault(FaultRefused, telephony.ErrRejected)
}

func (b *Box) restOnce(ctx context.Context, sid, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return fault(FaultInput, telephony.ErrInvalid)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, b.url("/api/v0/"+path), bytes.NewReader(body))
	if err != nil {
		return fault(FaultAddress, telephony.ErrInvalid)
	}
	req.Header.Set("Authorization", "AVM-SID "+sid)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	status, got, err := do(b.pages, req)
	if err != nil {
		return err
	}
	var a apiAnswer
	known := json.Unmarshal(got, &a) == nil
	switch {
	case known && len(a.Errors) > 0:
		return codeFault(a.Errors[0].Code)
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return errSession
	case status == http.StatusNotFound:
		return fault(FaultOld, telephony.ErrRejected)
	case status < 200 || status > 299:
		return fault(FaultBox, telephony.ErrProvider)
	case out != nil && json.Unmarshal(got, out) != nil:
		return fault(FaultBox, telephony.ErrProvider)
	}
	return nil
}

// rest calls the newer pages. A box that knows no session even after a new sign-in does not have them.
func (b *Box) rest(ctx context.Context, method, path string, in, out any) error {
	stale := ""
	for range 2 {
		sid, err := b.signedIn(ctx, stale)
		if err != nil {
			return err
		}
		if err = b.restOnce(ctx, sid, method, path, in, out); !errors.Is(err, errSession) {
			return err
		}
		stale = sid
	}
	return fault(FaultOld, telephony.ErrRejected)
}

type rightsAnswer struct {
	Active word `json:"twofactor_auth_active"`
	State  word `json:"twofactor_auth_state"`
	Error  word `json:"twofactor_auth_start_error"`
}

// parseState reads a list like "button,dtmf,googleauth;3822", which names the code without its beginning.
func parseState(s string) Ask {
	types, code, _ := strings.Cut(s, ";")
	return ParseAsk(strings.Replace(types, "dtmf", "dtmf;*1"+strings.TrimPrefix(code, "*1"), 1))
}

type restVenue struct{ b *Box }

func (v restVenue) state(ctx context.Context) (done, over bool, err error) {
	var r rightsAnswer
	err = v.b.rest(ctx, http.MethodGet, pathRights, nil, &r)
	return r.Active == "1", r.Active != "1" && r.State == "", err
}

func (v restVenue) code(ctx context.Context, code string) error {
	sid, err := v.b.signedIn(ctx, "")
	if err != nil {
		return err
	}
	return sidVenue{v.b, sid}.code(ctx, code)
}

func (v restVenue) cancel(ctx context.Context) {
	_ = v.b.rest(ctx, http.MethodPut, pathRights, map[string]string{"twofactor_auth_cancel": "1"}, nil)
}

// confirmSession gives one confirmation for all that this session asks for.
func (b *Box) confirmSession(ctx context.Context, c confirming) error {
	var r rightsAnswer
	if err := b.rest(ctx, http.MethodGet, pathRights, nil, &r); err != nil {
		return err
	}
	if r.Active == "1" {
		return nil
	}
	v, began := restVenue{b}, b.count(ctx)
	// The refused call may have begun the confirmation of this session. One of somebody else shows only at the start.
	if r.State != "" {
		return b.confirm(ctx, c, parseState(string(r.State)), v, began)
	}
	r = rightsAnswer{}
	stays := context.WithoutCancel(ctx)
	err := b.rest(stays, http.MethodPut, pathRights, map[string]string{"twofactor_auth_start": "1"}, nil)
	if err == nil {
		err = b.rest(stays, http.MethodGet, pathRights, nil, &r)
	}
	switch {
	case err != nil:
		b.fail(ctx, v, began)
		return err
	case r.Active == "1":
		b.uncount(ctx, began)
		return nil
	case r.State != "":
		return b.confirm(ctx, c, parseState(string(r.State)), v, began)
	}
	b.uncount(ctx, began)
	switch r.Error {
	case "91":
		return fault(FaultConfirmBusy, telephony.ErrRejected)
	case "92":
		return fault(FaultConfirmBlocked, telephony.ErrRejected)
	}
	return fault(FaultBox, telephony.ErrProvider)
}

func (b *Box) allowed(ctx context.Context, do func() error) error {
	err := do()
	if !errors.Is(err, errConfirm) {
		return err
	}
	c, err := b.ready(ctx)
	if err != nil {
		return err
	}
	defer c.free()
	if err := b.confirmSession(ctx, c); err != nil {
		return err
	}
	if err = do(); errors.Is(err, errConfirm) {
		return fault(FaultRefused, telephony.ErrRejected)
	}
	return err
}

type user struct {
	UID      word `json:"UID"`
	Name     word `json:"name"`
	Enabled  word `json:"enabled"`
	Admin    word `json:"box_admin_rights"`
	Phone    word `json:"phone_rights"`
	Secret   word `json:"googleauth_sharedsecret"`
	SecretAt word `json:"googleauth_sharedsecret_url"`
}

func (b *Box) users(ctx context.Context) ([]user, error) {
	var a struct {
		User []user `json:"user"`
	}
	if err := b.rest(ctx, http.MethodGet, pathUsers, nil, &a); err != nil {
		return nil, err
	}
	return a.User[:min(len(a.User), maxUsers)], nil
}

func (b *Box) userByName(ctx context.Context, name string) (user, bool, error) {
	all, err := b.users(ctx)
	if err != nil {
		return user{}, false, err
	}
	i := slices.IndexFunc(all, func(u user) bool { return string(u.Name) == name })
	if i < 0 {
		return user{}, false, nil
	}
	if !userID.MatchString(string(all[i].UID)) {
		return user{}, false, fault(FaultBox, telephony.ErrProvider)
	}
	return all[i], true, nil
}

// HasUser says whether the box has a user with this name.
func (b *Box) HasUser(ctx context.Context, name string) (bool, error) {
	_, there, err := b.userByName(ctx, name)
	return there, err
}

// SetUser makes Popcan's own user, or gives the one that is there this password, and answers its id on the box.
func (b *Box) SetUser(ctx context.Context, name, password string) (string, error) {
	if !userName.MatchString(name) || !userPassword.MatchString(password) {
		return "", fault(FaultInput, telephony.ErrInvalid)
	}
	u, there, err := b.userByName(ctx, name)
	if err != nil {
		return "", err
	}
	method, path := http.MethodPost, pathUser
	in := map[string]any{"name": name, "password": password, "enabled": "1", "box_admin_rights": atHome, "phone_rights": atHome, "homeauto_rights": atHome, "nas_rights": 0, "vpn_access": "0"}
	if there {
		method, path, in = http.MethodPut, pathUser+"/"+string(u.UID), map[string]any{"password": password}
		if u.Enabled != "1" {
			in["enabled"] = "1"
		}
		if u.Admin != "3" || u.Phone != "3" {
			in["box_admin_rights"], in["phone_rights"], in["homeauto_rights"] = atHome, atHome, atHome
		}
	}
	write := func() error {
		if ctx.Err() != nil {
			return fault(FaultConfirmExpired, telephony.ErrRejected)
		}
		return b.rest(context.WithoutCancel(ctx), method, path, in, nil)
	}
	if err := b.allowed(ctx, write); err != nil {
		return "", err
	}
	if there {
		return string(u.UID), nil
	}
	if u, there, err = b.userByName(context.WithoutCancel(ctx), name); err == nil && !there {
		err = fault(FaultRefused, telephony.ErrRejected)
	}
	return string(u.UID), err
}

// DropUser removes the user with this name; one that is gone is no error.
func (b *Box) DropUser(ctx context.Context, name string) error {
	if !userName.MatchString(name) {
		return fault(FaultInput, telephony.ErrInvalid)
	}
	u, there, err := b.userByName(ctx, name)
	if err != nil || !there {
		return err
	}
	return b.allowed(ctx, func() error { return b.rest(ctx, http.MethodDelete, pathUser+"/"+string(u.UID), nil, nil) })
}

// clock says whether the box knows the time. It names no zone, so only the minutes within a quarter can be compared.
// A form Popcan does not know counts as right, because its pages look only whether there is one.
func (b *Box) clock(ctx context.Context) error {
	var a struct {
		Local word `json:"localtime"`
	}
	if err := b.rest(ctx, http.MethodGet, pathBox, nil, &a); err != nil {
		return err
	}
	for _, form := range []string{"15:04:05 2.1.2006", "15:04 2.1.2006"} {
		at, err := time.Parse(form, string(a.Local))
		if err != nil {
			continue
		}
		const zone = 15 * time.Minute
		off := at.Sub(b.o.Now())
		if off.Abs() < 15*time.Hour && (off-off.Round(zone)).Abs() <= maxDrift {
			return nil
		}
		return fault(FaultClock, telephony.ErrRejected)
	}
	if a.Local == "" {
		return fault(FaultClock, telephony.ErrRejected)
	}
	return nil
}

// MakeCodes sets up an authenticator app for a user and answers its secret and the time of the code it used up. It is
// FaultRefused when whoever is signed in may not do that for this user, FaultCodes when it cannot be done at all.
func (b *Box) MakeCodes(ctx context.Context, uid string) (secret string, used time.Time, err error) {
	if !userID.MatchString(uid) {
		return "", used, fault(FaultInput, telephony.ErrInvalid)
	}
	if err := b.clock(ctx); err != nil {
		return "", used, err
	}
	change := func(field, value string) error {
		return b.rest(ctx, http.MethodPut, pathUser+"/"+uid, map[string]string{field: value}, nil)
	}
	if err := b.allowed(ctx, func() error { return change("googleauth_sharedsecret", "1") }); err != nil {
		return "", used, err
	}
	ctx = context.WithoutCancel(ctx)
	all, err := b.users(ctx)
	if err != nil {
		return "", used, err
	}
	i := slices.IndexFunc(all, func(u user) bool { return string(u.UID) == uid })
	if i < 0 {
		return "", used, fault(FaultCodes, telephony.ErrRejected)
	}
	secret = string(all[i].Secret)
	key, err := totp.ParseSecret(secret)
	if err != nil {
		secret = string(all[i].SecretAt)
		if key, err = totp.ParseSecret(secret); err != nil {
			return "", used, fault(FaultCodes, telephony.ErrRejected)
		}
	}
	code, at := totp.Code(key, b.o.Now())
	if left := at.Add(totp.Period * time.Second).Sub(b.o.Now()); left < codeLeft {
		if err := b.o.Wait(ctx, left+codeLate); err != nil {
			return "", used, fault(FaultCodes, telephony.ErrRejected)
		}
		code, at = totp.Code(key, b.o.Now())
	}
	if err := change("googleauth_check_token", code); err != nil {
		return "", used, codesFault(err)
	}
	if err := change("googleauth_devicename", "Popcan"); err != nil {
		return "", used, codesFault(err)
	}
	return secret, at, nil
}

func codesFault(err error) error {
	if f, _ := FaultOf(err); f == FaultRefused || errors.Is(err, errCode) {
		return fault(FaultCodes, telephony.ErrRejected)
	}
	return err
}

// Names are the users a box shows to everybody at its sign-in; a box may hide them.
func (b *Box) Names(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.url("/login_sid.lua?version=2"), nil)
	if err != nil {
		return nil, fault(FaultAddress, telephony.ErrInvalid)
	}
	status, body, err := do(b.pages, req)
	if err != nil {
		return nil, err
	}
	s, err := readSession(status, body)
	return s.Users[:min(len(s.Users), maxUsers)], err
}

type noCodeKey struct{}

// NoCode says to a Confirmer that a code of an authenticator app does not confirm this.
func NoCode(ctx context.Context) bool { return ctx.Value(noCodeKey{}) != nil }

func withoutCode(ctx context.Context) context.Context {
	return context.WithValue(ctx, noCodeKey{}, true)
}

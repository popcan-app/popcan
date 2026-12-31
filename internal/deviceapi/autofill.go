package deviceapi

import (
	"context"
	"encoding/json"
	"strings"
)

const (
	EventAutofillQuery  = "autofill.query"
	EventAutofillGet    = "autofill.get"
	EventAutofillCancel = "autofill.cancel"
	EventAutofillDone   = "autofill.done"
	EventAutofillSave   = "autofill.save"

	// FeatureAutofillSave is the phone that hands over what was typed on it.
	FeatureAutofillSave = "autofillSave"
)

const (
	maxAutofillEvent  = 64 << 10
	maxAutofillID     = 1024
	maxAutofillFields = 64
	maxAutofillSigner = 128
	maxAutofillSigns  = 16
	maxAutofillText   = 2048
	maxAutofillOffer  = 32
	maxAutofillName   = 300
	// The phone keeps at most 2048 characters, each up to 4 bytes here.
	maxAutofillPassword = 8 << 10
)

// AutofillField is one fillable field the device reports. Its hint, type and value are untrusted display data and never
// steer matching (SEC-8); the server reads only the device-computed identity of the caller.
type AutofillField struct {
	Hint  string `json:"hint,omitempty"`
	Type  string `json:"type,omitempty"`
	Value string `json:"value,omitempty"`
}

// AutofillQuery is the autofill.query event: a fillable field was focused. Package, Signers and WebDomain are computed by
// the device and are the only identity the server trusts. Signers are base64url SHA-256 of the app's real signing certs.
// WebDomain is present only when the device verified the caller is the trusted Popcan Chromium; it is stripped for every
// other app, so its presence means trusted-for-site and its absence means app-only.
type AutofillQuery struct {
	RequestID string          `json:"requestId"`
	Package   string          `json:"package"`
	Signers   []string        `json:"signers"`
	User      int             `json:"user,omitempty"`
	WebDomain string          `json:"webDomain,omitempty"`
	Fields    []AutofillField `json:"fields"`
}

// AutofillGet is the autofill.get event: the user picked an offered entry.
type AutofillGet struct {
	RequestID string `json:"requestId"`
	EntryID   string `json:"entryId"`
}

// Reasons of an AutofillDone that filled nothing.
const (
	AutofillNoValue = "no_value"
	AutofillGone    = "gone"
	AutofillFailed  = "failed"
)

// AutofillDone is the autofill.done event: what became of the login the server gave for an AutofillGet of the same request.
type AutofillDone struct {
	RequestID string `json:"requestId"`
	EntryID   string `json:"entryId"`
	Filled    bool   `json:"filled"`
	Reason    string `json:"reason,omitempty"`
}

// AutofillSave is the autofill.save event: the person at the phone wants to keep a login they typed. It names the caller as
// AutofillQuery does and holds neither the name nor the password; AutofillTake gets them.
type AutofillSave struct {
	RequestID string   `json:"requestId"`
	Package   string   `json:"package"`
	Signers   []string `json:"signers"`
	User      int      `json:"user,omitempty"`
	WebDomain string   `json:"webDomain,omitempty"`
}

// AutofillTyped is a login typed on the phone.
type AutofillTyped struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password"`
}

// AutofillEntry is one offered dataset. It carries an id, a label and an optional username, never a secret value.
type AutofillEntry struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Username string `json:"username,omitempty"`
}

// AutofillOffer is the autofill.offer method: the entries to show for a request.
type AutofillOffer struct {
	RequestID string          `json:"requestId"`
	Entries   []AutofillEntry `json:"entries"`
	// Save lets the phone ask whether to keep what is typed there. A phone without FeatureAutofillSave does not get it.
	Save bool `json:"save,omitempty"`
}

// AutofillResponse answers autofill.get with the secret to fill and autofill.save with nothing, or refuses with Error.
type AutofillResponse struct {
	RequestID string `json:"requestId"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	OTP       string `json:"otp,omitempty"`
	Error     string `json:"error,omitempty"`
}

func (c *Client) AutofillOffer(ctx context.Context, o AutofillOffer) error {
	if o.Entries == nil {
		o.Entries = []AutofillEntry{}
	}
	o.Entries = capSlice(o.Entries, maxAutofillOffer)
	o.Save = o.Save && c.Hello().Has(FeatureAutofillSave)
	return c.Call(ctx, "autofill.offer", o, nil)
}

func (c *Client) AutofillRespond(ctx context.Context, r AutofillResponse) (bool, error) {
	var out struct {
		Answered bool `json:"answered"`
	}
	err := c.Call(ctx, "autofill.respond", r, &out)
	return out.Answered, err
}

// AutofillTake gets the login of an autofill.save. The phone gives it once. One that is empty or too long to keep whole is
// ErrProtocol: a password is never cut.
func (c *Client) AutofillTake(ctx context.Context, requestID string) (AutofillTyped, error) {
	var out AutofillTyped
	if err := c.Call(ctx, "autofill.take", RequestRef{RequestID: requestID}, &out); err != nil {
		return AutofillTyped{}, err
	}
	if out.Password == "" || len(out.Password) > maxAutofillPassword || len(out.Username) > maxAutofillName*4 || strings.ContainsRune(out.Password+out.Username, 0) {
		return AutofillTyped{}, ErrProtocol
	}
	return out, nil
}

// DecodeAutofillSave reads an autofill.save event with the caps of DecodeAutofillQuery.
func DecodeAutofillSave(data []byte) (AutofillSave, error) {
	q, err := DecodeAutofillQuery(data)
	if err != nil {
		return AutofillSave{}, err
	}
	return AutofillSave{RequestID: q.RequestID, Package: q.Package, Signers: q.Signers, User: q.User, WebDomain: q.WebDomain}, nil
}

// DecodeAutofillQuery reads an autofill.query event, capping every string and list and trusting no length it reads.
func DecodeAutofillQuery(data []byte) (AutofillQuery, error) {
	var q AutofillQuery
	if len(data) > maxAutofillEvent || json.Unmarshal(data, &q) != nil || q.RequestID == "" || len(q.RequestID) > maxAutofillID {
		return AutofillQuery{}, ErrProtocol
	}
	q.Package = truncate(q.Package, 255)
	q.WebDomain = truncate(q.WebDomain, maxAutofillText)
	q.Signers = cleanAutofillSigners(q.Signers)
	q.Fields = capSlice(q.Fields, maxAutofillFields)
	for i := range q.Fields {
		q.Fields[i].Hint = truncate(q.Fields[i].Hint, 64)
		q.Fields[i].Type = truncate(q.Fields[i].Type, 64)
		q.Fields[i].Value = truncate(q.Fields[i].Value, maxAutofillText)
	}
	if q.User < 0 {
		q.User = 0
	}
	return q, nil
}

func cleanAutofillSigners(in []string) []string {
	out := make([]string, 0, min(len(in), maxAutofillSigns))
	for _, s := range in {
		if len(out) == maxAutofillSigns {
			break
		}
		if s == "" || len(s) > maxAutofillSigner {
			continue
		}
		out = append(out, s)
	}
	return out
}

// DecodeAutofillGet reads an autofill.get event with the same caps.
func DecodeAutofillGet(data []byte) (AutofillGet, error) {
	var g AutofillGet
	if len(data) > 4096 || json.Unmarshal(data, &g) != nil || g.RequestID == "" || len(g.RequestID) > maxAutofillID || g.EntryID == "" {
		return AutofillGet{}, ErrProtocol
	}
	g.EntryID = truncate(g.EntryID, 64)
	return g, nil
}

// DecodeAutofillDone reads an autofill.done event with the same caps. A reason it does not know is a failure.
func DecodeAutofillDone(data []byte) (AutofillDone, error) {
	var d AutofillDone
	if len(data) > 4096 || json.Unmarshal(data, &d) != nil || d.RequestID == "" || len(d.RequestID) > maxAutofillID || d.EntryID == "" {
		return AutofillDone{}, ErrProtocol
	}
	d.EntryID = truncate(d.EntryID, 64)
	switch {
	case d.Filled:
		d.Reason = ""
	case d.Reason != AutofillNoValue && d.Reason != AutofillGone:
		d.Reason = AutofillFailed
	}
	return d, nil
}

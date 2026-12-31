package fritzbox

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// MaxPhones is how many internet telephones a box keeps.
	MaxPhones  = 10
	maxNumbers = 50
	voip       = "X_VoIP"
	auth       = "X_AVM-DE_Auth"
	own        = "X_AVM-DE_"
	// newPhone is the index of a telephone the box does not have yet.
	newPhone = -1
)

var control = map[string]string{voip: "/upnp/control/x_voip", auth: "/upnp/control/x_auth"}

type arg struct{ name, value string }

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func envelope(service, action, token string, args []arg) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`)
	if token != "" {
		b.WriteString(`<s:Header><avm:token xmlns:avm="avm.de" s:mustUnderstand="1">` + escape(token) + `</avm:token></s:Header>`)
	}
	b.WriteString(`<s:Body><u:` + action + ` xmlns:u="urn:dslforum-org:service:` + service + `:1">`)
	for _, a := range args {
		b.WriteString("<New" + a.name + ">" + escape(a.value) + "</New" + a.name + ">")
	}
	b.WriteString(`</u:` + action + `></s:Body></s:Envelope>`)
	return b.Bytes()
}

// leaves are the texts of the elements without children, by name without a prefix.
func leaves(doc []byte) (map[string]string, error) {
	out := map[string]string{}
	d := xml.NewDecoder(bytes.NewReader(doc))
	var text strings.Builder
	leaf := false
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil || len(out) > 200 {
			return nil, fault(FaultBox, telephony.ErrProvider)
		}
		switch t := t.(type) {
		case xml.StartElement:
			leaf = true
			text.Reset()
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if leaf {
				out[t.Name.Local] = text.String()
			}
			leaf = false
		}
	}
}

func upnpFault(code string) error {
	switch code {
	case "401", "602":
		return fault(FaultOld, telephony.ErrRejected)
	case "606":
		return fault(FaultRights, telephony.ErrRejected)
	case "866":
		return errConfirm
	case "867":
		return fault(FaultConfirmBlocked, telephony.ErrRejected)
	case "868":
		return fault(FaultConfirmBusy, telephony.ErrRejected)
	}
	return fault(FaultRefused, telephony.ErrRejected)
}

// errConfirm is the box asking for a confirmation; it stays in this package.
var errConfirm = &Error{Fault: FaultConfirmNobody, kind: telephony.ErrRejected}

func (b *Box) call(ctx context.Context, service, action, token string, args ...arg) (map[string]string, error) {
	b.mu.Lock()
	err := b.heldNow()
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if b.cred.Key == "" {
		return nil, fault(FaultCertificate, telephony.ErrConnect)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+net.JoinHostPort(b.cred.Host, portSOAP)+control[service], bytes.NewReader(envelope(service, action, token, args)))
	if err != nil {
		return nil, fault(FaultAddress, telephony.ErrInvalid)
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", "urn:dslforum-org:service:"+service+":1#"+action)
	status, body, err := do(b.soap, req)
	if err != nil {
		if !errors.Is(err, telephony.ErrUnsure) {
			err = soapDown(err)
		}
		return nil, err
	}
	if status == http.StatusUnauthorized {
		b.mu.Lock()
		defer b.mu.Unlock()
		return nil, b.refuse(0)
	}
	b.mu.Lock()
	b.refused = 0
	b.mu.Unlock()
	if status != http.StatusOK && status != http.StatusInternalServerError {
		return nil, fault(FaultBox, telephony.ErrProvider)
	}
	out, err := leaves(body)
	if err != nil {
		return nil, err
	}
	if status == http.StatusInternalServerError {
		return nil, upnpFault(out["errorCode"])
	}
	return out, nil
}

// Number is a number of the box. Full is empty when the box does not say its country. Bare says that a call from it to a
// number with a country is dialled as the digits alone.
type Number struct {
	Raw, Full, Type, Index, Name string
	Bare                         bool
}

// SIM says whether the number belongs to the SIM card in the box, which alone gets SMS.
func (n Number) SIM() bool { return strings.EqualFold(n.Type, "eGSM") }

type item struct {
	fields  map[string]string
	numbers []string
}

// items reads the lists of the box: Item elements with texts, and in the list of telephones an inner list of numbers.
func items(doc string, most int) ([]item, error) {
	if strings.TrimSpace(doc) == "" {
		return nil, nil
	}
	d := xml.NewDecoder(strings.NewReader(doc))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var out []item
	var path []string
	var text strings.Builder
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil || len(path) > 16 {
			return nil, fault(FaultBox, telephony.ErrProvider)
		}
		switch t := t.(type) {
		case xml.StartElement:
			path = append(path, t.Name.Local)
			text.Reset()
			if len(path) == 2 {
				if len(out) == most {
					return out, nil
				}
				out = append(out, item{fields: map[string]string{}})
			}
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			switch name := t.Name.Local; {
			case len(path) == 3 && text.Len() > 0:
				out[len(out)-1].fields[strings.TrimPrefix(name, own)] = text.String()
			case len(path) > 3 && name == "Number" && len(out[len(out)-1].numbers) < maxNumbers:
				out[len(out)-1].numbers = append(out[len(out)-1].numbers, textcap.Line(text.String(), 40))
			}
			path = path[:len(path)-1]
			text.Reset()
		}
	}
}

func listIn(out map[string]string) string {
	for _, name := range []string{"NewNumberList", "NewX_AVM-DE_ClientList", "New" + own + "NumberList"} {
		if v := out[name]; v != "" {
			return v
		}
	}
	return ""
}

// Numbers are the numbers of the box, those of its SIM first.
func (b *Box) Numbers(ctx context.Context) ([]Number, error) {
	out, err := b.call(ctx, voip, own+"GetNumbers", "")
	if err != nil {
		return nil, err
	}
	rows, err := items(listIn(out), maxNumbers)
	if err != nil {
		return nil, err
	}
	country := ""
	if c, err := b.call(ctx, voip, own+"GetVoIPCommonCountryCode", ""); err == nil {
		if c := strings.TrimLeft(c["New"+own+"LKZ"], "+0"); len(c) <= 3 && c != "" && strings.Trim(c, "0123456789") == "" {
			country = c
		}
	} else if errors.Is(err, telephony.ErrAuth) {
		return nil, err
	}
	nums := make([]Number, 0, len(rows))
	for _, r := range rows {
		n := Number{Raw: textcap.Line(r.fields["Number"], 40), Type: textcap.Line(r.fields["Type"], 20), Index: textcap.Line(r.fields["Index"], 10), Name: textcap.Line(r.fields["Name"], 60)}
		if n.Raw == "" {
			continue
		}
		n.Full = full(n.Raw, country)
		n.Bare = n.SIM() && country == ""
		nums = append(nums, n)
	}
	slices.SortStableFunc(nums, func(a, b Number) int {
		switch {
		case a.SIM() == b.SIM():
			return 0
		case a.SIM():
			return -1
		}
		return 1
	})
	return nums, nil
}

// Phone is an internet telephone of the box.
type Phone struct {
	Index    int
	User     string
	Name     string
	Outgoing string
	Incoming []string
}

func (b *Box) Phones(ctx context.Context) ([]Phone, error) {
	out, err := b.call(ctx, voip, own+"GetClients", "")
	if err != nil {
		return nil, err
	}
	rows, err := items(listIn(out), MaxPhones*2)
	if err != nil {
		return nil, err
	}
	phones := make([]Phone, 0, len(rows))
	for _, r := range rows {
		i, err := strconv.Atoi(r.fields["ClientIndex"])
		if err != nil || i < 0 || i > 100 {
			continue
		}
		phones = append(phones, Phone{Index: i, User: textcap.Line(r.fields["ClientUsername"], 64), Name: textcap.Line(r.fields["PhoneName"], 64), Outgoing: textcap.Line(r.fields["OutGoingNumber"], 40), Incoming: r.numbers})
	}
	return phones, nil
}

var (
	phoneUser     = regexp.MustCompile(`^[0-9A-Za-z._-]{4,64}$`)
	phonePassword = regexp.MustCompile(`^[0-9A-Za-z._-]{8,64}$`)
	phoneName     = regexp.MustCompile(`^[0-9A-Za-z ._-]{1,32}$`)
)

// NewPhone is a telephone for one number of the box. With the user of one that is there it takes that one's place, so
// a setup that stopped half way leaves no second telephone.
type NewPhone struct {
	User, Password, Name string
	Number               Number
}

// SetPhone makes the telephone and gives the confirmation the box asks for.
func (b *Box) SetPhone(ctx context.Context, p NewPhone) (Phone, error) {
	if !phoneUser.MatchString(p.User) || !phonePassword.MatchString(p.Password) || !phoneName.MatchString(p.Name) || p.Number.Raw == "" {
		return Phone{}, fault(FaultInput, telephony.ErrInvalid)
	}
	have, err := b.Phones(ctx)
	if err != nil {
		return Phone{}, err
	}
	index := newPhone
	for _, h := range have {
		if h.User == p.User {
			index = h.Index
		}
	}
	if index == newPhone {
		if len(have) >= MaxPhones {
			return Phone{}, fault(FaultPhonesFull, telephony.ErrRejected)
		}
		for index = 0; slices.ContainsFunc(have, func(h Phone) bool { return h.Index == index }); index++ {
		}
	}
	in := `<?xml version="1.0"?><List><Item><Number>` + escape(p.Number.Raw) + `</Number><Type>` + escape(p.Number.Type) + `</Type><Index>` + escape(p.Number.Index) + `</Index><Name></Name></Item></List>`
	// The client id stays empty: with one the box was reported to refuse the sign-in of the telephone.
	if err := b.confirmed(ctx, own+"SetClient4",
		arg{own + "ClientIndex", strconv.Itoa(index)}, arg{own + "ClientPassword", p.Password}, arg{own + "ClientUsername", p.User},
		arg{own + "PhoneName", p.Name}, arg{own + "ClientId", ""}, arg{own + "OutGoingNumber", p.Number.Raw}, arg{own + "InComingNumbers", in}); err != nil {
		return Phone{}, err
	}
	now, err := b.Phones(ctx)
	if err != nil {
		return Phone{}, err
	}
	for _, h := range now {
		if h.User == p.User {
			return h, nil
		}
	}
	return Phone{}, fault(FaultRefused, telephony.ErrRejected)
}

// DropPhone removes the telephone with this user; one that is gone is no error.
func (b *Box) DropPhone(ctx context.Context, user string) error {
	have, err := b.Phones(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(have, func(h Phone) bool { return h.User == user && user != "" })
	if i < 0 {
		return nil
	}
	return b.confirmed(ctx, own+"DeleteClient", arg{own + "ClientIndex", strconv.Itoa(have[i].Index)})
}

// confirmed calls an action of the telephony that may need a confirmation. Asking for one starts none on the box.
func (b *Box) confirmed(ctx context.Context, action string, args ...arg) error {
	_, err := b.call(ctx, voip, action, "", args...)
	if !errors.Is(err, errConfirm) {
		return err
	}
	b.mu.Lock()
	apart := b.apart
	b.mu.Unlock()
	if apart {
		ctx = withoutCode(ctx)
	}
	c, err := b.ready(ctx)
	if err != nil {
		return err
	}
	defer func() { c.free() }()
	if c.way == WayCode {
		if err := b.confirmSession(ctx, c); err != nil {
			return err
		}
		if _, err = b.call(ctx, voip, action, "", args...); !errors.Is(err, errConfirm) {
			return err
		}
		b.mu.Lock()
		b.apart = true
		b.mu.Unlock()
		c.free()
		if c, err = b.ready(withoutCode(ctx)); err != nil {
			c.free = func() {}
			return err
		}
	}
	began := b.count(ctx)
	st, err := b.call(ctx, auth, "SetConfig", "", arg{"Action", "start"})
	if err != nil {
		if errors.Is(err, telephony.ErrUnsure) || errors.Is(err, telephony.ErrProvider) {
			b.fail(ctx, tokenVenue{b, ""}, began)
		} else {
			b.uncount(ctx, began)
		}
		return err
	}
	switch st["NewState"] {
	case "waitingforauth":
	case "anotherauthprocess":
		b.uncount(ctx, began)
		return fault(FaultConfirmBusy, telephony.ErrRejected)
	case "blocked":
		b.uncount(ctx, began)
		return fault(FaultConfirmBlocked, telephony.ErrRejected)
	default:
		b.fail(ctx, tokenVenue{b, st["NewToken"]}, began)
		return fault(FaultBox, telephony.ErrProvider)
	}
	token := st["NewToken"]
	if err := b.confirm(ctx, c, ParseAsk(st["NewMethods"]), tokenVenue{b, token}, began); err != nil {
		return err
	}
	if _, err = b.call(ctx, voip, action, token, args...); errors.Is(err, errConfirm) {
		return fault(FaultRefused, telephony.ErrRejected)
	}
	return err
}

type tokenVenue struct {
	b     *Box
	token string
}

func (v tokenVenue) state(ctx context.Context) (done, over bool, err error) {
	st, err := v.b.call(ctx, auth, "GetState", v.token)
	return st["NewState"] == "authenticated", st["NewState"] != "waitingforauth", err
}

func (v tokenVenue) code(context.Context, string) error {
	return fault(FaultConfirmNobody, telephony.ErrRejected)
}

func (v tokenVenue) cancel(ctx context.Context) {
	_, _ = v.b.call(ctx, auth, "SetConfig", v.token, arg{"Action", "stop"})
}

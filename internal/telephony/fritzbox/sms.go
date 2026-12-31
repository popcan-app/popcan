package fritzbox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// MaxPart is how many UTF-16 units the box takes in one SMS, MaxParts how many SMS one text may become.
	MaxPart     = 70
	MaxParts    = 4
	maxMessages = 1000

	// sending is how long the box may take to hand an SMS to the network, looking how long its list is asked after that.
	sending  = time.Minute
	looking  = 30 * time.Second
	lookStep = 2 * time.Second
)

type smsList struct {
	Confirms loose             `json:"tfaEnabled"`
	Messages []json.RawMessage `json:"messages"`
}

type smsRow struct {
	UID        word `json:"uid"`
	Sender     word `json:"sender"`
	Receiver   word `json:"receiver"`
	StatusName word `json:"status_name"`
	Date       word `json:"date"`
	Text       word `json:"text"`
}

var brokenZone = regexp.MustCompile(`([+-])(\d{1,2}):?(\d{2})?$`)

// readDate answers no time also for one from before SMS of today, which a box without a clock yet may write.
func readDate(s string) time.Time {
	if t := parseDate(s); t.Year() >= 2020 {
		return t
	}
	return time.Time{}
}

func parseDate(s string) time.Time {
	if len(s) > 40 {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	clock := strings.IndexByte(s, 'T')
	if clock < 0 {
		return time.Time{}
	}
	m := brokenZone.FindStringSubmatchIndex(s[clock:])
	if m == nil {
		return time.Time{}
	}
	zone := s[clock:][m[0]:m[1]]
	g := brokenZone.FindStringSubmatch(zone)
	hours := g[2]
	if len(hours) == 1 {
		hours = "0" + hours
	}
	t, err := time.Parse(time.RFC3339, s[:clock+m[0]]+g[1]+hours+":"+cmp.Or(g[3], "00"))
	if err != nil {
		return time.Time{}
	}
	return t
}

func remoteID(uid string, at time.Time) string {
	if at.IsZero() {
		return uid
	}
	return uid + "-" + strconv.FormatInt(at.Unix(), 10)
}

func (b *Box) smsList(ctx context.Context) (smsList, error) {
	a, _, err := b.page(ctx, url.Values{"page": {"smsList"}}, false)
	if err != nil {
		return smsList{}, err
	}
	var d struct {
		List *smsList `json:"smsListData"`
	}
	if json.Unmarshal(a.Data, &d) != nil {
		return smsList{}, fault(FaultBox, telephony.ErrProvider)
	}
	if d.List == nil {
		return smsList{}, fault(FaultNoSMS, telephony.ErrUnsupported)
	}
	return *d.List, nil
}

// Received are the SMS that came to the box at or after since, oldest first. One whose date cannot be read has none.
func (b *Box) Received(ctx context.Context, since time.Time) ([]telephony.Message, error) {
	l, err := b.smsList(ctx)
	if err != nil {
		return nil, err
	}
	var out []telephony.Message
	for _, raw := range l.Messages {
		var r smsRow
		if json.Unmarshal(raw, &r) != nil || r.UID == "" || len(r.UID) > 20 || r.Sender == "" {
			continue
		}
		if r.StatusName != "received" && r.StatusName != "new" && r.StatusName != "unknown" {
			continue
		}
		at, from := readDate(string(r.Date)), telephony.Normalize(string(r.Sender))
		if from == "" || !at.IsZero() && at.Before(since) {
			continue
		}
		out = append(out, telephony.Message{RemoteID: remoteID(string(r.UID), at), From: from, Text: textcap.Clean(string(r.Text), telephony.MaxText), At: at, Direction: telephony.In})
	}
	slices.SortStableFunc(out, func(a, b telephony.Message) int { return a.At.Compare(b.At) })
	return out[max(0, len(out)-maxMessages):], nil
}

// Parts splits a text into what the box takes, at a space where there is one. More than one say which they are.
func Parts(text string) []string {
	if units(text) <= MaxPart {
		if text == "" {
			return nil
		}
		return []string{text}
	}
	parts := split(text, MaxPart-len("1/2 "))
	if len(parts) > MaxParts {
		return parts
	}
	for i := range parts {
		parts[i] = fmt.Sprintf("%d/%d %s", i+1, len(parts), parts[i])
	}
	return parts
}

func units(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func split(text string, most int) []string {
	var out []string
	for text != "" {
		n, end, space, whole, before := 0, len(text), 0, 0, rune(0)
		for i, r := range text {
			if i > 0 && !joins(before, r) {
				whole = i
			}
			if n += utf16.RuneLen(r); n > most {
				end = cmp.Or(space, whole, i)
				break
			}
			if unicode.IsSpace(r) && n > most/2 {
				space = i + utf8.RuneLen(r)
			}
			before = r
		}
		out, text = append(out, text[:end]), text[end:]
	}
	return out
}

// joins says that two characters are drawn as one, as an accent or the parts of an emoji are.
func joins(before, r rune) bool {
	const joiner = '\u200d'
	return before == joiner || r == joiner || unicode.Is(unicode.M, r) || r >= 0x1f3fb && r <= 0x1f3ff
}

type applied struct {
	Apply  word `json:"apply"`
	Second word `json:"second_apply"`
	Ask    word `json:"twofactor"`
	NewUID word `json:"new_uid"`
}

func (b *Box) smsPage(ctx context.Context, form url.Values, once bool) (applied, string, error) {
	form.Set("page", "smsSendMsg")
	a, sid, err := b.page(ctx, form, once)
	if err != nil {
		return applied{}, sid, err
	}
	var d applied
	if json.Unmarshal(a.Data, &d) != nil || d.Apply == "" && d.Second == "" {
		return applied{}, sid, fault(FaultBox, telephony.ErrProvider)
	}
	return d, sid, nil
}

// became looks into the list of the box for an SMS whose sending had no answer. unsure is the answer when the list does
// not say it either. One the box only keeps gets the second step, without which it goes nowhere.
func (b *Box) became(ctx context.Context, before smsList, to, text string, unsure error) (string, error) {
	old := map[word]bool{}
	for _, raw := range before.Messages {
		var r smsRow
		if json.Unmarshal(raw, &r) == nil {
			old[r.UID] = true
		}
	}
	handed := false
	return b.watch(ctx, func(r smsRow) bool {
		if old[r.UID] || telephony.Normalize(string(r.Receiver)) != to || string(r.Text) != text {
			return false
		}
		if r.StatusName == "pending" && !handed {
			handed = true
			_ = b.handOver(ctx, to, text, string(r.UID))
		}
		return true
	}, func() (string, error) { return "", unsure })
}

// watch waits until the list says that the SMS went out or did not. missing answers for one that is not in it.
func (b *Box) watch(ctx context.Context, ours func(smsRow) bool, missing func() (string, error)) (string, error) {
	uid := ""
	for end := b.o.Now().Add(looking); ; {
		last := !b.o.Now().Before(end)
		l, err := b.smsList(ctx)
		if errors.Is(err, telephony.ErrAuth) {
			break
		}
		for _, raw := range l.Messages {
			var r smsRow
			if json.Unmarshal(raw, &r) != nil || r.UID == "" || len(r.UID) > 20 || !ours(r) {
				continue
			}
			uid = string(r.UID)
			switch r.StatusName {
			case "sent":
				return uid, nil
			case "error":
				return "", fault(FaultRefused, telephony.ErrRejected)
			}
		}
		if err == nil && uid == "" {
			if id, err := missing(); err == nil {
				return id, nil
			}
		}
		if last || b.o.Wait(ctx, lookStep) != nil {
			break
		}
	}
	if uid == "" {
		if id, err := missing(); err != nil {
			return id, err
		}
	}
	return uid, fault(FaultBox, telephony.ErrUnsure)
}

// handOver is the second step of the page, which gives an SMS the box has stored to the network.
func (b *Box) handOver(ctx context.Context, to, text, uid string) error {
	d, _, err := b.smsPage(context.WithValue(ctx, slowKey{}, true), url.Values{"recipient": {to}, "newMessage": {text}, "second_apply": {""}, "new_uid": {uid}}, true)
	switch {
	case err != nil:
		f, until := FaultOf(err)
		return faultUntil(f, telephony.ErrUnsure, until)
	case cmp.Or(d.Second, d.Apply) != "ok":
		return fault(FaultRefused, telephony.ErrUnsure)
	}
	return nil
}

// SendSMS sends one part and gives the confirmation the box asks for. A refusal that is no ErrUnsure means that
// nothing was sent.
func (b *Box) SendSMS(ctx context.Context, to, text string) (string, error) {
	if !strings.HasPrefix(to, "+") || telephony.Normalize(to) != to || text == "" || len(Parts(text)) != 1 {
		return "", fault(FaultInput, telephony.ErrInvalid)
	}
	c, err := b.ready(ctx)
	if err != nil {
		return "", err
	}
	defer c.free()
	l, err := b.smsList(ctx)
	if err != nil {
		return "", notSent(err)
	}
	if !l.Confirms {
		return "", fault(FaultConfirmOff, telephony.ErrRejected)
	}
	sid, err := b.signedIn(ctx, "")
	if err != nil {
		return "", notSent(err)
	}
	if st, err := b.twofactor(ctx, sid, "tfa_active", ""); err != nil {
		return "", notSent(err)
	} else if st.Active {
		return "", fault(FaultConfirmBusy, telephony.ErrRejected)
	}
	form := func() url.Values { return url.Values{"recipient": {to}, "newMessage": {text}} }
	// A confirmation that began goes on when the asker is gone, because one that is dropped counts as failed.
	ctx = context.WithoutCancel(ctx)
	began := b.count(ctx)
	first := form()
	first.Set("apply", "")
	d, sid, err := b.smsPage(ctx, first, false)
	if err != nil {
		if err = maySent(err); errors.Is(err, telephony.ErrUnsure) {
			b.fail(ctx, sidVenue{b, sid}, began)
		} else {
			b.uncount(ctx, began)
		}
		return "", err
	}
	if d.Apply != "twofactor" {
		b.uncount(ctx, began)
	} else {
		if err := b.confirm(ctx, c, ParseAsk(string(d.Ask)), sidVenue{b, sid}, began); err != nil {
			return "", notSent(err)
		}
		again := form()
		again.Set("apply", "")
		again.Set("confirmed", "")
		again.Set("twofactor", "")
		if d, sid, err = b.smsPage(context.WithValue(ctx, slowKey{}, true), again, true); err != nil {
			if err = maySent(err); errors.Is(err, telephony.ErrUnsure) {
				return b.became(ctx, l, to, text, err)
			}
			return "", err
		}
		if d.Apply == "twofactor" {
			b.fail(ctx, sidVenue{b, sid}, time.Time{})
		}
	}
	switch d.Apply {
	case "ok":
	case "valerror", "saveerror", "confirm", "twofactor":
		return "", fault(FaultRefused, telephony.ErrRejected)
	default:
		return "", fault(FaultBox, telephony.ErrUnsure)
	}
	if d.NewUID == "" || len(d.NewUID) > 20 {
		return "", nil
	}
	uid := string(d.NewUID)
	err = b.handOver(ctx, to, text, uid)
	return b.watch(ctx, func(r smsRow) bool { return string(r.UID) == uid }, func() (string, error) { return uid, err })
}

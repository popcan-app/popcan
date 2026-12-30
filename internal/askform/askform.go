// Package askform is what a question to the owner is made of: its fields, the answer to them and an amount of money.
package askform

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

var ErrInvalid = errors.New("askform: invalid")

const (
	KindChoice  = "choice"
	KindSize    = "size"
	KindText    = "text"
	KindAddress = "address"
	KindDate    = "date"
	KindNumber  = "number"
	KindInteger = "integer"
	KindBoolean = "boolean"

	MaxFields  = 12
	MaxOptions = 30
	MaxOption  = 200
	MaxName    = 64
	MaxLabel   = 120
	MaxHint    = 300
	MaxText    = 1000
	MaxAnswer  = 16 << 10
	dateLayout = "2006-01-02"
)

var Kinds = []string{KindChoice, KindSize, KindText, KindAddress, KindDate, KindNumber, KindInteger, KindBoolean}

// AskOption is one answer to pick. It is written as an object and read from a plain string too.
type AskOption struct {
	Label string `json:"label"`
	Note  string `json:"note,omitempty" doc:"What it means, in one line"`
	Best  bool   `json:"best,omitempty" doc:"The one the agent recommends"`
}

func (o *AskOption) UnmarshalJSON(raw []byte) error {
	if len(raw) > 0 && raw[0] == '"' {
		*o = AskOption{}
		return json.Unmarshal(raw, &o.Label)
	}
	type object AskOption
	var v object
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	*o = AskOption(v)
	return nil
}

// OptionsOf are options with nothing but a label.
func OptionsOf(labels ...string) []AskOption {
	if len(labels) == 0 {
		return nil
	}
	out := make([]AskOption, len(labels))
	for i, l := range labels {
		out[i].Label = l
	}
	return out
}

// Labels are the texts of options, which is also what an answer names them by.
func Labels(options []AskOption) []string {
	out := make([]string, len(options))
	for i, o := range options {
		out[i] = o.Label
	}
	return out
}

type AskField struct {
	Name     string      `json:"name"`
	Kind     string      `json:"kind" enum:"choice,size,text,address,date,number,integer,boolean"`
	Label    string      `json:"label"`
	Hint     string      `json:"hint,omitempty"`
	Options  []AskOption `json:"options,omitempty"`
	Min      *float64    `json:"min,omitempty"`
	Max      *float64    `json:"max,omitempty"`
	Optional bool        `json:"optional,omitempty"`
	Several  bool        `json:"several,omitempty" doc:"More than one option may be picked; the answer is an array of strings"`
	Own      bool        `json:"own,omitempty" doc:"The answer may also be the owner's own words instead of an option"`
}

var (
	nameShape = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)
	// A secret typed here would reach the agent: those go through credentials_request.
	secret = regexp.MustCompile(`(?i)pass\s?-?(word|code|phrase)|passwd|\bpwd\b|\b(pin|cvv2?|cvc2?|otp|2fa|totp|secrets?)\b|one[\s-]?time|(verification|security|sms|auth\w*|confirmation|log ?in|sign-? ?in)[\s-]*code|card[\s-]*(number|no\b|code)|\b(recovery|seed|private|api)[\s-]*(key|phrase|word|code|token)|\btoken\b|пароль|код из смс|пин-?код`)
)

// Secret says whether a text asks for something an agent must never read.
func Secret(text string) bool { return secret.MatchString(split(text)) }

var camel = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func split(s string) string { return camel.ReplaceAllString(strings.ReplaceAll(s, "_", " "), "$1 $2") }

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Clean checks the fields an agent or a skill asks for.
func Clean(in []AskField) ([]AskField, error) {
	if len(in) == 0 || len(in) > MaxFields {
		return nil, bad("name 1 to %d fields", MaxFields)
	}
	out := make([]AskField, 0, len(in))
	for _, f := range in {
		if !nameShape.MatchString(f.Name) || slices.ContainsFunc(out, func(o AskField) bool { return o.Name == f.Name }) {
			return nil, bad("each field needs its own short name")
		}
		if !slices.Contains(Kinds, f.Kind) {
			return nil, bad("kind is one of %s", strings.Join(Kinds, ", "))
		}
		f.Label, f.Hint = textcap.Line(f.Label, MaxLabel), textcap.Line(f.Hint, MaxHint)
		if f.Label == "" {
			f.Label = f.Name
		}
		if Secret(f.Name) || Secret(f.Label) || Secret(f.Hint) {
			return nil, bad("%s looks like a password, code or card number; ask for it with credentials_request, never here", f.Name)
		}
		n := len(f.Options)
		labels := textcap.List(Labels(f.Options), MaxOptions, MaxOption)
		// Decode does not know notes, several choices and own answers yet, so nobody is offered them.
		f.Options, f.Several, f.Own = OptionsOf(labels...), false, false
		seen := map[string]bool{}
		for _, o := range labels {
			if seen[o] {
				return nil, bad("the options of %s repeat", f.Name)
			}
			seen[o] = true
		}
		switch {
		case n > MaxOptions || n != len(f.Options):
			return nil, bad("%s takes up to %d short options", f.Name, MaxOptions)
		case f.Kind == KindChoice && n == 0:
			return nil, bad("%s needs options", f.Name)
		case f.Kind != KindChoice && f.Kind != KindSize && n > 0:
			return nil, bad("only choice and size take options")
		case f.Kind != KindNumber && f.Kind != KindInteger && (f.Min != nil || f.Max != nil):
			return nil, bad("only number and integer take min and max")
		case f.Min != nil && f.Max != nil && *f.Min > *f.Max:
			return nil, bad("min of %s is above max", f.Name)
		}
		if n == 0 {
			f.Options = nil
		}
		out = append(out, f)
	}
	return out, nil
}

// Decode checks an owner's answer against the fields and writes it in one form. It reads untrusted input.
func Decode(fields []AskField, raw []byte) (json.RawMessage, error) {
	if len(raw) == 0 || len(raw) > MaxAnswer {
		return nil, ErrInvalid
	}
	var in map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&in) != nil || in == nil {
		return nil, ErrInvalid
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, ErrInvalid
	}
	out := map[string]any{}
	for _, f := range fields {
		v, ok := in[f.Name]
		delete(in, f.Name)
		if s, isText := v.(string); !ok || v == nil || isText && strings.TrimSpace(s) == "" {
			if !f.Optional {
				return nil, bad("%s is missing", f.Name)
			}
			continue
		}
		c, err := value(f, v)
		if err != nil {
			return nil, err
		}
		out[f.Name] = c
	}
	if len(in) > 0 {
		return nil, bad("the answer has a field nobody asked for")
	}
	return json.Marshal(out)
}

func value(f AskField, v any) (any, error) {
	wrong := bad("%s does not fit", f.Name)
	switch f.Kind {
	case KindBoolean:
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return nil, wrong
	case KindNumber, KindInteger:
		n, ok := v.(json.Number)
		if !ok {
			return nil, wrong
		}
		x, err := n.Float64()
		if err != nil || math.IsInf(x, 0) || math.Abs(x) > 1e15 || f.Min != nil && x < *f.Min || f.Max != nil && x > *f.Max {
			return nil, wrong
		}
		if f.Kind == KindInteger {
			if x != math.Trunc(x) {
				return nil, wrong
			}
			return int64(x), nil
		}
		return x, nil
	}
	s, ok := v.(string)
	if !ok || len(s) > 4*MaxText {
		return nil, wrong
	}
	if len(f.Options) > 0 {
		if !slices.Contains(Labels(f.Options), s) {
			return nil, wrong
		}
		return s, nil
	}
	if f.Kind == KindDate {
		if _, err := time.Parse(dateLayout, s); err != nil {
			return nil, wrong
		}
		return s, nil
	}
	clean := textcap.Line(s, MaxText)
	if f.Kind == KindText || f.Kind == KindAddress {
		clean = strings.TrimSpace(textcap.Clean(s, MaxText))
	}
	if clean == "" {
		return nil, wrong
	}
	return clean, nil
}

// Missing are fields for the required parameters of a function that were not given. names holds those no field fits.
func Missing(schema json.RawMessage, given json.RawMessage) (fields []AskField, names []string, err error) {
	s, err := scripthost.ParseSchema(schema)
	if err != nil {
		return nil, nil, ErrInvalid
	}
	have := map[string]json.RawMessage{}
	if len(given) > 0 && json.Unmarshal(given, &have) != nil {
		return nil, nil, bad("params is an object")
	}
	for _, name := range slices.Sorted(slices.Values(s.Required)) {
		if v, ok := have[name]; ok && string(v) != "null" {
			continue
		}
		p := s.Properties[name]
		if p == nil {
			names = append(names, name)
			continue
		}
		f := AskField{Name: name, Label: label(name), Hint: textcap.Line(p.Description, MaxHint), Min: p.Minimum, Max: p.Maximum}
		switch {
		case len(p.Enum) > 0:
			f.Kind, f.Min, f.Max = KindChoice, nil, nil
			for _, e := range p.Enum {
				o, ok := e.(string)
				if !ok {
					f.Kind = ""
					break
				}
				f.Options = append(f.Options, AskOption{Label: o})
			}
			if f.Kind != "" && strings.Contains(strings.ToLower(name), "size") {
				f.Kind = KindSize
			}
		case p.Type == "boolean":
			f.Kind = KindBoolean
		case p.Type == "integer":
			f.Kind = KindInteger
		case p.Type == "number":
			f.Kind = KindNumber
		case p.Type == "string" && p.Format == "date":
			f.Kind = KindDate
		case p.Type == "string" && p.Format == "address":
			f.Kind = KindAddress
		case p.Type == "string" && p.Format == "size":
			f.Kind = KindSize
		case p.Type == "string":
			f.Kind = KindText
		}
		if f.Kind == "" || !nameShape.MatchString(name) || Secret(name) || Secret(p.Description) || len(fields) == MaxFields {
			names = append(names, name)
			continue
		}
		if c, cerr := Clean([]AskField{f}); cerr != nil {
			names = append(names, name)
		} else {
			fields = append(fields, c[0])
		}
	}
	return fields, names, nil
}

func label(name string) string {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(split(name), "-", " ")))
	if s == "" {
		return name
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// AskPayment is what the owner sees before money leaves. Amount is empty when the skill does not know it.
type AskPayment struct {
	Amount   string `json:"amount,omitempty" doc:"Decimal amount; empty when it is not known"`
	Currency string `json:"currency,omitempty"`
	To       string `json:"to,omitempty"`
	Unknown  bool   `json:"unknown,omitempty" doc:"The amount is not known, so no limit can hold it"`

	Limit         string `json:"limit,omitempty" doc:"What agents may pay at once without asking; empty while every payment is asked for"`
	DayLimit      string `json:"dayLimit,omitempty"`
	Spent         string `json:"spent,omitempty" doc:"What agents paid in the last 24 hours, in limitCurrency"`
	LimitCurrency string `json:"limitCurrency,omitempty"`
}

// Milli is how many parts of one unit an amount is kept in.
const Milli = 1000

var (
	amountShape = regexp.MustCompile(`^(\d{1,9})(?:\.(\d{1,3}))?$`)
	currency    = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Amount reads a decimal amount into thousandths.
func Amount(s string) (int64, bool) {
	m := amountShape.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	whole, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, false
	}
	part, err := strconv.ParseInt((m[2] + "000")[:3], 10, 64)
	if err != nil {
		return 0, false
	}
	return whole*Milli + part, true
}

func FormatAmount(milli int64) string {
	s := fmt.Sprintf("%d.%03d", milli/Milli, milli%Milli)
	return strings.TrimSuffix(s, "0")
}

func Currency(s string) bool { return currency.MatchString(s) }

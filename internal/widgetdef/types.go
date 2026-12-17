package widgetdef

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

type WidgetDefinition struct {
	Version    int    `json:"version"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Icon       string `json:"icon,omitempty"`
	Accent     string `json:"accent,omitempty"`
	Tone       string `json:"tone,omitempty"`
	Size       string `json:"size,omitempty"`
	HideHeader bool   `json:"hideHeader,omitempty"`
	Flush      bool   `json:"flush,omitempty"`
	Mono       bool   `json:"mono,omitempty"`
	Maker      string `json:"maker,omitempty"`
	UpdatedAt  int64  `json:"updatedAt,omitempty"`
	Face       *Face  `json:"face,omitempty"`
	Blocks     Blocks `json:"blocks"`
}

type Block interface{ Type() string }

type Blocks []Block

type Text struct {
	Text string `json:"text"`
}

type Ring struct {
	Value float64  `json:"value"`
	Max   *float64 `json:"max,omitempty"`
	Label string   `json:"label"`
}

type Stat struct {
	Value   string `json:"value"`
	Unit    string `json:"unit,omitempty"`
	Delta   string `json:"delta,omitempty"`
	Caption string `json:"caption,omitempty"`
	Variant string `json:"variant,omitempty"`
	Ring    *Ring  `json:"ring,omitempty"`
}

type Progress struct {
	Value     float64  `json:"value"`
	Max       *float64 `json:"max,omitempty"`
	Label     string   `json:"label"`
	ValueText string   `json:"valueText,omitempty"`
	Suffix    string   `json:"suffix,omitempty"`
	Caption   string   `json:"caption,omitempty"`
	Variant   string   `json:"variant,omitempty"`
}

type Tier struct {
	Name  string   `json:"name"`
	Value float64  `json:"value"`
	Max   *float64 `json:"max,omitempty"`
	Label string   `json:"label"`
	Next  string   `json:"next,omitempty"`
}

type ListItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Detail      string `json:"detail,omitempty"`
	Value       string `json:"value,omitempty"`
	Status      string `json:"status,omitempty"`
	StatusLabel string `json:"statusLabel,omitempty"`
	Image       string `json:"image,omitempty"`
}

type List struct {
	Items    []ListItem `json:"items"`
	MaxItems *int       `json:"maxItems,omitempty"`
	Empty    string     `json:"empty,omitempty"`
	Mono     bool       `json:"mono,omitempty"`
}

type Series struct {
	ID     string    `json:"id"`
	Label  string    `json:"label"`
	Tone   string    `json:"tone,omitempty"`
	Values []float64 `json:"values"`
}

type Chart struct {
	Kind       string    `json:"kind"`
	Values     []float64 `json:"values,omitzero"`
	Series     []Series  `json:"series,omitempty"`
	Labels     []string  `json:"labels,omitempty"`
	Label      string    `json:"label"`
	Bleed      bool      `json:"bleed,omitempty"`
	Empty      string    `json:"empty,omitempty"`
	StartLabel string    `json:"startLabel,omitempty"`
	EndLabel   string    `json:"endLabel,omitempty"`
}

// Code is given by format and value; Render fills kind and modules or bars for the panel.
type Code struct {
	Format  string   `json:"format,omitempty"`
	Value   string   `json:"value,omitempty"`
	ECLevel string   `json:"ecLevel,omitempty"`
	Version int      `json:"version,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	Modules []string `json:"modules,omitempty"`
	Bars    []int    `json:"bars,omitempty"`
	Label   string   `json:"label"`
	Caption string   `json:"caption,omitempty"`
}

type Image struct {
	Src string `json:"src"`
	Alt string `json:"alt"`
}

type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Field struct {
	Kind        string        `json:"kind"`
	Name        string        `json:"name"`
	Label       string        `json:"label"`
	Description string        `json:"description,omitempty"`
	Required    bool          `json:"required,omitempty"`
	Placeholder string        `json:"placeholder,omitempty"`
	MaxLength   *float64      `json:"maxLength,omitempty"`
	Multiline   bool          `json:"multiline,omitempty"`
	Min         *float64      `json:"min,omitempty"`
	Max         *float64      `json:"max,omitempty"`
	Step        *float64      `json:"step,omitempty"`
	Unit        string        `json:"unit,omitempty"`
	Options     []FieldOption `json:"options,omitempty"`
}

type Button struct {
	Label   string  `json:"label"`
	Action  string  `json:"action"`
	Variant string  `json:"variant,omitempty"`
	Fields  []Field `json:"fields,omitempty"`
}

type Row struct {
	Blocks Blocks `json:"blocks"`
}

type Divider struct{}

type Updated struct {
	At int64  `json:"at,omitempty"`
	By string `json:"by,omitempty"`
}

type Caption struct {
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

type RingBlock struct {
	Ring
}

type CTA struct {
	Icon   string  `json:"icon"`
	Text   string  `json:"text"`
	Label  string  `json:"label"`
	Action string  `json:"action"`
	Fields []Field `json:"fields,omitempty"`
}

type Shortcut struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Icon   string `json:"icon"`
	Action string `json:"action"`
	Accent string `json:"accent,omitempty"`
	Title  string `json:"title,omitempty"`
}

type Shortcuts struct {
	Items []Shortcut `json:"items"`
}

type Shot struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Src    string `json:"src,omitempty"`
	Failed bool   `json:"failed,omitempty"`
	Action string `json:"action,omitempty"`
}

type Gallery struct {
	Items []Shot `json:"items"`
}

type Stamps struct {
	Have  int    `json:"have"`
	Of    int    `json:"of"`
	Label string `json:"label"`
}

type Meter struct {
	Value float64  `json:"value"`
	Max   *float64 `json:"max,omitempty"`
	Label string   `json:"label"`
	Tone  string   `json:"tone,omitempty"`
}

type Pass struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Subtitle     string  `json:"subtitle,omitempty"`
	Tone         string  `json:"tone,omitempty"`
	Color        string  `json:"color,omitempty"`
	Icon         string  `json:"icon,omitempty"`
	Number       string  `json:"number,omitempty"`
	RevealNumber bool    `json:"revealNumber,omitempty"`
	Balance      string  `json:"balance,omitempty"`
	Unit         string  `json:"unit,omitempty"`
	Note         string  `json:"note,omitempty"`
	Stamps       *Stamps `json:"stamps,omitempty"`
	Meter        *Meter  `json:"meter,omitempty"`
	Code         *Code   `json:"code,omitempty"`
}

type Wallet struct {
	Pass Pass `json:"pass"`
}

func (*Text) Type() string      { return "text" }
func (*Stat) Type() string      { return "stat" }
func (*Progress) Type() string  { return "progress" }
func (*Tier) Type() string      { return "tier" }
func (*List) Type() string      { return "list" }
func (*Chart) Type() string     { return "chart" }
func (*Code) Type() string      { return "code" }
func (*Image) Type() string     { return "image" }
func (*Button) Type() string    { return "button" }
func (*Row) Type() string       { return "row" }
func (*Divider) Type() string   { return "divider" }
func (*Updated) Type() string   { return "updated" }
func (*Caption) Type() string   { return "caption" }
func (*RingBlock) Type() string { return "ring" }
func (*CTA) Type() string       { return "cta" }
func (*Shortcuts) Type() string { return "shortcuts" }
func (*Gallery) Type() string   { return "gallery" }
func (*Wallet) Type() string    { return "wallet" }

var factories = map[string]func() Block{
	"text": func() Block { return &Text{} }, "stat": func() Block { return &Stat{} }, "progress": func() Block { return &Progress{} },
	"tier": func() Block { return &Tier{} }, "list": func() Block { return &List{} }, "chart": func() Block { return &Chart{} },
	"code": func() Block { return &Code{} }, "image": func() Block { return &Image{} }, "button": func() Block { return &Button{} },
	"row": func() Block { return &Row{} }, "divider": func() Block { return &Divider{} }, "updated": func() Block { return &Updated{} },
	"caption": func() Block { return &Caption{} }, "ring": func() Block { return &RingBlock{} }, "cta": func() Block { return &CTA{} },
	"shortcuts": func() Block { return &Shortcuts{} }, "gallery": func() Block { return &Gallery{} }, "wallet": func() Block { return &Wallet{} },
}

func strict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.More() {
		return errors.New("trailing data")
	}
	return nil
}

func (bs *Blocks) UnmarshalJSON(raw []byte) error {
	d := &decoder{}
	out, err := d.list(raw, "blocks", 0)
	if err != nil {
		return err
	}
	*bs = out
	return nil
}

// DropUnknown decodes blocks like Blocks itself, but a block this version cannot read is left out instead of failing all.
func DropUnknown(raw []byte) (Blocks, error) { return (&decoder{lenient: true}).list(raw, "blocks", 0) }

type decoder struct {
	blocks  int
	lenient bool
}

func (d *decoder) list(raw []byte, path string, depth int) (Blocks, error) {
	if len(raw) > MaxRawBytes {
		return nil, &Error{Path: path, Code: "too_long"}
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, &Error{Path: path, Code: "type"}
	}
	if items == nil {
		return nil, nil
	}
	if len(items) > MaxBlocks {
		return nil, &Error{Path: path, Code: "too_many"}
	}
	out := make(Blocks, 0, len(items))
	for i, item := range items {
		got, err := d.block(item, idx(path, i), depth)
		if err != nil {
			if d.lenient {
				continue
			}
			return nil, err
		}
		d.blocks += len(got)
		if d.blocks > MaxBlocks {
			return nil, &Error{Path: idx(path, i), Code: "too_many_blocks"}
		}
		out = append(out, got...)
	}
	return out, nil
}

type probe struct {
	Type *string         `json:"type"`
	Kind json.RawMessage `json:"kind"`
}

type rowBody struct {
	Type   string          `json:"type"`
	Blocks json.RawMessage `json:"blocks"`
}

func (d *decoder) block(raw json.RawMessage, path string, depth int) ([]Block, error) {
	var p probe
	if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &p) != nil {
		if len(raw) > 0 && raw[0] == '{' {
			return nil, &Error{Path: path + ".type", Code: "type"}
		}
		return nil, &Error{Path: path, Code: "type"}
	}
	if p.Type == nil {
		if p.Kind != nil {
			return decodeLegacy(raw, path)
		}
		return nil, &Error{Path: path + ".type", Code: "required"}
	}
	typ := *p.Type
	if typ == "row" {
		if depth >= MaxRowDepth {
			return nil, &Error{Path: path, Code: "too_deep"}
		}
		var r rowBody
		if err := strict(raw, &r); err != nil {
			return nil, &Error{Path: path, Code: "type", Hint: jsonHint(err)}
		}
		if r.Blocks == nil {
			return []Block{&Row{}}, nil
		}
		inner, err := d.list(r.Blocks, at(path, "blocks"), depth+1)
		if err != nil {
			return nil, err
		}
		return []Block{&Row{Blocks: inner}}, nil
	}
	mk, ok := factories[typ]
	if !ok {
		if text := fallbackOf(raw); text != "" {
			return []Block{&Text{Text: text}}, nil
		}
		return nil, &Error{Path: path + ".type", Code: "unknown_type", Hint: enumHint(typ, BlockTypes) + "; a block with a fallback text is shown as that text"}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, &Error{Path: path, Code: "type"}
	}
	delete(fields, "type")
	rest, err := json.Marshal(fields)
	if err != nil {
		return nil, &Error{Path: path, Code: "type"}
	}
	b := mk()
	if err := strict(rest, b); err != nil {
		if IsFaceBlock(b) {
			return nil, explain(rest, reflect.TypeOf(b), path, err)
		}
		if inner, ok := errors.AsType[*Error](err); ok {
			return nil, &Error{Path: path + "." + inner.Path, Code: inner.Code, Hint: inner.Hint}
		}
		return nil, &Error{Path: path, Code: "type", Hint: jsonHint(err)}
	}
	return []Block{b}, nil
}

func fallbackOf(raw json.RawMessage) string {
	var f struct {
		Fallback string `json:"fallback"`
	}
	if json.Unmarshal(raw, &f) != nil {
		return ""
	}
	return textcap.Line(f.Fallback, MaxLabelLength)
}

func jsonHint(err error) string {
	if _, want, got, ok := scripthost.TypeMismatch(err); ok {
		ute, _ := errors.AsType[*json.UnmarshalTypeError](err)
		return "field " + textcap.Line(ute.Field, 64) + " must be " + want + "; got " + got
	}
	msg := err.Error()
	if f, ok := bytes.CutPrefix([]byte(msg), []byte("json: unknown field ")); ok {
		return "unknown field " + textcap.Line(string(f), 48)
	}
	return ""
}

func (bs Blocks) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, b := range bs {
		if i > 0 {
			buf.WriteByte(',')
		}
		if b == nil || reflect.ValueOf(b).IsNil() {
			return nil, errors.New("widgetdef: nil block")
		}
		body, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		buf.WriteString(`{"type":`)
		t, _ := json.Marshal(b.Type())
		buf.Write(t)
		if len(body) > 2 {
			buf.WriteByte(',')
			buf.Write(body[1:])
		} else {
			buf.WriteByte('}')
		}
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

func (Blocks) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type:        huma.TypeArray,
		Description: "Blocks of the label kit's widget schema version 1 (widget.schema.json), parsed by the panel with parseWidget",
		MaxItems:    new(MaxBlocks),
		Items: &huma.Schema{
			Type:                 huma.TypeObject,
			Required:             []string{"type"},
			AdditionalProperties: true,
			Properties: map[string]*huma.Schema{
				"type": {Type: huma.TypeString, Enum: anyOf(BlockTypes)},
			},
		},
	}
}

func anyOf(list []string) []any {
	out := make([]any, 0, len(list))
	for _, s := range list {
		out = append(out, s)
	}
	return out
}

func walk(bs Blocks, fn func(Block)) {
	for _, b := range bs {
		fn(b)
		if r, ok := b.(*Row); ok {
			walk(r.Blocks, fn)
		}
	}
}

// Actions lists every action the face and the blocks name, nested rows included.
func Actions(face *Face, bs Blocks) []string {
	var out []string
	add := func(a string) {
		if a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	if face != nil {
		for _, part := range face.parts("face") {
			for _, b := range part.buttons {
				add(b.Action)
			}
			for _, r := range part.rows {
				add(r.Action)
			}
		}
	}
	walk(bs, func(b Block) {
		switch v := b.(type) {
		case *Prompt:
			add(v.Action)
		case *Checklist:
			add(v.Action)
		case *Counter:
			add(v.Action)
		case *Choice:
			add(v.Action)
		case *Scroll:
			for _, it := range v.Items {
				add(it.Action)
			}
		case *Button:
			add(v.Action)
		case *CTA:
			add(v.Action)
		case *Shortcuts:
			for _, it := range v.Items {
				add(it.Action)
			}
		case *Gallery:
			for _, it := range v.Items {
				add(it.Action)
			}
		}
	})
	return out
}

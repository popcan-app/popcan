package widgetdef

import (
	"cmp"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/textcap"
)

// Parse decodes a stored widget with unknown fields refused and checks it.
func Parse(raw []byte) (WidgetDefinition, error) {
	if len(raw) > MaxBytes {
		return WidgetDefinition{}, &Error{Path: "", Code: "too_long"}
	}
	var w WidgetDefinition
	if err := strict(raw, &w); err != nil {
		if e, ok := errors.AsType[*Error](err); ok {
			return WidgetDefinition{}, e
		}
		return WidgetDefinition{}, &Error{Path: "", Code: "type", Hint: jsonHint(err)}
	}
	if err := Check(&w, Stored); err != nil {
		return WidgetDefinition{}, err
	}
	return w, nil
}

// MaxArgsBytes caps a whole tool call or skill argument that carries a definition or blocks.
const MaxArgsBytes = MaxRawBytes + 4<<10

// Decode reads a definition or blocks from an agent, a skill or an MCP client into v: size capped, unknown fields refused.
func Decode(raw []byte, v any) error {
	if len(raw) > MaxArgsBytes {
		return &Error{Path: "", Code: "too_long"}
	}
	if err := strict(raw, v); err != nil {
		if e, ok := errors.AsType[*Error](err); ok {
			return e
		}
		return explain(raw, reflect.TypeOf(v), "", err)
	}
	return nil
}

// ParseBlocks decodes stored blocks, legacy ones converted, and checks them.
func ParseBlocks(raw []byte) (Blocks, error) {
	if len(raw) > MaxBytes {
		return nil, &Error{Path: "blocks", Code: "too_long"}
	}
	var bs Blocks
	if err := json.Unmarshal(raw, &bs); err != nil {
		if e, ok := errors.AsType[*Error](err); ok {
			return nil, e
		}
		return nil, &Error{Path: "blocks", Code: "type"}
	}
	if err := CheckBlocks(bs); err != nil {
		return nil, err
	}
	return bs, nil
}

// PhotoTones are the lightest, the darkest and the average colour of a photo's blurred copy, as #rrggbb.
type PhotoTones struct {
	Light   string
	Dark    string
	Average string
}

// Look measures a stored photo for the glass over it.
type Look func(assetID string) (PhotoTones, bool)

func clone(bs Blocks) (Blocks, error) {
	raw, err := json.Marshal(bs)
	if err != nil {
		return nil, err
	}
	var out Blocks
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Render turns a stored widget into the panel's form: codes encoded into modules or bars, asset refs into /media/ paths.
// Stored widgets were checked when they were saved; Render checks the result again before it is shown.
func Render(w WidgetDefinition) (WidgetDefinition, error) { return RenderWith(w, nil) }

// RenderWith is Render with the glass of photos.
func RenderWith(w WidgetDefinition, look Look) (WidgetDefinition, error) {
	bs, err := clone(w.Blocks)
	if err != nil {
		return WidgetDefinition{}, &Error{Path: "blocks", Code: "invalid"}
	}
	w.Blocks = bs
	r := &renderer{look: look, maker: cmp.Or(textcap.Line(w.Maker, MaxFaceLabel), DefaultMaker)}
	if w.Face != nil {
		if w.Face, err = cloneFace(w.Face); err != nil {
			return WidgetDefinition{}, &Error{Path: "face", Code: "invalid"}
		}
		if err := r.face(w.Face); err != nil {
			return WidgetDefinition{}, err
		}
	}
	if err := r.blocks("blocks", w.Blocks); err != nil {
		return WidgetDefinition{}, err
	}
	if w.Blocks == nil {
		w.Blocks = Blocks{}
	}
	if err := Check(&w, View); err != nil {
		return WidgetDefinition{}, err
	}
	return w, nil
}

func media(ref string) string {
	if id, ok := assets.ParseRef(ref); ok {
		return MediaPrefix + id
	}
	return ref
}

func cloneFace(f *Face) (*Face, error) {
	raw, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	type plain Face
	out := &Face{}
	return out, json.Unmarshal(raw, (*plain)(out))
}

type renderer struct {
	cells int
	look  Look
	maker string
}

func (r *renderer) face(f *Face) error {
	if f.Code != nil {
		if err := r.encode("face.code", f.Code); err != nil {
			return err
		}
	}
	if p := f.Picture; p != nil {
		id, ok := assets.ParseRef(p.Src)
		p.Src = media(p.Src)
		if ok && p.Kind == "photo" && r.look != nil {
			if t, known := r.look(id); known {
				p.Blur, p.Light, p.Dark, p.Average = p.Src+BlurSuffix, t.Light, t.Dark, t.Average
			}
		}
		for i := range p.Images {
			p.Images[i].Src = media(p.Images[i].Src)
		}
	}
	for _, part := range f.parts("face") {
		for i := range part.rows {
			part.rows[i].Image = media(part.rows[i].Image)
		}
	}
	return nil
}

// secret encodes a reveal block's code to learn that it can be drawn, then takes the secret out.
func (r *renderer) secret(path string, v *Reveal) error {
	if v.Secret != nil && v.Secret.Code != nil {
		if err := r.encode(at(path, "secret.code"), v.Secret.Code); err != nil {
			return err
		}
	}
	v.Shape, v.Secret = v.shownShape(), nil
	return nil
}

// RenderSecret is what a reveal block shows after the tap, its code drawn as modules or bars.
func RenderSecret(s Secret) (Secret, error) {
	if s.Code == nil {
		return s, nil
	}
	c := *s.Code
	if err := (&renderer{}).encode("secret.code", &c); err != nil {
		return Secret{}, err
	}
	return Secret{Code: &c}, nil
}

// WithoutSecrets is a copy of the blocks for lists: reveal blocks keep their words and say what kind of secret they hold.
func WithoutSecrets(bs Blocks) Blocks {
	out := slices.Clone(bs)
	for i, b := range out {
		if v, ok := b.(*Reveal); ok {
			cp := *v
			cp.Shape, cp.Secret = v.shownShape(), nil
			out[i] = &cp
		}
	}
	return out
}

func (r *renderer) blocks(path string, bs Blocks) error {
	for i, b := range bs {
		p := idx(path, i)
		switch v := b.(type) {
		case *Reveal:
			if err := r.secret(p, v); err != nil {
				return err
			}
		case *Prompt:
			if v.Via = skillOf(v.Action); v.Action == ActionAnswer {
				v.Via = r.maker
			}
		case *Scroll:
			for j := range v.Items {
				v.Items[j].Image = media(v.Items[j].Image)
			}
		case *Code:
			if err := r.encode(p, v); err != nil {
				return err
			}
		case *Image:
			v.Src = media(v.Src)
		case *List:
			for j := range v.Items {
				v.Items[j].Image = media(v.Items[j].Image)
			}
		case *Gallery:
			for j := range v.Items {
				v.Items[j].Src = media(v.Items[j].Src)
			}
		case *Wallet:
			if v.Pass.Code != nil {
				if err := r.encode(at(p, "pass.code"), v.Pass.Code); err != nil {
					return err
				}
			}
		case *Row:
			if err := r.blocks(at(p, "blocks"), v.Blocks); err != nil {
				return err
			}
		}
		if f, ok := b.(interface{ fill(string) }); ok {
			f.fill(plainText(b))
		}
	}
	return nil
}

func (r *renderer) encode(path string, c *Code) error {
	code, err := barcode.Encode(barcode.Format(c.Format), c.Value, barcode.Options{ECLevel: c.ECLevel, Version: c.Version})
	if err != nil {
		hint := "cannot be encoded"
		if be, ok := errors.AsType[*barcode.Error](err); ok {
			hint = strings.TrimPrefix(be.Error(), "barcode: ")
		}
		return &Error{Path: path, Code: "code", Hint: hint}
	}
	r.cells += len(code.Bars)
	for _, row := range code.Modules {
		r.cells += len(row)
	}
	if r.cells > MaxCodeCells {
		return &Error{Path: path, Code: "too_large", Hint: "the codes of one widget draw too many modules and bars"}
	}
	c.Kind, c.Modules, c.Bars = code.Kind(), code.Modules, code.Bars
	c.Format, c.Value, c.ECLevel, c.Version = "", "", "", 0
	return nil
}

// CheckCodes encodes every code once so a value the format refuses is reported when the widget is saved.
func CheckCodes(face *Face, bs Blocks) error {
	cp, err := clone(bs)
	if err != nil {
		return &Error{Path: "blocks", Code: "invalid"}
	}
	r := &renderer{}
	if face != nil && face.Code != nil {
		c := *face.Code
		if err := r.encode("face.code", &c); err != nil {
			return err
		}
	}
	return r.blocks("blocks", cp)
}

// Photo is the asset id of a face's photo, which the glass blurs.
func Photo(face *Face) (string, bool) {
	if face == nil || face.Picture == nil || face.Picture.Kind != "photo" {
		return "", false
	}
	return assets.ParseRef(face.Picture.Src)
}

// Assets lists the asset ids the face and the blocks refer to.
func Assets(face *Face, bs Blocks) []string {
	var out []string
	add := func(ref string) {
		if id, ok := assets.ParseRef(ref); ok {
			out = append(out, id)
		}
	}
	if face != nil {
		if p := face.Picture; p != nil {
			add(p.Src)
			for _, im := range p.Images {
				add(im.Src)
			}
		}
		for _, part := range face.parts("face") {
			for _, row := range part.rows {
				add(row.Image)
			}
		}
	}
	walk(bs, func(b Block) {
		switch v := b.(type) {
		case *Scroll:
			for _, it := range v.Items {
				add(it.Image)
			}
		case *Image:
			add(v.Src)
		case *List:
			for _, it := range v.Items {
				add(it.Image)
			}
		case *Gallery:
			for _, it := range v.Items {
				add(it.Src)
			}
		}
	})
	return out
}

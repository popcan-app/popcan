package widgetdef

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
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
func Render(w WidgetDefinition) (WidgetDefinition, error) {
	bs, err := clone(w.Blocks)
	if err != nil {
		return WidgetDefinition{}, &Error{Path: "blocks", Code: "invalid"}
	}
	w.Blocks = bs
	if err := renderBlocks("blocks", w.Blocks); err != nil {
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

func renderBlocks(path string, bs Blocks) error {
	for i, b := range bs {
		p := idx(path, i)
		switch v := b.(type) {
		case *Code:
			if err := encode(p, v); err != nil {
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
				if err := encode(at(p, "pass.code"), v.Pass.Code); err != nil {
					return err
				}
			}
		case *Row:
			if err := renderBlocks(at(p, "blocks"), v.Blocks); err != nil {
				return err
			}
		}
	}
	return nil
}

func encode(path string, c *Code) error {
	code, err := barcode.Encode(barcode.Format(c.Format), c.Value, barcode.Options{ECLevel: c.ECLevel, Version: c.Version})
	if err != nil {
		hint := "cannot be encoded"
		if be, ok := errors.AsType[*barcode.Error](err); ok {
			hint = strings.TrimPrefix(be.Error(), "barcode: ")
		}
		return &Error{Path: path, Code: "code", Hint: hint}
	}
	c.Kind, c.Modules, c.Bars = code.Kind(), code.Modules, code.Bars
	c.Format, c.Value, c.ECLevel, c.Version = "", "", "", 0
	return nil
}

// CheckCodes encodes every code once so a value the format refuses is reported when the widget is saved.
func CheckCodes(bs Blocks) error {
	cp, err := clone(bs)
	if err != nil {
		return &Error{Path: "blocks", Code: "invalid"}
	}
	return renderBlocks("blocks", cp)
}

// Assets lists the asset ids the blocks refer to.
func Assets(bs Blocks) []string {
	var out []string
	add := func(ref string) {
		if id, ok := assets.ParseRef(ref); ok {
			out = append(out, id)
		}
	}
	walk(bs, func(b Block) {
		switch v := b.(type) {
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

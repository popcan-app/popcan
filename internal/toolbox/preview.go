package toolbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	// CardImages is the key of a card's private images: data URLs by asset id.
	CardImages = "app.popcan/images"
	// CardData is the key of a card's data where the answer carries its Brief instead.
	CardData = "app.popcan/card"
)

const (
	maxCardImages     = 24
	maxCardImageBytes = 45 << 10
	maxCardImagesSum  = 1 << 20
)

var cardImageSides = []int{640, 480, 320, 200, 96}

type storedCard struct {
	widgets.Stored
	Saved bool `json:"saved"`
}

type previewCard struct {
	widgets.Preview
	CanSave bool `json:"canSave"`
	// Saved and Next repeat the text: some clients give their model the card's data instead of it.
	Saved bool   `json:"saved"`
	Next  string `json:"next"`
}

func widgetPreviewTool(d Deps) Tool {
	return Tool{
		Name: "widget_preview", Scope: "widgets.read",
		Description: "Show the owner a widget before it exists: checks and cleans a draft exactly as widget_define does, answers the cleaned definition and stores nothing. In a chat that shows cards the owner sees it drawn, in every size, light and dark, with a Save button; elsewhere describe it to the owner and save it with widget_define. Without definition it shows a widget that exists as it is stored now: yours, or one a skill draws. The blocks are those of widget_define.",
		Schema:      obj(map[string]prop{"id": widgetID(), "definition": widgetDefinition()}, "id"),
		Card:        &CardSpec{Name: cards.WidgetPreview, Calls: []string{"widget_define"}},
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			if in, err := decodeWidget[widgetDraft](args); err == nil && in.Definition == nil {
				return d.storedWidget(ctx, c, in.ID)
			}
			in, err := decodeDraft(args)
			if err != nil {
				return Result{}, err
			}
			p, err := d.Widgets.Preview(ctx, c.widgetOwner(), in.ID, *in.Definition)
			if err != nil {
				return Result{}, err
			}
			save := c.can("widgets.write")
			next := "Nothing is stored. The owner may press Save on the card if their client shows one, and widgets_list tells whether they did; otherwise ask them and save it with widget_define."
			if !save {
				next = "Nothing is stored, and you may not save widgets: that needs the widgets.write scope."
			}
			res, err := jsonText(struct {
				Valid      bool               `json:"valid"`
				Saved      bool               `json:"saved"`
				ID         string             `json:"id"`
				Replaces   bool               `json:"replaces"`
				Definition widgets.Definition `json:"definition"`
				Advice     []string           `json:"advice,omitempty"`
				Next       string             `json:"next"`
			}{true, false, p.ID, p.Replaces, p.Draft, d.tapAdvice(ctx, p.Draft.Face, p.Draft.Blocks), next})
			if err != nil {
				return Result{}, err
			}
			data, err := json.Marshal(previewCard{Preview: p, CanSave: save, Next: next})
			if err != nil {
				return Result{}, err
			}
			res.Card = &Card{Name: cards.WidgetPreview, Data: data, Private: d.widgetImages(p.Draft)}
			return res, nil
		},
	}
}

func (d Deps) widgetImages(defs ...widgets.Definition) func(context.Context) map[string]any {
	return func(ctx context.Context) map[string]any {
		var ids []string
		for _, def := range defs {
			ids = append(ids, widgetdef.Assets(def.Face, def.Blocks)...)
		}
		pics := d.cardImages(ctx, ids)
		for _, def := range defs {
			if id, ok := widgetdef.Photo(def.Face); ok && d.Assets != nil {
				if g, err := d.Assets.Glass(ctx, id); err == nil {
					pics[id+widgetdef.BlurSuffix] = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(g.JPEG)
				}
			}
		}
		return map[string]any{CardImages: pics}
	}
}

// storedWidget shows a widget as it is kept, so a card never makes a skill run.
func (d Deps) storedWidget(ctx context.Context, c Caller, id string) (Result, error) {
	w, err := d.Widgets.Stored(ctx, id)
	if err != nil {
		return Result{}, err
	}
	// A widget of a skill holds what its functions read for the owner, which the caller of a lite or client chat does not.
	if w.Owner != c.widgetOwner() && c.Kind != "owner" && (!strings.HasPrefix(w.Owner, "skill:") || c.Lite || c.Client != "") {
		return Result{}, widgets.ErrNotFound
	}
	res, err := jsonText(struct {
		ID         string             `json:"id"`
		Stored     bool               `json:"stored"`
		Definition widgets.Definition `json:"definition"`
		Sizes      []string           `json:"sizes,omitempty"`
		Stale      string             `json:"stale,omitempty"`
		Advice     []string           `json:"advice,omitempty"`
	}{id, true, w.Draft, w.In, w.Stale, d.tapAdvice(ctx, w.Draft.Face, w.Draft.Blocks)})
	if err != nil {
		return Result{}, err
	}
	data, err := json.Marshal(storedCard{Stored: w, Saved: true})
	if err != nil {
		return Result{}, err
	}
	res.Card = &Card{Name: cards.WidgetPreview, Data: data, Private: d.widgetImages(w.Drafts...)}
	return res, nil
}

func (d Deps) cardImages(ctx context.Context, ids []string) map[string]string {
	out := map[string]string{}
	if d.Assets == nil {
		return out
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	sum := 0
	for _, id := range ids[:min(len(ids), maxCardImages)] {
		if ctx.Err() != nil {
			return out
		}
		a, raw, err := d.Assets.Read(ctx, id)
		if err != nil {
			continue
		}
		mime, data, ok := cardImage(a.MIME, raw)
		if !ok {
			continue
		}
		url := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
		if sum += len(url); sum > maxCardImagesSum {
			return out
		}
		out[id] = url
	}
	return out
}

// cardImage makes a picture small enough for the kit's cap on image URLs.
func cardImage(mime string, raw []byte) (string, []byte, bool) {
	if len(raw) <= maxCardImageBytes && (mime == "image/png" || mime == "image/jpeg") {
		return mime, raw, true
	}
	pic, _, err := images.Decode(raw)
	if err != nil {
		return "", nil, false
	}
	format := "png"
	if o, ok := pic.(interface{ Opaque() bool }); ok && o.Opaque() {
		format = "jpeg"
	}
	var small image.Image
	for _, side := range cardImageSides {
		if small, err = images.Thumb(pic, side); err != nil {
			return "", nil, false
		}
		if data, err := images.Encode(small, format, 80); err == nil && len(data) <= maxCardImageBytes {
			return "image/" + format, data, true
		}
	}
	return "", nil, false
}

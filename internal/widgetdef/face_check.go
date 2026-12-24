package widgetdef

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (c *checker) refuse(path, code, hint string) {
	if c.err == nil {
		c.err = &Error{Path: path, Code: code, Hint: hint}
	}
}

func number(v float64) string { return strconv.FormatFloat(v, 'g', 12, 64) }

func (c *checker) between(path string, v, lo, hi float64) {
	if math.IsNaN(v) || v < lo || v > hi {
		c.refuse(path, "range", "expected "+number(lo)+" to "+number(hi)+"; got "+number(v))
	}
}

func (c *checker) optBetween(path string, v *float64, lo, hi float64) {
	if v != nil {
		c.between(path, *v, lo, hi)
	}
}

func (c *checker) line(path, s string, limit int, required bool) {
	c.str(path, s, limit, required, false)
}

func (c *checker) color(path, v string) {
	if v != "" && !colorRe.MatchString(v) {
		c.refuse(path, "invalid", "expected a colour as #rrggbb; got "+sent(v))
	}
}

func (c *checker) words(path string, w *FaceWords) {
	c.line(at(path, "label"), w.Label, MaxFaceLabel, false)
	c.line(at(path, "big"), w.Big, MaxFaceBig, false)
	c.line(at(path, "title"), w.Title, MaxFaceTitle, false)
	c.line(at(path, "detail"), w.Detail, MaxLabelLength, false)
	c.line(at(path, "note"), w.Note, MaxLabelLength, false)
}

func (c *checker) face(path string, f *Face) {
	c.enum(at(path, "layout"), f.Layout, FaceLayouts, false)
	c.enum(at(path, "palette"), f.Palette, FacePalettes, false)
	c.color(at(path, "color"), f.Color)
	c.words(path, &f.FaceWords)
	c.line(at(path, "rowsTitle"), f.RowsTitle, MaxFaceLabel, false)
	c.line(at(path, "empty"), f.Empty, MaxFaceLabel, false)
	if f.Layout != "code" && f.Code != nil {
		c.refuse(at(path, "code"), "invalid", "face.code is always open, so it needs the code layout; a ticket or any code behind a tap goes into a reveal block")
	}
	if f.Layout == "code" && f.Code == nil {
		c.refuse(at(path, "code"), "required", "the code layout draws face.code: format, value and label")
	}
	if f.Code != nil {
		c.code(at(path, "code"), f.Code)
	}
	if f.Picture != nil {
		c.picture(at(path, "picture"), f.Picture)
	}
	for _, part := range f.parts(path) {
		c.faceRows(at(part.path, "rows"), part.rows)
		c.faceButtons(at(part.path, "buttons"), part.buttons)
	}
	for _, size := range f.sizes() {
		if s := size.face; s != nil {
			c.words(at(path, size.name), &s.FaceWords)
			c.enum(at(at(path, size.name), "show"), s.Show, FaceShows, false)
		}
	}
}

func (c *checker) faceRows(path string, rows []FaceRow) {
	if !c.count(path, len(rows), MaxFaceRows) {
		return
	}
	for i, r := range rows {
		p := idx(path, i)
		c.label(at(p, "title"), r.Title, true)
		c.line(at(p, "short"), r.Short, MaxFaceShort, false)
		c.label(at(p, "detail"), r.Detail, false)
		c.line(at(p, "value"), r.Value, MaxFaceLabel, false)
		c.line(at(p, "tag"), r.Tag, MaxFaceTag, false)
		c.enum(at(p, "icon"), r.Icon, FaceIcons(), false)
		c.image(at(p, "image"), r.Image, false)
		c.line(at(p, "initials"), r.Initials, 2, false)
		c.optBetween(at(p, "progress"), r.Progress, 0, 1)
		c.faceAction(at(p, "action"), r.Action, may{none: true, open: true})
	}
}

func (c *checker) faceButtons(path string, buttons []FaceButton) {
	if !c.count(path, len(buttons), MaxFaceButtons) {
		return
	}
	for i, b := range buttons {
		p := idx(path, i)
		c.line(at(p, "label"), b.Label, MaxFaceLabel, true)
		c.line(at(p, "short"), b.Short, MaxFaceShort, false)
		c.enum(at(p, "icon"), b.Icon, FaceIcons(), false)
		c.faceAction(at(p, "action"), b.Action, may{open: true})
		if b.Fields != nil && IsOpen(b.Action) {
			c.refuse(at(p, "fields"), "unknown_field", "a button that opens a page sends nothing; leave the fields out")
		}
		if b.Fields != nil && IsState(b.Action) {
			c.refuse(at(p, "fields"), "unknown_field", "a button that changes a kept value sends nothing; leave the fields out")
		}
		c.fields(at(p, "fields"), b.Fields)
	}
}

func (c *checker) noSecret(path string, words ...string) {
	if slices.ContainsFunc(words, AsksForSecret) {
		c.refuse(path, "secret", "a widget never asks for a password, a PIN, a card number or a one-time code; leave the sign-in to the owner in the app")
	}
}

// asksNothingSecret reads the words around a field: the widget could ask there instead of on the field itself.
func (c *checker) asksNothingSecret(w *WidgetDefinition) {
	typed := false
	fields := func(fs []Field) {
		typed = typed || slices.ContainsFunc(fs, func(f Field) bool { return f.Kind == "text" || f.Kind == "number" })
	}
	var parts []facePart
	if w.Face != nil {
		parts = w.Face.parts("face")
	}
	for _, part := range parts {
		for _, b := range part.buttons {
			fields(b.Fields)
		}
	}
	walk(w.Blocks, func(b Block) {
		switch v := b.(type) {
		case *Prompt:
			typed = true
		case *Button:
			fields(v.Fields)
		case *CTA:
			fields(v.Fields)
		}
	})
	if !typed {
		return
	}
	c.noSecret("title", w.Title)
	for _, part := range parts {
		c.noSecret(part.path, part.words.Label, part.words.Big, part.words.Title, part.words.Detail, part.words.Note)
		for i, r := range part.rows {
			c.noSecret(idx(at(part.path, "rows"), i), r.Title, r.Short, r.Detail, r.Value)
		}
		for i, b := range part.buttons {
			c.noSecret(idx(at(part.path, "buttons"), i), b.Label, b.Short)
		}
	}
	walk(w.Blocks, func(b Block) {
		switch v := b.(type) {
		case *Text:
			if w.Face != nil {
				c.noSecret("blocks", v.Text)
			}
		case *Button:
			c.noSecret("blocks", v.Label)
		case *CTA:
			c.noSecret("blocks", v.Text, v.Label)
		}
	})
}

func (c *checker) ownFields(path string, p *Picture) {
	allowed := pictureFields[p.Kind]
	v := reflect.ValueOf(p).Elem()
	for i, m := range membersOf(v.Type()) {
		if m.name == "kind" || v.Field(i).IsZero() || slices.Contains(allowed, m.name) {
			continue
		}
		if p.Kind == "photo" && slices.Contains(glassFields, m.name) {
			if c.mode == Stored {
				c.refuse(at(path, m.name), "unknown_field", "the server makes the glass from the photo; leave it out")
			}
			continue
		}
		c.refuse(at(path, m.name), "unknown_field", "a picture of kind "+p.Kind+" takes "+strings.Join(allowed, ", "))
	}
}

func (c *checker) picture(path string, p *Picture) {
	c.enum(at(path, "kind"), p.Kind, FacePictureKinds, true)
	if c.err != nil {
		return
	}
	c.ownFields(path, p)
	switch p.Kind {
	case "figure":
		c.figure(path, p)
	case "icon":
		c.enum(at(path, "icon"), p.Icon, FaceIcons(), true)
		c.enum(at(path, "tone"), p.Tone, FaceTones, false)
	case "art":
		c.enum(at(path, "art"), p.Art, FaceArts(), true)
	case "scene":
		c.enum(at(path, "scene"), p.Scene, FaceScenes, true)
		c.line(at(path, "stamp"), p.Stamp, MaxFaceTag, false)
	case "photo":
		c.image(at(path, "src"), p.Src, true)
		c.label(at(path, "alt"), p.Alt, true)
		c.focus(at(path, "focus"), p.Focus)
		c.optBetween(at(path, "zoom"), p.Zoom, 1, 4)
		c.line(at(path, "chip"), p.Chip, MaxFaceShort, false)
		if p.Blur != "" && p.Blur != p.Src+BlurSuffix {
			c.fail(at(path, "blur"), "url")
		}
		c.color(at(path, "light"), p.Light)
		c.color(at(path, "dark"), p.Dark)
		c.color(at(path, "average"), p.Average)
	case "images":
		if len(p.Images) == 0 {
			c.refuse(at(path, "images"), "required", "expected one or two images with src and alt")
		}
		if c.count(at(path, "images"), len(p.Images), MaxFaceImages) {
			for i, im := range p.Images {
				q := idx(at(path, "images"), i)
				c.image(at(q, "src"), im.Src, true)
				c.label(at(q, "alt"), im.Alt, true)
				c.focus(at(q, "focus"), im.Focus)
				c.line(at(q, "tag"), im.Tag, MaxFaceShort, false)
			}
		}
	case "map":
		c.streetMap(path, p)
	case "draw":
		c.drawing(path, p)
	}
}

func (c *checker) drawing(path string, p *Picture) {
	c.line(at(path, "label"), p.Label, MaxFaceLabel, false)
	shapes := at(path, "shapes")
	if len(p.Shapes) == 0 {
		c.refuse(shapes, "required", "expected 1 to 16 shapes, each with d, SVG path data on the 256 grid")
	}
	if !c.count(shapes, len(p.Shapes), MaxDrawShapes) {
		return
	}
	total := 0
	for i, s := range p.Shapes {
		q := idx(shapes, i)
		d, ok := CleanPath(s.D)
		switch {
		case s.D == "":
			c.fail(at(q, "d"), "required")
		case len(s.D) > MaxDrawChars:
			c.refuse(at(q, "d"), "too_long", fmt.Sprintf("at most %d characters; got %d", MaxDrawChars, len(s.D)))
		case !ok:
			c.refuse(at(q, "d"), "invalid", "expected SVG path data that starts with M and uses only M L H V C S Q T A Z, numbers up to 10000 and arc flags 0 or 1")
		}
		total += len(d)
		c.enum(at(q, "fill"), s.Fill, FaceTones, false)
		c.enum(at(q, "stroke"), s.Stroke, FaceTones, false)
		c.optBetween(at(q, "width"), s.Width, 0.5, MaxDrawWidth)
	}
	if total > MaxDrawChars {
		c.refuse(shapes, "too_long", fmt.Sprintf("at most %d characters of path data in all, written with two decimals; got %d", MaxDrawChars, total))
	}
}

func (c *checker) focus(path string, f *Focus) {
	if f != nil {
		c.between(at(path, "x"), f.X, 0, 100)
		c.between(at(path, "y"), f.Y, 0, 100)
	}
}

func (c *checker) figure(path string, p *Picture) {
	c.enum(at(path, "figure"), p.Figure, FaceFigures, true)
	c.label(at(path, "label"), p.Label, true)
	if c.err != nil {
		return
	}
	have := map[string]bool{"value": p.Value != nil, "max": p.Max != nil, "values": len(p.Values) > 0, "parts": len(p.Parts) > 0, "grid": len(p.Grid) > 0, "spans": len(p.Spans) > 0, "ranges": len(p.Ranges) > 0}
	for _, need := range FigureNeeds[p.Figure] {
		if !have[need] {
			c.refuse(at(path, need), "required", "the "+p.Figure+" figure is drawn from "+strings.Join(FigureNeeds[p.Figure], " and "))
		}
	}
	c.optNum(at(path, "value"), p.Value, -MaxNumber)
	c.optNum(at(path, "max"), p.Max, 0)
	c.optNum(at(path, "target"), p.Target, -MaxNumber)
	if c.count(at(path, "values"), len(p.Values), MaxFaceValues) {
		for i, v := range p.Values {
			c.num(idx(at(path, "values"), i), v, -MaxNumber)
		}
	}
	c.names(at(path, "labels"), p.Labels, MaxFaceMarks, MaxFaceTag)
	if c.count(at(path, "marks"), len(p.Marks), MaxFaceMarks) {
		for i, v := range p.Marks {
			c.between(idx(at(path, "marks"), i), float64(v), 0, MaxFaceValues)
		}
	}
	if c.count(at(path, "parts"), len(p.Parts), MaxFaceParts) {
		for i, v := range p.Parts {
			q := idx(at(path, "parts"), i)
			c.line(at(q, "label"), v.Label, MaxFaceLabel, true)
			c.num(at(q, "value"), v.Value, 0)
			c.line(at(q, "text"), v.Text, MaxFaceShort, false)
			c.enum(at(q, "tone"), v.Tone, FaceTones, false)
		}
	}
	if len(p.Grid) > 0 {
		c.grid(at(path, "grid"), p.Grid)
	}
	if c.count(at(path, "spans"), len(p.Spans), MaxFaceParts) {
		for i, v := range p.Spans {
			q := idx(at(path, "spans"), i)
			c.between(at(q, "from"), v.From, 0, 24)
			c.between(at(q, "to"), v.To, 0, 24)
			if v.To <= v.From {
				c.refuse(at(q, "to"), "range", "expected an hour after from; split a span that crosses midnight in two")
			}
			c.enum(at(q, "tone"), v.Tone, FaceTones, false)
		}
	}
	if c.count(at(path, "ranges"), len(p.Ranges), MaxFaceParts) {
		for i, v := range p.Ranges {
			q := idx(at(path, "ranges"), i)
			c.line(at(q, "label"), v.Label, MaxFaceTag, true)
			c.num(at(q, "low"), v.Low, -MaxNumber)
			c.num(at(q, "high"), v.High, -MaxNumber)
		}
	}
	c.line(at(path, "text"), p.Text, MaxFaceShort, false)
	c.line(at(path, "caption"), p.Caption, MaxFaceShort, false)
}

func (c *checker) names(path string, list []string, limit, size int) {
	if c.count(path, len(list), limit) {
		for i, s := range list {
			c.line(idx(path, i), s, size, true)
		}
	}
}

func (c *checker) grid(path string, rows [][]int) {
	if len(rows) == 0 {
		c.refuse(path, "required", "expected rows of levels 0 to 4")
		return
	}
	if !c.count(path, len(rows), MaxFaceGridRows) {
		return
	}
	for i, row := range rows {
		p := idx(path, i)
		if len(row) == 0 || len(row) != len(rows[0]) {
			c.refuse(p, "invalid", fmt.Sprintf("expected every row as long as the first, %d; got %d", len(rows[0]), len(row)))
			return
		}
		if !c.count(p, len(row), MaxFaceGridColumns) {
			return
		}
		for j, v := range row {
			c.between(idx(p, j), float64(v), 0, MaxFaceLevel)
		}
	}
}

func (c *checker) streetMap(path string, p *Picture) {
	if p.Source != "openstreetmap" {
		c.refuse(at(path, "source"), "enum", "expected openstreetmap: only lines taken from its data, the card names it")
	}
	c.label(at(path, "label"), p.Label, true)
	c.optBetween(at(path, "done"), p.Done, 0, 1)
	c.enum(at(path, "here"), p.Here, FaceIcons(), false)
	c.enum(at(path, "end"), p.End, FaceIcons(), false)
	if len(p.Streets) == 0 {
		c.refuse(at(path, "streets"), "required", "expected the streets around the route, each with line and width 0 to 3")
	}
	if !c.count(at(path, "streets"), len(p.Streets), MaxFaceStreets) || !c.count(at(path, "parks"), len(p.Parks), MaxFaceStreets) {
		return
	}
	points := 0
	for i, s := range p.Streets {
		q := idx(at(path, "streets"), i)
		c.between(at(q, "width"), float64(s.Width), 0, 3)
		c.points(at(q, "line"), s.Line, 2, &points)
	}
	for i, l := range p.Parks {
		c.points(idx(at(path, "parks"), i), l, 3, &points)
	}
	if len(p.Route) > 0 {
		c.points(at(path, "route"), p.Route, 2, &points)
	}
}

func (c *checker) points(path string, line []float64, least int, total *int) {
	if len(line) < least*2 || len(line)%2 != 0 {
		c.refuse(path, "invalid", fmt.Sprintf("expected latitude, longitude, latitude, longitude and so on, at least %d points; got %d numbers", least, len(line)))
		return
	}
	if *total += len(line) / 2; *total > MaxFacePoints {
		c.refuse(path, "too_many", fmt.Sprintf("a map takes at most %d points in all", MaxFacePoints))
		return
	}
	for i, v := range line {
		limit := 85.0
		if i%2 == 1 {
			limit = 180
		}
		c.between(idx(path, i), v, -limit, limit)
	}
}

func (c *checker) faceBlocks(path string, bs Blocks) {
	if !c.count(path, len(bs), MaxFaceBlocks) {
		return
	}
	seen := map[string]bool{}
	for i, b := range bs {
		p := idx(path, i)
		if id := blockID(b); id != "" {
			c.once(p, id, seen)
		}
		if t, ok := b.(*Text); ok {
			c.line(at(p, "text"), t.Text, MaxLabelLength, true)
			continue
		}
		if !IsFaceBlock(b) {
			c.refuse(at(p, "type"), "enum", "with a face, blocks are "+strings.Join(FaceBlockTypes, ", ")+" or text; got "+sent(b.Type())+". Pictures, rows, buttons and codes go into the face")
			return
		}
		c.faceBlock(p, b)
	}
}

func (c *checker) faceBlock(path string, b Block) {
	switch v := b.(type) {
	case *Scroll:
		c.line(at(path, "label"), v.Label, MaxFaceLabel, false)
		c.line(at(path, "empty"), v.Empty, MaxFaceLabel, false)
		c.more(path, v.Fallback)
		if c.items(at(path, "items"), len(v.Items), v.Items == nil, MaxFaceScroll) {
			seen := ids{}
			for i, it := range v.Items {
				p := idx(at(path, "items"), i)
				c.once(p, it.ID, seen)
				c.label(at(p, "title"), it.Title, true)
				c.label(at(p, "detail"), it.Detail, false)
				c.line(at(p, "value"), it.Value, MaxFaceLabel, false)
				c.image(at(p, "image"), it.Image, false)
				c.faceAction(at(p, "action"), it.Action, may{none: true, open: true})
			}
		}
	case *Prompt:
		c.prompt(path, v)
	case *Checklist:
		c.line(at(path, "label"), v.Label, MaxFaceLabel, false)
		c.line(at(path, "empty"), v.Empty, MaxFaceLabel, false)
		c.faceAction(at(path, "action"), v.Action, may{none: true})
		c.more(path, v.Fallback)
		if c.items(at(path, "items"), len(v.Items), v.Items == nil, MaxFaceChecks) {
			seen := ids{}
			for i, it := range v.Items {
				p := idx(at(path, "items"), i)
				c.once(p, it.ID, seen)
				c.label(at(p, "title"), it.Title, true)
				c.label(at(p, "detail"), it.Detail, false)
			}
		}
	case *Counter:
		c.line(at(path, "label"), v.Label, MaxFaceLabel, true)
		c.num(at(path, "value"), v.Value, -MaxNumber)
		if v.Step != nil && (*v.Step <= 0 || *v.Step > MaxNumber) {
			c.refuse(at(path, "step"), "range", "expected a number above 0; got "+number(*v.Step))
		}
		c.optNum(at(path, "goal"), v.Goal, 0)
		c.line(at(path, "unit"), v.Unit, MaxFaceShort, false)
		c.optNum(at(path, "undo"), v.Undo, -MaxNumber)
		if c.mode == Stored && v.Undo != nil {
			c.refuse(at(path, "undo"), "unknown_field", "the server knows the last step; leave it out")
		}
		c.faceAction(at(path, "action"), v.Action, may{none: true})
		c.more(path, v.Fallback)
	case *Choice:
		c.choice(path, v)
	case *Reveal:
		c.reveal(path, v)
	case *Timer:
		c.timer(path, v)
	case *Steps:
		c.line(at(path, "label"), v.Label, MaxFaceLabel, false)
		c.more(path, v.Fallback)
		if len(v.Items) < 2 {
			c.refuse(at(path, "items"), "required", "expected 2 to 10 steps")
		}
		if c.count(at(path, "items"), len(v.Items), MaxFaceSteps) {
			for i, it := range v.Items {
				p := idx(at(path, "items"), i)
				c.line(at(p, "label"), it.Label, MaxFaceLabel, true)
				c.enum(at(p, "icon"), it.Icon, FaceIcons(), false)
				c.line(at(p, "detail"), it.Detail, MaxFaceLabel, false)
			}
		}
		c.between(at(path, "at"), float64(v.At), 0, float64(len(v.Items)))
	case *Heatmap:
		c.line(at(path, "label"), v.Label, MaxFaceLabel, true)
		c.more(path, v.Fallback)
		c.grid(at(path, "grid"), v.Grid)
		c.names(at(path, "rows"), v.Rows, MaxFaceGridRows, MaxFaceShort)
		c.names(at(path, "columns"), v.Columns, MaxFaceGridColumns, MaxFaceTag)
	case *Split:
		c.line(at(path, "label"), v.Label, MaxFaceLabel, true)
		c.more(path, v.Fallback)
		if len(v.Parts) == 0 {
			c.refuse(at(path, "parts"), "required", "expected 1 to 12 parts")
		}
		if c.count(at(path, "parts"), len(v.Parts), MaxFaceParts) {
			seen := ids{}
			for i, it := range v.Parts {
				p := idx(at(path, "parts"), i)
				c.once(p, it.ID, seen)
				c.line(at(p, "label"), it.Label, MaxFaceLabel, true)
				c.num(at(p, "value"), it.Value, 0)
				c.line(at(p, "text"), it.Text, MaxFaceShort, false)
			}
		}
	}
}

type ids map[string]bool

func (c *checker) once(path, id string, seen ids) {
	c.id(at(path, "id"), id)
	if seen[id] {
		c.fail(path, "duplicate")
	}
	seen[id] = true
}

func (c *checker) items(path string, n int, missing bool, limit int) bool {
	if missing {
		c.fail(path, "required")
	}
	return c.count(path, n, limit)
}

func (c *checker) more(path, text string) { c.label(at(path, "fallback"), text, false) }

func (c *checker) prompt(path string, v *Prompt) {
	c.line(at(path, "label"), v.Label, MaxFaceLabel, true)
	c.line(at(path, "placeholder"), v.Placeholder, MaxFaceLabel, false)
	c.line(at(path, "button"), v.Button, MaxFaceShort, true)
	c.line(at(path, "to"), v.To, MaxFaceLabel, true)
	c.faceAction(at(path, "action"), v.Action, may{answer: true})
	c.more(path, v.Fallback)
	if v.MaxLength != 0 {
		c.between(at(path, "maxLength"), float64(v.MaxLength), 1, MaxTextLength)
	}
	if c.mode == Stored && v.Via != "" {
		c.refuse(at(path, "via"), "unknown_field", "the server names the skill that gets the text; leave it out")
	}
	if c.mode == View && (v.Action == ActionAnswer && blank(v.Via) || v.Action != ActionAnswer && v.Via != skillOf(v.Action)) {
		c.fail(at(path, "via"), "invalid")
	}
	c.noSecret(at(path, "label"), v.Label)
	c.noSecret(at(path, "placeholder"), v.Placeholder)
	c.noSecret(at(path, "button"), v.Button)
	c.noSecret(at(path, "to"), v.To)
	c.noSecret(at(path, "label"), v.Label+" "+v.Placeholder)
}

func (c *checker) choice(path string, v *Choice) {
	c.line(at(path, "label"), v.Label, MaxFaceLabel, true)
	c.faceAction(at(path, "action"), v.Action, may{none: true, answer: true})
	c.more(path, v.Fallback)
	if len(v.Options) < 2 {
		c.refuse(at(path, "options"), "required", "expected 2 to 6 options with id and label")
	}
	if !c.count(at(path, "options"), len(v.Options), MaxFaceOptions) {
		return
	}
	seen := ids{}
	for i, o := range v.Options {
		p := idx(at(path, "options"), i)
		c.once(p, o.ID, seen)
		c.line(at(p, "label"), o.Label, MaxFaceLabel, true)
	}
	if v.Chosen != "" && !seen[v.Chosen] {
		c.refuse(at(path, "chosen"), "enum", "expected the id of one of the options")
	}
}

func (c *checker) reveal(path string, v *Reveal) {
	c.line(at(path, "label"), v.Label, MaxFaceLabel, true)
	c.line(at(path, "button"), v.Button, MaxFaceShort, true)
	c.more(path, v.Fallback)
	if c.mode == View {
		if v.Secret != nil {
			c.fail(at(path, "secret"), "invalid")
		}
		c.enum(at(path, "shape"), v.Shape, []string{"text", "code"}, true)
		return
	}
	secret := at(path, "secret")
	if v.Secret == nil || (v.Secret.Text == "") == (v.Secret.Code == nil) {
		c.refuse(secret, "required", `expected exactly one of {"text": "..."} and {"code": {"format", "value", "label"}}; widgets_list leaves secrets out, so give it again`)
		return
	}
	if v.Shape != "" {
		c.refuse(at(path, "shape"), "unknown_field", "the server tells words from a code; leave it out")
	}
	hidden := v.Secret.Text
	if v.Secret.Code != nil {
		hidden = v.Secret.Code.Value
		c.code(at(secret, "code"), v.Secret.Code)
	} else {
		c.label(at(secret, "text"), v.Secret.Text, true)
	}
	for _, shown := range []string{v.Label, v.Button, v.Fallback} {
		if strings.Contains(shown, strings.TrimSpace(hidden)) {
			c.refuse(path, "secret", "the label, the button or the fallback shows the secret before the tap")
		}
	}
}

func (c *checker) timer(path string, v *Timer) {
	c.line(at(path, "label"), v.Label, MaxFaceLabel, true)
	c.line(at(path, "done"), v.Done, MaxFaceShort, false)
	c.more(path, v.Fallback)
	if (v.Ends == nil) == (v.Starts == nil) {
		c.refuse(at(path, "ends"), "required", "expected exactly one of ends (counts down) and starts (counts up)")
	}
	for i, t := range []*int64{v.Ends, v.Starts} {
		if t != nil && (*t < minTimerMillis || *t > MaxNumber) {
			c.refuse(at(path, []string{"ends", "starts"}[i]), "range", "expected milliseconds since 1970, like Date.now(); seconds are a thousand times smaller")
		}
	}
	if v.Total != 0 {
		c.between(at(path, "total"), float64(v.Total), 1, maxTimerSeconds)
	}
}

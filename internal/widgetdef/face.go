package widgetdef

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
)

const (
	MaxFaceRows        = 12
	MaxFaceButtons     = 2
	MaxFaceBlocks      = 4
	MaxFaceParts       = 12
	MaxFaceValues      = 96
	MaxFaceGridRows    = 12
	MaxFaceGridColumns = 31
	MaxFaceLevel       = 4
	MaxFaceMarks       = 31
	MaxFaceImages      = 2
	MaxFaceStreets     = 1500
	MaxFacePoints      = 6000
	MaxFaceOptions     = 6
	MaxFaceSteps       = 10
	MaxFaceScroll      = 50
	MaxFaceChecks      = 30
	MaxFaceLabel       = 80
	MaxFaceBig         = 24
	MaxFaceTitle       = 120
	MaxFaceShort       = 24
	MaxFaceTag         = 12
	maxTimerSeconds    = 31_536_000
	minTimerMillis     = 100_000_000_000
	BlurSuffix         = "/blur"
)

var (
	FaceLayouts      = []string{"plain", "scene", "split", "side", "stack", "tiles", "code"}
	FaceFigures      = []string{"ring", "gauge", "bars", "curve", "dots", "pills", "week", "month", "clock", "grid", "stack", "mosaic", "pie", "sun", "moon", "flight", "tide", "day", "range", "seats", "doors", "coaches", "sound"}
	FaceScenes       = []string{"sun", "heat", "cloud", "rain", "storm", "snow", "fog", "wind", "night", "box"}
	FaceTones        = []string{"accent", "mid", "soft", "ink", "pill"}
	FaceShows        = []string{"picture", "block", "rows", "buttons", "text"}
	FacePalettes     = []string{"rust", "blue", "yellow", "lavender", "green", "black", "paper", "night", "sky", "berry", "rain", "sunny", "ice", "peach", "mint", "teal", "plum", "sand", "rose", "white", "snow", "sea", "kraft", "lime"}
	FacePictureKinds = []string{"figure", "icon", "art", "scene", "photo", "images", "map", "draw"}
	FaceBlockTypes   = []string{"scroll", "prompt", "check", "counter", "choice", "reveal", "timer", "steps", "heatmap", "split"}
)

var schemaEnums = sync.OnceValue(func() map[string][]string {
	var s struct {
		Defs map[string]struct {
			Enum []string `json:"enum"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(schemaFile, &s); err != nil {
		return nil
	}
	out := make(map[string][]string, len(s.Defs))
	for k, v := range s.Defs {
		out[k] = v.Enum
	}
	return out
})

// FaceIcons and FaceArts are the kit's system icons and drawn pictures, as schema.json lists them.
func FaceIcons() []string { return schemaEnums()["faceIcon"] }

func FaceArts() []string { return schemaEnums()["faceArt"] }

type FaceWords struct {
	Label  string `json:"label,omitempty"`
	Big    string `json:"big,omitempty"`
	Title  string `json:"title,omitempty"`
	Detail string `json:"detail,omitempty"`
	Note   string `json:"note,omitempty"`
}

type FaceRow struct {
	Title    string   `json:"title"`
	Short    string   `json:"short,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Value    string   `json:"value,omitempty"`
	Tag      string   `json:"tag,omitempty"`
	Icon     string   `json:"icon,omitempty"`
	Image    string   `json:"image,omitempty"`
	Initials string   `json:"initials,omitempty"`
	Progress *float64 `json:"progress,omitempty"`
	Done     bool     `json:"done,omitempty"`
	Strong   bool     `json:"strong,omitempty"`
	Off      bool     `json:"off,omitempty"`
	Action   string   `json:"action,omitempty"`
}

type FaceButton struct {
	Label  string  `json:"label"`
	Short  string  `json:"short,omitempty"`
	Icon   string  `json:"icon,omitempty"`
	Quiet  bool    `json:"quiet,omitempty"`
	Action string  `json:"action"`
	Fields []Field `json:"fields,omitempty"`
}

type FaceSize struct {
	FaceWords
	Rows    []FaceRow    `json:"rows,omitzero"`
	Buttons []FaceButton `json:"buttons,omitzero"`
	Show    string       `json:"show,omitempty"`
}

// Face is what a widget says in the kit's drawn form: words, one picture, rows and buttons. The kit decides the look.
type Face struct {
	FaceWords
	Layout    string       `json:"layout,omitempty"`
	Palette   string       `json:"palette,omitempty"`
	Color     string       `json:"color,omitempty"`
	Alert     bool         `json:"alert,omitempty"`
	Picture   *Picture     `json:"picture,omitempty"`
	Code      *Code        `json:"code,omitempty"`
	Rows      []FaceRow    `json:"rows,omitzero"`
	RowsTitle string       `json:"rowsTitle,omitempty"`
	Empty     string       `json:"empty,omitempty"`
	Buttons   []FaceButton `json:"buttons,omitzero"`
	S         *FaceSize    `json:"s,omitempty"`
	M         *FaceSize    `json:"m,omitempty"`
	L         *FaceSize    `json:"l,omitempty"`
}

type Focus struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type Part struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Text  string  `json:"text,omitempty"`
	Tone  string  `json:"tone,omitempty"`
}

type Span struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
	Tone string  `json:"tone,omitempty"`
}

type Range struct {
	Label string  `json:"label"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
}

type FaceImage struct {
	Src   string `json:"src"`
	Alt   string `json:"alt"`
	Focus *Focus `json:"focus,omitempty"`
	Tag   string `json:"tag,omitempty"`
}

type Street struct {
	Width int       `json:"width,omitempty"`
	Line  []float64 `json:"line"`
}

// Picture is the one main picture of a face; Kind says which of the fields belong to it.
type Picture struct {
	Kind string `json:"kind"`

	Figure  string    `json:"figure,omitempty"`
	Label   string    `json:"label,omitempty"`
	Value   *float64  `json:"value,omitempty"`
	Max     *float64  `json:"max,omitempty"`
	Values  []float64 `json:"values,omitempty"`
	Target  *float64  `json:"target,omitempty"`
	Labels  []string  `json:"labels,omitempty"`
	Marks   []int     `json:"marks,omitempty"`
	Parts   []Part    `json:"parts,omitempty"`
	Grid    [][]int   `json:"grid,omitempty"`
	Spans   []Span    `json:"spans,omitempty"`
	Ranges  []Range   `json:"ranges,omitempty"`
	Text    string    `json:"text,omitempty"`
	Caption string    `json:"caption,omitempty"`

	Icon string `json:"icon,omitempty"`
	Tone string `json:"tone,omitempty"`

	Art    string `json:"art,omitempty"`
	Ground *bool  `json:"ground,omitempty"`

	Scene string `json:"scene,omitempty"`
	Stamp string `json:"stamp,omitempty"`

	Src     string   `json:"src,omitempty"`
	Alt     string   `json:"alt,omitempty"`
	Focus   *Focus   `json:"focus,omitempty"`
	Zoom    *float64 `json:"zoom,omitempty"`
	Chip    string   `json:"chip,omitempty"`
	Blur    string   `json:"blur,omitempty"`
	Light   string   `json:"light,omitempty"`
	Dark    string   `json:"dark,omitempty"`
	Average string   `json:"average,omitempty"`

	Images []FaceImage `json:"images,omitempty"`

	Source  string      `json:"source,omitempty"`
	Streets []Street    `json:"streets,omitzero"`
	Parks   [][]float64 `json:"parks,omitempty"`
	Route   []float64   `json:"route,omitempty"`
	Done    *float64    `json:"done,omitempty"`
	Here    string      `json:"here,omitempty"`
	End     string      `json:"end,omitempty"`

	Shapes []DrawShape `json:"shapes,omitempty"`
}

// DrawShape is one path of a draw picture on the 256 grid, coloured by face tones only.
type DrawShape struct {
	D      string   `json:"d"`
	Fill   string   `json:"fill,omitempty"`
	Stroke string   `json:"stroke,omitempty"`
	Width  *float64 `json:"width,omitempty"`
}

var pictureFields = map[string][]string{
	"figure": {"figure", "label", "value", "max", "values", "target", "labels", "marks", "parts", "grid", "spans", "ranges", "text", "caption"},
	"icon":   {"icon", "tone"},
	"art":    {"art", "ground"},
	"scene":  {"scene", "stamp"},
	"photo":  {"src", "alt", "focus", "zoom", "chip"},
	"images": {"images"},
	"map":    {"source", "label", "streets", "parks", "route", "done", "here", "end"},
	"draw":   {"shapes", "label"},
}

var glassFields = []string{"blur", "light", "dark", "average"}

// FigureNeeds names the numbers each figure is drawn from.
var FigureNeeds = map[string][]string{
	"ring": {"value"}, "gauge": {"value"}, "bars": {"values"}, "curve": {"values"}, "dots": {"value", "max"}, "pills": {"value", "max"},
	"week": {"values"}, "month": {"value", "max"}, "clock": {"value"}, "grid": {"grid"}, "stack": {"parts"}, "mosaic": {"parts"}, "pie": {"parts"},
	"sun": {"value"}, "moon": {"value"}, "flight": {"value"}, "tide": {"value"}, "day": {"spans"}, "range": {"ranges"},
	"seats": {"value", "max"}, "doors": {"value", "max"}, "coaches": {"value", "max"}, "sound": {"value"},
}

type fallback struct {
	Fallback string `json:"fallback,omitempty"`
}

type ScrollItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Value  string `json:"value,omitempty"`
	Image  string `json:"image,omitempty"`
	Action string `json:"action,omitempty"`
}

type Scroll struct {
	Label string       `json:"label,omitempty"`
	Items []ScrollItem `json:"items"`
	Empty string       `json:"empty,omitempty"`
	fallback
}

// Prompt sends what the owner types to a skill function or, with ActionAnswer, to the widget's maker. Via is filled by
// Render with the skill or the maker that gets it.
type Prompt struct {
	Label       string `json:"label"`
	Placeholder string `json:"placeholder,omitempty"`
	Button      string `json:"button"`
	To          string `json:"to"`
	Via         string `json:"via,omitempty"`
	MaxLength   int    `json:"maxLength,omitempty"`
	Action      string `json:"action"`
	fallback
}

type CheckItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Done   bool   `json:"done,omitempty"`
}

// Checklist, Counter and Choice keep what the owner tapped on the server. ID names the block across versions; without
// Action a tap changes only what the widget shows.
type Checklist struct {
	ID     string      `json:"id,omitempty"`
	Label  string      `json:"label,omitempty"`
	Items  []CheckItem `json:"items"`
	Empty  string      `json:"empty,omitempty"`
	Action string      `json:"action,omitempty"`
	fallback
}

// Undo of a Counter is the step the owner can take back; only the server writes it.
type Counter struct {
	ID     string   `json:"id,omitempty"`
	Label  string   `json:"label"`
	Value  float64  `json:"value"`
	Step   *float64 `json:"step,omitempty"`
	Goal   *float64 `json:"goal,omitempty"`
	Unit   string   `json:"unit,omitempty"`
	Undo   *float64 `json:"undo,omitempty"`
	Action string   `json:"action,omitempty"`
	fallback
}

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Choice struct {
	ID      string   `json:"id,omitempty"`
	Label   string   `json:"label"`
	Options []Option `json:"options"`
	Chosen  string   `json:"chosen,omitempty"`
	Action  string   `json:"action,omitempty"`
	fallback
}

// Secret is what a reveal block shows after the tap: words or a code.
type Secret struct {
	Text string `json:"text,omitempty"`
	Code *Code  `json:"code,omitempty"`
}

// Reveal keeps its secret on the server. Render drops Secret and fills Shape.
type Reveal struct {
	Label  string  `json:"label"`
	Button string  `json:"button"`
	Secret *Secret `json:"secret,omitempty"`
	Shape  string  `json:"shape,omitempty"`
	fallback
}

func (r *Reveal) shownShape() string {
	switch {
	case r.Secret != nil && r.Secret.Code != nil:
		return "code"
	case r.Secret != nil || r.Shape == "":
		return "text"
	}
	return r.Shape
}

type Timer struct {
	Label  string `json:"label"`
	Ends   *int64 `json:"ends,omitempty"`
	Starts *int64 `json:"starts,omitempty"`
	Total  int64  `json:"total,omitempty"`
	Done   string `json:"done,omitempty"`
	fallback
}

type Step struct {
	Label  string `json:"label"`
	Icon   string `json:"icon,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type Steps struct {
	Label string `json:"label,omitempty"`
	Items []Step `json:"items"`
	At    int    `json:"at"`
	fallback
}

type Heatmap struct {
	Label   string   `json:"label"`
	Grid    [][]int  `json:"grid"`
	Rows    []string `json:"rows,omitempty"`
	Columns []string `json:"columns,omitempty"`
	fallback
}

type Share struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Text  string  `json:"text,omitempty"`
	Done  bool    `json:"done,omitempty"`
}

type Split struct {
	Label string  `json:"label"`
	Parts []Share `json:"parts"`
	fallback
}

func (*Scroll) Type() string    { return "scroll" }
func (*Prompt) Type() string    { return "prompt" }
func (*Checklist) Type() string { return "check" }
func (*Counter) Type() string   { return "counter" }
func (*Choice) Type() string    { return "choice" }
func (*Reveal) Type() string    { return "reveal" }
func (*Timer) Type() string     { return "timer" }
func (*Steps) Type() string     { return "steps" }
func (*Heatmap) Type() string   { return "heatmap" }
func (*Split) Type() string     { return "split" }

func init() {
	for _, mk := range []func() Block{
		func() Block { return &Scroll{} }, func() Block { return &Prompt{} }, func() Block { return &Checklist{} }, func() Block { return &Counter{} }, func() Block { return &Choice{} },
		func() Block { return &Reveal{} }, func() Block { return &Timer{} }, func() Block { return &Steps{} }, func() Block { return &Heatmap{} }, func() Block { return &Split{} },
	} {
		factories[mk().Type()] = mk
	}
}

// IsFaceBlock tells whether a block is drawn only on a face.
func IsFaceBlock(b Block) bool { return slices.Contains(FaceBlockTypes, b.Type()) }

func (f *Face) UnmarshalJSON(raw []byte) error {
	if len(raw) > MaxBytes {
		return &Error{Path: "face", Code: "too_long", Hint: "a face takes at most 64 KiB; send fewer or shorter map lines"}
	}
	type plain Face
	if err := strict(raw, (*plain)(f)); err != nil {
		return explain(raw, reflect.TypeFor[plain](), "face", err)
	}
	return nil
}

type namedSize struct {
	name string
	face *FaceSize
}

func (f *Face) sizes() []namedSize { return []namedSize{{"s", f.S}, {"m", f.M}, {"l", f.L}} }

type facePart struct {
	path    string
	words   FaceWords
	rows    []FaceRow
	buttons []FaceButton
}

func (f *Face) parts(path string) []facePart {
	out := []facePart{{path, f.FaceWords, f.Rows, f.Buttons}}
	for _, size := range f.sizes() {
		if s := size.face; s != nil {
			out = append(out, facePart{at(path, size.name), s.FaceWords, s.Rows, s.Buttons})
		}
	}
	return out
}

// EnsureFace gives a widget of interactive blocks alone a face, so an agent may send just the blocks.
func EnsureFace(face *Face, bs Blocks) *Face {
	if face != nil || len(bs) == 0 {
		return face
	}
	some := false
	for _, b := range bs {
		if _, text := b.(*Text); !text && !IsFaceBlock(b) {
			return nil
		}
		some = some || IsFaceBlock(b)
	}
	if !some {
		return nil
	}
	return &Face{}
}

func skillOf(action string) string {
	slug, _, _ := strings.Cut(action, "#")
	return slug
}

func (*Face) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: true, Description: "The widget's face of the label kit's widget schema version 1 (widget.schema.json), parsed by the panel with parseWidget"}
}

func (Secret) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type: huma.TypeObject, AdditionalProperties: false, Description: "What a reveal block hides: words, or a code drawn as modules or bars",
		Properties: map[string]*huma.Schema{"text": {Type: huma.TypeString}, "code": {Type: huma.TypeObject, AdditionalProperties: true}},
	}
}

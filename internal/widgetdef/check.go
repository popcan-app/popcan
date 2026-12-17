package widgetdef

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
)

const (
	Version          = 1
	MaxBytes         = 64 << 10
	MaxRawBytes      = 2 * MaxBytes
	MaxIDLength      = 128
	MaxLabelLength   = 160
	MaxTextLength    = 2000
	MaxBlocks        = 64
	MaxRowDepth      = 3
	MaxListItems     = 50
	MaxChartPoints   = 512
	MaxChartLabels   = 24
	MaxChartLabelLen = 32
	MaxChartBars     = 96
	MaxChartSeries   = 8
	MaxQRSize        = barcode.MaxModules
	MaxBarcodeBars   = barcode.MaxBars
	MaxBarWidth      = barcode.MaxBarWidth
	MaxShortcuts     = 8
	MaxGalleryItems  = 24
	MaxFields        = 24
	MaxFieldOptions  = 6
	MaxFieldName     = 64
	MaxPassStamps    = 20
	MaxPassNumber    = 64
	MaxCodeValue     = barcode.MaxText2D
	MaxCodeCells     = 1 << 16
	MaxNumber        = 1e15
	MediaPrefix      = "/media/"
)

var (
	Accents          = []string{"primary", "brand", "agent", "ok", "warn", "danger"}
	Tones            = []string{"plain", "tint", "solid"}
	Sizes            = []string{"s", "m", "l", "w"}
	Statuses         = []string{"ok", "busy", "warn", "error", "off"}
	WalletTones      = []string{"brand", "primary", "agent", "danger", "stage", "paper"}
	WalletColors     = []string{"green", "amber", "blue", "yellow", "violet", "teal", "orange", "slate", "pink", "red", "sky", "emerald", "indigo", "purple", "gold", "charcoal", "brown"}
	MeterTones       = []string{"primary", "agent", "ok", "warn", "danger"}
	ButtonVariants   = []string{"primary", "secondary", "brand", "agent", "danger", "ghost"}
	ValueChartKinds  = []string{"line", "spark", "bar"}
	ChartKinds       = []string{"line", "spark", "bar", "stacked-bar"}
	ChartTones       = []string{"primary", "agent", "ok", "warn", "brand", "danger", "muted"}
	StatVariants     = []string{"widget", "tile"}
	ProgressVariants = []string{"ring", "mini"}
	FieldKinds       = []string{"text", "number", "select", "switch"}
	CodeKinds        = []string{"qr", "barcode"}
	Icons            = []string{"bell", "bot", "calendar", "camera", "car", "chart", "clock", "coins", "credit-card", "gift", "globe", "hard-drive", "heart", "list-checks", "map-pin", "message", "package", "play", "quote", "refresh", "shield", "shopping-cart", "sparkles", "star", "ticket", "train", "wallet", "zap"}
	BlockTypes       = []string{"text", "stat", "progress", "tier", "list", "chart", "code", "image", "button", "row", "divider", "updated", "caption", "ring", "cta", "shortcuts", "gallery", "wallet", "scroll", "prompt", "check", "counter", "choice", "reveal", "timer", "steps", "heatmap", "split"}
	reservedNames    = []string{"__proto__", "constructor", "prototype"}

	ErrInvalid = errors.New("invalid widget")

	slugRe = regexp.MustCompile(`^[a-z](?:[a-z0-9-]{0,62}[a-z0-9])?$`)
	refRe  = regexp.MustCompile(`^([a-z](?:[a-z0-9-]{0,62}[a-z0-9])?)#[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	runRe  = regexp.MustCompile(`^run_[a-z2-7]{16}$`)
)

func ValidSlug(s string) bool { return slugRe.MatchString(s) && s != "types" }

func ValidRef(ref string) bool {
	m := refRe.FindStringSubmatch(ref)
	return m != nil && ValidSlug(m[1]) && !strings.HasSuffix(ref, "#meta")
}

func ValidRun(id string) bool { return runRe.MatchString(id) }

// Error names where a definition breaks the schema, what is expected there and, for a field that takes one of a list of
// words, the word that came. It never repeats other content.
type Error struct {
	Path string
	Code string
	Hint string
}

func (e *Error) Error() string {
	s := ErrInvalid.Error() + ": " + e.Path + ": " + e.Code
	if e.Hint != "" {
		s += " (" + e.Hint + ")"
	}
	return s
}

func (e *Error) Unwrap() error { return ErrInvalid }

type Mode int

const (
	// Stored is what agents and skills send and the server keeps: codes as format and value, images as asset refs.
	Stored Mode = iota
	// View is what the panel gets: codes as modules or bars, images under /media/.
	View
)

type checker struct {
	mode   Mode
	blocks int
	err    *Error
}

func (c *checker) fail(path, code string) {
	if c.err == nil {
		c.err = &Error{Path: path, Code: code}
	}
}

func at(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func idx(path string, i int) string { return fmt.Sprintf("%s.%d", path, i) }

func unsafeRune(r rune, newline bool) bool {
	if r == '\n' || r == '\t' {
		return !newline
	}
	return unicode.IsControl(r)
}

// blank tells whether nothing of s is left on the screen. The kit drops these characters and then the whole part that
// needs the words, so a block after it would take its place.
func blank(s string) bool {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c, r == 0x2028, r == 0x2029, r == 0xfeff:
			return -1
		}
		return r
	}, s)) == ""
}

func (c *checker) str(path, s string, maxLen int, required, newline bool) {
	switch {
	case !utf8.ValidString(s):
		c.fail(path, "invalid")
	case strings.IndexFunc(s, func(r rune) bool { return unsafeRune(r, newline) }) >= 0:
		c.fail(path, "invalid")
	case utf8.RuneCountInString(s) > maxLen:
		c.refuse(path, "too_long", fmt.Sprintf("at most %d characters; got %d", maxLen, utf8.RuneCountInString(s)))
	case required && blank(s):
		c.fail(path, "required")
	}
}

func (c *checker) label(path, s string, required bool) {
	c.str(path, s, MaxLabelLength, required, false)
}

func (c *checker) text(path, s string, required bool) { c.str(path, s, MaxTextLength, required, true) }

func validID(s string) bool {
	if s == "" || len(s) > MaxIDLength {
		return false
	}
	for i := range len(s) {
		if s[i] < 0x21 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

func (c *checker) id(path, s string) {
	switch {
	case s == "":
		c.fail(path, "required")
	case len(s) > MaxIDLength:
		c.fail(path, "too_long")
	case !validID(s):
		c.fail(path, "invalid")
	}
}

func (c *checker) enum(path, v string, list []string, required bool) {
	if v == "" {
		if required {
			c.fail(path, "required")
		}
		return
	}
	if !slices.Contains(list, v) {
		c.refuse(path, "enum", enumHint(v, list))
	}
}

func (c *checker) num(path string, v float64, lo float64) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < lo || v > MaxNumber {
		c.fail(path, "range")
	}
}

func (c *checker) optNum(path string, v *float64, lo float64) {
	if v != nil {
		c.num(path, *v, lo)
	}
}

func (c *checker) count(path string, n, limit int) bool {
	if n > limit {
		c.refuse(path, "too_many", fmt.Sprintf("at most %d; got %d", limit, n))
		return false
	}
	return true
}

func (c *checker) action(path, a string, run bool) {
	switch {
	case a == "":
		c.refuse(path, "required", "expected a skill function as slug#function")
	case ValidRef(a), run && ValidRun(a):
	default:
		c.refuse(path, "invalid", "expected a skill function as slug#function, never a web address; got "+sent(a))
	}
}

func (c *checker) image(path, src string, required bool) {
	if src == "" {
		if required {
			c.fail(path, "required")
		}
		return
	}
	var ok bool
	if c.mode == Stored {
		_, ok = assets.ParseRef(src)
	} else {
		id, cut := strings.CutPrefix(src, MediaPrefix)
		ok = cut && assets.ValidID(id)
	}
	if !ok {
		c.refuse(path, "url", "expected asset:<sha256> from assets_save; web addresses are never shown")
	}
}

func (c *checker) widget(w *WidgetDefinition) {
	if w.Version != Version {
		c.fail("version", "version")
	}
	c.id("id", w.ID)
	c.label("title", w.Title, true)
	c.enum("icon", w.Icon, Icons, false)
	c.enum("accent", w.Accent, Accents, false)
	c.enum("tone", w.Tone, Tones, false)
	c.enum("size", w.Size, Sizes, false)
	c.label("maker", w.Maker, false)
	if w.UpdatedAt < 0 || w.UpdatedAt > MaxNumber {
		c.fail("updatedAt", "range")
	}
	if c.mode == Stored {
		c.asksNothingSecret(w)
	}
	if w.Face == nil {
		c.blockList("blocks", w.Blocks, 0)
		return
	}
	c.face("face", w.Face)
	c.faceBlocks("blocks", w.Blocks)
}

func (c *checker) blockList(path string, bs Blocks, depth int) {
	if !c.count(path, len(bs), MaxBlocks) {
		return
	}
	for i, b := range bs {
		c.blocks++
		if c.blocks > MaxBlocks {
			c.fail(idx(path, i), "too_many_blocks")
			return
		}
		c.block(idx(path, i), b, depth)
	}
}

func (c *checker) block(path string, b Block, depth int) {
	switch v := b.(type) {
	case *Text:
		c.text(at(path, "text"), v.Text, true)
	case *Stat:
		c.label(at(path, "value"), v.Value, true)
		c.label(at(path, "unit"), v.Unit, false)
		c.label(at(path, "delta"), v.Delta, false)
		c.label(at(path, "caption"), v.Caption, false)
		c.enum(at(path, "variant"), v.Variant, StatVariants, false)
		if v.Ring != nil {
			c.ring(at(path, "ring"), v.Ring)
		}
	case *Progress:
		c.num(at(path, "value"), v.Value, -MaxNumber)
		c.optNum(at(path, "max"), v.Max, 0)
		c.label(at(path, "label"), v.Label, true)
		c.label(at(path, "valueText"), v.ValueText, false)
		c.label(at(path, "suffix"), v.Suffix, false)
		c.label(at(path, "caption"), v.Caption, false)
		c.enum(at(path, "variant"), v.Variant, ProgressVariants, false)
	case *Tier:
		c.label(at(path, "name"), v.Name, true)
		c.num(at(path, "value"), v.Value, -MaxNumber)
		c.optNum(at(path, "max"), v.Max, 0)
		c.label(at(path, "label"), v.Label, true)
		c.label(at(path, "next"), v.Next, false)
	case *List:
		c.list(path, v)
	case *Chart:
		c.chart(path, v)
	case *Code:
		c.code(path, v)
	case *Image:
		c.image(at(path, "src"), v.Src, true)
		c.str(at(path, "alt"), v.Alt, MaxLabelLength, false, false)
	case *Button:
		c.label(at(path, "label"), v.Label, true)
		c.action(at(path, "action"), v.Action, false)
		c.enum(at(path, "variant"), v.Variant, ButtonVariants, false)
		c.fields(at(path, "fields"), v.Fields)
	case *Row:
		if depth >= MaxRowDepth {
			c.fail(path, "too_deep")
			return
		}
		c.blockList(at(path, "blocks"), v.Blocks, depth+1)
	case *Divider:
	case *Updated:
		if v.At < 0 || v.At > MaxNumber {
			c.fail(at(path, "at"), "range")
		}
		c.label(at(path, "by"), v.By, false)
	case *Caption:
		c.label(at(path, "title"), v.Title, true)
		c.label(at(path, "detail"), v.Detail, false)
	case *RingBlock:
		c.ring(path, &v.Ring)
	case *CTA:
		c.enum(at(path, "icon"), v.Icon, Icons, true)
		c.label(at(path, "text"), v.Text, true)
		c.label(at(path, "label"), v.Label, true)
		c.action(at(path, "action"), v.Action, false)
		c.fields(at(path, "fields"), v.Fields)
	case *Shortcuts:
		c.shortcuts(path, v)
	case *Gallery:
		c.gallery(path, v)
	case *Wallet:
		c.pass(at(path, "pass"), &v.Pass)
	default:
		if b != nil && IsFaceBlock(b) {
			c.refuse(at(path, "type"), "enum", sent(b.Type())+" is drawn on a face: give the widget a face and only "+strings.Join(FaceBlockTypes, ", ")+" or text as blocks")
			return
		}
		c.fail(at(path, "type"), "unknown_type")
	}
}

func (c *checker) ring(path string, r *Ring) {
	c.num(at(path, "value"), r.Value, -MaxNumber)
	c.optNum(at(path, "max"), r.Max, 0)
	c.label(at(path, "label"), r.Label, true)
}

func (c *checker) list(path string, v *List) {
	items := at(path, "items")
	if v.Items == nil {
		c.fail(items, "required")
	}
	if !c.count(items, len(v.Items), MaxListItems) {
		return
	}
	seen := map[string]bool{}
	for i, it := range v.Items {
		p := idx(items, i)
		c.id(at(p, "id"), it.ID)
		if seen[it.ID] {
			c.fail(p, "duplicate")
		}
		seen[it.ID] = true
		c.label(at(p, "title"), it.Title, true)
		c.label(at(p, "detail"), it.Detail, false)
		c.label(at(p, "value"), it.Value, false)
		c.enum(at(p, "status"), it.Status, Statuses, false)
		c.label(at(p, "statusLabel"), it.StatusLabel, false)
		c.image(at(p, "image"), it.Image, false)
	}
	if v.MaxItems != nil && (*v.MaxItems < 0 || *v.MaxItems > MaxListItems) {
		c.fail(at(path, "maxItems"), "range")
	}
	c.label(at(path, "empty"), v.Empty, false)
}

func (c *checker) chartLabels(path string, labels []string, limit int) {
	if !c.count(path, len(labels), limit) {
		return
	}
	for i, l := range labels {
		c.str(idx(path, i), l, MaxChartLabelLen, false, false)
	}
}

func (c *checker) chart(path string, v *Chart) {
	c.enum(at(path, "kind"), v.Kind, ChartKinds, true)
	c.label(at(path, "label"), v.Label, true)
	c.label(at(path, "empty"), v.Empty, false)
	if v.Kind != "stacked-bar" {
		if v.Series != nil || v.StartLabel != "" || v.EndLabel != "" {
			c.fail(path, "invalid")
		}
		if v.Values == nil {
			c.fail(at(path, "values"), "required")
		}
		if c.count(at(path, "values"), len(v.Values), MaxChartPoints) {
			for i, x := range v.Values {
				c.num(idx(at(path, "values"), i), x, -MaxNumber)
			}
		}
		c.chartLabels(at(path, "labels"), v.Labels, MaxChartLabels)
		return
	}
	if v.Values != nil || v.Bleed {
		c.fail(path, "invalid")
	}
	c.label(at(path, "startLabel"), v.StartLabel, false)
	c.label(at(path, "endLabel"), v.EndLabel, false)
	c.chartLabels(at(path, "labels"), v.Labels, MaxChartBars)
	series := at(path, "series")
	if len(v.Series) == 0 {
		c.fail(series, "required")
		return
	}
	if !c.count(series, len(v.Series), MaxChartSeries) {
		return
	}
	seen := map[string]bool{}
	for i, s := range v.Series {
		p := idx(series, i)
		c.id(at(p, "id"), s.ID)
		if seen[s.ID] {
			c.fail(p, "duplicate")
		}
		seen[s.ID] = true
		c.label(at(p, "label"), s.Label, true)
		c.enum(at(p, "tone"), s.Tone, ChartTones, false)
		if s.Values == nil {
			c.fail(at(p, "values"), "required")
		}
		if c.count(at(p, "values"), len(s.Values), MaxChartBars) {
			for j, x := range s.Values {
				c.num(idx(at(p, "values"), j), x, 0)
			}
		}
	}
}

func (c *checker) code(path string, v *Code) {
	c.label(at(path, "label"), v.Label, true)
	c.label(at(path, "caption"), v.Caption, false)
	if c.mode == Stored {
		if v.Kind != "" || v.Modules != nil || v.Bars != nil {
			c.fail(path, "invalid")
		}
		c.enum(at(path, "format"), v.Format, formats(), true)
		switch {
		case v.Value == "":
			c.fail(at(path, "value"), "required")
		case len(v.Value) > MaxCodeValue || !utf8.ValidString(v.Value):
			c.fail(at(path, "value"), "too_long")
		}
		if v.ECLevel != "" && !slices.Contains(barcode.ECLevels, v.ECLevel) {
			c.fail(at(path, "ecLevel"), "enum")
		}
		if v.Version < 0 || v.Version > barcode.MaxQRVersion {
			c.fail(at(path, "version"), "range")
		}
		return
	}
	if v.Format != "" || v.Value != "" || v.ECLevel != "" || v.Version != 0 {
		c.fail(path, "invalid")
	}
	switch v.Kind {
	case "qr":
		if v.Bars != nil || len(v.Modules) == 0 || len(v.Modules) > MaxQRSize {
			c.fail(at(path, "modules"), "invalid")
			return
		}
		n := len(v.Modules[0])
		for _, row := range v.Modules {
			if len(row) != n || n == 0 || n > MaxQRSize || strings.Trim(row, "01") != "" {
				c.fail(at(path, "modules"), "invalid")
				return
			}
		}
	case "barcode":
		if v.Modules != nil || len(v.Bars) > MaxBarcodeBars {
			c.fail(at(path, "bars"), "invalid")
			return
		}
		for _, w := range v.Bars {
			if w < 0 || w > MaxBarWidth {
				c.fail(at(path, "bars"), "range")
				return
			}
		}
	default:
		c.fail(at(path, "kind"), "enum")
	}
}

func (c *checker) fields(path string, fs []Field) {
	if !c.count(path, len(fs), MaxFields) {
		return
	}
	seen := map[string]bool{}
	for i, f := range fs {
		p := idx(path, i)
		c.enum(at(p, "kind"), f.Kind, FieldKinds, true)
		switch {
		case f.Name == "":
			c.fail(at(p, "name"), "required")
		case len(f.Name) > MaxFieldName:
			c.fail(at(p, "name"), "too_long")
		case !validID(f.Name):
			c.fail(at(p, "name"), "invalid")
		case slices.Contains(reservedNames, f.Name):
			c.fail(at(p, "name"), "reserved")
		case seen[f.Name]:
			c.fail(p, "duplicate")
		}
		seen[f.Name] = true
		c.label(at(p, "label"), f.Label, true)
		c.text(at(p, "description"), f.Description, false)
		c.label(at(p, "placeholder"), f.Placeholder, false)
		if c.mode == Stored {
			c.noSecret(at(p, "label"), f.Label, f.Placeholder, f.Name, f.Description)
		}
		if f.MaxLength != nil && (*f.MaxLength < 1 || *f.MaxLength > MaxTextLength || math.IsNaN(*f.MaxLength)) {
			c.fail(at(p, "maxLength"), "range")
		}
		c.optNum(at(p, "min"), f.Min, -MaxNumber)
		c.optNum(at(p, "max"), f.Max, -MaxNumber)
		c.optNum(at(p, "step"), f.Step, 0)
		c.label(at(p, "unit"), f.Unit, false)
		opts := at(p, "options")
		if f.Kind == "select" && len(f.Options) == 0 {
			c.fail(opts, "required")
		}
		if c.count(opts, len(f.Options), MaxFieldOptions) {
			for j, o := range f.Options {
				c.label(at(idx(opts, j), "value"), o.Value, true)
				c.label(at(idx(opts, j), "label"), o.Label, true)
			}
		}
	}
}

func (c *checker) shortcuts(path string, v *Shortcuts) {
	items := at(path, "items")
	if v.Items == nil {
		c.fail(items, "required")
	}
	if !c.count(items, len(v.Items), MaxShortcuts) {
		return
	}
	seen := map[string]bool{}
	for i, it := range v.Items {
		p := idx(items, i)
		c.id(at(p, "id"), it.ID)
		if seen[it.ID] {
			c.fail(p, "duplicate")
		}
		seen[it.ID] = true
		c.label(at(p, "label"), it.Label, true)
		c.enum(at(p, "icon"), it.Icon, Icons, true)
		c.action(at(p, "action"), it.Action, false)
		c.enum(at(p, "accent"), it.Accent, Accents, false)
		c.label(at(p, "title"), it.Title, false)
	}
}

func (c *checker) gallery(path string, v *Gallery) {
	items := at(path, "items")
	if v.Items == nil {
		c.fail(items, "required")
	}
	if !c.count(items, len(v.Items), MaxGalleryItems) {
		return
	}
	seen := map[string]bool{}
	for i, it := range v.Items {
		p := idx(items, i)
		c.id(at(p, "id"), it.ID)
		if seen[it.ID] {
			c.fail(p, "duplicate")
		}
		seen[it.ID] = true
		c.label(at(p, "label"), it.Label, true)
		c.image(at(p, "src"), it.Src, false)
		if it.Action != "" {
			c.action(at(p, "action"), it.Action, true)
		}
	}
}

func (c *checker) pass(path string, p *Pass) {
	c.id(at(path, "id"), p.ID)
	c.label(at(path, "name"), p.Name, true)
	c.label(at(path, "subtitle"), p.Subtitle, false)
	c.enum(at(path, "tone"), p.Tone, WalletTones, false)
	c.enum(at(path, "color"), p.Color, WalletColors, false)
	c.enum(at(path, "icon"), p.Icon, Icons, false)
	c.str(at(path, "number"), p.Number, MaxPassNumber, false, false)
	c.label(at(path, "balance"), p.Balance, false)
	c.label(at(path, "unit"), p.Unit, false)
	c.text(at(path, "note"), p.Note, false)
	if s := p.Stamps; s != nil {
		if s.Have < 0 || s.Have > MaxPassStamps {
			c.fail(at(path, "stamps.have"), "range")
		}
		if s.Of < 0 || s.Of > MaxPassStamps {
			c.fail(at(path, "stamps.of"), "range")
		}
		c.label(at(path, "stamps.label"), s.Label, true)
	}
	if m := p.Meter; m != nil {
		c.num(at(path, "meter.value"), m.Value, -MaxNumber)
		c.optNum(at(path, "meter.max"), m.Max, 0)
		c.label(at(path, "meter.label"), m.Label, true)
		c.enum(at(path, "meter.tone"), m.Tone, MeterTones, false)
	}
	if p.Code != nil {
		c.code(at(path, "code"), p.Code)
	}
}

func formats() []string {
	out := make([]string, 0, len(barcode.Formats))
	for _, f := range barcode.Formats {
		out = append(out, string(f))
	}
	return out
}

// Check validates a whole widget in the given mode; the error is an *Error.
func Check(w *WidgetDefinition, mode Mode) error {
	c := &checker{mode: mode}
	c.widget(w)
	if c.err != nil {
		return c.err
	}
	return nil
}

// CheckBlocks validates blocks alone in the stored form: the interactive ones of a face, or all others.
func CheckBlocks(bs Blocks) error {
	c := &checker{mode: Stored}
	if EnsureFace(nil, bs) != nil {
		c.faceBlocks("blocks", bs)
	} else {
		c.blockList("blocks", bs, 0)
	}
	if c.err != nil {
		return c.err
	}
	return nil
}

package vcard

import (
	"cmp"
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/popcan-app/popcan/internal/contentline"
	"github.com/popcan-app/popcan/internal/textcap"
)

// Object is one card as it was written, with all Popcan does not understand.
type Object struct{ props []contentline.Prop }

type File struct {
	Objects []*Object
	// Skipped is how many cards were not taken: without any name, cut off, or over the size of a card.
	Skipped int
}

const (
	labelName = "X-ABLABEL"
	old21     = "2.1"
)

// kinds are the values of TYPE that say what a number, address or place is.
var kinds = []string{"cell", "mobile", "iphone", "home", "work", "fax", "pager", "main", "other"}

func Read(data []byte) (File, error) {
	props, err := contentline.Read(data, contentline.Limits{Bytes: MaxBytes, Lines: maxLines, LineBytes: MaxObject})
	if err != nil {
		return File{}, ErrTooLarge
	}
	var f File
	var cur *Object
	size, cards := 0, 0
	for _, p := range props {
		switch {
		case p.Group == "" && p.Name == "BEGIN" && strings.EqualFold(strings.TrimSpace(p.Value), "VCARD"):
			if cards++; cards > MaxCards {
				return File{}, ErrTooLarge
			}
			if cur != nil {
				f.Skipped++
			}
			cur, size = &Object{}, len(p.Raw())
			cur.props = append(cur.props, p)
		case cur != nil:
			cur.props = append(cur.props, p)
			size += len(p.Raw())
			if p.Group != "" || p.Name != "END" || !strings.EqualFold(strings.TrimSpace(p.Value), "VCARD") {
				continue
			}
			if size > MaxObject || cur.Card().Name == "" {
				f.Skipped++
			} else {
				f.Objects = append(f.Objects, cur)
			}
			cur = nil
		}
	}
	if cur != nil {
		f.Skipped++
	}
	if len(f.Objects) == 0 {
		return File{}, ErrEmpty
	}
	return f, nil
}

// Call gives a card without a UID one.
func (o *Object) Call(uid string) {
	if i := o.index("UID"); i < 0 {
		o.add(contentline.NewProp("UID", contentline.Escape(uid)), "BEGIN", "VERSION")
	} else if strings.TrimSpace(o.props[i].Value) == "" {
		o.props[i] = o.props[i].With(contentline.Escape(uid), nil)
	}
}

// Open reads an object that was kept before.
func Open(raw []byte) (*Object, error) {
	f, err := Read(raw)
	if err != nil {
		return nil, err
	}
	return f.Objects[0], nil
}

// New makes the object of a card that has none.
func New(c Card) *Object {
	o := &Object{props: []contentline.Prop{contentline.NewProp("BEGIN", "VCARD"), contentline.NewProp("VERSION", "4.0")}}
	if c.UID != "" {
		o.props = append(o.props, contentline.NewProp("UID", contentline.Escape(c.UID)))
	}
	o.props = append(o.props, contentline.NewProp("END", "VCARD"))
	o.Set(Card{}, c, time.Time{})
	return o
}

func (o *Object) Bytes() []byte {
	var b strings.Builder
	for _, p := range o.props {
		b.WriteString(p.Raw())
	}
	return []byte(b.String())
}

func (o *Object) index(name string) int {
	return slices.IndexFunc(o.props, func(p contentline.Prop) bool { return p.Name == name })
}

func (o *Object) version() string {
	if i := o.index("VERSION"); i >= 0 {
		return strings.TrimSpace(o.props[i].Value)
	}
	return ""
}

func quoted(p contentline.Prop) bool {
	return strings.EqualFold(p.Param("ENCODING"), "QUOTED-PRINTABLE") || slices.Contains(p.Params["TYPE"], "quoted-printable")
}

// plain is the value without the encodings of vCard 2.1, still with its escapes.
func plain(p contentline.Prop) string {
	v := p.Value
	if quoted(p) {
		if b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(v))); err == nil {
			v = strings.TrimRight(string(b), "\r\n")
		}
	}
	if utf8.ValidString(v) {
		return v
	}
	if out, err := charmap.Windows1252.NewDecoder().String(v); err == nil {
		return out
	}
	return v
}

func text(v string, n int) string { return textcap.Line(contentline.Unescape(v), n) }

func (o *Object) label(p contentline.Prop) string {
	if p.Group != "" {
		for _, x := range o.props {
			if x.Group == p.Group && x.Name == labelName {
				l := text(x.Value, 40)
				l = strings.TrimSuffix(strings.TrimPrefix(l, "_$!<"), ">!$_")
				if l = strings.ToLower(l); l != "" {
					return l
				}
			}
		}
	}
	types := p.Params["TYPE"]
	if len(types) == 1 && strings.Contains(types[0], ",") {
		types = strings.Split(types[0], ",")
	}
	found := ""
	for _, t := range types {
		switch t {
		case "cell", "mobile", "iphone":
			return "mobile"
		case "fax":
			return t
		case "home", "work", "pager", "main", "other":
			found = cmp.Or(found, t)
		}
	}
	return found
}

// value is what Popcan shows of a number, an address or a place, empty when it is none.
func value(p contentline.Prop) string {
	switch p.Name {
	case "TEL":
		v := text(plain(p), 80)
		if len(v) > 4 && strings.EqualFold(v[:4], "tel:") {
			v = v[4:]
		}
		return v
	case "EMAIL":
		if v := strings.TrimPrefix(text(plain(p), 320), "mailto:"); strings.Contains(v, "@") {
			return v
		}
	case "ADR":
		var parts []string
		all := contentline.Split(plain(p), ';')
		// Google writes the whole address once more behind its parts.
		for _, x := range all[:min(len(all), 7)] {
			if x = text(x, maxField); x != "" {
				parts = append(parts, x)
			}
		}
		return textcap.Line(strings.Join(parts, ", "), maxField)
	}
	return ""
}

// listed are the places of the properties of one kind that Popcan shows.
func (o *Object) listed(name string) []int {
	var out []int
	for i, p := range o.props {
		if p.Name == name && value(p) != "" && len(out) < maxValues {
			out = append(out, i)
		}
	}
	return out
}

func (o *Object) values(name string) []Value {
	var out []Value
	for _, i := range o.listed(name) {
		out = append(out, Value{Label: o.label(o.props[i]), Value: value(o.props[i])})
	}
	return out
}

func (o *Object) Card() Card {
	get := func(name string) string {
		if i := o.index(name); i >= 0 {
			return plain(o.props[i])
		}
		return ""
	}
	n := append(contentline.Split(get("N"), ';'), "", "")
	return finish(Card{
		UID: text(get("UID"), 200), Name: text(get("FN"), maxField), Family: text(n[0], maxField), Given: text(n[1], maxField),
		Org: text(contentline.Split(get("ORG"), ';')[0], maxField), Title: text(get("TITLE"), maxField), Note: textcap.Clean(contentline.Unescape(get("NOTE")), maxNote),
		Birthday: text(get("BDAY"), 40), Phones: o.values("TEL"), Emails: o.values("EMAIL"), Addresses: o.values("ADR"),
	})
}

// write gives a property another value. The encoding and what else tells about the old text go.
func (o *Object) write(p contentline.Prop, escaped string) contentline.Prop {
	drop := []string{"ENCODING", "CHARSET", "ALTREP", "QUOTED-PRINTABLE", "LABEL", "X-APPLE-OMIT-YEAR"}
	if o.version() != old21 {
		return p.With(escaped, drop)
	}
	// vCard 2.1 has no escape for a new line and no word for the character set but this one.
	flat := strings.NewReplacer(`\n`, "\r\n", `\,`, ",", `\\`, `\`).Replace(escaped)
	if !strings.ContainsFunc(flat, func(r rune) bool { return r < ' ' || r > '~' }) {
		return p.With(flat, drop)
	}
	var b strings.Builder
	for i := range len(flat) {
		if c := flat[i]; c < ' ' || c > '~' || c == '=' {
			b.WriteString("=" + strings.ToUpper(string("0123456789abcdef"[c>>4])+string("0123456789abcdef"[c&15])))
		} else {
			b.WriteByte(c)
		}
	}
	return p.With(b.String(), drop, "CHARSET=UTF-8", "ENCODING=QUOTED-PRINTABLE")
}

func (o *Object) add(p contentline.Prop, after ...string) int {
	at := len(o.props) - 1
	for i, x := range o.props {
		if slices.Contains(after, x.Name) {
			at = i + 1
		}
	}
	o.props = slices.Insert(o.props, at, p)
	return at
}

// drop takes a property away with what only its group said about it.
func (o *Object) drop(i int) {
	group := o.props[i].Group
	o.props = slices.Delete(o.props, i, i+1)
	if group == "" || slices.ContainsFunc(o.props, func(p contentline.Prop) bool { return p.Group == group && !strings.HasPrefix(p.Name, "X-AB") }) {
		return
	}
	o.props = slices.DeleteFunc(o.props, func(p contentline.Prop) bool { return p.Group == group })
}

func (o *Object) setText(name, value string) {
	i := o.index(name)
	switch {
	case i >= 0 && value == "":
		o.drop(i)
	case i >= 0:
		o.props[i] = o.write(o.props[i], contentline.Escape(value))
	case value != "":
		o.add(o.write(contentline.NewProp(name, ""), contentline.Escape(value)), "VERSION", "UID", "FN", "N", "ORG", "TITLE")
	}
}

// setPart changes some parts of a value such as N and leaves the others.
func (o *Object) setPart(name string, size int, parts map[int]string) {
	i := o.index(name)
	if i < 0 {
		i = o.add(contentline.NewProp(name, ""), "VERSION", "UID", "FN", "N")
	}
	all := contentline.Split(plain(o.props[i]), ';')
	for len(all) < size {
		all = append(all, "")
	}
	for n, v := range parts {
		all[n] = contentline.Escape(v)
	}
	if strings.Trim(strings.Join(all, ""), " ") == "" {
		o.drop(i)
		return
	}
	o.props[i] = o.write(o.props[i], strings.Join(all, ";"))
}

func (o *Object) freeGroup() string {
	used := map[string]bool{}
	for _, p := range o.props {
		used[strings.ToLower(p.Group)] = true
	}
	for n := 1; ; n++ {
		if g := "item" + strconv.Itoa(n); !used[g] {
			return g
		}
	}
}

func (o *Object) setLabel(i int, label string) {
	p := o.props[i]
	var types []string
	for _, w := range p.Written() {
		name, v, named := strings.Cut(w, "=")
		if named && !strings.EqualFold(strings.TrimSpace(name), "TYPE") {
			continue
		}
		if !named {
			v = name
		}
		for t := range strings.SplitSeq(strings.ReplaceAll(v, `"`, ""), ",") {
			if t = contentline.Quote(t); t != "" && !slices.Contains(kinds, strings.ToLower(t)) {
				types = append(types, t)
			}
		}
	}
	custom := ""
	switch {
	case label == "mobile":
		types = append(types, "CELL")
	case slices.Contains(kinds, label):
		types = append(types, strings.ToUpper(label))
	default:
		custom = label
	}
	bare := []string{"TYPE"}
	for _, w := range p.Written() {
		if !strings.Contains(w, "=") {
			bare = append(bare, strings.TrimSpace(w))
		}
	}
	for n, t := range types {
		if o.version() != old21 {
			types[n] = "TYPE=" + t
		}
	}
	p = p.With(p.Value, bare, types...)
	tag := -1
	if p.Group != "" {
		tag = slices.IndexFunc(o.props, func(x contentline.Prop) bool { return x.Group == p.Group && x.Name == labelName })
	}
	switch {
	case custom != "" && tag >= 0:
		o.props[tag] = o.props[tag].With(contentline.Escape(custom), nil)
	case custom != "":
		if p.Group == "" {
			p = p.Grouped(o.freeGroup())
		}
		o.props = slices.Insert(o.props, i+1, contentline.NewProp(strings.ToLower(p.Group)+".X-ABLabel", contentline.Escape(custom)))
	case tag >= 0:
		o.props[tag] = o.props[tag].With("", nil)
	}
	o.props[i] = p
}

// setList makes the values Popcan shows those in want. A value that stays keeps its line, and one that takes the place of another keeps
// what the line said besides.
func (o *Object) setList(name string, want []Value) {
	have := o.listed(name)
	line := make([]int, len(want))
	used := map[int]bool{}
	for n, w := range want {
		line[n] = -1
		for _, exact := range []bool{true, false} {
			for _, i := range have {
				if line[n] < 0 && !used[i] && value(o.props[i]) == w.Value && (!exact || o.label(o.props[i]) == w.Label) {
					line[n], used[i] = i, true
				}
			}
		}
	}
	left := slices.DeleteFunc(slices.Clone(have), func(i int) bool { return used[i] })
	missing := 0
	for _, i := range line {
		if i < 0 {
			missing++
		}
	}
	if missing == len(left) {
		for n := range line {
			if line[n] < 0 {
				line[n], left = left[0], left[1:]
			}
		}
	}
	for n, w := range want {
		if i := line[n]; i >= 0 && value(o.props[i]) != w.Value {
			o.props[i] = o.write(o.props[i], escapedValue(name, w.Value, o.props[i]))
		}
	}
	// Places change while lines come and go, so the lines are found again by what they are.
	find := func(raw string) int {
		return slices.IndexFunc(o.props, func(p contentline.Prop) bool { return p.Raw() == raw })
	}
	labels := map[string]string{}
	var named, gone []string
	for n, w := range want {
		if i := line[n]; i >= 0 && o.label(o.props[i]) != w.Label {
			named = append(named, o.props[i].Raw())
			labels[o.props[i].Raw()] = w.Label
		}
	}
	for _, i := range left {
		gone = append(gone, o.props[i].Raw())
	}
	for _, raw := range gone {
		if i := find(raw); i >= 0 {
			o.drop(i)
		}
	}
	for _, raw := range named {
		if i := find(raw); i >= 0 {
			o.setLabel(i, labels[raw])
		}
	}
	for n, w := range want {
		if line[n] < 0 {
			p := o.write(contentline.NewProp(name, ""), escapedValue(name, w.Value, contentline.Prop{}))
			i := o.add(p, "VERSION", "UID", "FN", "N", "ORG", "TITLE", "BDAY", "TEL", "EMAIL", "ADR", labelName, "X-ABADR")
			if w.Label != "" {
				o.setLabel(i, w.Label)
			}
		}
	}
}

func escapedValue(name, v string, old contentline.Prop) string {
	switch {
	case name == "ADR":
		return ";;" + contentline.Escape(v) + ";;;;"
	case name == "TEL" && strings.EqualFold(old.Param("VALUE"), "URI"):
		return "tel:" + strings.ReplaceAll(v, " ", "-")
	}
	return contentline.Escape(v)
}

// Set writes what differs between old and now and leaves all else.
func (o *Object) Set(old, now Card, at time.Time) {
	if old.Name != now.Name {
		o.setText("FN", now.Name)
	}
	parts := map[int]string{}
	if old.Family != now.Family {
		parts[0] = now.Family
	}
	if old.Given != now.Given {
		parts[1] = now.Given
	}
	if len(parts) > 0 {
		o.setPart("N", 5, parts)
	}
	if old.Org != now.Org {
		o.setPart("ORG", 1, map[int]string{0: now.Org})
	}
	for _, f := range []struct{ name, old, now string }{{"TITLE", old.Title, now.Title}, {"NOTE", old.Note, now.Note}, {"BDAY", old.Birthday, now.Birthday}} {
		if f.old != f.now {
			o.setText(f.name, f.now)
		}
	}
	for _, f := range []struct {
		name     string
		old, now []Value
	}{{"TEL", old.Phones, now.Phones}, {"EMAIL", old.Emails, now.Emails}, {"ADR", old.Addresses, now.Addresses}} {
		if !slices.Equal(f.old, f.now) {
			o.setList(f.name, f.now)
		}
	}
	// A card without a name of its own is called by its number or address, which may be gone now.
	if now.Name != "" && o.Card().Name != now.Name {
		o.setText("FN", now.Name)
	}
	if i := o.index("REV"); i >= 0 {
		o.props[i] = o.props[i].With(at.UTC().Format("20060102T150405Z"), []string{"VALUE"})
	}
}

// Join takes over what another card of the same person has beyond the fields Popcan understands, as far as there is room.
func (o *Object) Join(other *Object) {
	fields := []string{"BEGIN", "END", "VERSION", "PRODID", "UID", "REV", "KIND", "FN", "N", "ORG", "TITLE", "NOTE", "BDAY", "TEL", "EMAIL", "ADR", "LABEL", labelName, "X-ABADR", "X-ABUID"}
	once := []string{"PHOTO", "LOGO", "ANNIVERSARY", "GENDER", "NICKNAME", "TZ", "GEO", "CLASS", "SORT-STRING"}
	size := len(o.Bytes())
	type line struct{ name, value string }
	have, named, used := map[line]bool{}, map[string]bool{}, map[string]bool{}
	for _, p := range o.props {
		have[line{p.Name, p.Value}], named[p.Name], used[p.Group] = true, true, true
	}
	labels := map[string]contentline.Prop{}
	for _, p := range other.props {
		if _, ok := labels[p.Group]; !ok && p.Name == labelName {
			labels[p.Group] = p
		}
	}
	groups := map[string]string{}
	free := 1
	var more []contentline.Prop
	for _, p := range other.props {
		if slices.Contains(fields, p.Name) || !p.Known || slices.Contains(once, p.Name) && named[p.Name] {
			continue
		}
		group := p.Group
		p = o.carried(p).Grouped("")
		if size += len(p.Raw()) + 80; size > MaxObject {
			break
		}
		if have[line{p.Name, p.Value}] {
			continue
		}
		have[line{p.Name, p.Value}], named[p.Name] = true, true
		if group != "" {
			if groups[group] == "" {
				for used["ITEM"+strconv.Itoa(free)] {
					free++
				}
				groups[group] = "item" + strconv.Itoa(free)
				free++
				if l, ok := labels[group]; ok && size+len(l.Raw()) < MaxObject {
					size += len(l.Raw())
					more = append(more, l.Grouped(groups[group]))
				}
			}
			p = p.Grouped(groups[group])
		}
		more = append(more, p)
	}
	o.props = slices.Insert(o.props, len(o.props)-1, more...)
}

// carried is a property of another card in the form of this one's version.
func (o *Object) carried(p contentline.Prop) contentline.Prop {
	if quoted(p) {
		return o.write(p, contentline.Escape(plain(p)))
	}
	enc := strings.ToUpper(p.Param("ENCODING"))
	if o.version() != "4.0" || enc != "B" && enc != "BASE64" {
		return p
	}
	kind := "image/jpeg"
	if t := p.Param("TYPE"); t != "" && p.Name == "PHOTO" {
		kind = "image/" + strings.ToLower(t)
	}
	if b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(p.Value), "")); err == nil {
		return p.With("data:"+kind+";base64,"+base64.StdEncoding.EncodeToString(b), []string{"ENCODING", "TYPE"})
	}
	return p
}

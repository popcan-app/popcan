package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/ids"
)

// MoreTool gives the next part of an answer that was longer than its caller takes at once.
const MoreTool = "answer_more"

const (
	// RoomOutside is for programs the owner set up, which do not say how much they pass on: the least of those measured,
	// 10240 bytes in the Antigravity CLI, 20480 in Copilot, 40000 in Codex and 50000 characters in Claude Code.
	RoomOutside = 10_000
	minRoom     = 2_000
	// noteRoom is kept free for the line that says how to go on.
	noteRoom = 300

	maxHeld      = 512 << 10
	maxHeldAll   = 16 << 20
	maxHeldBy    = 12
	holdFor      = 10 * time.Minute
	maxJSONDepth = 64
)

var ErrNoMore = errors.New("toolbox: this answer is no longer kept; call the tool again")

// room is how many bytes of an answer reach this caller for certain. It is the one place that decides so.
func (c Caller) room() int {
	n := c.Room
	if n <= 0 {
		n = MaxTextBytes
		if c.Kind == "token" || c.Kind == "owner" {
			n = RoomOutside
		}
	}
	return min(max(n, minRoom), MaxTextBytes)
}

// share is how much text of its own a tool puts into one answer: at most what it wants and what the caller takes.
func (c Caller) share(want int) int { return min(want, c.room()-2*noteRoom) }

type heldAnswer struct {
	id, by, tool, text string
	room               int
	at                 time.Time
}

// answers keeps long answers for a while, in memory only.
type answers struct {
	mu   sync.Mutex
	list []heldAnswer
	now  func() time.Time
}

func (a *answers) time() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *answers) keep(by, tool, text string, room int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	h := heldAnswer{id: ids.New("ans_"), by: by, tool: tool, text: text, room: room, at: a.time()}
	all, own := len(text), 1
	kept := []heldAnswer{h}
	for _, o := range a.list {
		if o.by == by {
			own++
		}
		if all += len(o.text); all > maxHeldAll || o.by == by && own > maxHeldBy || h.at.Sub(o.at) > holdFor {
			all -= len(o.text)
			continue
		}
		kept = append(kept, o)
	}
	a.list = kept
	return h.id
}

func (a *answers) find(by, id string) (heldAnswer, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, h := range a.list {
		if h.id == id && h.by == by && a.time().Sub(h.at) <= holdFor {
			return h, true
		}
	}
	return heldAnswer{}, false
}

func holder(ctx context.Context, c Caller) string {
	return c.key() + "\n" + c.Draft + "\n" + chatref.Chat(ctx)
}

// fits cuts an answer to what the caller takes and keeps the rest for MoreTool. A caller with a closed list has no such
// tool, and a card reads its answers itself.
func (b *Box) fits(ctx context.Context, c Caller, tool string, res Result) string {
	text := res.Text
	t, _ := b.Find(tool)
	if tool == MoreTool || c.List != "" || t.Group == GroupCard {
		return capText(text, MaxTextBytes)
	}
	room := c.room()
	if res.First > 0 {
		room = min(room, max(res.First, minRoom))
	}
	if len(text) <= room {
		return text
	}
	id := b.held.keep(holder(ctx, c), tool, text, room-noteRoom)
	part, _ := partOf(text, room-noteRoom, 1)
	return part + moreNote(id, 1, len(part), len(text), true)
}

func moreNote(id string, n, size, all int, more bool) string {
	if !more {
		return fmt.Sprintf("\n[part %d, the last one]", n)
	}
	return fmt.Sprintf("\n[part %d, %d of %d bytes; %s with id %s and part %d goes on]", n, size, all, MoreTool, id, n+1)
}

func (b *Box) moreTool() Tool {
	return Tool{
		Name:        MoreTool,
		Description: "The next part of an answer that ended with a note about parts. Kept for ten minutes. Read on only when you need it.",
		Schema:      obj(map[string]prop{"id": str("id from the note", 64), "part": integer("Which part", 1, 1000)}, "id", "part"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				ID   string `json:"id"`
				Part int    `json:"part"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			h, ok := b.held.find(holder(ctx, c), in.ID)
			if !ok {
				return Result{}, ErrNoMore
			}
			if err := b.stillOpen(ctx, c, h.tool); err != nil {
				return Result{}, err
			}
			part, more := partOf(b.hidden(h.text), h.room, in.Part)
			if part == "" {
				return Result{}, fmt.Errorf("%w: the answer has fewer parts", ErrArgs)
			}
			return Result{Text: part + moreNote(h.id, in.Part, len(part), len(h.text), more)}, nil
		},
	}
}

// stillOpen refuses the rest of an answer the caller could not get now.
func (b *Box) stillOpen(ctx context.Context, c Caller, tool string) error {
	t, ok := b.Find(tool)
	if !ok {
		if t, ok = b.function(ctx, c, tool); !ok {
			return ErrNoMore
		}
	} else if t.Group != GroupExternal {
		if t, ok = c.offered(t); !ok || !t.on(ctx) {
			return ErrNoMore
		}
	}
	if !c.allowed(t) {
		return ErrDenied
	}
	if strings.HasPrefix(t.Scope, "devices.") && !b.deps.screenText(ctx) {
		return ErrScreenText
	}
	if b.rules != nil && c.Kind != "owner" {
		return b.rules.May(ctx, t.Scope)
	}
	return nil
}

func partOf(text string, room, n int) (part string, more bool) {
	for i := 1; ; i++ {
		part, text = cutPart(text, room)
		if i == n || text == "" {
			if i < n {
				return "", false
			}
			return part, text != ""
		}
	}
}

var frameLine = regexp.MustCompile(`^</?(` + strings.Join([]string{frameFile, frameTrace, frameRun, frameRequest, frameVisitors, frameAttachment, frameServerApp, frameAppNotes}, "|") + `)>$`)

// cutPart takes from text what fits room, at the end of a line where it can. A line of JSON is cut so that both sides are
// JSON, and a frame around the text of strangers is closed and opened again.
func cutPart(text string, room int) (part, rest string) {
	if len(text) <= room {
		return text, ""
	}
	room -= 2 * 50
	if whole := strings.TrimSpace(text); isJSON(whole) {
		if a, b, ok := cutJSON(whole, room); ok {
			return a, b
		}
	}
	size, frame := 0, ""
	for size < len(text) {
		line := text[size:]
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i+1]
		}
		if size+len(line) <= room {
			size += len(line)
			if m := frameLine.FindStringSubmatch(strings.TrimSuffix(line, "\n")); m != nil {
				switch {
				case frame == "" && line[1] != '/':
					frame = m[1]
				case line[1] == '/' && m[1] == frame:
					frame = ""
				}
			}
			continue
		}
		head, tail := text[:size], text[size:]
		if bare := strings.TrimSuffix(line, "\n"); size < room/2 || isJSON(bare) && len(line) > room {
			a, b, ok := "", "", false
			if isJSON(bare) {
				a, b, ok = cutJSON(bare, room-size)
			}
			if !ok && size < room/2 {
				a, b = cutLine(bare, room-size)
				ok = true
			}
			if ok {
				head, tail = head+a+"\n", b+line[len(bare):]+text[size+len(line):]
			}
		}
		if frame != "" {
			head, tail = strings.TrimSuffix(head, "\n")+"\n</"+frame+">", "<"+frame+">\n"+tail
		}
		return strings.TrimSuffix(head, "\n"), tail
	}
	return text, ""
}

func cutLine(s string, n int) (a, b string) {
	n = max(min(n, len(s)), 1)
	for n > 0 && n < len(s) && !utf8.RuneStart(s[n]) {
		n--
	}
	if i := strings.LastIndexByte(s[:n], ' '); i > n*3/4 {
		n = i + 1
	}
	if n == 0 {
		_, n = utf8.DecodeRuneInString(s)
	}
	return s[:n], s[n:]
}

func isJSON(s string) bool {
	return len(s) > 1 && (s[0] == '{' || s[0] == '[') && json.Valid([]byte(s))
}

// cutJSON makes two JSON values of one: a list goes on in the second, and so does a text or an object that was cut.
func cutJSON(s string, room int) (a, b string, ok bool) {
	return cutValue(json.RawMessage(s), room, 0)
}

type member struct {
	key string
	val json.RawMessage
}

func membersOf(v json.RawMessage) (out []member, object bool) {
	d := json.NewDecoder(bytes.NewReader(v))
	open, err := d.Token()
	if err != nil {
		return nil, false
	}
	object = open == json.Delim('{')
	for d.More() {
		var m member
		if object {
			k, err := d.Token()
			name, is := k.(string)
			if err != nil || !is {
				return nil, object
			}
			if m.key, err = plainJSON(name); err != nil {
				return nil, object
			}
			m.key += ":"
		}
		if d.Decode(&m.val) != nil {
			return nil, object
		}
		out = append(out, m)
	}
	return out, object
}

func joined(ms []member, object bool) string {
	var b strings.Builder
	ends := "[]"
	if object {
		ends = "{}"
	}
	b.WriteByte(ends[0])
	for i, m := range ms {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(m.key)
		b.Write(m.val)
	}
	b.WriteByte(ends[1])
	return b.String()
}

func cutValue(v json.RawMessage, room, depth int) (a, b string, ok bool) {
	v = bytes.TrimSpace(v)
	if len(v) == 0 || depth > maxJSONDepth || room < 16 {
		return "", "", false
	}
	switch v[0] {
	case '"':
		return cutString(v, room)
	case '{', '[':
	default:
		return "", "", false
	}
	ms, object := membersOf(v)
	size, n := 2, 0
	for n < len(ms) && size+len(ms[n].key)+len(ms[n].val)+1 <= room {
		size += len(ms[n].key) + len(ms[n].val) + 1
		n++
	}
	if n == len(ms) {
		return "", "", false
	}
	head, tail := ms[:n:n], ms[n:]
	if size < room/2 || n == 0 {
		x, y, cut := cutValue(ms[n].val, room-size-len(ms[n].key)-1, depth+1)
		if cut {
			head = append(head, member{ms[n].key, json.RawMessage(x)})
			tail = append([]member{{ms[n].key, json.RawMessage(y)}}, ms[n+1:]...)
		}
	}
	if len(head) == 0 {
		return "", "", false
	}
	return joined(head, object), joined(tail, object), true
}

func cutString(v json.RawMessage, room int) (a, b string, ok bool) {
	var s string
	if json.Unmarshal(v, &s) != nil || len(s) < 2 {
		return "", "", false
	}
	for n := min(room-2, len(s)-1); n > 0; n = n * 3 / 4 {
		x, y := cutLine(s, n)
		if y == "" {
			continue
		}
		ja, errA := plainJSON(x)
		jb, errB := plainJSON(y)
		if errA != nil || errB != nil {
			return "", "", false
		}
		if len(ja) <= room {
			return ja, jb, true
		}
	}
	return "", "", false
}

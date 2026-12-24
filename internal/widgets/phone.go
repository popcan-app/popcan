package widgets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/contracts/phone"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

const (
	// PhoneTTL is how many seconds a phone keeps a snapshot; PhoneTTLLive is for a widget drawn with the clock or the
	// weather. Fifteen minutes is the shortest period Android runs background work at.
	PhoneTTL     = 30 * 60
	PhoneTTLLive = 15 * 60
)

// PhoneFrame is the box of a size on a phone, the label kit's facePlatforms.
type PhoneFrame struct {
	W     int  `json:"w"`
	H     int  `json:"h"`
	Tap   int  `json:"tap" doc:"The smallest target a finger presses"`
	Pill  int  `json:"pill"`
	Paged bool `json:"paged"`
}

// PhoneLink is a press that opens a page: the phone opens the path under the server's own origin.
type PhoneLink struct {
	ActionID string `json:"actionId" doc:"The tap's action id, as in taps"`
	Kind     string `json:"kind" enum:"page,route"`
	Path     string `json:"path" doc:"The panel's path with the page's params, like /pages/docs/scan?mode=qr; never a web address"`
}

// PhoneSnapshot is a widget as a phone draws it on its home screen (contracts phone.Snapshot).
type PhoneSnapshot struct {
	V        int                        `json:"v" doc:"1"`
	ID       string                     `json:"id"`
	Rev      string                     `json:"rev" doc:"Changes whenever the tree does; compare it for equality only"`
	Version  int64                      `json:"version" doc:"The widget's updatedAt: a press sends it back as its version, with this size"`
	TTL      int                        `json:"ttl" doc:"Seconds the phone may keep the snapshot before it asks again"`
	Platform string                     `json:"platform" enum:"android,ios"`
	Size     string                     `json:"size" enum:"s,m,l" doc:"The size drawn: a widget a view draws in fixed sizes answers the nearest one it has"`
	Frame    PhoneFrame                 `json:"frame"`
	Tree     widgetdef.WidgetDefinition `json:"tree" doc:"The widget as the panel draws it, without secrets"`
	Taps     map[string]string          `json:"taps,omitempty" doc:"The action id of everything that can be pressed, by its place in the tree; widgets-tap takes it"`
	Links    []PhoneLink                `json:"links" doc:"The presses that open a page"`
}

// nearer lists the sizes to try for an asked one, nearest first.
var nearer = map[string][]string{"s": {"s", "m", "l"}, "m": {"m", "l", "s"}, "l": {"l", "m", "s"}}

// Render is a widget drawn for a phone's home screen in one size. Drawing never runs the skill: a widget a view draws
// answers what the view last stored. A widget the Overview leaves out is not drawn: a hidden one is not found, and one
// of a paused skill answers ErrPaused. A widget whose snapshot the contract refuses, as one with more than
// phone.MaxTaps presses, is invalid.
func (s *Service) Render(ctx context.Context, id, platform, size string) (PhoneSnapshot, error) {
	if _, ok := phone.FrameOf(platform, size); !ok {
		return PhoneSnapshot{}, invalid("size", "enum")
	}
	w, err := s.get(ctx, id)
	if err != nil {
		return PhoneSnapshot{}, err
	}
	if w.Hidden {
		return PhoneSnapshot{}, ErrNotFound
	}
	slug, bySkill := strings.CutPrefix(w.Owner, "skill:")
	if bySkill && s.paused != nil && s.paused(ctx, slug) {
		return PhoneSnapshot{}, ErrPaused
	}
	v, ttl, err := s.phoneSize(ctx, w, size)
	if err != nil {
		return PhoneSnapshot{}, err
	}
	v.Tone = w.Tone
	tree, _ := viewOf(v.withoutSecrets(), s.maker(ctx, w.Owner), s.look(ctx))
	if len(tree.Blocks) == 0 && tree.Face == nil {
		return PhoneSnapshot{}, ErrNotFound
	}
	tree.Size, tree.Tone = v.Size, v.Tone
	raw, err := json.Marshal(tree)
	if err != nil {
		return PhoneSnapshot{}, err
	}
	if len(raw) > phone.MaxTree {
		return PhoneSnapshot{}, invalid("tree", "maxLength")
	}
	f, _ := phone.FrameOf(platform, v.Size)
	out := PhoneSnapshot{
		V: phone.Version, ID: w.ID, Rev: revOf(raw), Version: w.UpdatedAt, TTL: ttl, Platform: platform, Size: v.Size,
		Frame: PhoneFrame(f), Tree: tree, Taps: widgetdef.TapIDs(tree), Links: s.phoneLinks(ctx, tree),
	}
	if len(out.Taps) > phone.MaxTaps {
		return PhoneSnapshot{}, invalid("taps", "maxItems")
	}
	if raw, err := json.Marshal(out); err != nil {
		return PhoneSnapshot{}, err
	} else if _, err := phone.Decode(raw); err != nil {
		return PhoneSnapshot{}, invalid("snapshot", "contract")
	}
	if bySkill && len(w.Sizes) > 0 && s.seen != nil {
		s.seen(slug, w.ID)
	}
	return out, nil
}

func revOf(tree []byte) string {
	sum := sha256.Sum256(tree)
	return hex.EncodeToString(sum[:8])
}

// seenBy is the snapshot for a caller some values are hidden from, and its tag. A hash of a hidden value would let the
// caller guess it, so rev and the tag are made of what is left, and the ids of presses are only numbered: nobody but
// the owner's session, which nothing is hidden from, can press them.
func (p PhoneSnapshot) seenBy(hide func([]byte) []byte) (PhoneSnapshot, string, error) {
	tree, err := json.Marshal(p.Tree)
	if err != nil {
		return PhoneSnapshot{}, "", err
	}
	if left := hide(tree); !bytes.Equal(left, tree) {
		p.Rev = revOf(left)
		ids := map[string]string{}
		id := func(old string) string {
			if ids[old] == "" {
				ids[old] = "hidden" + strconv.Itoa(len(ids)+1)
			}
			return ids[old]
		}
		taps := make(map[string]string, len(p.Taps))
		for _, at := range slices.Sorted(maps.Keys(p.Taps)) {
			taps[at] = id(p.Taps[at])
		}
		links := slices.Clone(p.Links)
		for i := range links {
			links[i].ActionID = id(links[i].ActionID)
		}
		p.Taps, p.Links = taps, links
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return PhoneSnapshot{}, "", err
	}
	sum := sha256.Sum256(hide(raw))
	return p, `"` + hex.EncodeToString(sum[:12]) + `"`, nil
}

// phoneSize is the widget in the size nearest the asked one, and how long a phone keeps it.
func (s *Service) phoneSize(ctx context.Context, w Widget, size string) (Widget, int, error) {
	if len(w.Sizes) == 0 {
		w.Size = size
		return w, PhoneTTL, nil
	}
	all, err := s.variants(ctx, w)
	if err != nil {
		return Widget{}, 0, err
	}
	rows, err := s.q.ItemViews(ctx, db.ItemViewsParams{Kind: "widget", Item: w.ID})
	if err != nil {
		return Widget{}, 0, err
	}
	ttl := PhoneTTL
	if slices.ContainsFunc(rows, func(r db.RenderedView) bool { return r.Signals != "" }) {
		ttl = PhoneTTLLive
	}
	for _, want := range nearer[size] {
		if i := slices.IndexFunc(all, func(v Widget) bool { return v.Size == want }); i >= 0 {
			return all[i], ttl, nil
		}
	}
	return Widget{}, 0, invalid("size", "enum")
}

// phoneLinks are the presses of a tree that open a page, each once. A link to a page its skill no longer declares is
// left out, as a tap on it would be refused.
func (s *Service) phoneLinks(ctx context.Context, tree widgetdef.WidgetDefinition) []PhoneLink {
	out := []PhoneLink{}
	for _, t := range widgetdef.Taps(tree) {
		if len(out) == phone.MaxLinks {
			break
		}
		if !widgetdef.IsOpen(t.Action) || slices.ContainsFunc(out, func(l PhoneLink) bool { return l.ActionID == t.ID }) {
			continue
		}
		l, err := widgetdef.ParseLink(t.Action)
		if err != nil || l.IsPage() && s.links != nil && s.links(ctx, l) != nil {
			continue
		}
		kind := phone.KindRoute
		if l.IsPage() {
			kind = phone.KindPage
		}
		out = append(out, PhoneLink{ActionID: t.ID, Kind: kind, Path: l.Path()})
	}
	return out
}

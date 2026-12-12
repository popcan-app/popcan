package widgetdef

import (
	"encoding/json"
	"slices"

	"github.com/popcan-app/popcan/internal/textcap"
)

type legacyItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Detail      string `json:"detail,omitempty"`
	Value       string `json:"value,omitempty"`
	Status      string `json:"status,omitempty"`
	StatusLabel string `json:"statusLabel,omitempty"`
}

type legacyShortcut struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Icon   string `json:"icon,omitempty"`
	Accent string `json:"accent,omitempty"`
	Run    string `json:"run"`
}

type legacyShot struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Failed bool   `json:"failed,omitempty"`
	Run    string `json:"run,omitempty"`
}

type legacyBlock struct {
	Kind      string           `json:"kind"`
	Value     string           `json:"value,omitempty"`
	Unit      string           `json:"unit,omitempty"`
	Delta     string           `json:"delta,omitempty"`
	Caption   string           `json:"caption,omitempty"`
	Chart     string           `json:"chart,omitempty"`
	Values    []float64        `json:"values,omitempty"`
	Labels    []string         `json:"labels,omitempty"`
	Items     []legacyItem     `json:"items,omitempty"`
	Text      string           `json:"text,omitempty"`
	Current   float64          `json:"current,omitempty"`
	Max       float64          `json:"max,omitempty"`
	Label     string           `json:"label,omitempty"`
	Shortcuts []legacyShortcut `json:"shortcuts,omitempty"`
	Shots     []legacyShot     `json:"shots,omitempty"`
	Action    string           `json:"action,omitempty"`
	Run       string           `json:"run,omitempty"`
}

var legacyIcons = map[string]string{"cart": "shopping-cart", "mail": "message"}

// LegacyIcon maps an icon of the flat widget format to the kit's list.
func LegacyIcon(icon, fallback string) string {
	if v, ok := legacyIcons[icon]; ok {
		return v
	}
	if slices.Contains(Icons, icon) {
		return icon
	}
	return fallback
}

func cut(s string, n int) string { return textcap.Line(s, n) }

func decodeLegacy(raw json.RawMessage, path string) ([]Block, error) {
	var b legacyBlock
	if err := strict(raw, &b); err != nil {
		return nil, &Error{Path: path, Code: "type", Hint: jsonHint(err)}
	}
	switch b.Kind {
	case "stat":
		out := []Block{&Stat{Value: orDash(b.Value), Unit: b.Unit, Delta: b.Delta, Caption: b.Caption}}
		if len(b.Values) > 1 {
			out = append(out, &Chart{Kind: "spark", Values: tail(b.Values, MaxChartPoints)})
		}
		return out, nil
	case "chart":
		var out []Block
		if b.Value != "" {
			out = append(out, &Stat{Value: b.Value, Unit: b.Unit, Caption: b.Caption})
		}
		kind := b.Chart
		if !slices.Contains(ValueChartKinds, kind) {
			kind = "line"
		}
		labels := make([]string, 0, min(len(b.Labels), MaxChartLabels))
		for _, l := range b.Labels[:min(len(b.Labels), MaxChartLabels)] {
			labels = append(labels, cut(l, MaxChartLabelLen))
		}
		if len(labels) == 0 {
			labels = nil
		}
		return append(out, &Chart{Kind: kind, Values: tail(b.Values, MaxChartPoints), Labels: labels, Label: b.Label}), nil
	case "list":
		l := &List{Items: []ListItem{}}
		for _, it := range b.Items[:min(len(b.Items), MaxListItems)] {
			status := it.Status
			if status == "danger" {
				status = "error"
			}
			l.Items = append(l.Items, ListItem{ID: it.ID, Title: cut(it.Title, MaxLabelLength), Detail: cut(it.Detail, MaxLabelLength), Value: it.Value, Status: status, StatusLabel: it.StatusLabel})
		}
		return []Block{l}, nil
	case "text":
		var out []Block
		if b.Text != "" {
			out = append(out, &Text{Text: b.Text})
		}
		if b.Caption != "" {
			out = append(out, &Caption{Title: b.Caption})
		}
		return out, nil
	case "progress":
		label := b.Label
		if label == "" {
			label = b.Caption
		}
		p := &Progress{Value: b.Current, Label: label}
		if b.Caption != label {
			p.Caption = b.Caption
		}
		if b.Max > 0 {
			p.Max = new(b.Max)
		}
		return []Block{p}, nil
	case "shortcuts":
		s := &Shortcuts{Items: []Shortcut{}}
		for _, sc := range b.Shortcuts[:min(len(b.Shortcuts), MaxShortcuts)] {
			s.Items = append(s.Items, Shortcut{ID: sc.ID, Label: sc.Label, Icon: LegacyIcon(sc.Icon, "zap"), Accent: sc.Accent, Action: sc.Run})
		}
		return []Block{s}, nil
	case "gallery":
		g := &Gallery{Items: []Shot{}}
		for _, sh := range b.Shots[:min(len(b.Shots), MaxGalleryItems)] {
			g.Items = append(g.Items, Shot{ID: sh.ID, Label: cut(sh.Label, MaxLabelLength), Failed: sh.Failed, Action: sh.Run})
		}
		return []Block{g}, nil
	case "cta":
		return []Block{&CTA{Icon: "zap", Text: b.Text, Label: b.Action, Action: b.Run}}, nil
	}
	return nil, &Error{Path: path + ".kind", Code: "unknown_type"}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func tail(v []float64, n int) []float64 {
	if v == nil {
		return []float64{}
	}
	if len(v) > n {
		return v[len(v)-n:]
	}
	return v
}

// Titled gives charts, progress bars and calls to action without a label or text the widget's title, as the flat format did.
func Titled(bs Blocks, title string) {
	walk(bs, func(b Block) {
		switch v := b.(type) {
		case *Chart:
			if v.Label == "" {
				v.Label = title
			}
		case *Progress:
			if v.Label == "" {
				v.Label = title
			}
		case *CTA:
			if v.Text == "" {
				v.Text = title
			}
		}
	})
}

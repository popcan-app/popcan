package compose

import (
	"strings"

	"github.com/popcan-app/popcan/internal/textcap"
)

// MaxTips is the longest text Tips answers, in characters.
const MaxTips = 2000

// Tips is what a catalogue file says to whoever installs it (x-casaos.tips.before_install): a stranger's plain text without
// hidden characters. It is in no plan.
func Tips(file []byte) string {
	r := &reader{}
	n := r.parse(File, Visible(file)).get("x-casaos").get("tips").get("before_install")
	for _, said := range []*node{n, n.get("custom"), n.get("en_US"), n.get("en_us"), n.get("en_GB"), n.get("en")} {
		if t := tip(said); t != "" {
			return t
		}
	}
	if n != nil {
		for _, f := range n.keys {
			if t := tip(f.node); t != "" {
				return t
			}
		}
	}
	return ""
}

func tip(n *node) string {
	if n == nil || n.kind != scalar {
		return ""
	}
	seen, _ := sift(strings.ToValidUTF8(n.raw, "\ufffd"), func(int) bool { return true })
	return textcap.Clean(seen, MaxTips)
}

package door

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	tagStart = "pa-"
	tagBytes = 12
	// An app may teach the door so many names of hidden cookies, each so long.
	maxHidden     = 64
	maxHiddenName = 128
)

// tags stand in front of the names of the cookies of a page at a port, since a browser gives the cookies of one host to every
// port of it. Nobody can make them without the key of the server. A script of a neighbour can read seen, never hidden.
type tags struct{ hidden, seen string }

func (d *Door) tagKey(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.key == "" {
		key, err := d.o.Q.DoorKey(ctx, rand.Text())
		if err != nil {
			return "", err
		}
		d.key = key
	}
	return d.key, nil
}

func (d *Door) tagsOf(ctx context.Context, page, who string) (tags, error) {
	key, err := d.tagKey(ctx)
	if err != nil {
		return tags{}, err
	}
	tag := func(kind string) string {
		m := hmac.New(sha256.New, []byte(key))
		_, _ = m.Write([]byte(kind + "\n" + page + "\n" + who))
		return tagStart + base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:tagBytes]) + "."
	}
	return tags{hidden: tag("hidden"), seen: tag("seen")}, nil
}

// whose tells the people of one browser apart, also on a path that asks nobody to sign in.
func (d *Door) whose(r *http.Request, g gate) string {
	v := g.visitor
	if g.anyone {
		var err error
		if v, err = d.visitor(r, g); err != nil {
			return "nobody"
		}
	}
	return whoIs(v)
}

func whoIs(v Visitor) string {
	if v.Person == "" {
		return "owner"
	}
	return "member " + v.Person
}

// tagged is ofApp at a port. A browser would drop what it takes over https alone.
func tagged(line string) (name, value, attributes string, hidden, ok bool) {
	name, value, line, ok = ofApp(line, false)
	if !ok {
		return "", "", "", false, false
	}
	var out strings.Builder
	for _, p := range strings.Split(line, ";")[1:] {
		p = strings.TrimSpace(p)
		key, what, _ := strings.Cut(p, "=")
		switch key, what = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(what); {
		case key == "secure", key == "partitioned", key == "samesite" && strings.EqualFold(what, "none"):
			continue
		case key == "httponly":
			hidden = true
		}
		out.WriteString("; " + p)
	}
	return name, value, out.String(), hidden, true
}

// setTagged gives the cookies of an answer their tags. A name the app once hid from scripts stays hidden, so that taking
// such a cookie back finds it.
func (d *Door) setTagged(ctx context.Context, g gate, h http.Header, lines []string) {
	if len(lines) == 0 {
		return
	}
	known, err := d.o.Q.DoorCookies(ctx, g.page.App)
	if err != nil {
		d.o.Log.Warn("the cookies of an app are not known", "app", g.page.App, "error", err)
	}
	for _, line := range lines {
		name, value, attributes, hidden, ok := tagged(line)
		if !ok {
			continue
		}
		had := slices.ContainsFunc(known, func(k string) bool { return sameName(k, name) })
		if hidden && !had && len(name) <= maxHiddenName {
			if _, err := d.o.Q.DoorCookieAdd(ctx, db.DoorCookieAddParams{App: g.page.App, Name: name, Most: maxHidden}); err != nil {
				d.o.Log.Warn("a cookie of an app was not noted", "app", g.page.App, "error", err)
			}
			known = append(known, name)
		}
		tag := g.tags.hidden
		if !hidden && !had {
			tag = g.tags.seen
			d.own.note(browserOf(g), name, value)
		}
		h.Add("Set-Cookie", tag+name+"="+value+attributes)
	}
}

// passTagged takes the cookies of this app out of those of the whole host. What it hides counts only with the tag that no
// script has seen, so one that a neighbour made up is dropped also when it comes alone.
func (d *Door) passTagged(ctx context.Context, g gate, lines []string) string {
	var hidden, seen []string
	for p := range strings.SplitSeq(strings.Join(lines, ";"), ";") {
		p = strings.TrimSpace(p)
		if own, ok := strings.CutPrefix(p, g.tags.hidden); ok {
			hidden = append(hidden, own)
		} else if own, ok := strings.CutPrefix(p, g.tags.seen); ok {
			seen = append(seen, own)
		}
	}
	if len(seen) > 0 {
		known, err := d.o.Q.DoorCookies(ctx, g.page.App)
		if err != nil {
			d.o.Log.Warn("the cookies of an app are not known", "app", g.page.App, "error", err)
			seen = nil
		}
		seen = slices.DeleteFunc(seen, func(p string) bool {
			name, _, _ := strings.Cut(p, "=")
			return slices.ContainsFunc(known, func(k string) bool { return sameName(k, strings.TrimSpace(name)) })
		})
	}
	if own := d.own.pass(browserOf(g), seen); own != "" {
		hidden = append(hidden, own)
	}
	return strings.Join(hidden, "; ")
}

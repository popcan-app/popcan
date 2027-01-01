package push

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	product  = "Popcan"
	maxTitle = 120
	maxText  = 400
)

// payload is what the service worker of the panel shows.
type payload struct {
	Tag   string `json:"tag"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// Path is the page of the panel a press opens.
	Path string `json:"path"`
	// Icon is a picture of this server, in place of that of Popcan.
	Icon string `json:"icon,omitempty"`
	// Quiet takes the place of a notice that is settled, without a sound.
	Quiet bool `json:"quiet,omitempty"`
}

func (p payload) bytes() []byte {
	p.Title, p.Text = textcap.Line(p.Title, maxTitle), textcap.Clean(p.Text, maxText)
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(p)
	return bytes.TrimSpace(b.Bytes())
}

// brief says that something came and not what. Only the names of apps and words of Popcan's own are in it.
func brief(it inbox.InboxItem) (title, text string) {
	switch it.Push() {
	case inbox.PushApproval:
		return product, "Something needs your approval."
	case inbox.PushQuestion:
		return product, "A question waits for your answer."
	case inbox.PushSignIn:
		return product, "A sign-in waits for you."
	case inbox.PushFailure:
		return product, "Something went wrong. Open Popcan to see what."
	case inbox.PushServers:
		return product, "There is news about your servers."
	case inbox.PushCall, inbox.PushSupport:
		return product, it.Title + "."
	case inbox.PushAppCall:
		return it.Sender, "Incoming call"
	case inbox.PushApp:
		return it.Sender, "New notification"
	case inbox.PushServerApp:
		if n := several(it); n > 1 {
			return it.Sender, strconv.FormatInt(n, 10) + " new messages"
		}
		return it.Sender, "New message"
	}
	return product, "You have a new message."
}

// several is how many messages of an app on the server one notice stands for.
func several(it inbox.InboxItem) int64 {
	if it.Posts == nil || it.Posts.Post != "" {
		return 1
	}
	return it.Posts.New
}

func words(it inbox.InboxItem, whole bool) (title, text string) {
	if !whole || it.Push() == inbox.PushServerApp && several(it) > 1 {
		return brief(it)
	}
	if it.Push() == inbox.PushServerApp && it.Posts != nil {
		switch it.Posts.Has {
		case inbox.HasCode:
			return it.Sender, "A mail with a code came. Open Popcan to see it."
		case inbox.HasLink:
			return it.Sender, "A mail with a link came. Open Popcan to see it."
		}
	}
	title, text = it.Title, it.Body
	if app := it.Push() == inbox.PushApp || it.Push() == inbox.PushAppCall || it.Push() == inbox.PushServerApp; app && it.Sender != "" && it.Sender != title {
		title = it.Sender + ": " + title
	}
	if it.Effect != "" {
		text = strings.TrimSpace(it.Effect + "\n" + text)
	}
	return title, text
}

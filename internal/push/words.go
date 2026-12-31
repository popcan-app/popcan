package push

import (
	"bytes"
	"encoding/json"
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
	}
	return product, "You have a new message."
}

func words(it inbox.InboxItem, whole bool) (title, text string) {
	if !whole {
		return brief(it)
	}
	title, text = it.Title, it.Body
	if app := it.Push() == inbox.PushApp || it.Push() == inbox.PushAppCall; app && it.Sender != "" && it.Sender != title {
		title = it.Sender + ": " + title
	}
	if it.Effect != "" {
		text = strings.TrimSpace(it.Effect + "\n" + text)
	}
	return title, text
}

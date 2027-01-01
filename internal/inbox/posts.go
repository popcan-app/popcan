package inbox

import "encoding/json"

// PostsKey begins the sender key of an app on the server.
const PostsKey = "server:"

// InboxPosts are the messages and mails of one app on the server that a row stands for: those of a day, or one alone that
// is important or has a code or a link.
type InboxPosts struct {
	App       string      `json:"app" doc:"The app, for server-apps-messages"`
	IconPath  string      `json:"iconPath,omitempty"`
	Day       string      `json:"day" doc:"In the owner's time zone; app-posts-list takes it"`
	Post      string      `json:"post,omitempty" doc:"The only one of this row, for app-posts-get; absent when it gathers a day"`
	Important bool        `json:"important"`
	Has       string      `json:"has,omitempty" enum:"code,link" doc:"A mail with a code, or with a link to sign in, confirm or reset. Neither stands in the row"`
	Count     int64       `json:"count" doc:"How often the app wrote"`
	LeftOut   int64       `json:"leftOut" doc:"How many of them were only counted"`
	Last      []InboxPost `json:"last" doc:"The last three, the newest first"`
}

type InboxPost struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
	At    int64  `json:"at"`
}

func postsOf(kept string) *InboxPosts {
	p := &InboxPosts{}
	if kept == "" || json.Unmarshal([]byte(kept), p) != nil {
		return nil
	}
	if p.Last == nil {
		p.Last = []InboxPost{}
	}
	return p
}

func (p *InboxPosts) texts() []string {
	out := []string{}
	if p != nil {
		for _, l := range p.Last {
			out = append(out, l.Title, l.Text)
		}
	}
	return out
}

// withheld keeps how many there are and nothing they say.
func (p *InboxPosts) withheld() *InboxPosts {
	if p == nil {
		return nil
	}
	out := *p
	out.Has, out.Last = "", []InboxPost{}
	return &out
}

func (p *InboxPosts) secret() bool { return p != nil && p.Has != "" }

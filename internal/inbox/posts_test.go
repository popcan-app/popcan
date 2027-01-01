package inbox

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestPostsOfAnAppAreWithheldFromAgents(t *testing.T) {
	t.Parallel()
	row := db.InboxItem{
		Kind: string(KindMessage), Source: "app", Sender: "Shelf", SenderKey: PostsKey + "shelf", Title: "2 messages",
		Posts: `{"app":"shelf","day":"2027-01-01","count":2,"last":[{"id":"a","title":"Sign-in","text":"Your code is 482913","at":5},{"id":"b","title":"Harbour","text":"","at":4}]}`,
	}
	it := toItem(row)
	if it.Posts == nil || len(it.Posts.Last) != 2 || it.Posts.Count != 2 || it.App() != "" {
		t.Fatalf("%+v %q", it.Posts, it.App())
	}
	plain, mail := it, it
	plain.Posts = &InboxPosts{App: "shelf", Count: 1, Last: []InboxPost{{Title: "Harbour"}}}
	mail.Posts = &InboxPosts{App: "shelf", Count: 1, Has: "link", Last: []InboxPost{{Title: "Harbour"}}}
	for name, c := range map[string]struct {
		it     InboxItem
		read   string
		listed bool
		words  bool
	}{
		"nothing":                        {it, agentpolicy.ReadNothing, false, false},
		"a code in a line":               {it, agentpolicy.ReadCodes, true, false},
		"a mail that says it has a link": {mail, agentpolicy.ReadCodes, true, false},
		"no code":                        {plain, agentpolicy.ReadCodes, false, false},
		"everything":                     {it, agentpolicy.ReadAll, true, true},
	} {
		got, listed := c.it.ForAgents(agentpolicy.Policy{Working: true, Read: c.read})
		if listed != c.listed {
			t.Errorf("%s: listed %v", name, listed)
		}
		b, err := json.Marshal(got)
		if words := strings.Contains(string(b), "Harbour"); err != nil || listed && words != c.words {
			t.Errorf("%s: %s %v", name, b, err)
		}
		if listed && got.Posts.Count != c.it.Posts.Count {
			t.Errorf("%s: %+v", name, got.Posts)
		}
	}
	if len(it.Posts.Last) != 2 {
		t.Error("the owner's item changed")
	}
}

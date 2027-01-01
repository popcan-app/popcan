package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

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

type keeper struct {
	seen []InboxPosts
	mute []string
}

func (k *keeper) SeenPosts(_ context.Context, p InboxPosts) error {
	k.seen = append(k.seen, p)
	return nil
}

func (k *keeper) MutePosts(_ context.Context, app string) error {
	k.mute = append(k.mute, app)
	return nil
}

func put(t *testing.T, s *Service, c *clock, id, title, to string) {
	t.Helper()
	line := InboxPost{ID: id, Title: title, To: to, At: c.now().Unix()}
	if err := s.PutPosts(t.Context(), s.q, PostsRow{App: "shelf", Sender: "Shelf", Day: "2027-01-01", Line: line}); err != nil {
		t.Fatal(err)
	}
}

func theRow(t *testing.T, s *Service) InboxItem {
	t.Helper()
	all, _, err := s.List(t.Context(), FilterAll, "", 10)
	if err != nil || len(all) != 1 || all[0].Posts == nil {
		t.Fatalf("%+v %v", all, err)
	}
	return all[0]
}

func TestAgentsDoNotHearOfMailToStrangers(t *testing.T) {
	t.Parallel()
	s, c := newSvc(t)
	everything := agentpolicy.Policy{Working: true, Read: agentpolicy.ReadAll}
	put(t, s, c, "a", "Mail to martin@example.com", "martin@example.com")
	if got, listed := theRow(t, s).ForAgents(everything); listed {
		t.Errorf("%+v", got)
	}
	put(t, s, c, "b", "Harbour", "")
	got, listed := theRow(t, s).ForAgents(everything)
	b, err := json.Marshal(got)
	if err != nil || !listed || strings.Contains(string(b), "martin") || got.Title != "Harbour" || got.Posts.Count != 1 {
		t.Errorf("%v %s", listed, b)
	}
}

func TestStrangersGoBeforeTheRest(t *testing.T) {
	t.Parallel()
	s, c := newSvc(t)
	put(t, s, c, "a", "Mail to martin@example.com", "martin@example.com")
	put(t, s, c, "b", "Mail to mia@example.com", "mia@example.com")
	c.add(time.Hour)
	put(t, s, c, "c", "Harbour", "")
	if err := s.PostsOld(t.Context(), s.q, time.Time{}, c.now()); err != nil {
		t.Fatal(err)
	}
	if it := theRow(t, s); it.Posts.Count != 1 || len(it.Posts.Last) != 1 || it.Title != "Harbour" || it.Body != "" {
		t.Errorf("%+v %+v", it, it.Posts)
	}
}

func TestTheKeeperHearsWhatTheOwnerDoesWithARow(t *testing.T) {
	t.Parallel()
	s, c := newSvc(t)
	k := &keeper{}
	s.SetPostsKeeper(k)
	put(t, s, c, "a", "Harbour", "")
	id := theRow(t, s).ID
	if err := errors.Join(s.MarkRead(t.Context(), id), s.Mute(t.Context(), id)); err != nil {
		t.Fatal(err)
	}
	if mutes, err := s.Mutes(t.Context()); err != nil || len(mutes) != 0 || !slices.Equal(k.mute, []string{"shelf"}) || len(k.seen) == 0 || k.seen[0].Day != "2027-01-01" {
		t.Errorf("%+v %+v %v", k, mutes, err)
	}
}

func TestOnlyAppsOnTheServerWriteUnderTheirName(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	for _, key := range []string{"server:shelf", "SERVER:shelf", " server:shelf", "ser\u200bver:shelf"} {
		if _, err := s.Post(t.Context(), Message{Kind: KindMessage, Sender: "Shelf", SenderKey: key, Title: "Hello"}); err == nil {
			t.Errorf("%q was taken", key)
		}
	}
}

package inbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// PostsKey begins the sender key of an app on the server.
const PostsKey = "server:"

const (
	HasCode = "code"
	HasLink = "link"

	maxLines = 3
	maxLine  = 1000
)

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
	New       int64       `json:"new,omitempty" doc:"How many came since the row was read"`
	Last      []InboxPost `json:"last" doc:"The last three, the newest first"`
}

type InboxPost struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
	At    int64  `json:"at"`
	To    string `json:"to,omitempty" doc:"Of a mail to somebody who is not in Popcan: the address. It was not sent on, and the row has none of its words"`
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
	out.Has, out.Post, out.Last = "", "", []InboxPost{}
	return &out
}

func (p *InboxPosts) secret() bool { return p != nil && p.Has != "" }

// lines are the title and the text of a row, for whoever shows only these.
func (p *InboxPosts) lines() (title, body string) {
	if p.Count > 1 && p.Post == "" {
		out := []string{}
		for _, l := range p.Last {
			out = append(out, l.line())
		}
		return strconv.FormatInt(p.Count, 10) + " messages", strings.Join(out, "\n")
	}
	if len(p.Last) == 0 {
		return "1 message", ""
	}
	if l := p.Last[0]; l.Title != "" {
		return l.Title, l.Text
	}
	return p.Last[0].line(), ""
}

func (l InboxPost) line() string {
	if l.Title != "" {
		return l.Title
	}
	if s := textcap.Line(l.Text, maxTitle); s != "" {
		return s
	}
	return "Without a subject"
}

func (p *InboxPosts) drop(gone func(InboxPost) bool) bool {
	had := len(p.Last)
	p.Last = slices.DeleteFunc(slices.Clone(p.Last), gone)
	return len(p.Last) < had
}

// withoutStrangers leaves out mail to strangers, which no agent hears of, and says whether anything is left.
func (it InboxItem) withoutStrangers() (InboxItem, bool) {
	if it.Posts == nil {
		return it, true
	}
	p := *it.Posts
	had := int64(len(p.Last))
	if !p.drop(func(l InboxPost) bool { return l.To != "" }) {
		return it, true
	}
	p.Count -= had - int64(len(p.Last))
	it.Posts = &p
	it.Title, it.Body = p.lines()
	return it, len(p.Last) > 0
}

// PostsRow is one message or mail for the Inbox. With Post it gets a row of its own, else it joins the others of its day.
type PostsRow struct {
	App, Sender, IconPath, Day, Post string

	Important bool
	Has       string
	Line      InboxPost
	// Again says that the same came a moment ago. It opens no row.
	Again bool
	Push  bool
}

func (r PostsRow) ref() string {
	if r.Post != "" {
		return r.Post
	}
	return r.Day
}

// PutPosts writes in the transaction that keeps the post. Call PostsChanged after it.
func (s *Service) PutPosts(ctx context.Context, q *db.Queries, r PostsRow) error {
	key := PostsKey + r.App
	r.Line.Title, r.Line.Text = textcap.Line(r.Line.Title, maxTitle), textcap.Clean(r.Line.Text, maxLine)
	old, err := q.InboxPostsOpen(ctx, db.InboxPostsOpenParams{SenderKey: key, Ref: r.ref()})
	fresh := errors.Is(err, sql.ErrNoRows)
	if err != nil && !fresh || fresh && r.Again {
		return errOr(err, fresh)
	}
	p := &InboxPosts{Last: []InboxPost{}}
	if was := postsOf(old.Posts); was != nil {
		p = was
	}
	if old.ReadAt != 0 {
		p.New = 0
	}
	p.App, p.IconPath, p.Day, p.Post, p.Important, p.Has = r.App, r.IconPath, r.Day, r.Post, r.Important, r.Has
	p.Count, p.New = p.Count+1, p.New+1
	p.drop(func(l InboxPost) bool { return l.ID == r.Line.ID })
	p.Last = append([]InboxPost{r.Line}, p.Last...)
	p.Last = p.Last[:min(len(p.Last), maxLines)]
	title, body := p.lines()
	push := ""
	if r.Push {
		push = s.pushed(ctx, PushServerApp)
	}
	if !fresh {
		return q.InboxPostsPut(ctx, db.InboxPostsPutParams{Title: title, Body: body, Posts: jsonOf(p), CreatedAt: r.Line.At, Push: push, ID: old.ID})
	}
	id := ids.New("inb_")
	if err := q.InboxInsert(ctx, db.InboxInsertParams{
		ID: id, Kind: string(KindMessage), Source: "app", Sender: textcap.Line(r.Sender, maxTitle), SenderKey: key, Ref: r.ref(), Title: title, Body: body,
		Options: "[]", Actions: "[]", Thread: "[]", Status: StatusOpen, CreatedAt: r.Line.At, Push: push,
	}); err != nil {
		return err
	}
	return q.InboxPostsNote(ctx, db.InboxPostsNoteParams{Title: title, Body: body, Posts: jsonOf(p), ID: id})
}

func errOr(err error, fine bool) error {
	if fine {
		return nil
	}
	return err
}

// PostLeftOut counts one that was not kept in the open row of the day, which stays read.
func (s *Service) PostLeftOut(ctx context.Context, q *db.Queries, app, day string) error {
	r, err := q.InboxPostsOpen(ctx, db.InboxPostsOpenParams{SenderKey: PostsKey + app, Ref: day})
	p := postsOf(r.Posts)
	if err != nil || p == nil {
		return errOr(err, errors.Is(err, sql.ErrNoRows))
	}
	p.Count, p.LeftOut = p.Count+1, p.LeftOut+1
	return notePosts(ctx, q, r.ID, p)
}

func notePosts(ctx context.Context, q *db.Queries, id string, p *InboxPosts) error {
	title, body := p.lines()
	return q.InboxPostsNote(ctx, db.InboxPostsNoteParams{Title: title, Body: body, Posts: jsonOf(p), ID: id})
}

// PostGone takes a post out of every row, those that are done too. A row without any goes.
func (s *Service) PostGone(ctx context.Context, q *db.Queries, app, post string) error {
	rows, err := q.InboxPostsWith(ctx, db.InboxPostsWithParams{SenderKey: PostsKey + app, Post: post})
	if err != nil {
		return err
	}
	return dropLines(ctx, q, rows, func(l InboxPost) bool { return l.ID == post })
}

func dropLines(ctx context.Context, q *db.Queries, rows []db.InboxItem, gone func(InboxPost) bool) error {
	for _, r := range rows {
		p := postsOf(r.Posts)
		if p == nil {
			continue
		}
		had := len(p.Last)
		if !p.drop(gone) {
			continue
		}
		p.Count = max(p.Count-int64(had-len(p.Last)), 1)
		err := notePosts(ctx, q, r.ID, p)
		if len(p.Last) == 0 {
			err = q.InboxPostsDelete(ctx, r.ID)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// PostsRead marks the row with this day or post as read, after that happened elsewhere.
func (s *Service) PostsRead(ctx context.Context, q *db.Queries, app, ref string) error {
	return q.InboxPostsReadRef(ctx, db.InboxPostsReadRefParams{Now: s.now().Unix(), SenderKey: PostsKey + app, Ref: ref})
}

// PostsOld deletes the rows from before all, and what is from before strangers of mail to them.
func (s *Service) PostsOld(ctx context.Context, q *db.Queries, all, strangers time.Time) error {
	if err := q.InboxPostsOld(ctx, all.Unix()); err != nil {
		return err
	}
	rows, err := q.InboxPostsStrangers(ctx)
	if err != nil {
		return err
	}
	return dropLines(ctx, q, rows, func(l InboxPost) bool { return l.To != "" && l.At < strangers.Unix() })
}

// PostsChanged tells whoever listens, after the transaction is done.
func (s *Service) PostsChanged(ctx context.Context) {
	if n, err := s.q.InboxCount(ctx); err == nil && n > maxItems {
		_ = s.q.InboxPrune(ctx, n-maxItems)
	}
	s.changed(ctx)
}

// PostsKeeper keeps what apps on the server wrote. It hears when the owner read a row, and when they mute an app.
type PostsKeeper interface {
	SeenPosts(ctx context.Context, p InboxPosts) error
	MutePosts(ctx context.Context, app string) error
}

func (s *Service) SetPostsKeeper(k PostsKeeper) {
	s.mu.Lock()
	s.keeper = k
	s.mu.Unlock()
}

func (s *Service) postsKeeper() PostsKeeper {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.keeper
}

func (s *Service) seenPosts(ctx context.Context, p *InboxPosts) error {
	if k := s.postsKeeper(); k != nil && p != nil {
		return k.SeenPosts(ctx, *p)
	}
	return nil
}

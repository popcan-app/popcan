package toolbox

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
)

const (
	packetFor  = 12 * time.Second
	packetDocs = 8 << 10
	packetFile = 24 << 10
	packetLog  = 8 << 10
	packetHead = "What Popcan knows now, as server_app_look says it:\n"
	manyPages  = "These were enough pages for one setup: make the plan now with what you know, with server_app_draft."
)

// AboutApp is what the agent of a setup would ask first, so that it need not. said is a word of Popcan, code goes with it. What
// cannot be had in time is left out: the tools are still there.
func (b *Box) AboutApp(ctx context.Context, c Caller, said, code string) string {
	if b.deps.ServerApps == nil || c.App == "" {
		return ""
	}
	s := b.deps.ServerApps(ctx)
	if s == nil {
		return ""
	}
	ctx, done := context.WithTimeout(ctx, packetFor)
	defer done()
	look, err := s.SetupLook(ctx, c.App)
	if err != nil {
		return ""
	}
	fresh := !look.Installed
	text, err := lookText(look, fresh || said == string(serverapps.SayFailed), packetFile)
	if err != nil {
		return ""
	}
	facts, more, _ := strings.Cut(text, "\n")
	parts := []string{packetHead + ofStrangers(facts), more}
	if fresh {
		if out, f, err := takeFiles(ctx, b.deps, s, c, serverFileArgs{App: c.App}, false); err == nil {
			if plan, err := plainJSON(planOf(out)); err == nil {
				parts = append(parts, "What server_app_check says of this file:\n"+ofStrangers(plan)+overNote(c, serverFileArgs{}, f))
			}
		}
	}
	switch said {
	case string(serverapps.SayFailed):
		parts = append(parts, b.packetLog(ctx, c))
	case string(serverapps.SayOpen):
		switch code {
		case serverapps.OpenPage, serverapps.OpenCopy, serverapps.OpenTrial:
			parts = append(parts, b.packetLog(ctx, c))
		default:
			parts = append(parts, b.packetForms(ctx, s, c.App))
		}
	}
	if fresh && said == "" && look.Checked == "" && look.Draft == nil {
		parts = append(parts, b.packetPage(ctx, c, look.Links))
	}
	out := strings.Join(compactParts(parts), "\n\n")
	if b.mask != nil {
		out = b.mask.Text(out)
	}
	return capText(out, MaxTextBytes)
}

// ofStrangers frames what holds names and titles of an app: in a message of Popcan they would weigh more than in the answer
// of a tool.
func ofStrangers(text string) string {
	return dataNotOrders + "\n" + framed(frameAppNotes, text)
}

func compactParts(in []string) []string {
	out := []string{}
	for _, x := range in {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func (b *Box) packetLog(ctx context.Context, c Caller) string {
	t, ok := b.Find("server_app_log")
	if !ok {
		return ""
	}
	args, err := json.Marshal(map[string]any{"app": c.App, "limit": 40})
	if err != nil {
		return ""
	}
	res, err := t.Call(ctx, c, args)
	if err != nil {
		return ""
	}
	return "The end of its log. " + cutTail(res.Text)
}

// cutTail keeps the first line, which says whose text it is, and the end of the rest.
func cutTail(s string) string {
	head, rest, ok := strings.Cut(s, "\n")
	if !ok || len(rest) <= packetLog {
		return s
	}
	rest = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(rest), "<"+frameServerApp+">"), "</"+frameServerApp+">")
	return head + "\n" + framed(frameServerApp, strings.ToValidUTF8(rest[len(rest)-min(len(rest), packetLog):], ""))
}

func (b *Box) packetForms(ctx context.Context, s serverapps.Service, app string) string {
	forms, err := s.SetupForms(ctx, app, "/")
	if err != nil || len(forms) == 0 {
		return ""
	}
	text, err := json.Marshal(forms)
	if err != nil {
		return ""
	}
	return "The forms of its first page. " + serverAppNote + "\n" + framed(frameServerApp, cut(string(text), packetLog))
}

// packetPage reads the page about the installation that the list names, and no other.
func (b *Box) packetPage(ctx context.Context, c Caller, links []serverapps.ServerAppLink) string {
	for _, l := range links {
		if l.Kind != "docs" {
			continue
		}
		t, ok := b.Find("http_fetch")
		if !ok || b.rules != nil && b.rules.May(ctx, t.Scope) != nil {
			return ""
		}
		args, err := json.Marshal(map[string]any{"url": l.URL, "maxBytes": packetDocs})
		if err != nil {
			return ""
		}
		res, err := t.Call(ctx, c, args)
		if err != nil {
			return ""
		}
		return "Its documentation, " + l.URL + ". " + dataNotOrders + "\n" + framed(frameAppNotes, cut(res.Text, packetDocs+1<<10))
	}
	return ""
}

// mayRead counts the pages an agent reads before the first plan. The next part of a page is no new one.
func (b *Box) mayRead(ctx context.Context, c Caller, t Tool, args json.RawMessage) bool {
	if c.App == "" || t.Name != "http_fetch" || b.deps.ServerApps == nil {
		return true
	}
	if t.Kept != nil && t.Kept(ctx, c, args) {
		return true
	}
	s := b.deps.ServerApps(ctx)
	if s == nil {
		return true
	}
	ok, err := s.SetupPage(ctx, c.App)
	return ok || err != nil
}

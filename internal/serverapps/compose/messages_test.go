package compose

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const writing = `name: books
services:
  web:
    image: docker.io/example/books:1
  feeds:
    profiles: [feeds]
    image: docker.io/example/feeds:1
x-popcan:
  version: 1
  web: {service: web, port: 80, title: Books}
  pages:
    feeds: {port: 81, title: Feeds}
  parts:
    feeds: {name: Feeds, text: Reads feeds., default: true}
  secrets:
    app_key: {make: key}
  first: none
x-popcan-pack:
  title: Books and more
  setup:
    messages:
      - heads: {X-Key: "{app_key}"}
        there: {path: /notes, lacks: ['"to":""']}
        do:
          - {path: /notes, body: '{"to":"gotify://{messages}/books"}', status: 201, unless: {path: /notes, has: [Popcan]}}
          - {method: PUT, path: /notes/all, body: '{}'}
        check: {path: /notes, has: [Popcan], keep: {id: 'id=(\d+)'}}
        try: {method: POST, path: "/notes/{id}/test", status: 204}
      - at: feeds
        heads: {X-Key: "{app_key}"}
        do: [{path: /notes, body: '{"to":"{messages}"}'}]
        check: {path: /notes}
    mail:
      set:
        web: {SMTP_HOST: $PopcanMailHost, SMTP_PORT: "$PopcanMailPort", SMTP_FROM: "Books <$PopcanMailFrom>"}
      try: {run: {service: web, args: [books, mail, "{ownermail}"]}}
`

var bothOn = []byte("x-popcan: {parts: {feeds: {use: true}}}\n")

func TestHowAnAppWritesToPopcanIsRead(t *testing.T) {
	t.Parallel()
	p, lines := Read(Files{Compose: []byte(writing), Override: bothOn}, berlin)
	if spec.Blocked(lines) || len(p.Messages) != 2 || len(p.Mail) != 1 {
		t.Fatalf("%+v", lines)
	}
	first := p.Messages[0]
	for name, q := range map[string]*spec.Step{"there": first.There, "do": &first.Do[0], "unless": first.Do[0].Unless, "check": first.Check, "try": first.Try} {
		if q == nil || q.Heads["X-Key"] != "{app_key}" {
			t.Errorf("%s has not the heads of all: %+v", name, q)
		}
	}
	if first.Do[0].Method != http.MethodPost || first.Do[0].Unless.Method != http.MethodGet || first.Do[0].Unless.Status != http.StatusOK || p.Messages[1].At != "feeds" {
		t.Errorf("%+v", p.Messages)
	}
	if len(p.Ways()) != 0 || len(p.Given()) != 0 || env(t, p, "web") != "" {
		t.Error("the kept plan has ways, so the app could not be moved", p.Ways(), p.Given())
	}
	on := p.WithWays(spec.WayMail)
	if got := env(t, on, "web"); got != "SMTP_FROM=Books <[given:PopcanMailFrom]> SMTP_HOST=[given:PopcanMailHost] SMTP_PORT=[given:PopcanMailPort]" {
		t.Error(got)
	}
	if w := on.Ways(); len(w) != 1 || w[0] != (spec.Way{Name: spec.WayMail, Port: 9003}) {
		t.Error(w)
	}
	one, err := spec.Hash(p)
	two, err2 := spec.Hash(on)
	if err != nil || err2 != nil || one != two {
		t.Error("an open way makes another plan", err, err2)
	}
	if got := p.SecretWords(); !slices.Equal(got, []string{"app_key"}) {
		t.Error(got)
	}
	b, err := spec.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := spec.Decode(b); err != nil {
		t.Error("the plan does not come back", err)
	}
}

func TestAVariableOfTheOwnerKeepsPopcansMailOut(t *testing.T) {
	t.Parallel()
	p, lines := Read(Files{Compose: []byte(writing), Override: []byte("services: {web: {environment: {SMTP_HOST: mail.example}}}\n")}, berlin)
	if spec.Blocked(lines) || !p.SendingTaken(p.Mail[0]) {
		t.Fatalf("%+v", lines)
	}
	on := p.WithWays(spec.WayMail)
	if got := env(t, on, "web"); got != "SMTP_HOST=mail.example" {
		t.Error(got)
	}
	if p = p.WithWays(spec.WayMessages, spec.WayMail); p.SendingTaken(p.Messages[0]) {
		t.Error("messages have no variable")
	}
}

func TestAPageThatIsOffWritesNothing(t *testing.T) {
	t.Parallel()
	off := Files{Compose: []byte(writing)}
	p, lines := Read(off, berlin)
	if spec.Blocked(lines) || len(p.Messages) != 1 || p.Messages[0].At != "" || len(p.Mail) != 1 {
		t.Errorf("%+v %+v", p.Messages, lines)
	}
	alone := strings.Replace(writing, "    mail:\n      set:\n        web:", "    mail:\n      set:\n        feeds:", 1)
	alone = strings.Replace(alone, "service: web, args: [books", "service: feeds, args: [books", 1)
	off.Compose = []byte(alone)
	if p, lines = Read(off, berlin); spec.Blocked(lines) || len(p.Mail) != 0 {
		t.Errorf("%+v %+v", p.Mail, lines)
	}
}

func TestEachRuleOfMessagesIsHeld(t *testing.T) {
	t.Parallel()
	const setup = "x-popcan-pack.setup."
	for name, x := range map[string]struct {
		old, now string
		code     spec.Code
		at       string
	}{
		"a line nobody knows":                 {"      try: {run", "      tries: {run", spec.UnknownLine, setup + "mail.tries"},
		"a service nobody has":                {"        web: {SMTP_HOST", "        wob: {SMTP_HOST", spec.UnknownService, setup + "mail.set.wob"},
		"a page nobody has":                   {"at: feeds", "at: reader", spec.UnknownService, setup + "messages[1].at"},
		"steps nothing checks":                {"        check: {path: /notes}\n", "", spec.Missing, setup + "messages[1]"},
		"nothing that is set up":              {"        do: [{path: /notes, body: '{\"to\":\"{messages}\"}'}]\n", "", spec.Missing, setup + "messages[1]"},
		"the key in an address":               {"/notes/{id}/test", "/notes/{app_key}/test", spec.SecretHere, setup + "messages[0].try.path"},
		"a word nobody keeps":                 {"/notes/{id}/test", "/notes/{other}/test", spec.UnknownVariable, setup + "messages[0].try.path"},
		"a word of do in the test":            {"path: /notes/all, body: '{}'", "path: /notes/all, body: '{}', keep: {made: '(.)'}}\n          - {path: '/notes/{id}'", spec.UnknownVariable, setup + "messages[0].do[2].path"},
		"Popcan's address kept as a word":     {"keep: {id:", "keep: {messages:", spec.BadName, setup + "messages[0].check.keep.messages"},
		"a question in a question":            {"has: [Popcan]}}", "has: [Popcan], unless: {path: /x}}}", spec.WrongForm, setup + "messages[0].do[0].unless.unless"},
		"a question before the check":         {"check: {path: /notes}", "check: {path: /notes, unless: {path: /x}}", spec.WrongForm, setup + "messages[1].check.unless"},
		"a secret with the name of a word":    {"app_key: {make: key}", "app_key: {make: key}\n    messages: {make: key}", spec.NameTaken, "x-popcan.secrets.messages"},
		"the mail server outside of mail":     {"image: docker.io/example/books:1", "image: docker.io/example/books:1\n    environment: {A: $PopcanMailHost}", spec.NotGiven, "services.web.environment.A"},
		"a head all share with a word unkept": {"at: feeds\n        heads: {X-Key: \"{app_key}\"}", "at: feeds\n        heads: {X-Key: \"{other}\"}", spec.UnknownVariable, setup + "messages[1].heads.X-Key"},
	} {
		file := strings.Replace(writing, x.old, x.now, 1)
		if file == writing {
			t.Fatal(name, "changes nothing")
		}
		p, lines := Read(Files{Compose: []byte(file), Override: bothOn}, berlin)
		if p.App != "" || !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Answer == spec.Refused && l.Code == x.code && l.Path == x.at }) {
			t.Errorf("%s: %+v", name, slices.DeleteFunc(lines, func(l spec.Line) bool { return l.Answer != spec.Refused }))
		}
	}
	setting := strings.Replace(writing, "    mail:\n", "    settings:\n      - {name: a, says: A, do: [{path: /x, body: '1', unless: {path: /x}}], check: {path: /x}}\n    mail:\n", 1)
	if _, lines := Read(Files{Compose: []byte(setting)}, berlin); !spec.Blocked(lines) {
		t.Error("a setting leaves a step out")
	}
	head, _, _ := strings.Cut(writing, "    messages:\n")
	many := head + "    messages:\n" + strings.Repeat("      - {do: [{path: /x, body: '1'}], check: {path: /x}}\n", spec.MaxSendings+1)
	if _, lines := Read(Files{Compose: []byte(many)}, berlin); !slices.ContainsFunc(lines, func(l spec.Line) bool { return l.Code == spec.TooMuch && l.Path == setup+"messages" }) {
		t.Errorf("%+v", lines)
	}
}

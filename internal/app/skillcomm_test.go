package app

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

const (
	codeLetter  = "From: Shop <no-reply@shop.example.com>\r\nTo: me@example.com\r\nSubject: Your code\r\nMessage-Id: <c1@shop.example.com>\r\n\r\nYour code is 739204\r\n"
	plainLetter = "From: Ann <ann@example.org>\r\nTo: me@example.com\r\nSubject: Lunch\r\nMessage-Id: <p1@example.org>\r\n\r\nLunch at noon?\r\n"
)

func TestSkillMailFollowsAgentPolicies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	m := a.skillMail()
	if _, err := a.Surfaces.Mail.Create(ctx, mail.MailAccountInput{
		Name: "Me", Address: "me@example.com", Kind: "webhook", HookProvider: "raw",
		SMTP: &mail.MailServerConfig{Host: "smtp.example.com", Port: 465, Security: "tls", Username: "me@example.com"}, SMTPPassword: "test-only",
	}); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{codeLetter, plainLetter} {
		if err := a.Surfaces.Mail.Deliver(ctx, "x@example.org", []string{"me@example.com"}, []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	owner := skills.CommCaller{Owner: true, ID: "owner"}
	agent := skills.CommCaller{ID: "tok_1"}

	all, err := m.Search(ctx, owner, skills.MailQuery{Limit: 50})
	if err != nil || len(all) != 2 {
		t.Fatal(err, all)
	}
	codes, err := m.Search(ctx, agent, skills.MailQuery{Limit: 50})
	if err != nil || len(codes) != 1 || codes[0].Subject != "Your code" {
		t.Fatal(err, codes)
	}
	plain := all[0].ID
	if all[0].Subject != "Lunch" {
		plain = all[1].ID
	}
	if _, err := m.Read(ctx, agent, plain); !errors.Is(err, skills.ErrCommNotFound) {
		t.Fatalf("agent read a message the policy hides: %v", err)
	}
	if b, err := m.Read(ctx, owner, plain); err != nil || b.Text != "Lunch at noon?" {
		t.Fatal(err, b)
	}
	if l, _ := a.Surfaces.Mail.MessagesAs(ctx, mail.MailFilter{Limit: 50}); len(l.Items) != 1 {
		t.Fatalf("a call without a principal saw %d messages", len(l.Items))
	}

	_ = a.Settings.Set(ctx, mail.KeyAgentSend, mail.SendAsk)
	r, err := m.Send(ctx, agent, skills.MailDraft{To: []string{"bo@example.net"}, Subject: "Hi", Text: "Hello"})
	if err != nil || r.Status != skills.SendPending || r.ID == "" {
		t.Fatal(err, r)
	}
	if out, err := a.Surfaces.Mail.AgentSend(ctx, r.ID); err != nil || out.Status != mail.OutboxPending {
		t.Fatal(err, out)
	}
	if _, err := m.Send(ctx, agent, skills.MailDraft{To: []string{"bo@example.net"}, Text: "x", From: "other@example.net"}); !errors.Is(err, skills.ErrCommInvalid) {
		t.Fatal(err)
	}
	_ = a.Settings.Set(ctx, mail.KeyAgentSend, mail.SendReplies)
	if _, err := m.Send(ctx, agent, skills.MailDraft{To: []string{"bo@example.net"}, Text: "x"}); !errors.Is(err, skills.ErrCommDenied) {
		t.Fatalf("replies policy let a new message through: %v", err)
	}
	if _, err := m.Reply(ctx, agent, codes[0].ID, "Thanks"); err != nil {
		t.Fatalf("reply to a readable message: %v", err)
	}
	_ = a.Settings.Set(ctx, mail.KeyAgentSend, mail.SendNever)
	if _, err := m.Reply(ctx, agent, codes[0].ID, "Thanks"); !errors.Is(err, skills.ErrCommDenied) {
		t.Fatal(err)
	}
	_ = a.Settings.Set(ctx, mail.KeyAgentRead, mail.ReadNothing)
	if _, err := m.Search(ctx, agent, skills.MailQuery{Limit: 5}); !errors.Is(err, skills.ErrCommDenied) {
		t.Fatal(err)
	}
}

func TestSkillSMSFollowsAgentPolicies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s := a.skillSMS()
	agent := skills.CommCaller{ID: "tok_1"}
	if l, err := s.List(ctx, agent, "", 10); err != nil || len(l) != 0 {
		t.Fatal(err, l)
	}
	if _, err := s.List(ctx, agent, "not a number at all, much longer than any phone number could be written", 10); !errors.Is(err, skills.ErrCommInvalid) {
		t.Fatal(err)
	}
	if _, err := s.Send(ctx, agent, "", "+15550111", "Hi"); !errors.Is(err, skills.ErrCommUnavailable) {
		t.Fatal(err)
	}
	_ = a.Settings.Set(ctx, numbers.KeyReadSMS, numbers.ReadNothing)
	if _, err := s.List(ctx, agent, "", 10); !errors.Is(err, skills.ErrCommDenied) {
		t.Fatal(err)
	}
}

func TestPickLine(t *testing.T) {
	t.Parallel()
	ov := numbers.NumbersOverview{Lines: []numbers.NumbersLine{
		{ID: "l1", Number: "+15550100", Enabled: true, SMS: false},
		{ID: "l2", Number: "+15550101", Enabled: true, SMS: true},
		{ID: "l3", Number: "+15550102", Enabled: true, SMS: true},
		{ID: "l4", Number: "+15550103", Enabled: false, SMS: true},
	}}
	cases := []struct {
		name, from, signup, want string
		err                      error
	}{
		{"first usable", "", "", "l2", nil},
		{"signup line", "", "l3", "l3", nil},
		{"signup line unusable", "", "l1", "l2", nil},
		{"by number", "+1 555 0102", "", "l3", nil},
		{"sms off", "+15550100", "", "", skills.ErrCommInvalid},
		{"turned off", "+15550103", "", "", skills.ErrCommInvalid},
		{"unknown", "+15559999", "", "", skills.ErrCommInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := ov
			o.SignupLine = c.signup
			got, err := pickLine(o, c.from)
			if got != c.want || !errors.Is(err, c.err) && (c.err != nil || err != nil) {
				t.Fatalf("%q %v", got, err)
			}
		})
	}
	if _, err := pickLine(numbers.NumbersOverview{}, ""); !errors.Is(err, skills.ErrCommUnavailable) {
		t.Fatal(err)
	}
}

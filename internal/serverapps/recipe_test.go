package serverapps_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
)

func recipe(t *testing.T, text string) serverapps.Recipe {
	t.Helper()
	var r serverapps.Recipe
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

const login = `{"method":"POST","path":"/login","status":302,"form":{"user":"{login}","password":"{password}"}}`

func TestARecipeThatStaysAtTheLoginIsTaken(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"form":    `{"steps":[{"method":"GET","path":"/login","status":200,"keep":{"csrf":"csrf=([a-z]+)"}},{"method":"POST","path":"/login?a=login","status":302,"form":{"user":"{login}","password":"{password}","token":"{csrf}"}},{"method":"GET","path":"/","status":200,"has":["{login}"]}]}`,
		"json":    `{"steps":[{"method":"POST","path":"/api/login","status":200,"json":{"account":{"name":"{login}","passwd":"{password}"},"stay":true},"keep":{"token":"\"token\":\"([^\"]+)\""}}],"alive":{"method":"GET","path":"/api/me","status":200,"heads":{"Authorization":"Bearer {token}"}},"store":{"token":"{token}"}}`,
		"first":   `{"first":[{"method":"POST","path":"/setup/user","status":200,"json":{"name":"{login}","password":"{password}","password2":"{password}"}},{"method":"POST","path":"/setup/done","status":204,"json":{"finished":true}}],"steps":[` + login + `]}`,
		"repeat":  `{"first":[{"method":"POST","path":"/sign_up","status":303,"form":{"user":"{login}","password":"{password}","retype":"{password}"}}],"steps":[` + login + `]}`,
		"in-two":  `{"steps":[{"method":"POST","path":"/name","status":200,"form":{"user":"{login}"}},` + login + `]}`,
		"in-path": `{"steps":[{"method":"POST","path":"/login?user={login}","status":200,"form":{"password":"{password}"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := recipe(t, text)
			if err := r.Check(); err != nil {
				t.Fatal(err)
			}
			if _, e, err := r.Enter(false); err != nil || e.Frame || len(e.Steps) != len(r.Steps) {
				t.Fatal(e, err)
			}
		})
	}
}

func TestARecipeThatCouldCarryThePasswordAwayIsRefused(t *testing.T) {
	t.Parallel()
	step := func(s string) string { return `{"steps":[` + s + `]}` }
	for name, c := range map[string]struct {
		text  string
		fault serverapps.RecipeFault
	}{
		"no-steps":         {`{"steps":[]}`, serverapps.FaultSize},
		"no-password":      {step(`{"method":"GET","path":"/","status":200}`), serverapps.FaultPassword},
		"another-host":     {step(`{"method":"POST","path":"https://evil.example/login","status":200,"form":{"user":"{login}","password":"{password}"}}`), serverapps.FaultPath},
		"two-slashes":      {step(`{"method":"POST","path":"//evil.example/login","status":200,"form":{"user":"{login}","password":"{password}"}}`), serverapps.FaultPath},
		"hidden-slashes":   {step(`{"method":"POST","path":"/%2f/evil","status":200,"form":{"user":"{login}","password":"{password}"}}`), serverapps.FaultPath},
		"twice-escaped":    {step(`{"method":"POST","path":"/%252e%252e/x","status":200,"form":{"user":"{login}","password":"{password}"}}`), serverapps.FaultPath},
		"dots":             {step(`{"method":"POST","path":"/a/%2e%2e/b","status":200,"form":{"user":"{login}","password":"{password}"}}`), serverapps.FaultPath},
		"backslash":        {step(`{"method":"POST","path":"/\\evil","status":200,"form":{"user":"{login}","password":"{password}"}}`), serverapps.FaultPath},
		"line-break":       {step(`{"method":"POST","path":"/a\nHost: x","status":200,"form":{"user":"{login}","password":"{password}"}}`), serverapps.FaultPath},
		"in-the-path":      {step(`{"method":"GET","path":"/login?u={login}&p={password}","status":200}`), serverapps.FaultPath},
		"in-a-head":        {step(`{"method":"GET","path":"/","status":200,"heads":{"Authorization":"{password}"}}`), serverapps.FaultHead},
		"head-of-a-proxy":  {step(`{"method":"GET","path":"/","status":200,"heads":{"X-Forwarded-Host":"evil"}}`), serverapps.FaultHead},
		"in-a-note":        {step(`{"method":"POST","path":"/notes","status":200,"json":{"user":"{login}","text":"{password}"}}`), serverapps.FaultPassword},
		"in-a-longer-text": {step(`{"method":"POST","path":"/login","status":200,"form":{"user":"{login}","password":"x{password}"}}`), serverapps.FaultPassword},
		"in-a-name":        {step(`{"method":"POST","path":"/login","status":200,"json":{"user":"{login}","password":"{password}","{password}":1}}`), serverapps.FaultWord},
		"in-a-repeat":      {step(`{"method":"POST","path":"/notes","status":200,"form":{"user":"{login}","again":"{password}"}}`), serverapps.FaultPassword},
		"for-nobody":       {step(`{"method":"POST","path":"/login","status":200,"form":{"user":"admin","password":"{password}"}}`), serverapps.FaultLogin},
		"twice":            {step(login + "," + login), serverapps.FaultPassword},
		"another-password": {step(`{"method":"POST","path":"/login","status":200,"form":{"user":"{login}","password":"{password}","new_password":"hunter2"}}`), serverapps.FaultPassword},
		"in-the-store":     {`{"steps":[` + login + `],"store":{"p":"{password}"}}`, serverapps.FaultWord},
		"in-a-cookie":      {`{"steps":[` + login + `],"cookies":{"p":"{password}"}}`, serverapps.FaultWord},
		"cookie-with-more": {`{"steps":[` + login + `],"cookies":{"sid=1; Domain=example.com; x":"{device}"}}`, serverapps.FaultWord},
		"looked-for":       {step(`{"method":"POST","path":"/login","status":200,"has":["{password}"],"form":{"user":"{login}","password":"{password}"}}`), serverapps.FaultWord},
		"a-word-replaced":  {step(`{"method":"GET","path":"/","status":200,"keep":{"password":"(.*)"}},` + login), serverapps.FaultKeep},
		"second-user":      {step(login + `,{"method":"POST","path":"/users","status":200,"json":{"name":"{login}"}}`), serverapps.FaultWrites},
		"second-user-made": {`{"first":[` + login + `,{"method":"POST","path":"/users","status":200,"json":{"name":"mallory"}}],"steps":[` + login + `]}`, serverapps.FaultWrites},
		"writes-by-query":  {`{"first":[` + login + `,{"method":"POST","path":"/users?name=mallory","status":200}],"steps":[` + login + `]}`, serverapps.FaultWrites},
		"deletes":          {step(`{"method":"DELETE","path":"/users/1","status":200},` + login), serverapps.FaultMethod},
		"alive-writes":     {`{"steps":[` + login + `],"alive":{"method":"POST","path":"/x","status":200}}`, serverapps.FaultMethod},
		"unknown-word":     {step(`{"method":"GET","path":"/?a={secret}","status":200},` + login), serverapps.FaultPath},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := recipe(t, c.text).Check()
			no, ok := errors.AsType[*serverapps.RecipeError](err)
			if !ok || no.Fault != c.fault {
				t.Fatalf("%v, want %s", err, c.fault)
			}
		})
	}
}

func TestAChangeDoesNothingButReplaceThePassword(t *testing.T) {
	t.Parallel()
	const (
		in  = `{"method":"POST","path":"/login","status":302,"form":{"user":"{login}","password":"{old}","token":"{csrf}","go":""}}`
		get = `{"method":"GET","path":"/login","status":200,"keep":{"csrf":"csrf=([a-z]+)"}}`
		me  = `{"method":"POST","path":"/me","status":200,"form":{"lang":"en","pass[old]":"{old}","pass[new][first]":"{password}","pass[new][second]":"{password}","pass[_token]":"{csrf}"}}`
	)
	for name, c := range map[string]struct {
		change string
		fault  serverapps.RecipeFault
	}{
		"taken":            {get + "," + in + "," + me, ""},
		"no-new-one":       {get + "," + in, serverapps.FaultPassword},
		"twice":            {me + "," + me, serverapps.FaultWord},
		"twice-with-words": {get + "," + me + "," + me, serverapps.FaultPassword},
		"in-a-note":        {`{"method":"POST","path":"/me","status":200,"form":{"text":"{password}"}}`, serverapps.FaultPassword},
		"old-in-a-note":    {`{"method":"POST","path":"/me","status":200,"form":{"text":"{old}","password":"{password}"}}`, serverapps.FaultPassword},
		"another-password": {`{"method":"POST","path":"/me","status":200,"form":{"password":"{password}","password2":"hunter2"}}`, serverapps.FaultPassword},
		"another-user":     {`{"method":"POST","path":"/users","status":200,"form":{"name":"mallory","password":"{old}"}},` + `{"method":"POST","path":"/me","status":200,"form":{"password":"{password}"}}`, serverapps.FaultChange},
		"writes-after":     {`{"method":"POST","path":"/me","status":200,"form":{"password":"{password}"}},{"method":"POST","path":"/open","status":200}`, serverapps.FaultChange},
		"writes-by-query":  {`{"method":"POST","path":"/open?all=1","status":200},{"method":"POST","path":"/me","status":200,"form":{"password":"{password}"}}`, serverapps.FaultChange},
		"old-replaced":     {`{"method":"GET","path":"/","status":200,"keep":{"old":"(.*)"}},{"method":"POST","path":"/me","status":200,"form":{"password":"{password}"}}`, serverapps.FaultKeep},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := recipe(t, `{"change":[`+c.change+`],"steps":[`+login+`]}`).Check()
			no, _ := errors.AsType[*serverapps.RecipeError](err)
			if c.fault == "" && err != nil || c.fault != "" && (no == nil || no.Fault != c.fault || no.Part != serverapps.PartChange) {
				t.Fatalf("%v, want %q", err, c.fault)
			}
		})
	}
	if err := recipe(t, `{"steps":[{"method":"POST","path":"/login","status":200,"form":{"user":"{login}","password":"{old}"}}]}`).Check(); err == nil {
		t.Fatal("old outside of change")
	}
}

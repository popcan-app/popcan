package publicpage_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/publicpage"
)

const asking = `import { useRef, useState } from "react"
export const meta = { title: "Hello", description: "A page" }
TOP
export default function Page() {
  const [shown, setShown] = useState(false)
  const box = useRef<HTMLInputElement>(null)
  return <main><h1>Hello</h1><button type="button" onClick={() => { setShown(!shown); box.current?.focus() }}>Show</button>FIELD</main>
}
`

func TestTheScriptOfAPageSaysWhatItAsksFor(t *testing.T) {
	t.Parallel()
	password, card, both := []string{publicpage.SecretPassword}, []string{publicpage.SecretCard}, []string{publicpage.SecretPassword, publicpage.SecretCard}
	const wrapped = `function Field({ label, type = "text", ...rest }: any) { return <label>{label}<input className="f" type={type} {...rest} /></label> }`
	const passed = `function Field(props: any) { return <input className="f" {...props} /> }`
	const listed = `const FIELDS = [{ name: "a", type: "email" }, { name: "b", type: KIND }]`
	cases := map[string]struct {
		top, field string
		want       []string
	}{
		"plain":                     {"", `<input type="text" />`, nil},
		"no-type":                   {"", `<input name="a" onChange={() => {}} />`, nil},
		"password-and-card":         {"", `<input type="password" autoComplete="cc-number" />`, both},
		"switch":                    {"", `<input type={shown ? "text" : "password"} />`, password},
		"switch-of-plain":           {"", `<input type={shown ? "text" : "email"} />`, nil},
		"and":                       {"", `<input type={(!shown && "password") || "text"} />`, password},
		"variable":                  {`const KIND = "password"`, `<input type={KIND} />`, password},
		"pieces":                    {`const HEAD = ["pass", "x"][0]`, "<input type={`${HEAD}word`} />", password},
		"joined":                    {"", `<input type={["pass", "word"].join("")} />`, password},
		"from-elsewhere":            {"", `<input type={location.hash.slice(1)} />`, password},
		"object":                    {`const P = { type: "password" }`, `<input {...P} />`, password},
		"object-of-plain":           {`const P = { type: "email" }`, `<input {...P} />`, nil},
		"unknown-object":            {"", `<input {...JSON.parse(location.hash)} />`, both},
		"overridden-object":         {"", `<input {...JSON.parse(location.hash)} type="text" autoComplete="off" />`, nil},
		"set-by-hand":               {"", `<input ref={box} onFocus={() => { if (box.current) box.current.type = shown ? "text" : "password" }} />`, password},
		"card-switch":               {"", `<input autoComplete={shown ? "off" : "cc-number"} />`, card},
		"card-pieces":               {"", `<input autoComplete={"cc-" + location.hash} />`, card},
		"component":                 {wrapped, `<><Field label="A" type="email" /><Field label="B" /></>`, nil},
		"component-with-a-password": {wrapped, `<><Field label="A" type="email" /><Field label="B" type={shown ? "text" : "password"} /></>`, password},
		"passed-on":                 {passed, `<><Field type="email" /><Field name="b" /></>`, nil},
		"passed-on-with-a-variable": {passed + "\nconst KIND = \"pass\" + \"word\"", `<Field type={KIND} />`, password},
		"list":                      {strings.Replace(listed, "KIND", `"tel"`, 1), `<>{FIELDS.map((f) => <input key={f.name} type={f.type} name={f.name} />)}</>`, nil},
		"list-with-a-password":      {strings.Replace(listed, "KIND", `"password"`, 1), `<>{FIELDS.map(({ name, type }) => <input key={name} type={type} />)}</>`, password},
		"other-tag":                 {`const Tag: any = "input"`, `<Tag type={shown ? "text" : "password"} />`, password},
	}
	pages := map[string]string{}
	for name, c := range cases {
		pages[name] = strings.NewReplacer("TOP", c.top, "FIELD", c.field).Replace(asking)
	}
	svc := newEnv(t).untyped(t)
	if err := svc.Keep(t.Context(), pages); err != nil {
		t.Fatal(err)
	}
	for name, c := range cases {
		p, err := svc.Get(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if got := publicpage.SecretKinds(p.Browser); !slices.Equal(got, c.want) || p.SecretFields != (len(c.want) > 0) {
			t.Errorf("%s: %v, %v, not %v", name, got, p.SecretFields, c.want)
		}
	}
}

func TestTheExamplesAskForNoSecret(t *testing.T) {
	t.Parallel()
	pages := map[string]string{"booking": publicpage.Booking, "contact": publicpage.Contact, "poll": publicpage.Poll, "questions": publicpage.Questions}
	svc := newEnv(t).untyped(t)
	if err := svc.Keep(t.Context(), pages); err != nil {
		t.Fatal(err)
	}
	for name := range pages {
		if p, err := svc.Get(t.Context(), name); err != nil || p.SecretFields {
			t.Errorf("%s: %v %v", name, p.SecretFields, err)
		}
	}
}

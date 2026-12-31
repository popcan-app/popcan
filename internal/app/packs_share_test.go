package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/packs/check"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
)

const (
	plantedName   = "Marta Lindqvist"
	plantedStreet = "Birkenweg 47"
	plantedCity   = "80331 Tannstadt"
	plantedNumber = "+49 171 5550742"
	plantedSecret = "ghp_Zk3vT9qLw7XbR2mNc8YdJ4sHf6GpA1uE5oQi"
)

var plantedCode = map[string]string{
	"index.ts": `import type { Meta } from "popcan"

export const meta: Meta = { name: "Greenleaf letters", app: "com.greenleaf.example", description: "Finds letters in the Greenleaf app", needs: ["devices", "apps:com.greenleaf.example"] }

export { letters } from "./letters"
`,
	"letters.ts": `import { devices, fn, s } from "popcan"
import { trimmed } from "../../shared/text/trim"
import { type Node, titles } from "./parse"

const from = "Marta Lindqvist"

// Ask Marta Lindqvist when it breaks.
export const letters = fn(
  { why: "List the letters", needs: ["devices", "apps:com.greenleaf.example"], returns: s.array(s.string()) },
  () => titles(devices.tree(0) as Node, from, "+49 171 5550742").map(trimmed),
)
`,
	"parse.ts": `export interface Node {
  text?: string
  nodes?: Node[]
  windows?: Node[]
  children?: Node[]
}

export function titles(root: Node, from: string, number: string): string[] {
  const all: string[] = []
  const walk = (n: Node) => {
    if (n.text) all.push(n.text)
    for (const c of [...(n.windows ?? []), ...(n.nodes ?? []), ...(n.children ?? [])]) walk(c)
  }
  walk(root)
  return all.filter((t) => t.includes(from) || t.includes(number))
}
`,
	"parse.test.ts": `import { expect, test } from "popcan/test"
import { titles } from "./parse"

test("finds a letter", () =>
  expect(titles({ children: [{ text: "Letter from Marta Lindqvist, Birkenweg 47" }, { text: "Other" }] }, "Marta Lindqvist", "+49 171 5550742")).toHaveLength(1))
`,
	"fixtures/screen.json": `{ "text": "Marta Lindqvist, Birkenweg 47, 80331 Tannstadt, +49 171 5550742" }` + "\n",
}

func (e *signInEnv) plants(code map[string]string) {
	e.t.Helper()
	ctx := e.t.Context()
	e.hasLeaf()
	if _, err := e.a.Surfaces.Contacts.Create(ctx, contacts.ContactInput{
		Name: plantedName, Phones: []contacts.ContactValue{{Value: "0171 5550742"}}, Addresses: []contacts.ContactValue{{Value: plantedStreet + "\n" + plantedCity}},
	}); err != nil {
		e.t.Fatal(err)
	}
	e.dev.Update(func(st *deviceapitest.State) {
		st.Windows = []deviceapi.Window{inFrontWindow(1, leafApp,
			deviceapi.Node{Ref: "w1:0.0", Text: "Letter from " + plantedName + " in " + plantedStreet, Package: leafApp},
			deviceapi.Node{Ref: "w1:0.1", Text: "Call " + plantedNumber + " in " + plantedCity, Package: leafApp},
			deviceapi.Node{Ref: "w1:0.2", Text: "Settings", Package: leafApp},
		)}
	})
	trim := "export const trimmed = (s: string) => s.trim()\n"
	if _, err := e.a.Agents.Skills.EditWorkspace(ctx, skillsOwner, "You", []skills.FileChange{{Path: "shared/text/trim.ts", Content: &trim}}, true, "Trim"); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.a.Agents.Skills.ApplyWorkspace(ctx, skillsOwner, "You", "Trim"); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.a.Agents.Skills.Save(ctx, leaf, code, "Mine", "Owner"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *signInEnv) rested(s packs.Share) packs.Share {
	e.t.Helper()
	for end := time.Now().Add(time.Minute); s.Working; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			e.t.Fatal("the share does not end")
		}
		var next packs.Share
		e.do(http.MethodGet, packsAt+"/share/"+s.ID, nil, &next)
		s = next
	}
	if s.Failed != "" {
		e.t.Fatalf("%s\n%s", s.Failed, e.log.String())
	}
	return s
}

func (e *signInEnv) shares(slug string) packs.Share {
	e.t.Helper()
	var s packs.Share
	e.do(http.MethodPost, packsAt+"/share", map[string]any{"slug": slug}, &s)
	return e.rested(s)
}

func (e *signInEnv) sets(s packs.Share, in packs.ShareEdit) packs.Share {
	e.t.Helper()
	var out packs.Share
	e.do(http.MethodPut, packsAt+"/share/"+s.ID, in, &out)
	return e.rested(out)
}

func open(t *testing.T, b []byte) (id string, files map[string][]byte) {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	files = map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		var rest string
		id, rest, _ = strings.Cut(f.Name, "/")
		files[rest] = text
	}
	return id, files
}

func TestTheFirstNameOfAContactIsKnown(t *testing.T) {
	t.Parallel()
	k := &known{}
	k.contact(contacts.ContactItem{Name: plantedName, Given: "Marta", Family: "Lindqvist"})
	if !slices.Contains(k.list, takes.Private{Kind: takes.KindGiven, Text: "Marta"}) {
		t.Fatalf("%+v", k.list)
	}
}

func TestNothingPlantedIsInAShare(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.plants(plantedCode)
	s := e.shares(leaf)
	if s.Ready || !slices.Equal(s.Missing, []string{leaf + "#letters"}) || s.Header.Version != 1 || s.Header.App == nil || s.Source != sources.Community || len(s.Can.Lines) == 0 {
		t.Fatalf("%+v", s)
	}
	header := s.Header
	header.Authors, header.Name = []packfile.Author{{GitHub: "ada-example"}}, "Greenleaf letters"
	s = e.sets(s, packs.ShareEdit{Header: &header, Try: []packs.ShareTry{{Function: leaf + "#letters"}}})
	for range 10 {
		var edit packs.ShareEdit
		for _, f := range s.Finds {
			a := packs.FindAnswer{File: f.File, Line: f.Line, Kind: f.Kind, Text: f.Text, Do: "replace"}
			if f.Text == plantedName {
				a.Do, a.Setting = "setting", "sender"
			}
			edit.Answers = append(edit.Answers, a)
		}
		if len(edit.Answers) == 0 {
			break
		}
		s = e.sets(s, edit)
	}
	if !s.Ready || len(s.Missing) > 0 || len(s.LeftOut) > 0 {
		t.Fatalf("%+v", s)
	}
	if c, b := e.ask(e.fullToken("*"), http.MethodGet, packsAt+"/share/"+s.ID+"/zip", ""); c != http.StatusForbidden {
		t.Fatal(c, b)
	}
	id, files := open(t, []byte(e.get(e.owner, packsAt+"/share/"+s.ID+"/zip")))
	var b strings.Builder
	for at, text := range files {
		b.WriteString(at + "\n" + string(text) + "\n")
	}
	all := b.String()
	for _, private := range []string{plantedName, "Marta", "Lindqvist", "Birkenweg", plantedCity, "Tannstadt", "80331", plantedNumber, "5550742"} {
		if strings.Contains(strings.ToLower(all), strings.ToLower(private)) {
			t.Errorf("%s is still there", private)
		}
	}
	dir := "files/apps/" + leafApp + "/"
	take, err := takes.Parse(files["takes/"+leaf+"/letters.81500.json"])
	if err != nil {
		t.Fatal(err)
	}
	var returns []string
	if err := json.Unmarshal(take.Returns, &returns); err != nil || len(returns) != 2 {
		t.Errorf("%s %v", take.Returns, err)
	}
	if !strings.Contains(string(files[dir+"letters.ts"]), `settings.get("sender")`) || !strings.Contains(string(files[dir+"settings.ts"]), "sender: {") || files[dir+"lib/text/trim.ts"] == nil {
		t.Errorf("%s", all)
	}
	p, problems := packfile.Read(id, files, true)
	rep, err := check.Pack(t.Context(), e.a.Agents.Skills, nil, p, nil)
	if err != nil || len(problems) > 0 || len(rep.Problems) > 0 {
		t.Errorf("%v %+v %v", problems, rep.Problems, err)
	}
	if t.Failed() {
		t.Log(all)
	}
}

func TestASecretStopsAShare(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.plants(map[string]string{"index.ts": `import { devices, fn } from "popcan"
export const meta = { name: "Greenleaf", app: "com.greenleaf.example", description: "Adds", needs: ["devices", "apps:com.greenleaf.example"] }
const token = "` + plantedSecret + `"
export const size = fn({ why: "Say how long it is", needs: ["devices", "apps:com.greenleaf.example"] }, () => JSON.stringify(devices.tree(0)).length > token.length)
`})
	header := packfile.Header{Name: "Greenleaf", Text: "Adds.", Authors: []packfile.Author{{GitHub: "ada-example"}}}
	s := e.sets(e.shares(leaf), packs.ShareEdit{Header: &header, Try: []packs.ShareTry{{Function: leaf + "#size"}}})
	i := slices.IndexFunc(s.Finds, func(f takes.Find) bool { return f.Secret })
	if i < 0 || s.Ready {
		t.Fatalf("%+v", s)
	}
	at := packsAt + "/share/" + s.ID
	if c, b := e.ask(e.owner, http.MethodGet, at+"/zip", ""); c != http.StatusConflict || !strings.Contains(b, "not-ready") {
		t.Fatal(c, b)
	}
	f := s.Finds[i]
	for _, do := range []string{"fine", "setting"} {
		b, _ := json.Marshal(packs.ShareEdit{Answers: []packs.FindAnswer{{File: f.File, Kind: f.Kind, Text: f.Text, Do: do, Setting: "word"}}})
		if c, b := e.ask(e.owner, http.MethodPut, at, string(b)); c != http.StatusUnprocessableEntity {
			t.Fatal(c, b)
		}
	}
	mcp := e.mcp(e.fullToken("*"))
	res, got := e.call(mcp, "packs_share", map[string]any{"slug": leaf})
	text, _ := got["text"].(string)
	if res.IsError || !strings.Contains(text, `"kind":"secret"`) || !strings.Contains(text, "/apps/packs/share/"+s.ID) || strings.Contains(text, plantedSecret) || strings.Contains(text, f.Text) {
		t.Fatal(text)
	}
	s = e.sets(s, packs.ShareEdit{Answers: []packs.FindAnswer{{File: f.File, Kind: f.Kind, Text: f.Text, Do: "replace"}}})
	if !s.Ready {
		t.Fatalf("%+v", s)
	}
	_, files := open(t, []byte(e.get(e.owner, at+"/zip")))
	for p, b := range files {
		if bytes.Contains(b, []byte(plantedSecret)) {
			t.Error(p)
		}
	}
}

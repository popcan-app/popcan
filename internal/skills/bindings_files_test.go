package skills_test

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skillfiles"
	"github.com/popcan-app/popcan/internal/skills"
)

const filesSkill = `import { files, fn, http, storage } from "popcan"
export const meta = { name: "Files", hosts: ["api.shop.example"], needs: ["files.read", "files.write", "storage", "net"] }
const R = ["files.read"], W = ["files.read", "files.write"]
export const look = fn({ why: "Look", needs: R }, () => ({ list: files.list("/Download", { kind: "download" }).files.map((f) => f.name), all: files.saved({ app: "com.example.shop" }).length, none: files.stat("/nope"), text: files.read("/Download/a.txt").data }))
export const bytes = fn({ why: "Bytes", needs: R }, () => files.read("/Download/a.txt", { encoding: "base64", offset: 1, limit: 2 }))
export const other = fn({ why: "Another profile", needs: R }, () => files.stat("/Download/a.txt", { profile: 10 })?.size)
export const keep = fn({ why: "Keep", needs: ["files.read", "storage"], mutates: true }, () => [files.toStorage("/Download/a.txt", "in/a.txt").bytes, storage.read("in/a.txt").data])
export const steal = fn({ why: "Keep without the right", needs: R }, () => files.toStorage("/Download/a.txt", "in/a.txt"))
export const tidy = fn({ why: "Tidy", needs: W, mutates: true }, () => files.move(files.rename("/Download/a.txt", "b.txt").path, "/Documents/b.txt").path)
export const taken = fn({ why: "Take a name that is there", needs: W, mutates: true }, () => files.rename("/Download/a.txt", "c.pdf"))
export const drop = fn({ why: "Delete", needs: W, mutates: true, risk: ["deletes"] }, () => { files.remove("/Download/c.pdf"); return files.stat("/Download/c.pdf") })
export const sneak = fn({ why: "Delete unsaid", needs: W, mutates: true }, () => files.remove("/Download/c.pdf"))
export const quiet = fn({ why: "Change unsaid", needs: W }, () => files.rename("/Download/a.txt", "b.txt"))
export const give = fn({ why: "Give", needs: W, mutates: true }, () => files.send("/Download/c.pdf", "paperless", { waitMs: 1000 }))
export const whole = fn({ why: "Send whole", needs: ["net", "files.read"], mutates: true }, () => http.fetch("https://api.shop.example/raw", { method: "PUT", file: { path: "/Download/c.pdf" } }).status)
export const form = fn({ why: "Send in a form", needs: ["net", "files.read"], mutates: true }, () => http.fetch("https://api.shop.example/form", { method: "POST", file: { path: "/Download/c.pdf", field: "document", fields: { title: "Bill" } } }).status)
export const leak = fn({ why: "Send without the right", needs: ["net"], mutates: true }, () => http.fetch("https://api.shop.example/raw", { method: "PUT", file: { path: "/Download/c.pdf" } }).status)
export const both = fn({ why: "Send two bodies", needs: ["net", "files.read"], mutates: true }, () => http.fetch("https://api.shop.example/raw", { method: "PUT", body: "x", file: { path: "/Download/c.pdf" } }).status)
`

type sentBody struct{ kind, body string }

func filesEnv(t *testing.T) (env, *fake.Files, *[]sentBody) {
	t.Helper()
	phone := fake.NewFiles(
		fake.File{PhoneFile: agenttools.PhoneFile{Path: "/Download/a.txt", App: "com.example.shop", Saved: "saved"}, Data: []byte("héllo")},
		fake.File{PhoneFile: agenttools.PhoneFile{Path: "/Download/c.pdf", App: "com.example.shop", Saved: "download", Type: "application/pdf"}, Data: []byte("%PDF")},
		fake.File{PhoneFile: agenttools.PhoneFile{Path: "/Download/a.txt", Profile: 10}, Data: []byte("other")},
	)
	phone.Apps, phone.Takes = []string{"paperless"}, true
	sent := &[]sentBody{}
	e := newEnvWith(t, func(d *skills.Deps) {
		d.Files, d.Storage = phone, skillfiles.New(t.TempDir(), skillfiles.DefaultLimits)
		d.Fetch = func(_ context.Context, r fetch.Request) (fetch.Response, error) {
			b, err := io.ReadAll(r.Upload.Body)
			if err != nil || int64(len(b)) != r.Upload.Size {
				t.Errorf("%d bytes of %d: %v", len(b), r.Upload.Size, err)
			}
			*sent = append(*sent, sentBody{r.Upload.Type, string(b)})
			return fetch.Response{Status: 201}, nil
		}
	})
	if _, err := e.svc.Save(t.Context(), "files", scripthost.Files{"index.ts": filesSkill}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "files")
	return e, phone, sent
}

func TestASkillWorksOnTheFilesOfThePhone(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"look":  `{"list":["c.pdf"],"all":2,"none":null,"text":"héllo"}`,
		"bytes": `{"bytes":6,"data":"w6k=","next":3}`,
		"other": `5`,
		"keep":  `[6,"héllo"]`,
		"tidy":  `"/Documents/b.txt"`,
		"drop":  `null`,
		"give":  `{"app":"paperless","name":"c.pdf","taken":true}`,
		"whole": `201`,
		"form":  `201`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, phone, sent := filesEnv(t)
			out, err := e.svc.Call(t.Context(), owner, "files#"+name, nil, skills.Hooks{})
			if err != nil {
				t.Fatal(err)
			}
			var got, wanted any
			_, _ = json.Unmarshal(out, &got), json.Unmarshal([]byte(want), &wanted)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(wanted)
			if string(a) != string(b) {
				t.Fatalf("%s, want %s", a, b)
			}
			switch name {
			case "give":
				if string(phone.Sent()["paperless/c.pdf"]) != "%PDF" {
					t.Error(phone.Sent())
				}
			case "whole":
				if len(*sent) != 1 || (*sent)[0] != (sentBody{"application/pdf", "%PDF"}) {
					t.Errorf("%+v", *sent)
				}
			case "form":
				_, p, err := mime.ParseMediaType((*sent)[0].kind)
				if err != nil {
					t.Fatal(err)
				}
				f, err := multipart.NewReader(strings.NewReader((*sent)[0].body), p["boundary"]).ReadForm(1 << 20)
				if err != nil || f.Value["title"][0] != "Bill" || f.File["document"][0].Filename != "c.pdf" || f.File["document"][0].Size != 4 {
					t.Errorf("%+v %v", f, err)
				}
			}
		})
	}
}

func TestWhatASkillMayNotDoWithFiles(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"steal": "storage", "taken": "there already", "sneak": `risk: ["deletes"]`, "quiet": "mutates", "leak": "files.read", "both": "not both",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, phone, sent := filesEnv(t)
			_, err := e.svc.Call(t.Context(), owner, "files#"+name, nil, skills.Hooks{})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatal(err)
			}
			if _, err := phone.Stat(t.Context(), 0, "/Download/c.pdf"); err != nil || len(*sent) > 0 {
				t.Error(err, *sent)
			}
		})
	}
}

func TestADryRunChangesNoFile(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"tidy", "drop", "give"} {
		e, phone, _ := filesEnv(t)
		_, _ = e.svc.Call(t.Context(), owner, "files#"+name, nil, skills.Hooks{DryRun: true})
		for _, p := range []string{"/Download/a.txt", "/Download/c.pdf"} {
			if _, err := phone.Stat(t.Context(), 0, p); err != nil {
				t.Error(name, p, err)
			}
		}
		if len(phone.Sent()) > 0 {
			t.Error(name, "sent it")
		}
	}
}

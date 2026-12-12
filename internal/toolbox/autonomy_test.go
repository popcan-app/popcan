package toolbox_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/wallet"
)

const ikiSkill = `import { fn, s, devices, image, assets, wallet } from "popcan"
export const meta = { name: "IKI" }
export const refresh = fn({ why: "Refresh the IKI card", params: s.object({ device: s.string() }), needs: ["devices", "devices.control", "image", "widgets", "wallet"], mutates: true }, ({ device }: { device: string }) => {
  devices.tap(device, 0, 10, 20)
  const shot = devices.screenshot(device, 0)
  const found = image.codes(shot)
  const art = assets.save(shot)
  wallet.upsert({ key: "iki", kind: "card", title: "IKI", number: "4006381333931", codeFormat: "ean13", balance: "335", unit: "pts" })
  wallet.offers("iki", [{ key: "milk", title: "Milk -20%", data: { image: art } }])
  return found.length
})
`

var agentRights = []string{"skills.read", "skills.run", "skills.draft", "devices.read", "devices.control", "widgets.read", "widgets.write", "wallet.read", "wallet.write", "data.read", "data.write", "inbox.write", "tasks.write"}

func TestOwnerTaskBecomesAScheduledSkill(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1_800_000_000, 0) }
	w := wallet.New(st, clock)
	as, err := assets.New(filepath.Join(t.TempDir(), "assets"), st.Q, clock)
	if err != nil {
		t.Fatal(err)
	}
	w.SetAssets(as)
	dev := fake.New()
	sk := skills.New(skills.MemoryRepo(clock), st.Q, scripthost.New(nil, nil), skills.Deps{Devices: dev, Wallet: w, Assets: as}, clock)
	rs := runs.New(st.Q, sk, clock, runs.Config{})
	rs.Start(ctx)
	t.Cleanup(func() { _ = rs.Close() })
	ts := tasks.New(st.Q, rs, tasks.Access{Skills: sk, Agent: func(context.Context) []string { return agentRights }}, clock, time.UTC)
	box, err := toolbox.Default(toolbox.Deps{Skills: sk, Runs: rs, Devices: dev, Wallet: w, Assets: as, Tasks: ts, Wait: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	e := env{box: box, dev: dev, sk: sk}
	ag := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Claude Code", Can: scopes(agentRights...)}
	cards := func() int {
		l, err := w.List(ctx, wallet.KindCard, "", "", 10, false)
		if err != nil {
			t.Fatal(err)
		}
		return len(l.Items)
	}

	body, _ := json.Marshal(map[string]any{"slug": "iki", "files": []map[string]string{{"path": "index.ts", "content": ikiSkill}}, "message": "IKI card"})
	if saved := callJSON(t, e, ag, "skills_save", string(body)); saved["saved"] != true {
		t.Fatal(saved)
	}
	dry := callJSON(t, e, ag, "skills_dryrun", `{"slug":"iki","function":"refresh","params":{"device":"pixel-1"},"device":"pixel-1"}`)
	if dry["status"] != "done" || dry["stoppedBefore"] != nil {
		t.Fatal("the dry run did not finish", dry)
	}
	if cards() != 0 {
		t.Fatal("a dry run wrote to the Wallet")
	}
	if applied := callJSON(t, e, ag, "skills_apply", `{"slug":"iki"}`); applied["applied"] != true || applied["review"] != false {
		t.Fatal("a skill within the agent's rights applies at once", applied)
	}
	if run := callJSON(t, e, ag, "skills_call", `{"ref":"iki#refresh","params":{"device":"pixel-1"}}`); run["status"] != "done" {
		t.Fatal(run)
	}
	if cards() != 1 {
		t.Fatal("skills_call did not fill the Wallet")
	}
	offers, err := w.List(ctx, wallet.KindOffer, "", "", 10, false)
	if err != nil || len(offers.Items) != 1 || offers.Items[0].Data.Image == "" {
		t.Fatalf("the offer and its image: %v %+v", err, offers.Items)
	}

	made := callJSON(t, e, ag, "tasks_schedule", `{"name":"IKI daily","skill":"iki#refresh","params":{"device":"pixel-1"},"cron":"0 8 * * *","device":"pixel-1"}`)
	id, _ := made["id"].(string)
	if id == "" {
		t.Fatal(made)
	}
	before, _ := rs.List(ctx, "iki", "", 50)
	if _, err := ts.RunNow(ctx, auth.Principal{Kind: "owner"}, id); err != nil {
		t.Fatal(err)
	}
	after, _ := rs.List(ctx, "iki", id, 50)
	if len(after) != 1 {
		t.Fatalf("the schedule started %d runs (%d before)", len(after), len(before))
	}
	if r, err := rs.Wait(ctx, after[0].ID, 10*time.Second); err != nil || r.Status != runs.StatusDone {
		t.Fatal("the scheduled skill failed", err, r.Status, r.Error)
	}
}

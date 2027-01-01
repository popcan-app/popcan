package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/serverapps"
)

type placedApps struct{ serverapps.Service }

func (placedApps) Get(context.Context, string) (serverapps.ServerAppDetail, error) {
	card := &serverapps.ServerAppCard{Kind: serverapps.CardFile, Says: "words of a stranger"}
	words := []string{"steps of a stranger"}
	return serverapps.ServerAppDetail{Steps: words, Know: words, GoesWith: []serverapps.ServerAppGoesWith{{Text: words[0]}}, Include: []serverapps.ServerAppInclude{{ID: "mail", Text: words[0]}}, First: true, Card: card, QR: []string{"0110"}, Places: []serverapps.ServerAppPlace{{Machine: "m_1", Name: "Attic"}}, Seats: []rooms.DiskRoom{{Name: "Attic"}}}, nil
}

func TestAnAgentDoesNotSeeWhatIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	tools := serverTools(Deps{ServerApps: func(context.Context) serverapps.Service { return placedApps{} }})
	res, err := tools[0].Call(t.Context(), Caller{}, json.RawMessage(`{"app":"notes"}`))
	if err != nil || !strings.Contains(res.Text, `"places":[]`) || !strings.Contains(res.Text, `"id":"mail"`) || strings.Contains(res.Text, "Attic") {
		t.Fatal(res.Text, err)
	}
	for _, not := range []string{"stranger", "0110", `"first"`} {
		if strings.Contains(res.Text, not) {
			t.Errorf("an agent reads %s", not)
		}
	}
}

type seatedApps struct {
	placedApps
	got *serverapps.ServerAppApply
}

func (s seatedApps) Apply(_ context.Context, _ string, in serverapps.ServerAppApply, _ serverapps.By) (serverapps.ServerAppApplied, error) {
	*s.got = in
	return serverapps.ServerAppApplied{}, nil
}

func TestAnAgentNamesADiskByItsName(t *testing.T) {
	t.Parallel()
	list := disks.DiskList{Servers: []disks.DiskServer{
		{Main: true, Disks: []disks.Disk{{Main: true}, {ID: "id-big", Name: "Big"}}},
		{Disks: []disks.Disk{{ID: "id-far", Name: "Far"}}},
	}}
	got := serverapps.ServerAppApply{}
	tools := serverTools(Deps{
		ServerApps: func(context.Context) serverapps.Service { return seatedApps{got: &got} },
		Disks:      func(context.Context) (disks.DiskList, error) { return list, nil },
	})
	tool := tools[slices.IndexFunc(tools, func(x Tool) bool { return x.Name == "server_app_apply" })]
	for name, want := range map[string]string{"": "", "Main disk": "", "big": "id-big", "Far": "refused", "sdb": "refused"} {
		got = serverapps.ServerAppApply{Seat: "refused"}
		_, err := tool.Call(t.Context(), Caller{}, json.RawMessage(`{"app":"notes","plan":"h","disk":"`+name+`"}`))
		if got.Seat != want || errors.Is(err, ErrArgs) != (want == "refused") {
			t.Errorf("%q: %q %v", name, got.Seat, err)
		}
	}
}

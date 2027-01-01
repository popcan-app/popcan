package toolbox

import (
	"context"
	"encoding/json"

	"github.com/popcan-app/popcan/internal/disks"
)

type diskThing struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Bytes int64  `json:"bytes"`
}

// diskFacts has nothing that is written on a disk or that names a drive: anybody could have written it.
type diskFacts struct {
	Server  string      `json:"server,omitempty"`
	Name    string      `json:"name"`
	Main    bool        `json:"main,omitempty"`
	Size    int64       `json:"size"`
	Free    int64       `json:"free"`
	State   string      `json:"state"`
	Health  string      `json:"health"`
	UsedFor string      `json:"usedFor,omitempty"`
	Things  []diskThing `json:"things"`
}

func disksTool(d Deps) Tool {
	return Tool{
		Name: "disks", Scope: disks.ScopeRead,
		Description: "The disks of the owner's servers: size and free room in bytes (-1 when not known), state, health, what each is used for and what lies on it. Health: fine, cable (check the cable), soon (replace it soon), silent (it does not tell). Only the owner changes anything about a disk, in the panel under Settings, Server, Disks.",
		Schema:      obj(map[string]prop{}),
		Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
			if _, err := decode[struct{}](args); err != nil {
				return Result{}, err
			}
			list, err := d.Disks(ctx)
			if err != nil {
				return Result{}, err
			}
			out := []diskFacts{}
			for _, s := range list.Servers {
				for _, v := range s.Disks {
					x := diskFacts{Server: s.Name, Name: v.Name, Main: v.Main, Size: v.Size, Free: v.Free, State: v.State, Health: v.Health, UsedFor: v.UsedFor, Things: []diskThing{}}
					if v.Main {
						x.Name = "Main disk"
					}
					if s.State == "away" {
						x.State = s.State
					}
					for _, t := range v.Things {
						x.Things = append(x.Things, diskThing{t.Kind, t.Title, t.Bytes})
					}
					out = append(out, x)
				}
			}
			return jsonText(out)
		},
	}
}

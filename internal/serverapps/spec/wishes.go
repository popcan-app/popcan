package spec

import "slices"

// Wish is something the owner has to say yes to.
type Wish struct {
	Code    Code   `json:"code"`
	Service string `json:"service"`
	Subject string `json:"subject"`
	Write   bool   `json:"write"`
}

func (p Plan) Wishes() []Wish {
	out := []Wish{}
	for _, s := range p.Services {
		for _, m := range s.Mounts {
			if m.Kind == FromShared {
				out = append(out, Wish{Code: SharedCode(m.Name), Service: s.Name, Subject: m.Name, Write: !m.ReadOnly})
			}
		}
	}
	for _, c := range p.Connect {
		out = append(out, Wish{Code: OtherApp, Service: c.From, Subject: c.String(), Write: true})
	}
	for _, x := range p.Storage {
		if x.Use || x.Needed {
			out = append(out, Wish{Code: OwnBucket, Subject: x.Ask, Write: true})
		}
	}
	if w := p.Web; w != nil {
		if w.Outside {
			out = append(out, Wish{Code: OutsideOpen, Service: w.Service})
		}
		if w.SignIn == SignInApp {
			out = append(out, Wish{Code: AppSignIn, Service: w.Service})
		}
		for _, path := range w.Open {
			out = append(out, Wish{Code: OpenPath, Service: w.Service, Subject: path})
		}
	}
	return out
}

// SharedCode tells one shared folder from all of them.
func SharedCode(folder string) Code {
	if folder == "." {
		return AllShared
	}
	return SharedFolder
}

func (p Plan) Service(name string) (Service, bool) {
	for _, s := range p.Services {
		if s.Name == name {
			return s, true
		}
	}
	return Service{}, false
}

// GuessedMemory is what a service counts for that names no limit. It may take more, since the limit is a guess too.
const GuessedMemory int64 = 512 << 20

// Memory is the room all services together are given beside the other apps.
func (p Plan) Memory() int64 {
	var sum int64
	for _, s := range p.Services {
		switch l := s.Limits; {
		case l.MemoryFrom == MemoryDefault:
			sum += min(l.Memory, GuessedMemory)
		case l.MemoryFrom == MemoryHint && l.Reserved > 0:
			sum += min(l.Memory, max(l.Reserved, GuessedMemory))
		default:
			sum += l.Memory
		}
	}
	return sum
}

// MemoryOf is Memory for some of the services.
func (p Plan) MemoryOf(services ...string) int64 {
	p.Services = slices.DeleteFunc(slices.Clone(p.Services), func(s Service) bool { return !slices.Contains(services, s.Name) })
	return p.Memory()
}

// Texts are all texts of the plan that can hold a secret or the app's own address.
func (p Plan) Texts() []Text {
	var out []Text
	for _, s := range p.Services {
		out = append(append(out, s.Entrypoint...), s.Command...)
		for _, v := range s.Env {
			out = append(out, v.Value)
		}
		if s.Health != nil {
			out = append(out, s.Health.Test...)
		}
	}
	for _, c := range p.Configs {
		out = append(out, c.Content)
	}
	for _, f := range p.Files {
		if len(f.Fill) > 0 {
			out = append(out, f.Fill)
		}
	}
	return out
}

// HoldsAddress says that the containers of the app are made with its own address, and anew when that changes.
func (p Plan) HoldsAddress() bool {
	return slices.ContainsFunc(p.Texts(), func(t Text) bool {
		return slices.ContainsFunc(t, func(x Part) bool { return x.Address != "" })
	})
}

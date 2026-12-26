package spec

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
		if s.Limits.MemoryFrom == MemoryDefault {
			sum += min(s.Limits.Memory, GuessedMemory)
			continue
		}
		sum += s.Limits.Memory
	}
	return sum
}

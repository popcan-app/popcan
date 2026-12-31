package compose

import (
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var (
	serviceName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	userName    = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31}(:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31})?$`)
	groupName   = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31}$`)
	capability  = regexp.MustCompile(`^[a-zA-Z_]{1,40}$`)
	signal      = regexp.MustCompile(`^([1-9][0-9]?|[A-Z][A-Z0-9]{1,9}([+-][0-9]{1,2})?)$`)
	varName     = regexp.MustCompile(`^[^=\x00-\x20\x7f][^=\x00-\x1f\x7f]{0,255}$`)
)

func (r *reader) takeAliases(services *node) {
	r.aliases = map[string]*node{}
	for _, f := range services.keys {
		r.aliases[f.name] = f.at
	}
}

func (r *reader) alias(s *spec.Service, n *node, name string) {
	if !serviceName.MatchString(name) || isPopcans(name) {
		r.refuse(n, spec.BadName, name)
		return
	}
	if name == s.Name || slices.Contains(s.Names, name) {
		return
	}
	if _, taken := r.aliases[name]; taken {
		r.refuse(n, spec.NameTaken, name)
		return
	}
	r.aliases[name] = n
	s.Names = append(s.Names, name)
}

func (r *reader) service(f field) spec.Service {
	s := spec.Service{
		Name: f.name, Names: []string{}, Groups: []string{}, Env: []spec.Var{}, Mounts: []spec.Mount{}, Ports: []spec.Port{},
		Hosts: []spec.Host{}, Needs: []spec.Need{}, DropCaps: []string{}, Restart: spec.Restart{When: spec.RestartNever},
		Stop: spec.Stop{Grace: 10 * time.Second}, Limits: spec.Limits{Processes: DefaultProcesses},
	}
	if f.node.kind != mapping {
		r.refuse(f.at, spec.Missing, "image")
		return s
	}
	image, timeFile := false, false
	var hint int64
	extra := func(n *node) {
		if v, ok := r.word(n); ok {
			r.say(spec.Dropped, n, spec.ExtraName, v)
			r.alias(&s, n, v)
		}
	}
	said := map[*int64]bool{}
	once := func(n *node, to *int64, v int64, ok bool) {
		switch {
		case !ok:
		case said[to] && *to != v:
			r.refuse(n, spec.KeyTwice, n.raw)
		default:
			*to, said[to] = v, true
		}
	}
	memory := func(n *node) {
		v, ok := r.size(n, minMemory, maxMemory)
		once(n, &s.Limits.Memory, v, ok)
	}
	processes := func(n *node) {
		v, ok := r.number(n, 1, maxProcesses)
		once(n, &s.Limits.Processes, v, ok)
	}
	cpus := func(n *node) {
		v, ok := r.cpus(n)
		once(n, &s.Limits.MilliCPU, v, ok)
	}
	reserved := func(n *node) {
		v, ok := r.size(n, 0, maxMemory)
		once(n, &hint, v, ok)
	}
	part := func(name string) func(*node) { return r.never(spec.MachinePart, name) }
	r.each(f.node, map[string]func(*node){
		"image":          func(n *node) { image = true; s.Image = r.image(n) },
		"command":        func(n *node) { s.Command = r.line(n) },
		"entrypoint":     func(n *node) { s.Entrypoint = r.line(n) },
		"environment":    func(n *node) { r.environment(&s, n) },
		"env_file":       func(*node) {},
		"volumes":        func(n *node) { timeFile = r.mounts(&s, n) },
		"tmpfs":          func(n *node) { r.tmpfs(&s, n) },
		"configs":        func(n *node) { r.useTexts(&s, n, configKey) },
		"ports":          func(n *node) { r.readPorts(&s, n) },
		"expose":         func(n *node) { r.expose(&s, n) },
		"restart":        func(n *node) { r.restart(&s, n) },
		"container_name": extra,
		"hostname":       extra,
		"network_mode":   r.networkMode,
		"networks":       func(n *node) { r.useNetworks(&s, n) },
		"depends_on":     func(n *node) { r.needs(&s, n) },
		"healthcheck":    func(n *node) { s.Health = r.health(n) },
		"deploy": func(n *node) {
			r.each(n, map[string]func(*node){
				"resources": func(n *node) {
					r.each(n, map[string]func(*node){
						"limits": func(n *node) {
							r.each(n, map[string]func(*node){"memory": memory, "cpus": cpus, "pids": processes})
						},
						"reservations": func(n *node) {
							r.each(n, map[string]func(*node){
								"memory":  reserved,
								"cpus":    r.drop(spec.OwnRules, "cpus"),
								"devices": r.never(spec.Graphics, "devices"),
							})
						},
					})
				},
			})
		},
		"mem_limit":       memory,
		"mem_reservation": reserved,
		"memswap_limit":   r.drop(spec.SwapFixed, ""),
		"cpus":            cpus,
		"pids_limit":      processes,
		"shm_size": func(n *node) {
			if v, ok := r.size(n, 0, maxShared); ok {
				s.Limits.SharedMemory = v
			}
		},
		"ulimits": func(n *node) { r.files(&s, n) },
		"stop_grace_period": func(n *node) {
			if v, ok := r.span(n, maxGrace); ok {
				s.Stop.Grace = v
			}
		},
		"stop_signal": func(n *node) { s.Stop.Signal, _ = r.match(n, signal) },
		"init":        r.set(&s.Init),
		"tty":         r.set(&s.TTY),
		"stdin_open":  r.set(&s.Stdin),
		"read_only":   r.set(&s.ReadOnly),
		"working_dir": func(n *node) {
			if v, ok := r.word(n); ok {
				if s.WorkingDir, ok = target(v); !ok {
					r.refuse(n, spec.BadTarget, v)
				}
			}
		},
		"cap_drop": func(n *node) {
			for _, c := range r.matches(n, capability) {
				s.DropCaps = append(s.DropCaps, strings.TrimPrefix(strings.ToUpper(c), "CAP_"))
			}
			slices.Sort(s.DropCaps)
			s.DropCaps = slices.Compact(s.DropCaps)
		},
		"user": func(n *node) {
			if s.User, _ = r.match(n, userName); s.User != "" {
				r.users[s.Name] = s.User
			}
		},
		"group_add":     func(n *node) { s.Groups = r.matches(n, groupName) },
		"extra_hosts":   func(n *node) { r.hosts(&s, n) },
		"security_opt":  func(n *node) { r.security(&s, n) },
		"cpu_shares":    r.drop(spec.OwnRules, "cpu_shares"),
		"logging":       r.drop(spec.OwnRules, "logging"),
		"profiles":      r.never(spec.WrongForm, "profiles"),
		"labels":        func(n *node) { r.labels(s.Name, n) },
		"cap_add":       r.never(spec.KernelRight, "cap_add"),
		"privileged":    r.privileged,
		"devices":       r.never(spec.Device, "devices"),
		"gpus":          r.never(spec.Graphics, "gpus"),
		"runtime":       r.never(spec.Graphics, "runtime"),
		"pid":           part("pid"),
		"ipc":           part("ipc"),
		"uts":           part("uts"),
		"userns_mode":   part("userns_mode"),
		"cgroup":        part("cgroup"),
		"cgroup_parent": part("cgroup_parent"),
		"sysctls":       part("sysctls"),
		"build":         r.never(spec.NotSupported, "build"),
		"develop":       r.never(spec.NotSupported, "develop"),
		"extends":       r.never(spec.NotSupported, "extends"),
		"secrets":       func(n *node) { r.useTexts(&s, n, secretKey) },
	})
	if !image {
		r.refuse(f.at, spec.Missing, "image")
	}
	s.Limits.MemoryFrom = spec.MemoryLimit
	switch {
	case s.Limits.Memory > 0:
	case hint > 0:
		s.Limits.Memory, s.Limits.MemoryFrom, s.Limits.Reserved = min(max(2*hint, DefaultMemory), maxMemory), spec.MemoryHint, hint
	default:
		s.Limits.Memory, s.Limits.MemoryFrom = DefaultMemory, spec.MemoryDefault
	}
	s.Limits.MemoryAndSwap = s.Limits.Memory
	if timeFile && r.vars.TZ != "" && !slices.ContainsFunc(s.Env, func(v spec.Var) bool { return v.Name == "TZ" }) {
		s.Env = append(s.Env, spec.Var{Name: "TZ", Value: spec.Plain(r.vars.TZ)})
	}
	slices.Sort(s.Names)
	sortBy(s.Env, func(v spec.Var) string { return v.Name })
	sortBy(s.Mounts, func(m spec.Mount) string { return m.Target })
	sortBy(s.Hosts, func(h spec.Host) string { return h.Name })
	sortBy(s.Needs, func(n spec.Need) string { return n.Service })
	sortPorts(s.Ports)
	s.Ports = slices.Compact(s.Ports)
	return s
}

func (r *reader) environment(s *spec.Service, n *node) {
	if n.kind == none {
		return
	}
	if n.kind != mapping {
		r.wrong(n, "")
		return
	}
	if len(n.keys) > maxList {
		r.refuse(n, spec.TooMuch, strconv.Itoa(maxList))
		return
	}
	for _, f := range n.keys {
		if !varName.MatchString(f.name) {
			r.refuse(f.at, spec.BadName, f.name)
			continue
		}
		if f.node.kind == none {
			value, known := r.known[f.name]
			if !known {
				r.say(spec.Dropped, f.at, spec.NoValue, f.name)
				continue
			}
			if r.answers(f.name) {
				if code := r.take(value); code != "" {
					r.refuse(f.at, code, f.name)
					continue
				}
			}
			s.Env = append(s.Env, spec.Var{Name: f.name, Value: value})
			continue
		}
		value, ok := r.words(f.node)
		if !ok {
			continue
		}
		if !canonical(f.node) {
			r.say(spec.Said, f.node, spec.NumberText, f.name)
		}
		s.Env = append(s.Env, spec.Var{Name: f.name, Value: value})
	}
}

func canonical(n *node) bool {
	switch n.tag {
	case "!!int":
		v, err := strconv.ParseInt(n.raw, 10, 64)
		return err == nil && strconv.FormatInt(v, 10) == n.raw
	case "!!float":
		v, err := strconv.ParseFloat(n.raw, 64)
		return err == nil && strconv.FormatFloat(v, 'f', -1, 64) == n.raw
	case "!!bool":
		return n.raw == "true" || n.raw == "false"
	}
	return true
}

func (r *reader) restart(s *spec.Service, n *node) {
	v, ok := r.word(n)
	if !ok {
		return
	}
	when, most, counted := strings.Cut(v, ":")
	switch when {
	case "no", "false":
	case "always", "unless-stopped":
		s.Restart.When = spec.RestartUnasked
	case "on-failure":
		s.Restart.When = spec.RestartFailed
		if counted {
			times, err := strconv.Atoi(most)
			if err != nil || times < 0 || times > maxRetries {
				r.refuse(n, spec.BadValue, v)
			}
			s.Restart.Most, counted = times, false
		}
	default:
		counted = true
	}
	if counted {
		r.refuse(n, spec.BadValue, v)
	}
}

func (r *reader) networkMode(n *node) {
	v, ok := r.word(n)
	switch {
	case !ok:
	case v == "host":
		r.refuse(n, spec.HostNetwork, "")
	case v == "" || v == "bridge" || v == "default":
		r.say(spec.Dropped, n, spec.OneNetwork, v)
	default:
		r.refuse(n, spec.OtherNetwork, v)
	}
}

func (r *reader) useNetworks(s *spec.Service, n *node) {
	r.say(spec.Dropped, n, spec.OneNetwork, "")
	if n.kind != mapping {
		return
	}
	for _, f := range n.keys {
		r.each(f.node, map[string]func(*node){
			"aliases": func(n *node) {
				for _, item := range r.items(n) {
					if v, ok := r.word(item); ok {
						r.alias(s, item, v)
					}
				}
			},
			"ipv4_address": r.never(spec.OtherNetwork, "ipv4_address"),
			"ipv6_address": r.never(spec.OtherNetwork, "ipv6_address"),
			"priority":     r.drop(spec.OneNetwork, "priority"),
		})
	}
}

func (r *reader) topNetworks(n *node) {
	r.say(spec.Dropped, n, spec.OneNetwork, "")
	if n.kind != mapping {
		return
	}
	for _, f := range n.keys {
		r.each(f.node, map[string]func(*node){
			"driver": func(n *node) {
				if v, ok := r.word(n); ok && v != "bridge" && v != "" {
					r.refuse(n, spec.OtherNetwork, v)
				}
			},
			"name": func(n *node) { _, _ = r.word(n) },
			"internal": func(n *node) {
				if v, ok := r.flag(n); ok && v {
					r.say(spec.Dropped, n, spec.OneNetwork, "internal")
				}
			},
			"labels": func(*node) {},
			"external": func(n *node) {
				if v, ok := r.flag(n); ok && v {
					r.refuse(n, spec.OtherNetwork, "external")
				}
			},
			"ipam": r.never(spec.OtherNetwork, "ipam"),
		})
	}
}

func (r *reader) needs(s *spec.Service, n *node) {
	if n.kind == none {
		return
	}
	if n.kind != mapping {
		r.wrong(n, "")
		return
	}
	for _, f := range n.keys {
		need, required := spec.Need{Service: f.name, Until: spec.Started}, true
		r.each(f.node, map[string]func(*node){
			"condition": func(n *node) {
				v, ok := r.word(n)
				switch v {
				case "service_started":
				case "service_healthy":
					need.Until = spec.Healthy
				case "service_completed_successfully":
					need.Until = spec.Completed
				default:
					if ok {
						r.refuse(n, spec.BadValue, v)
					}
				}
			},
			"required": r.set(&required),
			"restart":  r.set(&need.Restart),
		})
		need.Optional = !required
		s.Needs = append(s.Needs, need)
	}
}

func (r *reader) order(services *node) {
	waits, users := map[string]int{}, map[string][]string{}
	for i := range r.plan.Services {
		s := &r.plan.Services[i]
		s.Needs = slices.DeleteFunc(s.Needs, func(n spec.Need) bool {
			at := services.get(s.Name).get("depends_on")
			if services.get(n.Service) != nil {
				return false
			}
			switch _, there := r.complete().Service(n.Service); {
			case r.hard[[2]string{s.Name, n.Service}]:
			case there && !n.Optional:
				r.refuse(at, spec.HardNeed, n.Service)
			case there:
			case n.Optional:
				r.say(spec.Dropped, at, spec.UnknownService, n.Service)
			default:
				r.refuse(at, spec.UnknownService, n.Service)
			}
			return true
		})
		waits[s.Name] = len(s.Needs)
		for _, n := range s.Needs {
			users[n.Service] = append(users[n.Service], s.Name)
		}
	}
	r.plan.Order = []string{}
	for {
		var ready []string
		for name, left := range waits {
			if left == 0 {
				ready = append(ready, name)
			}
		}
		if len(ready) == 0 {
			break
		}
		slices.Sort(ready)
		for _, name := range ready {
			delete(waits, name)
			for _, u := range users[name] {
				waits[u]--
			}
		}
		r.plan.Order = append(r.plan.Order, ready...)
	}
	for _, f := range services.keys {
		if _, stuck := waits[f.name]; stuck && !f.node.get("depends_on").empty() {
			r.refuse(f.node.get("depends_on"), spec.NeedsItself, f.name)
		}
	}
}

func (r *reader) health(n *node) *spec.Health {
	h := spec.Health{Interval: 30 * time.Second, Timeout: 30 * time.Second, StartInterval: 5 * time.Second, Retries: 3}
	if n.empty() {
		return nil
	}
	set := false
	span := func(to *time.Duration, least time.Duration) func(*node) {
		return func(n *node) {
			set = true
			if v, ok := r.span(n, maxSpan); ok {
				*to = max(v, least)
			}
		}
	}
	r.each(n, map[string]func(*node){
		"test": func(n *node) {
			set = true
			if n.kind == scalar {
				if t, ok := r.words(n); ok {
					h.Test = []spec.Text{spec.Plain("CMD-SHELL"), t}
				}
				return
			}
			h.Test = r.line(n)
			first := ""
			if len(h.Test) > 0 {
				first, _ = h.Test[0].Plain()
			}
			switch {
			case first == "NONE" && len(h.Test) == 1:
				h.Off, h.Test = true, nil
			case first == "CMD" && len(h.Test) > 1, first == "CMD-SHELL" && len(h.Test) == 2:
			default:
				r.wrong(n, "")
			}
		},
		"interval":       span(&h.Interval, time.Second),
		"timeout":        span(&h.Timeout, time.Second),
		"start_period":   span(&h.StartPeriod, 0),
		"start_interval": span(&h.StartInterval, time.Second),
		"retries": func(n *node) {
			set = true
			if v, ok := r.number(n, 1, maxRetries); ok {
				h.Retries = int(v)
			}
		},
		"disable": r.set(&h.Off),
	})
	switch {
	case h.Off:
		return &spec.Health{Off: true}
	case !set:
		return nil
	}
	return &h
}

func (r *reader) files(s *spec.Service, n *node) {
	r.each(n, map[string]func(*node){
		"nofile": func(n *node) {
			number := func(to *int64) func(*node) {
				return func(n *node) {
					if v, ok := r.number(n, 1, maxFiles); ok {
						*to = v
					}
				}
			}
			if n.kind == scalar {
				number(&s.Limits.OpenFiles)(n)
				s.Limits.OpenFilesFirst = s.Limits.OpenFiles
				return
			}
			r.each(n, map[string]func(*node){"soft": number(&s.Limits.OpenFilesFirst), "hard": number(&s.Limits.OpenFiles)})
			if s.Limits.OpenFiles == 0 || s.Limits.OpenFilesFirst == 0 || s.Limits.OpenFilesFirst > s.Limits.OpenFiles {
				r.refuse(n, spec.BadValue, "nofile")
			}
		},
	})
}

func (r *reader) hosts(s *spec.Service, n *node) {
	take := func(at *node, name, address string) {
		address = strings.Trim(address, "[] ")
		if isPopcans(name) {
			r.refuse(at, spec.BadName, name)
			return
		}
		if address == "host-gateway" && serviceName.MatchString(name) {
			r.say(spec.Dropped, at, spec.HostGateway, name)
			return
		}
		ip, err := netip.ParseAddr(address)
		if err != nil || ip.Zone() != "" || !serviceName.MatchString(name) {
			r.refuse(at, spec.BadValue, name)
			return
		}
		ip = ip.Unmap()
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			r.refuse(at, spec.MachineAddress, name)
			return
		}
		s.Hosts = append(s.Hosts, spec.Host{Name: name, Address: ip.String()})
	}
	if n.kind == mapping {
		for _, f := range n.keys {
			if v, ok := r.word(f.node); ok {
				take(f.at, f.name, v)
			}
		}
		return
	}
	for _, item := range r.items(n) {
		v, ok := r.word(item)
		if !ok {
			continue
		}
		name, address, equals := strings.Cut(v, "=")
		if !equals {
			name, address, _ = strings.Cut(v, ":")
		}
		take(item, name, address)
	}
}

func (r *reader) security(s *spec.Service, n *node) {
	for _, item := range r.items(n) {
		v, ok := r.word(item)
		switch {
		case !ok:
		case v == "no-new-privileges" || v == "no-new-privileges:true" || v == "no-new-privileges=true":
			s.Locked = true
		default:
			r.say(spec.Dropped, item, spec.SecurityOption, v)
		}
	}
}

func (r *reader) privileged(n *node) {
	if v, ok := r.flag(n); ok && v {
		r.refuse(n, spec.FullRights, "")
	} else if ok {
		r.say(spec.Dropped, n, spec.AlreadySo, "privileged")
	}
}

var (
	imageForm = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9.-]*(?::[0-9]{1,5})?/)?([a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*)(?::([A-Za-z0-9_][A-Za-z0-9_.-]{0,127}))?(?:@(sha256:[0-9a-f]{64}))?$`)
	anyDigit  = regexp.MustCompile(`[0-9]`)
	numeric   = regexp.MustCompile(`^(0x[0-9a-f]*|[0-9]+)$`)
)

func (r *reader) image(n *node) spec.Image {
	v, ok := r.word(n)
	if !ok {
		return spec.Image{}
	}
	i, ok := imageOf(v)
	if !ok {
		r.refuse(n, spec.BadImage, v)
		return spec.Image{}
	}
	if i.Digest == "" && !anyDigit.MatchString(i.Tag) {
		r.say(spec.Said, n, spec.MovingTag, i.Tag)
	}
	return i
}

func imageOf(v string) (spec.Image, bool) {
	m := imageForm.FindStringSubmatch(v)
	if m == nil || len(v) > 512 {
		return spec.Image{}, false
	}
	registry, path := strings.TrimSuffix(m[1], "/"), m[2]
	if registry != "" && !strings.ContainsAny(registry, ".:") && registry != "localhost" {
		if registry != strings.ToLower(registry) {
			return spec.Image{}, false
		}
		registry, path = "", registry+"/"+path
	}
	host, _, _ := strings.Cut(strings.ToLower(registry), ":")
	if last := host[strings.LastIndex(host, ".")+1:]; host != "" && (last == "" || last == "localhost" || numeric.MatchString(last)) {
		return spec.Image{}, false
	}
	if registry == "" || registry == "index.docker.io" {
		registry = "docker.io"
	}
	if registry == "docker.io" && !strings.Contains(path, "/") {
		path = "library/" + path
	}
	i := spec.Image{Source: strings.ToLower(registry) + "/" + path, Tag: m[3], Digest: m[4]}
	if i.Tag == "" && i.Digest == "" {
		i.Tag = "latest"
	}
	return i, true
}

package routing

import (
	"errors"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

var ErrRule = errors.New("routing: invalid rule")

const (
	ExitDirect = "direct"
	ExitBlock  = "block"
	MaxRules   = 200
)

type Condition struct {
	Kind  string `json:"kind" enum:"app,domain,net,time"`
	Value string `json:"value" maxLength:"255"`
}

type Rule struct {
	ID         string      `json:"id" maxLength:"32"`
	Enabled    bool        `json:"enabled"`
	Conditions []Condition `json:"conditions" maxItems:"8"`
	Exit       string      `json:"exit" maxLength:"64"`
	Note       string      `json:"note,omitempty" maxLength:"200"`
}

type Rules struct {
	Default string `json:"default" maxLength:"64"`
	Rules   []Rule `json:"rules" maxItems:"200"`
}

type Request struct {
	App  string
	Host string
	Addr netip.Addr
	Time time.Time
}

var (
	idRe     = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	domainRe = regexp.MustCompile(`^(\*\.)?([a-z0-9-]+\.)*[a-z0-9-]+$`)
	timeRe   = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d-([01]\d|2[0-3]):[0-5]\d$`)
)

func checkCondition(c Condition) error {
	v := c.Value
	switch c.Kind {
	case "app":
		if v == "" || len(v) > 255 {
			return ErrRule
		}
	case "domain":
		if !domainRe.MatchString(v) || len(v) > 253 {
			return ErrRule
		}
	case "net":
		if v == "local" {
			return nil
		}
		if _, err := netip.ParsePrefix(v); err != nil {
			return ErrRule
		}
	case "time":
		if !timeRe.MatchString(v) {
			return ErrRule
		}
	default:
		return ErrRule
	}
	return nil
}

func Check(r Rules, exits map[string]bool) (map[string]string, error) {
	if len(r.Rules) > MaxRules {
		return nil, ErrRule
	}
	known := func(e string) bool { return e == ExitDirect || e == ExitBlock || exits[e] }
	problems := map[string]string{}
	seen := map[string]bool{}
	for _, rule := range r.Rules {
		if !idRe.MatchString(rule.ID) || seen[rule.ID] || len(rule.Conditions) == 0 || len(rule.Conditions) > 8 {
			return nil, ErrRule
		}
		seen[rule.ID] = true
		for _, c := range rule.Conditions {
			if err := checkCondition(c); err != nil {
				return nil, err
			}
		}
		if !known(rule.Exit) {
			problems[rule.ID] = "exit"
		}
	}
	if r.Default != "" && !known(r.Default) {
		problems["default"] = "exit"
	}
	return problems, nil
}

func minutes(s string) int {
	h, _ := strconv.Atoi(s[:2])
	m, _ := strconv.Atoi(s[3:5])
	return h*60 + m
}

func local(a netip.Addr) bool {
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast()
}

func matches(c Condition, q Request) bool {
	host := strings.ToLower(strings.TrimSuffix(q.Host, "."))
	switch c.Kind {
	case "app":
		if c.Value == q.App {
			return true
		}
		cp, cu, cok := deviceapi.ParseAppTarget(c.Value)
		qp, _, qok := deviceapi.ParseAppTarget(q.App)
		return cok && qok && cu == 0 && cp == qp
	case "domain":
		if rest, ok := strings.CutPrefix(c.Value, "*."); ok {
			return strings.HasSuffix(host, "."+rest)
		}
		return host == c.Value
	case "net":
		a := q.Addr
		if !a.IsValid() {
			var err error
			if a, err = netip.ParseAddr(host); err != nil {
				return false
			}
		}
		a = a.Unmap()
		if c.Value == "local" {
			return local(a)
		}
		p, err := netip.ParsePrefix(c.Value)
		return err == nil && p.Contains(a)
	case "time":
		from, to := minutes(c.Value[:5]), minutes(c.Value[6:])
		now := q.Time.Hour()*60 + q.Time.Minute()
		if from <= to {
			return now >= from && now < to
		}
		return now >= from || now < to
	}
	return false
}

func Match(r Rules, q Request) int {
	for i, rule := range r.Rules {
		if !rule.Enabled {
			continue
		}
		ok := true
		for _, c := range rule.Conditions {
			if !matches(c, q) {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

func Exit(r Rules, q Request) string {
	if i := Match(r, q); i >= 0 {
		return r.Rules[i].Exit
	}
	if r.Default == "" {
		return ExitDirect
	}
	return r.Default
}

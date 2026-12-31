package ical

import (
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/contentline"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxAlarms = 20
	MaxPeople = 200
)

// Alarm is a reminder: at a moment, or so long before the start or the end. A negative Before is after it.
type Alarm struct {
	At      time.Time
	Before  time.Duration
	FromEnd bool
	Email   bool
}

const (
	AnswerYes     = "yes"
	AnswerNo      = "no"
	AnswerMaybe   = "maybe"
	AnswerWaiting = "waiting"
)

type Person struct {
	Name, Address string
	Organizer     bool
	Optional      bool
	// Answer is empty when nobody asked for one.
	Answer string
}

type Detail struct {
	Cancelled bool
	Alarms    []Alarm
	People    []Person
	// More is how many people there are beyond MaxPeople.
	More int
}

// Detail is what else is known of an event, or of one time of it.
func (o *Object) Detail(at *time.Time) Detail {
	c := o.main()
	if at != nil {
		if one := o.changed()[at.Unix()]; one != nil {
			c = one
		}
	}
	if c == nil {
		if c = o.first(); c == nil {
			return Detail{}
		}
	}
	d := Detail{Cancelled: strings.EqualFold(strings.TrimSpace(c.value("STATUS")), "CANCELLED")}
	for _, a := range c.subs("VALARM") {
		if al, ok := o.alarm(a); ok && len(d.Alarms) < MaxAlarms {
			d.Alarms = append(d.Alarms, al)
		}
	}
	known := map[string]int{}
	for _, p := range c.parts {
		if p.sub != nil || p.prop.Name != "ORGANIZER" && p.prop.Name != "ATTENDEE" {
			continue
		}
		who := person(p.prop.Line)
		key := strings.ToLower(who.Address)
		if key == "" {
			key = who.Name
		}
		if key == "" {
			continue
		}
		if i, ok := known[key]; ok {
			old := &d.People[i]
			old.Organizer = old.Organizer || who.Organizer
			if who.Answer != "" {
				old.Answer, old.Optional = who.Answer, who.Optional
			}
			if old.Name == "" {
				old.Name = who.Name
			}
			continue
		}
		if len(d.People) == MaxPeople {
			d.More++
			continue
		}
		known[key] = len(d.People)
		d.People = append(d.People, who)
	}
	return d
}

func (o *Object) first() *component {
	if all := o.root.subs(event); len(all) > 0 {
		return all[0]
	}
	return nil
}

func (o *Object) alarm(c *component) (Alarm, bool) {
	action := strings.ToUpper(strings.TrimSpace(c.value("ACTION")))
	t, ok := c.get("TRIGGER")
	// Apple writes the action NONE for an alarm the owner took away.
	if !ok || action == "NONE" {
		return Alarm{}, false
	}
	a := Alarm{Email: action == "EMAIL", FromEnd: strings.EqualFold(t.Param("RELATED"), "END")}
	v := strings.TrimSpace(t.Value)
	if after, neg := strings.CutPrefix(v, "-"); neg || strings.HasPrefix(v, "P") || strings.HasPrefix(v, "+P") {
		d, _ := ParseDuration(after)
		if d == 0 && !strings.Contains(after, "0") {
			return Alarm{}, false
		}
		if a.Before = d; !neg {
			a.Before = -d
		}
		return a, true
	}
	at, f, ok := o.clock.read(t.Line)
	a.At, a.FromEnd = at.UTC(), false
	return a, ok && !f.day
}

func person(l contentline.Line) Person {
	address := textcap.Line(l.Value, 320)
	if len(address) > 7 && strings.EqualFold(address[:7], "mailto:") {
		address = address[7:]
	} else if !strings.Contains(address, "@") {
		// Outlook and Exchange write paths of their directory here.
		address = ""
	}
	p := Person{Name: textcap.Line(contentline.Unquote(l.Param("CN")), 200), Address: strings.TrimSpace(address), Organizer: l.Name == "ORGANIZER"}
	if address == "" {
		p.Address = textcap.Line(strings.TrimPrefix(strings.ToLower(l.Param("EMAIL")), "mailto:"), 320)
	}
	if p.Organizer {
		return p
	}
	p.Optional = strings.EqualFold(l.Param("ROLE"), "OPT-PARTICIPANT")
	switch strings.ToUpper(l.Param("PARTSTAT")) {
	case "ACCEPTED":
		p.Answer = AnswerYes
	case "DECLINED":
		p.Answer = AnswerNo
	case "TENTATIVE":
		p.Answer = AnswerMaybe
	default:
		p.Answer = AnswerWaiting
	}
	return p
}

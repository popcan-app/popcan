package askform

import (
	"strconv"
	"strings"
)

const (
	ChannelSMS  = "sms"
	ChannelMail = "mail"

	PeriodDay   = "day"
	PeriodWeek  = "week"
	PeriodMonth = "month"
)

// AskLimit is the limit on what agents send that a message did not fit in, and why it waits for the owner.
type AskLimit struct {
	Channel string `json:"channel" enum:"sms,mail"`
	Period  string `json:"period" enum:"day,week,month"`
	Used    int    `json:"used"`
	Limit   int    `json:"limit"`
	Count   int    `json:"count" doc:"How many places this message takes: 1 for an SMS, the recipients of a mail"`
	Task    string `json:"task,omitempty" doc:"The task whose own limit it is; empty for the limits of the whole server"`
	Name    string `json:"taskName,omitempty"`
}

var periodWords = map[string]string{PeriodDay: "today", PeriodWeek: "in 7 days", PeriodMonth: "in 30 days"}

// Text says which limit stopped the message, such as "5 of 5 SMS today". A limit of 0 lets nothing go by itself, so there is nothing to count.
func (l AskLimit) Text() string {
	if l.Limit == 0 {
		return l.always()
	}
	what := "SMS"
	if l.Channel == ChannelMail {
		what = "mail recipients"
	}
	out := strconv.Itoa(l.Used) + " of " + strconv.Itoa(l.Limit) + " " + what + " " + periodWords[l.Period]
	if l.Task != "" {
		out += " for this task"
	}
	if l.Used < l.Limit {
		out += ", and this message has " + strconv.Itoa(l.Count)
	}
	return out
}

func (l AskLimit) always() string {
	out := "every SMS"
	if l.Channel == ChannelMail {
		out = "every mail"
	}
	if l.Task != "" {
		out += " of this task"
	}
	return out + " waits for a yes"
}

// Note is what an agent reads about a message that waits, so that it neither sends it again nor in parts.
func (l AskLimit) Note() string {
	return "It waits for the owner because of a sending limit: " + l.Text() + ". It is not lost. Do not send it again, split it up or send it another way."
}

// Why is what the owner reads next to the message.
func (l AskLimit) Why() string {
	var b strings.Builder
	b.WriteString("It waits because of your sending limit: " + l.Text() + ". Allowing it sends this one message and raises no limit. ")
	if l.Task != "" {
		b.WriteString("Change the limit in Popcan, in the task.")
	} else {
		b.WriteString("Change the limit in Popcan, Agent settings, Approvals.")
	}
	return b.String()
}

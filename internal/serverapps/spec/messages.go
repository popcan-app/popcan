package spec

import "strconv"

// WayMessages and WayMail are where an app writes messages and mail to. Neither is a way of a kept plan, so neither holds an
// app in its place.
const (
	WayMessages = "messages"
	WayMail     = "mail"

	MessagesPort = 9002
	MailPort     = 9003
)

// What the services of an app get as the mail server.
const (
	GivenMailHost = "PopcanMailHost"
	GivenMailPort = "PopcanMailPort"
	GivenMailFrom = "PopcanMailFrom"
)

// Words of the steps of a Sending beside those of a Setting: where messages go, with the port, and the owner's address.
const (
	WordMessages  = "messages"
	WordOwnerMail = "ownermail"
)

// MessagesAt is what WordMessages stands for.
func MessagesAt() string { return PopcanHost + ":" + strconv.Itoa(MessagesPort) }

// Sending is how Popcan has one page of an app write to it. The blocks messages and mail of setup.yaml are each one Sending or
// a list of them, for an app of several programs. heads stand for all steps of one, as in a Setting. Where something in Set
// is taken, or There answers as described, the owner set it up and nothing is touched.
type Sending struct {
	// At is the service whose page is asked, empty for the main one. With are parts that have to be on.
	At   string           `json:"at,omitempty"`
	With []string         `json:"with,omitempty"`
	Set  map[string][]Var `json:"set,omitempty"`

	There *Step  `json:"there,omitempty"`
	Do    []Step `json:"do,omitempty"`
	// Check is asked after Do and before every Try, which knows the words it keeps.
	Check *Step `json:"check,omitempty"`
	// Try has the app send a test. Without it the first one that comes is the proof.
	Try *Step `json:"try,omitempty"`
}

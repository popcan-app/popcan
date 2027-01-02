// Package errtext turns errors into words for whoever is outside the code: a program, an agent, the owner.
package errtext

import (
	"slices"
	"strings"
)

const script = "script error: "

// packages are the names the errors of this module begin with.
var packages = strings.Fields(`
admin agent agentcli agentdata agenttools agreements ai apigen app appdataapi apphistory appinstall applive applook appmsg apppolicy appposts apps
appstore appupdates askform asks assets assist attest audio audit auth backup barcode binder blocklist bookings calendar call calls carry catalogue
changes chathints check closedlist clouds cloudtest config contacts contentline copies cron csvimport declare decode deviceapi deviceapitest
devicekeys devices devicesync disks docker doctor door dropbox egress engine examples exits exitspeed export fake fence filesapi fixes fleet folders
fritzbox gateway gitpack gitssh google googleaccounts help helper holes home homebox hooks housekeeping ical inbox link linkopen machine machines
machinetest mail mailbox mailparse mcpclient mcpservices mitm modelhttp netapply netdata netplan network npmget numbers objects oidc onedrive openvpn
osupdates packfile packs pagedef pages people phonefit pipe places portal public publicpage publish push region repair rest restic routing run runner
runs savedfiles schedule scripthost secrets sendlimits serverapps settings setup shelf sidecar signals signin sipua skills slots sources spec speech
sqlview stash stats store storepics takes tasks telephony tickets toolbox totp trace traffic tunnel typecheck upkeep usage vcard views voice volcopy
wallet weather webdav webhooks wgnet widgetdef widgetimage widgets wire wireguard work workspace
`)

// Plain is text without the names of packages it begins with. What a script said itself stays as it is.
func Plain(text string) string {
	for {
		if said, ok := strings.CutPrefix(text, script); ok && said != "" {
			return said
		}
		name, rest, ok := strings.Cut(text, ": ")
		if !ok || rest == "" {
			return text
		}
		if _, known := slices.BinarySearch(packages, name); !known {
			return text
		}
		text = rest
	}
}

// Of is Plain for an error, and for every error inside it.
func Of(err error) string {
	text := err.Error()
	switch e := err.(type) { //nolint:errorlint // walks the tree itself
	case interface{ Unwrap() error }:
		text = inside(text, e.Unwrap())
	case interface{ Unwrap() []error }:
		for _, in := range e.Unwrap() {
			text = inside(text, in)
		}
	}
	return Plain(text)
}

func inside(text string, err error) string {
	if err == nil || err.Error() == "" {
		return text
	}
	return strings.Replace(text, err.Error(), Of(err), 1)
}

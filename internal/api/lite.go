package api

import "github.com/popcan-app/popcan/internal/auth"

const liteRefusal = "this token is for everyday tools: over the API it reaches only the Wallet, Calendar and Contacts; the owner can give it the developer mode in Settings"

// liteOperations are all a lite token may call over REST, with its scopes. Anything new starts refused: an operation
// goes here only when it neither writes code nor reaches the phone, its traffic, app data or the owner's agent.
var liteOperations = map[string]bool{
	"wallet-summary": true, "wallet-changes": true, "wallet-list": true, "wallet-get": true, "wallet-offers": true, "wallet-tx-list": true,
	"wallet-create": true, "wallet-update": true, "wallet-delete": true, "wallet-status": true, "wallet-tx-add": true,
	"calendar-range": true, "calendar-sources": true, "calendar-get": true,
	"calendar-create": true, "calendar-update": true, "calendar-delete": true,
	"contacts-list": true, "contacts-labels": true, "contacts-get": true,
	"contacts-create": true, "contacts-update": true, "contacts-delete": true,
}

func mayCall(p auth.Principal, operation string) bool { return !p.Lite() || liteOperations[operation] }

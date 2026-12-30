// Package web gives the server the list of packages its panel is built from.
package web

import _ "embed"

// ThirdParty has one "name version licence" to a line. make web-licences writes it and make check compares it.
//
//go:embed THIRD-PARTY
var ThirdParty string

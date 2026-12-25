// Package authtest makes passwords cheap to hash in every test that imports it.
package authtest

import "github.com/popcan-app/popcan/internal/auth/internal/cost"

func init() { cost.Lower() }

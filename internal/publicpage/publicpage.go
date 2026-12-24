// Package publicpage holds what an agent needs to write a page for visitors: the types of popcan/public and an example.
package publicpage

import _ "embed"

// Declarations are the types of the module popcan/public.
//
//go:embed public.d.ts
var Declarations string

// Booking is a page on which visitors book a time in the owner's calendar.
//
//go:embed booking.tsx
var Booking string

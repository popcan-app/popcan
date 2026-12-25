// Package publicpage is the workspace's file kind for pages visitors open: one React file with server functions, which is
// checked, cut in two, built and kept. Nothing here serves a page or calls its functions.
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

// Poll is a page with a database of its own.
//
//go:embed poll.tsx
var Poll string

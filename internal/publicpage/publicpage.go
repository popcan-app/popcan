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

// Guide tells agents how to write a page.
//
//go:embed guide.md
var Guide string

// Contact sends mail and a notice and says why a call failed.
//
//go:embed contact.tsx
var Contact string

// Questions asks a model and keeps a small value.
//
//go:embed questions.tsx
var Questions string

// Countdown is a page with an npm package.
//
//go:embed countdown.tsx
var Countdown string

// Poll is a page with a database of its own.
//
//go:embed poll.tsx
var Poll string

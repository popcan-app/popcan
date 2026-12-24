# publicpage

What an agent needs to write a page for visitors, one React file with server functions (DECISIONS 278): `Declarations`, the types of `popcan/public`, and `Booking`, an example. `runner.Host.BuildPage` splits and builds such a file. It is a trial: no page can be saved, published or called yet, and no server offers the `calendar` that `bookings()` asks for.

The runtime of `popcan/public` is in `popcan-app/agents` (`packages/runner/src/public.ts`); a part added there is declared here in the same piece of work. The tests check the example with TypeScript and React's own types, and that wrong calls are errors.

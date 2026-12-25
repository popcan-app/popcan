# publicpage

The workspace's file kind for pages visitors open: `public/<name>/index.tsx`, one React file with server functions (DECISIONS 278, 283). Nothing here serves a page or calls its functions, and a page is no skill: it has no row among the skills, no approval and no reference anybody could call.

- **Types and examples**: `Declarations` are the types of `popcan/public`; `Poll` is a page with a database that can be saved today, and agents find both in `.popcan/`. `Booking` asks for a calendar no server offers yet, so it only serves the tests. The runtime of `popcan/public` is in `popcan-app/agents` (`packages/runner/src/public.ts`); a part added there is declared here in the same piece of work.
- **`Service.Check`** builds a source without keeping it: the bundler splits it (`runner.Host.BuildPage`), the server half is described and checked as a skill's module is (`skills.Service.Check`), needs no stranger may have are refused, and the types are checked with React's own (`typecheck.Checker.CheckPage`). A problem has the line of the page where the check knows it. The last 16 builds stay in memory, so an edit, its landing and keeping it build once.
- **`Service.Keep`** stores the pages of main in the table `public_pages` and forgets those that are gone. A page that cannot be built keeps its last build; its version then differs from that of the source, and the app tries again every hour. `recipe` is part of the version: raise it when the way pages are built changes.
- **React** is `React`, one version for all pages, the one of `web/package.json` (a test compares them). It comes through `npmget.Tree`, and only the files a browser build needs are sent on.
- **What visitors can read**: `Page.Shared` names the values both halves hold. Agents get it with every check (`programs[].shared`), and it is stored for the dialog that publishes a page. A private value only the component uses is not in it: visitors get everything the component uses.
- **`Page.Browser`** starts with the licence texts of the packages in it and is a file of its own (`Page.Script`). `Page.Document` is the HTML around it and only names that file.

Untrusted input (SEC-2): the source is parsed in the bundler and by the compiler, never here; `heading` reads the title and the description of what the bundler answered, with caps.

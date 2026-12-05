# Questions

What only the maintainer can decide, each with a recommended answer. An answered question moves to docs/DECISIONS.md.

## 1. Strings the panel needs that translations lacks

The sign-in, setup and command palette strings are in `web/src/i18n/pending/`. Recommended: move them into `popcan-app/translations` as namespaces `auth`, `commands` and `app`, then delete the pending files.

## 2. The popcan.app root key and the server's popcan.app ID

`internal/link` needs the root public key it pins and an identity (`pop1…`) to sign state requests. Neither exists yet, so news, achievements and support stay empty. Recommended: compile the root public key into the binary as a constant once the portal has generated it offline, and let the owner create or restore an ID (24-word phrase) from Settings → popcan.app, kept sealed in the Stash.

## 3. Support checkout parameters

The Support page opens the bundle's `siteUrl` with `amount`, `currency` and `period` (`month` or `once`). Recommended: the portal accepts exactly these three query parameters on that page and nothing else.

# Questions

What only the maintainer can decide, each with a recommended answer. An answered question moves to docs/DECISIONS.md.

## 1. Strings the panel needs that translations lacks

The sign-in, setup and command palette strings are in `web/src/i18n/pending/`. Recommended: move them into `popcan-app/translations` as namespaces `auth`, `commands` and `app`, then delete the pending files.

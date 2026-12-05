# Questions

What only the maintainer can decide, each with a recommended answer. An answered question moves to docs/DECISIONS.md.

## 1. Strings the panel needs that translations lacks

The sign-in, setup and command palette strings are in `web/src/i18n/pending/`. Recommended: move them into `popcan-app/translations` as namespaces `auth`, `commands` and `app`, then delete the pending files.

## 2. The sidecar listens on every interface of the device's network namespace

The sidecar shares the Android container's network namespace, so its port (7300) is reachable from apps on the device too; only the bearer token keeps them out. Recommended: when the device repository adds a way to pin the listener (D-10), bind it to the `popcan-devices` interface only, and keep the token check regardless.

## 3. Reaching sidecars on the internal network

`popcan-devices` is created `Internal`; the server joins it when it runs in a container (it finds itself by hostname when `/.dockerenv` exists). A server running directly on the host has no route into an internal bridge on every host. Recommended: support only the containerised server in production and keep `OpenNetwork` for the `it` tests.

## 4. Screen transport

The display stream polls `display.screenshot` and transcodes PNG to JPEG on the server, which costs CPU at 15 fps. The device repository is adding an `@popcan.screen` H.264 socket and JPEG screenshots with `quality`/`maxSize` (D-11). Recommended: switch the stream to H.264 over WebCodecs when the feature flag appears in hello and keep the screenshot path as the fallback.

## 5. Choosing the provider

`devices.provider` is read once when the server starts (`docker` by default, `fake` for development). Recommended: keep it that way and show "restart required" in the panel when it changes.

## 6. Traffic interception in the sidecar

`internal/mitm` is ready but the sidecar does not start it yet: it needs the server's `network.Service` decisions and per-device CA over the sidecar link. Recommended: add a server-to-sidecar control channel (pushed policy and CA leaf material) in the next devices change rather than having the sidecar call the server.

## 7. The popcan.app root key and the server's popcan.app ID

`internal/link` needs the root public key it pins and an identity (`pop1…`) to sign state requests. Neither exists yet, so news, achievements and support stay empty. Recommended: compile the root public key into the binary as a constant once the portal has generated it offline, and let the owner create or restore an ID (24-word phrase) from Settings → popcan.app, kept sealed in the Stash.

## 8. Support checkout parameters

The Support page opens the bundle's `siteUrl` with `amount`, `currency` and `period` (`month` or `once`). Recommended: the portal accepts exactly these three query parameters on that page and nothing else.

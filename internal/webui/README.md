# webui

Serves the built web panel (`web/`, built by `make web` into `static/`, which git ignores except a placeholder). Unknown paths fall back to `index.html` so client routes work; missing `/assets/*` are 404. Every response carries a strict CSP (no inline scripts, no frames), `nosniff`, `DENY` framing and `same-origin` referrers. Hashed assets are cached for a year; files with a fixed name, such as the push worker and the manifest, are asked for again each time.

The build keeps every script, style and other text asset only compressed (`web/compress.ts`): a Brotli and a gzip copy in the place of the file. The handler picks one by `Accept-Encoding` (Brotli first), with `Vary` and the type of the file itself, and unpacks the gzip copy for a client that takes neither. Browsers offer Brotli only over HTTPS, so gzip serves the panel over plain HTTP. Fonts are compressed already and `index.html` is under a kilobyte; both are served as they are.

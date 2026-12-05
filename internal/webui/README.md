# webui

Serves the built web panel (`web/`, built by `make web` into `static/`, which git ignores except a placeholder). Unknown paths fall back to `index.html` so client routes work; missing `/assets/*` are 404. Every response carries a strict CSP (no inline scripts, no frames), `nosniff`, `DENY` framing and `same-origin` referrers. Hashed assets are cached for a year.

# agenttools/websearch

Search engine results for agents without their own search (DECISIONS 126), used by the toolbox's `web_search`, which loads the page in a device's Chromium.

- `URL` builds the results URL of `duckduckgo` (its HTML version), `bing` or `google` for a query of 1 to 500 bytes of UTF-8 text, whitespace folded and the query escaped; the URL always passes `agenttools.ValidNavigateURL`. Unknown engines and empty or oversized queries are refused.
- `Results` turns a results page's links (from `web.snapshot`, untrusted) into results: DuckDuckGo's `/l/?uddg=`, Google's `/url?q=` and Bing's `/ck/a?u=a1<base64>` redirect links are unwrapped; the engine's own links, non-http(s) links, links with credentials or control characters, links without text and duplicates (fragments ignored) are dropped; at most `limit` (1 to 50). Texts go through `textcap.Line`.

Tests cover each engine's link forms, hostile links and the caps; `FuzzResults` checks that no result is anything but an http(s) link with clean text.

# traffic/decode

`Body(b, contentEncoding, truncated)` undoes a captured body's `Content-Encoding`: `gzip`, `deflate` (zlib-wrapped or raw), `br` (`andybalholm/brotli`) and `zstd` (`klauspost/compress`), pure Go, at most two layers applied in reverse order; `identity` and an empty header pass the body through.

Bodies are untrusted (SEC-2): the output stops at 4 MiB (`MaxOut`, against decompression bombs; the zstd window is capped at 8 MiB and its decoder runs single-threaded in low-memory mode), and a body the capture cut short decodes as far as it goes. Both set `Truncated`. Unknown encodings, more than two layers and streams that yield nothing are errors. Decoding happens when a body is read, never at ingest: the ring keeps the raw bytes and its 256 KiB cap applies before decompression. `FuzzBody` covers it.

# storetext

Texts of app stores as plain blocks (untrusted input, SEC-2): `Blocks` reads HTML or plain lines and keeps headings, paragraphs and list items as text, without tags, addresses, scripts or control characters, at most 256 KiB of source, 400 blocks and the given number of runes. `Link` keeps an `http` or `https` address with a host and without credentials.

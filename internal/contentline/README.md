# contentline

The content-line syntax shared by vCard (RFC 6350) and iCalendar (RFC 5545): unfolding, `group.NAME;PARAM=a,"b;c":value`, escapes and folding for output.

- `Parse` takes untrusted bytes and never panics (fuzzed). It drops a leading BOM, accepts CRLF or LF, unfolds continuation lines and skips lines it cannot read. It fails with `ErrTooLarge` past `Limits` (total bytes, lines, bytes per unfolded line); at most 32 parameters per line and 16 values per parameter are kept. Names are upper-cased; `TYPE` values are lower-cased; a bare parameter (`EMAIL;HOME:`) counts as a `TYPE`.
- Values stay raw: callers use `Unescape` (`\n`, `\,`, `\;`, `\\`) and `Split` (on an unescaped separator). Bytes are not checked as UTF-8; callers clean text before storing it.
- `Escape` and `Fold` write values back; `Fold` keeps lines within 75 octets without splitting a UTF-8 sequence.

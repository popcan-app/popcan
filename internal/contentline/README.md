# contentline

The content-line syntax shared by vCard (RFC 6350) and iCalendar (RFC 5545): unfolding, `group.NAME;PARAM=a,"b;c":value`, escapes and folding for output.

- `Parse` takes untrusted bytes and never panics (fuzzed). It drops a leading BOM, accepts CRLF or LF, unfolds continuation lines and skips lines it cannot read. It fails with `ErrTooLarge` past `Limits` (total bytes, lines, bytes per unfolded line); at most 32 parameters per line and 16 values per parameter are kept. Names are upper-cased; `TYPE` values are lower-cased; a bare parameter (`EMAIL;HOME:`) counts as a `TYPE`.
- `Read` keeps each line as a `Prop` with its bytes and folds, also a line that is no property (`Known` is false). Only line ends become CRLF and blank lines go. It joins the soft breaks of quoted-printable text and keeps the blank line that ends a picture, both of vCard 2.1. `Prop.With` changes a value and the named parameters and leaves the others as they were written; `Prop.Grouped` changes the group. `Parse` stands on it and has the same limits.
- `Quote` and `Unquote` are for parameter values, with the escapes of RFC 6868.
- Values stay raw: callers use `Unescape` (`\n`, `\,`, `\;`, `\\`) and `Split` (on an unescaped separator). Bytes are not checked as UTF-8; callers clean text before storing it.
- `Escape` and `Fold` write values back; `Fold` keeps lines within 75 octets without splitting a UTF-8 sequence.

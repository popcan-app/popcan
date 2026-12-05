# csvimport

Parses password exports (CSV) uploaded by the owner into logins for Stash. A declared untrusted-input boundary (SEC-2): the file is an upload.

- Columns are found by header name (`name`/`title`, `url`/`login_uri`, `username`/`login_username`/`email`, `password`/`login_password`, `note`/`notes`, `totp`/`login_totp`), so browser and password-manager exports both work; a file without a password column is `ErrFormat`.
- Caps: 1 MiB (`ErrTooLarge`), 5000 logins (the rest counted as skipped), 4096 bytes per field, 64 columns. Invalid UTF-8 is replaced; rows without a password or any name are skipped and counted.
- Pure (no I/O) and fuzzed (`FuzzParse`); never panics.

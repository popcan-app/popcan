# csvimport

Parses password exports (CSV) uploaded by the owner into logins for Stash. A declared untrusted-input boundary (SEC-2): the file is an upload.

- Columns are found by header name (`name`/`title`, `url`/`login_uri`, `username`/`login_username`/`email`, `password`/`login_password`, `note`/`notes`, `totp`/`login_totp`, `email address`), so browser and password-manager exports both work; a file without a password column is `ErrFormat`.
- Caps: 1 MiB (`ErrTooLarge`), 5000 logins (the rest counted as skipped), 4096 bytes per field, 64 columns. Invalid UTF-8 is replaced; rows without a password and one-time codes, or without any name, are skipped and counted.
- A url column may hold several sites and apps (`androidapp://com.pkg`), comma-separated (`Places`). After the first each needs its scheme, and nothing after a query or fragment counts, so a comma inside an address adds no site.
- Pure (no I/O) and fuzzed (`FuzzParse`); never panics.

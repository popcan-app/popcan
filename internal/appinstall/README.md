# appinstall

The one worker that brings apps and updates to the phone, and the inspection of uploaded app files.

- A job is a row of `app_jobs`. A unique index allows one unfinished job per package, `Claim` keeps the worker away while another operation updates the app, and the worker does one job at a time.
- Order of a job: the phone runs, nobody uses the app (`Busy`), the source's file goes to the phone under an id no client can name (`deviceapi.OwnUpload`), its SHA-256 and size are compared, the phone's package manager reads it, and package, version, signer, age and processor are compared (`Compare`). Then `Busy` again, and the install. The backup before updates comes before the download: it stops the phone, which then forgets uploads, so it waits until nobody uses the phone at all, and one copy serves every update of the next 30 minutes. An uploaded file gets no backup, as installs of files never did. An older version never goes over a newer one and `downgrade` is never sent.
- Waiting (`phone-off`, `agent`, `owner`, `source`) is not a failure: the worker looks again every 15 seconds and when woken. After a restart unfinished jobs start again; one whose version is already there is done, with the permissions the owner chose for a new app. Cancelling a job does not cut a backup short. An update of an app that was removed meanwhile ends as `removed` and never brings it back.
- Automatic updates (`Auto`) start only in the quiet hours, end with them, and leave a version that failed alone for a day. They do not wake a phone that sleeps or is off. They follow the same checks and the same waiting.
- `received` in a job counts the bytes of the download under way; it is kept in memory only.
- `Inspect` streams a file to the phone while hashing it and answers a verdict. The file installs only by the id of that answer. At most 4 files are kept, for 25 minutes; a file that cannot be installed is dropped at once. One upload is read at a time, and one that stands still for 30 seconds is ended.
- A store whose own app installs (`catalogue.Installer`) is started and waited for; its signature check is its own.
- Every end is an audit entry (`app-installed`, `app-updated`, `app-install-failed`) and a line of `internal/apphistory`. Reasons are codes, never text of a source or of the phone.

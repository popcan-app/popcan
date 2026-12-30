# setup

How far the owner's first setup is, so that Home can offer to go on with it (DECISIONS 335).

- `setup_steps` keeps when the owner left a step, and of the step `agent` what was chosen. The choices themselves live where they belong: agreements, settings, connections.
- A step whose text waits for the owner's word is open, whatever is stored: `services` while a service of `internal/agreements` is pending, `agent` while the rules of apps are not accepted (not after "no agent"), `stash` while its consent is not. So a changed text brings its step back.
- `Progress` also says whether what the step `agent` chose is connected, and why a phone that should be on is not up.
- The step `languages` has no text either: it is done once the owner left it, and the download it began goes on as a job of `internal/speech/local`.
- The step `backups` has no text to agree to: the plan and the key are operations of `internal/backup`. A key left for later is asked for again by Home.
- Restoring a backup of another server instead of all this is `RegisterArrival` of [internal/backup](../backup/README.md).
- Both operations are the owner's session alone. Nothing on the server waits for a finished setup.

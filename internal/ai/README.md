# ai

What skills and the router of models (`internal/models`) agree on: the roles, the calls with their limits, and the errors a skill's author may read. No I/O.

- Roles: `agent`, `fast`, `vision`, `image`, `stt`, `tts`, `embedding`. A call names a role, never a key, an address or a model.
- Every call has a `Check`; the router runs it too, so a caller that forgets it gains nothing. Audio is recognised by its first bytes (`AudioFormat`), never by what a script calls it.
- `Public` lists the errors whose text reaches scripts. Anything else becomes a plain failure.
- What a `Service` answers is untrusted.

Tests: `TestChecks`, `FuzzAudioFormat`.

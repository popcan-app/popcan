# hear

Listening without a model of its own: the endpointer that finds phrases in PCM16 mono 16 kHz, the listening session of the panel's microphone and the captions stream. A `Transcriber` writes a phrase down; `internal/speech` and `internal/calls` give one each.

## Guarantees

- **Endpointer.** Phrases start after 60 ms over an adaptive noise floor, keep 300 ms before that, count only after 200 ms and end after `EndMs` of quiet or `MaxMs` (`MaxPhrase`, 30 s, when 0). It is no recogniser.
- **Sessions.** `NewSession` follows the control messages of `/api/v1/voice/listen` (`contracts/speech`) and asks `pick` who writes a phrase down for its use; `NewCaptions` starts listening at once with phrases of at most 8 s and 500 ms of quiet at the end. Both write down one phrase at a time and drop phrases past 4 waiting with `busy`. Every text is one clean line of at most 4000 characters.
- **Errors.** `ErrUnset`, `ErrCloud`, `ErrConsent`, `ErrEmpty`, `ErrFailed` and `ErrRefused` are the codes `unset`, `cloud`, `consent`, `refused`, `failed` and `refused`; `internal/speech` aliases them.
- **No imports above it.** Nothing here imports the agent, the models or the calls, so every package may listen; the messages come from `contracts/speech`.

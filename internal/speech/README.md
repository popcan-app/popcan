# speech

Voice for the whole panel: what the owner says, written down by the model of the role `stt`, and text read aloud by the model of the role `tts` (DECISIONS 187). While a role has no model, the languages and voices on this server do its work ([local](local/README.md)).

## Guarantees

- **Only through the roles.** Speech goes to models only through `ai.Service` with the caller `voice`; nothing here holds an address or a key. A role on an agent app (`external`) or on a connection without its key is not used and says why in `Status`.
- **Consent per request.** A model whose address is not local is used only while `voice.cloud` is on, asked before every request; otherwise `ErrCloud`. The panel shows the host that would get the audio.
- **Whoever hears cuts the phrases.** A device finds them itself, also when the server writes them down, by the rule and the made sounds of `contracts/speech`. `hear.Endpointer` is the same rule for the captions the server makes; `hear/cuts_test.go` holds it to those sounds. It is no recogniser: a cough is a phrase, the model then hears nothing.
- **The listening socket.** `GET /api/v1/voice/listen` (owner's session only) speaks `contracts/speech`: `start` with the device's own number `phrase` and a `use`, PCM16 little-endian mono 16 kHz in binary messages of at most 32000 bytes, `end`, `cancel`. Each answer carries that number; the server remembers none. A phrase ends after 30 s by itself. At most 4 wait; one is written down at a time.
- **Each use has its own consent**, asked at `start` and again right before the sound goes to a model: `chat` that of `voice.cloud`, `phone` also `a11y.captions`, `call` that of `internal/calls`, which wants a live call of this very session whose notice was played. Without it the phrase gets `consent` and its sound is thrown away.
- **Live words** (`partial`) come for the chat alone, and only where the server is the machine of the device or has at least 4 processors with nobody waiting for one (`Deps.Spare`). Whether they may come is decided for each phrase.
- **What a device may do itself.** `GET /api/v1/speech/place` says for each use whether the device may write it down, or the first reason why not: `consent`, `key` (the owner gave the role to a model), `here` (server and device are one machine). `here` is read from the address of the request, which whoever asks can choose, so it decides a place and never a right.
- **Files for a device.** `GET /api/v1/speech/files/{sha256}` gives the files that this answer lists now and nothing else, with ranges, kept by the browser for a year. The checksum is compared with the list and never becomes a path. The script of the worker may start WebAssembly and fetch nothing; every other file is sandboxed.
- **One yes a day.** `POST /api/v1/speech/place/used` marks `used.device_speech` in the statistics. It carries nothing, and the list of activity leaves it out.
- **Reading aloud, sentence by sentence.** `GET /api/v1/voice/speak` (owner's session only) is a socket for one text of at most 1 MiB with its JSON. The page sends `start` with `text`, then `played` for each sentence it played. It gets `sentence` with the number `n`, `of` how many, `mime` and `language`, each followed by its sound in one binary message as the model made it, and at last `end`, or `error` with a code of the listening socket. At most 2 sentences are made that were not played.
- **Stop is closing the socket.** The request that runs is cancelled; the program of local speech ends after the sentence it is in, and no other one begins.
- **A broken line goes on.** `start` with `from`, the number wanted next, `waiting`, the sentences the page has and did not play, and the `language` of the last one. The server keeps nothing between two sockets: the same text gives the same sentences.
- **Secrets are hidden first, then the text is cut.** `Deps.Hide` sees the whole text, as it was written and again without its Markdown. Only then come the limit of 1500 characters and the sentences (`spoken.go`), so half a secret is never spoken. The router hides again in each sentence.
- **One voice for one answer.** Each sentence is a request of its own and carries the language of the one before, which decides where the sentence alone does not.
- **A sentence the voice cannot read is left out**; two in a row end the reading with `refused`.
- **Captions.** `Captioner` is the `stt` role for `hear.NewCaptions`, under the same consent, and counts the seconds it hears per day (`CaptionSeconds`, in `Status` as `captionSeconds`), together with a call's (`CountCaption`); `Deps.Usage` keeps the count in `caption_usage` for 31 days, so a restart does not reset it. Phrases are cut at 8 s and end after 500 ms of quiet, so a caption comes while somebody is still talking.
- **Speaking as samples.** `SpeakPCM` asks the `tts` role for WAV, decodes it (`audio.DecodeWAV`, PCM16 8–48 kHz, one or two channels) and resamples it to the rate asked, for the phone's microphone and for calls; at most 1000 bytes of text and 120 s of sound. A model that answers in another format is `failed`.
- **Captions come in whole phrases.** `Captioner` never asks for words while somebody speaks (`hear.Early`): that costs several times the work of the whole phrase, and no page shows them.

## hear

`internal/speech/hear` holds what listening needs and nothing else (the endpointer, the listening session and its messages, the errors), so `internal/calls` uses it without importing the agent through `speech`. `NewSession` is one connection of a device that sends whole phrases, `NewCaptions` a stream that is always listening.

## Not here

- Matching commands: the panel matches what was written down against the grammar in its own language (`web/src/lib/voice-grammar.ts`), with no model in between.
- The phone's microphone: `internal/api/devicesapi/microphone.go`.

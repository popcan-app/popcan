# notice

The ready-made phrases a caller hears: that the call is recorded (`recorded`), that it is recorded and turned into text by a model (`transcribed`), and the request to leave a message (`voicemail`). Pure data and lookups: `Languages`, `Text`, `Sound`.

- `phrases/phrases.json` holds the texts, `phrases/<language>-<kind>.ulaw` the same as raw G.711 u-law at 8 kHz, at most 6 seconds. A language the package does not have is English.
- The texts are product content in the languages callers hear, like a locale. A native speaker has not checked them yet (docs/QUESTIONS.md).
- The sound was made once with Piper from voices trained only on recordings in the public domain or under CC0, listed in `NOTICE`, and is not made on the server. The Ukrainian voice needs lower-case text. To make a phrase again: `piper -m <voice>.onnx`, then `ffmpeg` with silence cut at both ends, `highpass=f=150,lowpass=f=3600,loudnorm=I=-18:TP=-3:LRA=7`, `-ar 8000 -ac 1 -f mulaw`.

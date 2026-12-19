# assist

Voice requests the panel's command grammar does not cover, and the owner's own ways of saying commands (DECISIONS 188).

- `Resolve` sends one phrase with the screen's elements (`e1…`) and the owner's apps (`a1…`) to the `fast` role as the caller `voice`, with a schema that allows one action: open an app, act on an element, type, scroll, choose between up to five, a goal for assist, or none. `Read` maps the answer back to what was sent; an index that names nothing reads as `none`. `a11y.cloud` is the consent for a model that is not local (`ErrCloud`); no model for the role is `ErrUnset`.
- The model's answer is untrusted and never decides anything risky: the panel does an action like its own commands, through the mirror's guard, dictation or launching an app, and a goal runs as an assist chat whose risky steps wait in the Inbox (`internal/agent/assist.go`).
- Phrases: up to 200 pairs of what speech wrote down and the command it stands for, kept in `voice_phrases`; `ForgetPhrases` deletes them all. The panel matches them, not the server.
- API (owner session, scope `voice.use`): `voice-intent`, `voice-phrases`, `voice-phrase-add`, `voice-phrase-delete`, `voice-phrases-forget`.
